package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"app-grabber-backend/internal/model"
)

// PostgreSQL ranks matches by title and package name, which can put a clone
// above the original app. Remember only the ordered IDs for recent queries.
// The cards themselves still come from PostgreSQL and obey the search TTL.
type searchOrder struct {
	mu      sync.Mutex
	entries [128]orderedQuery
	next    int
}

type orderedQuery struct {
	query   string
	limit   int
	ids     []string
	expires time.Time
}

// WithSearchOrderCache preserves a provider's ranking across repeated searches.
func (c *Catalog) WithSearchOrderCache() *Catalog {
	c.order = &searchOrder{}
	return c
}

func (s *searchOrder) put(query string, limit int, cards []model.App, ttl time.Duration) {
	ids := make([]string, len(cards))
	for i, card := range cards {
		ids[i] = card.PackageName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[s.next] = orderedQuery{strings.ToLower(query), limit, ids, time.Now().Add(ttl)}
	s.next = (s.next + 1) % len(s.entries)
}

func (s *searchOrder) get(query string, limit int) []string {
	query = strings.ToLower(query)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := 0; i < len(s.entries); i++ {
		entry := s.entries[(s.next+len(s.entries)-1-i)%len(s.entries)]
		if entry.query == query && entry.limit == limit && time.Now().Before(entry.expires) {
			return entry.ids
		}
	}
	return nil
}

func (c *Catalog) cachedSearch(ctx context.Context, query string, limit int) ([]model.App, error) {
	if c.order == nil {
		return c.cards.SearchByText(ctx, c.store, query, limit, c.searchTTL)
	}
	ids := c.order.get(query, limit)
	if len(ids) == 0 && strings.Contains(query, ".") {
		// Keep partial package-name lookup even before the first title search.
		return c.cards.SearchByText(ctx, c.store, query, limit, c.searchTTL)
	}
	cards := make([]model.App, 0, len(ids))
	for _, id := range ids {
		card, err := c.cards.GetFresh(ctx, c.store, id, c.searchTTL)
		if errors.Is(err, ErrNotFound) {
			return nil, nil // refresh the entire result rather than changing its order
		}
		if err != nil {
			return nil, err
		}
		cards = append(cards, card)
	}
	return cards, nil
}
