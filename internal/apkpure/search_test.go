package apkpure

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".html")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func searchPage(ids ...string) string {
	var html strings.Builder
	html.WriteString(`<div class="search-result-container"><div class="apk-list">`)
	for _, id := range ids {
		fmt.Fprintf(&html, `<a class="apk-item" data-dt-pkg="%s" href="/ru/app/%s">App</a>`, id, id)
	}
	html.WriteString("</div></div>")
	return html.String()
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestParseSearchResults(t *testing.T) {
	page := fixture(t, "search-telegram")
	want := []string{"org.telegram.messenger", "org.telegram.messenger.web", "org.thunderdog.challegram"}
	for _, limit := range []int{1, 2, 5} {
		got, err := parseSearch(strings.NewReader(page), "telegram", limit)
		if err != nil || !slices.Equal(got, want[:min(limit, len(want))]) {
			t.Fatalf("limit=%d ids=%v err=%v", limit, got, err)
		}
	}
	// The list may be the only block. Ignore outside links, duplicate or
	// inconsistent IDs, non-card links and external URLs.
	html := `<div class="apk-list"><a class="apk-item" href="/p/outside.app"></a></div>
	<div class="search-result-container"><div class="apk-list">
	<a class="apk-item" href="//other.example/p/wrong.host"></a>
	<a class="apk-item" href="https://apkpure.net.example/p/wrong.host"></a>
	<a class="apk-item" href="/p/bad-id"></a>
	<a class="apk-item" href="/p/wrong.app/download"></a>
	<a class="apk-item" href="/p/other.id" data-dt-pkg="wrong.id"></a>
	<a class="apk-item" href="/ru/%D1%82%D0%B5%D1%81%D1%82/com.MixedCase?ref=1"></a>
	<a class="apk-item" href="/p/com.MixedCase"></a>
	<a class="apk-item" href="https://apkpure.net/p/ru.kupibilet"></a>
	</div></div>`
	got, err := parseSearch(strings.NewReader(html), "test", 5)
	if err != nil || !slices.Equal(got, []string{"com.MixedCase", "ru.kupibilet"}) {
		t.Fatalf("unexpected IDs %v err=%v", got, err)
	}
}

func TestParseSearchEmptyOrUnavailable(t *testing.T) {
	got, err := parseSearch(strings.NewReader(fixture(t, "search-empty")), "missing", 5)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("explicit empty search: %v, %v", got, err)
	}
	for _, page := range []string{
		"<title>Just a moment...</title>", searchPage(), searchPage("bad-id"),
		searchPage("com.one") + searchPage("com.two"),
		searchPage("com.valid") + strings.Repeat(" ", maxSearchSize),
	} {
		if _, err := parseSearch(strings.NewReader(page), "test", 5); !errors.Is(err, ErrInvalidPage) {
			t.Errorf("invalid HTML should not be an empty result: %v", err)
		}
	}
}

func TestSearchEncodedQueryAndCardOrder(t *testing.T) {
	telegram := fixture(t, "telegram-net")
	firefox := fixture(t, "org.mozilla.firefox")
	const query = "телеграм + чат & a=b #123"
	var count atomic.Int32
	finished := make(chan struct{})
	client := Client{HTTP: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		count.Add(1)
		if r.Method != http.MethodGet || r.URL.Host != cardHost || r.URL.Scheme != "https" {
			t.Errorf("unexpected request %v", r.URL)
		}
		switch r.URL.Path {
		case "/ru/search":
			if len(r.URL.Query()) != 1 || r.URL.Query().Get("q") != query || r.URL.Fragment != "" {
				t.Errorf("bad query %s", r.URL)
			}
			return response(200, searchPage("org.telegram.messenger", "org.mozilla.firefox", "com.gone", "com.invalid", "com.error", "com.extra")), nil
		case "/p/org.telegram.messenger":
			select {
			case <-finished:
				return response(200, telegram), nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		case "/p/org.mozilla.firefox":
			close(finished)
			return response(200, firefox), nil
		case "/p/com.gone":
			return response(404, ""), nil
		case "/p/com.invalid":
			return response(200, "captcha"), nil
		case "/p/com.error":
			return response(502, ""), nil
		default:
			t.Errorf("unexpected lookup %s", r.URL)
			return response(400, ""), nil
		}
	})}}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cards, err := client.Search(ctx, "  "+query+" ", 100)
	if err != nil || len(cards) != 2 || cards[0].Name != "Telegram" || cards[1].Developer != "Mozilla" || count.Load() != 6 {
		t.Fatalf("cards=%+v requests=%d err=%v", cards, count.Load(), err)
	}
}

func TestSearchFailures(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		pageStatus, cardStatus int
		wantErr                bool
	}{
		{"redirect", 302, 0, true}, {"blocked", 403, 0, true}, {"rate limit", 429, 0, true}, {"missing search", 404, 0, true},
		{"gone card", 200, 410, false}, {"unreadable card", 200, 200, true}, {"store unavailable", 200, 503, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := Client{HTTP: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/ru/search" {
					resp := response(tc.pageStatus, searchPage("com.example"))
					resp.Header = http.Header{"Location": {"https://example.com/redirect"}}
					return resp, nil
				}
				if tc.cardStatus == 0 || r.URL.Path != "/p/com.example" {
					t.Errorf("unexpected request %v", r.URL)
				}
				return response(tc.cardStatus, ""), nil
			})}}
			cards, err := client.Search(context.Background(), "example", 5)
			if (err != nil) != tc.wantErr || len(cards) != 0 {
				t.Fatalf("cards=%v err=%v", cards, err)
			}
		})
	}
}

func TestSearchCancellationAndSlowCard(t *testing.T) {
	telegram := fixture(t, "telegram-net")
	client := Client{HTTP: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/ru/search":
			return response(200, searchPage("com.slow", "org.telegram.messenger")), nil
		case "/p/org.telegram.messenger":
			return response(200, telegram), nil
		default:
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
	})}}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	cards, err := client.Search(ctx, "test", 5)
	if err != nil || len(cards) != 1 || cards[0].PackageName != "org.telegram.messenger" {
		t.Fatalf("%+v %v", cards, err)
	}
	cancel()
	if _, err := client.Search(ctx, "test", 5); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation: %v", err)
	}
}

func TestSearchPrioritizesMatchingLocalizedTitle(t *testing.T) {
	page := `<div class="search-result-container"><div class="apk-list">
	<a class="apk-item" href="/ru/flight/com.flight"> <div class="title">Турецкие авиалинии</div></a>
	<a class="apk-item" href="/ru/kupi/ru.kupibilet" title="Купибилет — дешёвые авиабилеты"></a>
	<a class="apk-item" href="/ru/yappy/ru.ritmmedia.yappy" title="Yappy"></a>
	</div></div>`
	ids, err := parseSearch(strings.NewReader(page), "купибилет", 5)
	if err != nil || !slices.Equal(ids, []string{"ru.kupibilet"}) {
		t.Fatalf("unrelated recommendations leaked: %v, %v", ids, err)
	}
}
