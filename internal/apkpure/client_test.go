package apkpure

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"app-grabber-backend/internal/app"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestParseAPKPureNetPage(t *testing.T) {
	page, err := os.Open("testdata/telegram-net.html")
	if err != nil {
		t.Fatal(err)
	}
	defer page.Close()
	card, err := Parse(page, "org.telegram.messenger")
	if err != nil {
		t.Fatal(err)
	}
	if card.Name != "Telegram" || card.Developer != "Telegram FZ-LLC" || card.Category != "Связь" || card.Rating != 4.2 || card.IconURL == "" {
		t.Fatalf("unexpected page data: %+v", card)
	}
	if len(card.Screenshots) != 1 || !strings.Contains(card.Screenshots[0], "screen-1.jpg") ||
		card.Version == nil || *card.Version != "13.4.5" || card.UpdatedAt == nil || *card.UpdatedAt != "2026-12-07" ||
		card.SizeBytes == nil || *card.SizeBytes != 56308531 || card.SizePrecision == nil || *card.SizePrecision != "approximate" ||
		card.Downloads == nil || card.Downloads.Value != 32000000 || card.Downloads.Precision != "approximate" ||
		card.RatingsCount == nil || *card.RatingsCount != 2170 || card.DeveloperEmail != nil ||
		card.AgeRating != "Mature 17+" || card.AgeGroup == nil || *card.AgeGroup != "mature" {
		t.Fatalf("unexpected .net metadata: %+v", card.Metadata)
	}
}

func TestGetAppUpstreamStatus(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{
		{http.StatusNotFound, app.ErrNotFound},
		{http.StatusGone, app.ErrNotFound},
		{http.StatusForbidden, nil},
		{http.StatusTooManyRequests, nil},
		{http.StatusOK, ErrInvalidPage},
	} {
		client := Client{HTTP: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://apkpure.net/p/com.example.Missing" {
				t.Errorf("request URL = %s", r.URL)
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}}
		_, err := client.GetApp(context.Background(), "com.example.Missing")
		if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) || (tc.want == nil && errors.Is(err, app.ErrNotFound)) {
			t.Errorf("status %d: got error %v, want %v or upstream error", tc.status, err, tc.want)
		}
	}
}

func TestGetAppFollowsOnlyAPKPureCardRedirects(t *testing.T) {
	const id = "org.telegram.messenger"
	page := savedPage(t, id)
	for _, tc := range []struct {
		name, location string
		wantOK         bool
	}{
		{"canonical card", "/telegram/" + id, true},
		{"other host", "https://example.org/telegram/" + id, false},
		{"different package", "https://apkpure.com/p/com.whatsapp", false},
		{"downgrade to HTTP", "http://apkpure.com/telegram/" + id, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := Client{HTTP: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return &http.Response{
						StatusCode: http.StatusMovedPermanently,
						Header:     http.Header{"Location": {tc.location}},
						Body:       http.NoBody,
					}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(page))}, nil
			})}}
			card, err := client.GetApp(context.Background(), id)
			if tc.wantOK {
				if err != nil || card.PackageName != id || calls != 2 {
					t.Fatalf("card=%+v err=%v calls=%d", card, err, calls)
				}
				return
			}
			if err == nil || errors.Is(err, app.ErrNotFound) || calls != 1 {
				t.Fatalf("unexpected redirect result err=%v calls=%d", err, calls)
			}
		})
	}
}
