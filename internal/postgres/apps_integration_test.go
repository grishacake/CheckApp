package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"app-grabber-backend/internal/app"
	"app-grabber-backend/internal/model"
)

func TestAppsIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to test against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	storeCode := fmt.Sprintf("test_apps_%d", time.Now().UnixNano())
	var storeID int32
	if err := pool.QueryRow(ctx, `INSERT INTO public.stores (code, name) VALUES ($1, $1) RETURNING id`, storeCode).Scan(&storeID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cleanup, err := Open(cleanupCtx, dsn)
		if err != nil {
			t.Errorf("cleanup connection: %v", err)
			return
		}
		defer cleanup.Close()
		if _, err := cleanup.Exec(cleanupCtx, `
			WITH deleted AS (
				DELETE FROM public.store_apps WHERE store_id = $1 RETURNING app_id
			)
			DELETE FROM public.apps WHERE id IN (SELECT app_id FROM deleted)`, storeID); err != nil {
			t.Errorf("cleanup apps: %v", err)
		}
		if _, err := cleanup.Exec(cleanupCtx, `DELETE FROM public.stores WHERE id = $1`, storeID); err != nil {
			t.Errorf("cleanup store: %v", err)
		}
	})

	type snapshot struct {
		id                        int64
		appID, name               string
		card                      model.App
		scraped, created, updated time.Time
	}
	read := func(packageName string) snapshot {
		t.Helper()
		var got snapshot
		var metadata []byte
		err := pool.QueryRow(ctx, `
			SELECT sa.id, sa.app_id::text, a.name, sa.metadata, sa.scraped_at, a.created_at, a.updated_at
			FROM public.store_apps sa JOIN public.apps a ON a.id = sa.app_id
			WHERE sa.store_id = $1 AND sa.store_app_id = $2`, storeID, packageName).
			Scan(&got.id, &got.appID, &got.name, &metadata, &got.scraped, &got.created, &got.updated)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(metadata, &got.card); err != nil {
			t.Fatal(err)
		}
		return got
	}
	card := model.App{
		PackageName: "com.test.first", Name: storeCode + " original",
		StoreURL:  "https://play.google.com/store/apps/details?id=com.test.first",
		Developer: "Developer's name", IconURL: "https://example.com/icon.png",
		Category: "Education", Rating: 4.2, AgeRating: "3+",
		Metadata: model.Metadata{
			Screenshots:  []string{"https://cdn.example.org/shot.png"},
			RatingsCount: new(int64),
			Downloads:    &model.Downloads{Value: 1000, Precision: model.AtLeast},
		},
	}
	repo := NewAppRepository(pool)
	if err := repo.Save(ctx, storeCode, []model.App{card}); err != nil {
		t.Fatal(err)
	}
	first := read(card.PackageName)
	if !reflect.DeepEqual(first.card, card) || first.name != card.Name || first.appID == "" || first.scraped.IsZero() {
		t.Fatal("initial card was not persisted correctly")
	}
	if cached, err := repo.GetFresh(ctx, storeCode, card.PackageName, time.Hour); err != nil || !reflect.DeepEqual(cached, card) {
		t.Fatalf("fresh cache lookup failed: %v", err)
	}
	if !read(card.PackageName).scraped.Equal(first.scraped) {
		t.Fatal("cache read changed scraped_at")
	}
	if _, err := repo.GetFresh(ctx, storeCode, "com.test.missing", time.Hour); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("missing card: %v", err)
	}
	// Pre-metadata cards must refresh without losing the fallback or replacing IDs.
	if _, err := pool.Exec(ctx, `UPDATE public.store_apps SET metadata = jsonb_build_object(
		'package_name', store_app_id, 'name', 'Old card', 'category', 'Travel & Local', 'age_rating', 'Everyone')
		WHERE id = $1`, first.id); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetFresh(ctx, storeCode, card.PackageName, time.Hour); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("legacy cache should refresh: %v", err)
	}
	if found, err := repo.SearchByText(ctx, storeCode, card.PackageName, 5, time.Hour); err != nil || len(found) != 0 {
		t.Fatalf("legacy cache blocked provider search: %+v %v", found, err)
	}
	old, at, err := repo.Lookup(ctx, storeCode, card.PackageName)
	if err != nil || !old.Legacy || !at.Equal(first.scraped) || old.Category != "Путешествия и места" ||
		old.AgeGroup == nil || *old.AgeGroup != "family" || old.RatingsCount != nil {
		t.Fatalf("legacy fallback was lost: %+v %v", old, err)
	}
	if err := repo.Save(ctx, storeCode, []model.App{card}); err != nil {
		t.Fatal(err)
	}
	for _, timestamp := range []string{"NOW() - INTERVAL '25 hours'", "NOW() + INTERVAL '1 hour'"} {
		if _, err := pool.Exec(ctx, `UPDATE public.store_apps SET scraped_at = `+timestamp+` WHERE id = $1`, first.id); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.GetFresh(ctx, storeCode, card.PackageName, 24*time.Hour); !errors.Is(err, app.ErrNotFound) {
			t.Fatalf("stale or future-dated card was served: %v", err)
		}
	}
	card.Name = storeCode + " updated"
	card.Rating = 4.8
	if err := repo.Save(ctx, storeCode, []model.App{card}); err != nil {
		t.Fatal(err)
	}
	updated := read(card.PackageName)
	if updated.id != first.id || updated.appID != first.appID || !reflect.DeepEqual(updated.card, card) || updated.name != card.Name ||
		!updated.created.Equal(first.created) || !updated.scraped.After(first.scraped) || !updated.updated.After(first.updated) {
		t.Fatal("update replaced IDs, lost metadata, or failed to refresh timestamps")
	}
	second := card
	second.PackageName = "com.test.second"
	batch := []model.App{second, card}
	wantOrder := append([]model.App(nil), batch...)
	if err := repo.Save(ctx, storeCode, batch); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(batch, wantOrder) || read(second.PackageName).appID == first.appID {
		t.Fatal("repository reordered the response or merged packages by name")
	}

	// Concurrent overlapping batches in opposite orders must not deadlock or
	// leave duplicate store cards or unused parent products.
	results := make(chan error, 8)
	third := card
	third.PackageName = "com.test.concurrent"
	third.Name = storeCode + " concurrent"
	for i := 0; i < cap(results); i++ {
		go func(reverse bool) {
			cards := []model.App{card, third}
			if reverse {
				cards[0], cards[1] = cards[1], cards[0]
			}
			results <- repo.Save(ctx, storeCode, cards)
		}(i%2 == 0)
	}
	for i := 0; i < cap(results); i++ {
		if err := <-results; err != nil {
			t.Fatalf("concurrent save failed: %v", err)
		}
	}
	if got := read(third.PackageName); !reflect.DeepEqual(got.card, third) || got.appID == first.appID {
		t.Fatal("concurrent creation did not preserve an independent product")
	}
	// Failure on the second card must roll back the first card and its parent.
	invalid := []model.App{
		{PackageName: "com.test.rollbacka", Name: storeCode + " rollback"},
		{PackageName: "com.test.rollbackz", Name: strings.Repeat("x", 256)},
	}
	if err := repo.Save(ctx, storeCode, invalid); err == nil {
		t.Fatal("oversized name should fail and roll back the batch")
	}
	var cardCount, appCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM public.store_apps WHERE store_id = $1`, storeID).Scan(&cardCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM public.apps WHERE starts_with(name, $1)`, storeCode).Scan(&appCount); err != nil {
		t.Fatal(err)
	}
	if cardCount != 3 || appCount != 3 {
		t.Fatalf("duplicate rows or partial writes: cards=%d products=%d", cardCount, appCount)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.store_apps SET metadata = '{}'::jsonb WHERE store_id = $1 AND store_app_id = $2`, storeID, third.PackageName); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetFresh(ctx, storeCode, third.PackageName, time.Hour); err == nil || errors.Is(err, app.ErrNotFound) {
		t.Fatalf("corrupt metadata was accepted or reported as a cache miss: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.stores SET is_active = FALSE WHERE id = $1`, storeID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, storeCode, []model.App{card}); err == nil {
		t.Fatal("inactive store accepted a save")
	}
	if _, err := repo.GetFresh(ctx, storeCode, card.PackageName, time.Hour); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("inactive store served a cached card: %v", err)
	}

	// Re-activate store to verify full-text search.
	if _, err := pool.Exec(ctx, `UPDATE public.stores SET is_active = TRUE WHERE id = $1`, storeID); err != nil {
		t.Fatal(err)
	}
	ftsCard := model.App{
		PackageName: "com.test.searchapp",
		Name:        "Супер Мессенджер Pro",
	}
	if err := repo.Save(ctx, storeCode, []model.App{ftsCard}); err != nil {
		t.Fatalf("save for FTS: %v", err)
	}
	// Test Russian stem match
	foundRu, err := repo.SearchByText(ctx, storeCode, "мессенджеры", 5, time.Hour)
	if err != nil {
		t.Fatalf("search Russian stem: %v", err)
	}
	if len(foundRu) != 1 || foundRu[0].PackageName != ftsCard.PackageName {
		t.Fatalf("expected to find ftsCard by Russian stem, got %#v", foundRu)
	}
	// Test English word match
	foundEn, err := repo.SearchByText(ctx, storeCode, "Pro", 5, time.Hour)
	if err != nil {
		t.Fatalf("search English word: %v", err)
	}
	if len(foundEn) != 1 || foundEn[0].PackageName != ftsCard.PackageName {
		t.Fatalf("expected to find ftsCard by English word, got %#v", foundEn)
	}
	// Expired search window must return nothing
	foundExpired, err := repo.SearchByText(ctx, storeCode, "мессенджер", 5, time.Nanosecond)
	if err != nil {
		t.Fatalf("search expired: %v", err)
	}
	if len(foundExpired) != 0 {
		t.Fatalf("expected 0 results for expired window, got %d", len(foundExpired))
	}
	for _, query := range []string{ftsCard.PackageName, strings.ToUpper(ftsCard.PackageName), ftsCard.PackageName[1 : len(ftsCard.PackageName)-1]} {
		found, err := repo.SearchByText(ctx, storeCode, query, 5, time.Hour)
		if err != nil || len(found) == 0 || found[0].PackageName != ftsCard.PackageName {
			t.Fatalf("package fragment %q: results=%+v err=%v", query, found, err)
		}
	}
	for _, query := range []string{"%", "__missing_fragment__"} {
		found, err := repo.SearchByText(ctx, storeCode, query, 5, time.Hour)
		if err != nil || len(found) != 0 {
			t.Fatalf("literal fragment %q: %+v %v", query, found, err)
		}
	}

}
