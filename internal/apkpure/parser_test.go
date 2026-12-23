package apkpure

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func savedPage(t *testing.T, id string) []byte {
	t.Helper()
	f, err := os.Open("testdata/" + id + ".html.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	page, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestParseSavedCards(t *testing.T) {
	for _, tc := range []struct {
		id, name, developer, age string
		rating                   float64
	}{
		{"org.telegram.messenger", "Telegram", "Telegram FZ-LLC", "Mature 17+", 4.2},
		{"com.whatsapp", "WhatsApp", "WhatsApp LLC", "Everyone", 4.0},
	} {
		t.Run(tc.id, func(t *testing.T) {
			card, err := Parse(bytes.NewReader(savedPage(t, tc.id)), tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if card.PackageName != tc.id || card.Name != tc.name || card.Developer != tc.developer ||
				card.AgeRating != tc.age || card.Category != "Связь" || card.Rating != tc.rating ||
				!strings.HasSuffix(card.StoreURL, "/"+tc.id) || !strings.Contains(card.IconURL, "/icon.png") {
				t.Fatalf("unexpected card: %+v", card)
			}
		})
	}
}

func TestParseAPKPureShortMetadataName(t *testing.T) {
	for _, tc := range []struct {
		id, name, developer, category string
		rating                        float64
	}{
		{"ru.kupibilet", "Kupibilet — cheap flights", "IDDQD TRAVEL FZCO", "Travel & Local", 5},
		{"org.mozilla.firefox", "Firefox Fast & Private Browser", "Mozilla", "Communication", 4.5},
	} {
		t.Run(tc.id, func(t *testing.T) {
			page, err := os.ReadFile("testdata/" + tc.id + ".html")
			if err != nil {
				t.Fatal(err)
			}
			card, err := Parse(bytes.NewReader(page), tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if card.Name != tc.name || card.Developer != tc.developer || card.CategoryOriginal == nil || *card.CategoryOriginal != tc.category ||
				card.Rating != tc.rating || card.StoreURL != "https://apkpure.net/p/"+tc.id {
				t.Fatalf("unexpected card: %+v", card)
			}
		})
	}
}

func TestParseAPKPureRejectsUnrelatedMetadata(t *testing.T) {
	const id = "org.mozilla.firefox"
	data, err := os.ReadFile("testdata/" + id + ".html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	const link = `"url": "https://apkpure.net/p/org.mozilla.firefox",`
	const duplicate = `<script type="application/ld+json">{"@type":"MobileApplication","name":"Firefox","url":"https://apkpure.net/p/org.mozilla.firefox"}</script>`
	for name, input := range map[string]string{
		"short name without URL": strings.Replace(page, link, "", 1),
		"other URL even with matching name": strings.Replace(strings.Replace(page, link,
			`"url": "https://apkpure.net/p/com.example.other",`, 1), "Firefox Fast &amp; Private Browser", "Firefox", 1),
		"duplicate metadata": page + duplicate,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(input), id); !errors.Is(err, ErrInvalidPage) {
				t.Fatalf("expected invalid page, got %v", err)
			}
		})
	}
}

func TestParseRejectsInvalidPage(t *testing.T) {
	for _, tc := range []struct {
		name string
		page io.Reader
	}{
		{"wrong package", bytes.NewReader(savedPage(t, "com.whatsapp"))},
		{"error page", strings.NewReader("<html><title>Temporarily unavailable</title></html>")},
		{"oversized page", strings.NewReader(strings.Repeat(" ", maxPageSize+1))},
		{"missing reader", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(tc.page, "org.telegram.messenger"); !errors.Is(err, ErrInvalidPage) {
				t.Fatalf("expected invalid page, got %v", err)
			}
		})
	}
}

func TestParseUnratedCard(t *testing.T) {
	const page = `
<link rel="canonical" href="https://apkpure.com/example/com.example.MixedCase">
<script type="application/ld+json">
{"@type":"MobileApplication","name":"Example","publisher":{"name":"Example Dev"},"applicationSubCategory":"Tools"}
</script>
<div class="app-info"><h1>Example</h1><div class="app-icon"><img src="https://image.winudf.com/icon.png"></div></div>`
	card, err := Parse(strings.NewReader(page), "com.example.MixedCase")
	if err != nil {
		t.Fatal(err)
	}
	if card.PackageName != "com.example.MixedCase" || card.Rating != 0 || card.AgeRating != "" {
		t.Fatalf("unexpected card: %+v", card)
	}
}

func TestAPKPureOldReleaseMetadata(t *testing.T) {
	const id = "org.telegram.messenger"
	card, err := Parse(bytes.NewReader(savedPage(t, id)), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(card.Screenshots) != 7 || strings.Contains(card.Screenshots[0], "screen-0.jpg") ||
		card.DeveloperEmail != nil || card.UpdatedAt == nil || *card.UpdatedAt != "2026-11-24" ||
		card.Version == nil || *card.Version != "13.3.1" ||
		card.SizeBytes == nil || *card.SizeBytes != 40160461 || card.SizePrecision == nil || *card.SizePrecision != "approximate" ||
		card.RatingsCount == nil || *card.RatingsCount != 2166 ||
		card.Downloads == nil || card.Downloads.Value != 32000000 || card.Downloads.Precision != "approximate" {
		t.Fatalf("unexpected .com metadata: %+v", card.Metadata)
	}
}
