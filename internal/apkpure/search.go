package apkpure

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"app-grabber-backend/internal/app"
	"app-grabber-backend/internal/applink"
	"app-grabber-backend/internal/model"

	"github.com/PuerkitoBio/goquery"
)

const (
	searchURL      = "https://" + cardHost + "/ru/search"
	maxSearchSize  = 2 << 20
	maxSearchCards = 5
)

var _ app.Searcher = Client{}

// Search resolves a bounded set of catalog links through the same GetApp as a
// direct lookup. Never fetch an arbitrary URL supplied by the results page.
func (c Client) Search(ctx context.Context, query string, limit int) ([]model.App, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if query == "" || limit <= 0 {
		return []model.App{}, nil
	}
	ids, err := c.searchIDs(ctx, query, min(limit, maxSearchCards))
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []model.App{}, nil
	}
	return c.loadCards(ctx, ids)
}

func (c Client) searchIDs(ctx context.Context, query string, limit int) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchURL+"?q="+url.QueryEscape(query), nil)
	if err != nil {
		return nil, err
	}
	client := c.httpClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request APKPure search: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("APKPure search returned HTTP %d", resp.StatusCode)
	}
	return parseSearch(resp.Body, query, limit)
}

func parseSearch(body io.Reader, query string, limit int) ([]string, error) {
	reader := &io.LimitedReader{R: body, N: maxSearchSize + 1}
	doc, err := goquery.NewDocumentFromReader(reader)
	if err != nil {
		return nil, fmt.Errorf("read APKPure search: %w", err)
	}
	if reader.N == 0 {
		return nil, fmt.Errorf("%w: search page exceeds size limit", ErrInvalidPage)
	}
	results := doc.Find(".search-result-container")
	if results.Length() != 1 {
		return nil, fmt.Errorf("%w: missing or ambiguous search results", ErrInvalidPage)
	}
	// The main match (when present) is separate from the list. Skip download
	// links, developer profiles, and unrelated recommendations outside the list.
	links := results.Find(".search-brand-container .title-wrap a.top[href], .apk-list a.apk-item[href]")
	if links.Length() == 0 && results.Find(".search-telegram.res h1.title").Length() == 1 {
		return []string{}, nil
	}
	// APKPure interleaves unrelated suggestions (e.g. TikTok for Telegram).
	// Prefer direct matches, while allowing the store to correct spelling
	// or translate titles when no literal matches are available.
	query = strings.ToLower(query)
	seen := make(map[string]bool)
	var matches, suggestions []string
	for _, a := range links.EachIter() {
		href := strings.TrimSpace(a.AttrOr("href", ""))
		if strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//") {
			href = "https://" + cardHost + href
		}
		link, ok := applink.Parse(href)
		if !ok || link.Store != "apkpure" || !httpsURL(href) {
			continue
		}
		id := link.PackageName
		if pkg, present := a.Attr("data-dt-pkg"); present && pkg != id {
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		title := a.AttrOr("title", a.Find(".title").First().Text())
		if a.HasClass("top") || strings.Contains(strings.ToLower(title), query) || strings.Contains(strings.ToLower(id), query) {
			matches = append(matches, id)
			if len(matches) == limit {
				break
			}
		} else if len(suggestions) < limit {
			suggestions = append(suggestions, id)
		}
	}
	if len(matches) > 0 {
		return matches, nil
	}
	if len(suggestions) == 0 {
		return nil, fmt.Errorf("%w: no valid links in search results", ErrInvalidPage)
	}
	return suggestions, nil
}

func (c Client) loadCards(ctx context.Context, ids []string) ([]model.App, error) {
	// Reserve time to persist successful cards before the outer store timeout.
	// A slow detail page should not discard the rest of the response.
	budget := 6 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)*9/10)
	}
	remote, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	type result struct {
		card model.App
		err  error
	}
	loaded := make([]result, len(ids))
	jobs := make(chan int, len(ids))
	for i := range ids {
		jobs <- i
	}
	close(jobs)
	var workers sync.WaitGroup
	for range min(2, len(ids)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				if remote.Err() != nil {
					return
				}
				loaded[i].card, loaded[i].err = c.GetApp(remote, ids[i])
			}
		}()
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cards := make([]model.App, 0, len(ids))
	failure := remote.Err()
	for _, item := range loaded {
		switch {
		case errors.Is(item.err, app.ErrNotFound):
			continue // stale catalog link
		case item.err != nil:
			failure = item.err
		case item.card.PackageName != "":
			cards = append(cards, item.card)
		}
	}
	if len(cards) == 0 && failure != nil {
		return nil, fmt.Errorf("load APKPure search cards: %w", failure)
	}
	return cards, nil
}
