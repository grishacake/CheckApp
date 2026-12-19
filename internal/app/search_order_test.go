package app

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"app-grabber-backend/internal/model"
)

func TestOrderedSearchReadsFreshCardsInProviderOrder(t *testing.T) {
	ctx := context.Background()
	const ttl = time.Hour
	stored := map[string]model.App{}
	hits := 0
	source := storeSearchFunc(func(context.Context, string, int) ([]model.App, error) {
		hits++
		return []model.App{
			{PackageName: "org.telegram.messenger", Name: "Telegram"},
			{PackageName: "com.telegram.clone", Name: "Telegram"},
		}, nil
	})
	repo := cacheCardsStub{
		save: func(_ context.Context, store string, cards []model.App) error {
			for _, c := range cards {
				stored[c.PackageName] = c
			}
			return nil
		},
		get: func(_ context.Context, store, id string, age time.Duration) (model.App, error) {
			if store != "apkpure" || age != ttl {
				t.Fatalf("store=%s, ttl=%v", store, age)
			}
			card, ok := stored[id]
			if !ok {
				return model.App{}, ErrNotFound
			}
			return card, nil
		},
		search: func(_ context.Context, store, query string, n int, age time.Duration) ([]model.App, error) {
			if query != "com.tele" {
				t.Fatal("unexpected local ranking by package name")
			}
			return []model.App{stored["com.telegram.clone"]}, nil
		},
	}
	c := NewCatalog(nil, source, repo, "apkpure", time.Minute).WithSearchTTL(ttl).WithSearchOrderCache()
	first, err := c.Search(ctx, "telegram", 5)
	if err != nil || len(first) != 2 || hits != 1 {
		t.Fatalf("cold: %v %v", first, err)
	}
	stored[first[0].PackageName] = model.App{PackageName: first[0].PackageName, Name: "Telegram Updated"}
	again, err := c.Search(ctx, "Telegram", 5)
	if err != nil || len(again) != 2 || again[0].Name != "Telegram Updated" || again[1].PackageName != first[1].PackageName || hits != 1 {
		t.Fatalf("warm: %v hits=%d err=%v", again, hits, err)
	}
	local, err := c.Search(ctx, "com.tele", 5)
	if err != nil || len(local) != 1 || local[0].PackageName != "com.telegram.clone" || hits != 1 {
		t.Fatalf("fragment: %v %v", local, err)
	}
	delete(stored, first[1].PackageName)
	refreshed, err := c.Search(ctx, "telegram", 5)
	if err != nil || !reflect.DeepEqual(refreshed, first) || hits != 2 {
		t.Fatalf("stale: %v hits=%d err=%v", refreshed, hits, err)
	}
	c.cards = cacheCardsStub{get: func(context.Context, string, string, time.Duration) (model.App, error) {
		return model.App{}, errors.New("database unavailable")
	}}
	if _, err := c.Search(ctx, "telegram", 5); !errors.Is(err, ErrCacheRead) || hits != 2 {
		t.Fatalf("failure: %v hits=%d", err, hits)
	}
}

func TestSearchOrderExpirationAndLimit(t *testing.T) {
	var order searchOrder
	cards := []model.App{{PackageName: "org.app"}}
	order.put("expired", 5, cards, -time.Minute)
	order.put("active", 5, cards, time.Hour)
	if order.get("expired", 5) != nil || order.get("active", 2) != nil || order.get("active", 5) == nil {
		t.Fatal("expired entry or wrong limit")
	}
	for range len(order.entries) {
		order.put("another", 5, cards, time.Hour)
	}
	if order.get("active", 5) != nil {
		t.Fatal("old queries must be evicted")
	}
}
