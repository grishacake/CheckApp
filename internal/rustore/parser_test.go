package rustore_test

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"app-grabber-backend/internal/app"
	"app-grabber-backend/internal/model"
	"app-grabber-backend/internal/rustore"
)

func savedPage(t *testing.T, packageName string) []byte {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", packageName+".html.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	zipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer zipped.Close()
	page, err := io.ReadAll(zipped)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestParseSavedPages(t *testing.T) {
	for _, want := range []model.App{
		{
			PackageName: "ru.ozon.app.android",
			StoreURL:    "https://www.rustore.ru/catalog/app/ru.ozon.app.android",
			Name:        "OZON: товары, одежда, билеты",
			Developer:   `ООО "Интернет Решения"`,
			IconURL:     "https://static.rustore.ru/2026/6/30/b6/apk/514239/content/ICON/8a44b15d-a16e-41a4-b926-9088693015ca.png",
			Category:    "Покупки",
			Rating:      4.4,
			AgeRating:   "0+",
		},
		{
			PackageName: "org.telegram.messenger.web",
			StoreURL:    "https://www.rustore.ru/catalog/app/org.telegram.messenger.web",
			Name:        "Telegram",
			Developer:   "Telegram FZ-LLC",
			IconURL:     "https://static.rustore.ru/apk/2063507966/content/ICON/7faf2b87-4975-43f5-803a-d9ae7d180cc1.png",
			Category:    "Общение",
			Rating:      4,
			AgeRating:   "12+",
		},
		{
			PackageName: "com.unicostudio.braintest",
			StoreURL:    "https://www.rustore.ru/catalog/app/com.unicostudio.braintest",
			Name:        "Brain Test: Tricky Puzzles",
			Developer:   "Unico Studio",
			IconURL:     "https://static.rustore.ru/apk/2063550580/content/ICON/7d8dec8e-7c60-41fa-a5fd-ef2ff166fd61.",
			Category:    "Головоломки",
			Rating:      3.7,
			AgeRating:   "0+",
		},
		{
			PackageName: "mobi.avva.lider",
			StoreURL:    "https://www.rustore.ru/catalog/app/mobi.avva.lider",
			Name:        "Тест: Насколько ты лидер?",
			Developer:   "Vhenen",
			IconURL:     "https://static.rustore.ru/apk/2063531041/content/ICON/4f6a6d58-804e-46f2-aadf-13018ebef355.",
			Category:    "Викторины",
			Rating:      0,
			AgeRating:   "12+",
		},
		{
			PackageName: "com.gs.doubler.yourname",
			StoreURL:    "https://www.rustore.ru/catalog/app/com.gs.doubler.yourname",
			Name:        "Тест на твое имя",
			Developer:   "doubleR",
			IconURL:     "https://static.rustore.ru/apk/2063529769/content/ICON/85350d9d-812b-4791-9203-a31e4e84dd4d.",
			Category:    "Викторины",
			Rating:      0,
			AgeRating:   "0+",
		},
		{
			PackageName: "com.example.calculatorKSA1211",
			StoreURL:    "https://www.rustore.ru/catalog/app/com.example.calculatorKSA1211",
			Name:        "Калькулятор",
			Developer:   "A Ks",
			IconURL:     "https://static.rustore.ru/2026/6/1/c8/apk/2063641710/content/ICON/f97666a5-def9-4f5d-8239-f4624cdfc72e.png",
			Category:    "Полезные инструменты",
			Rating:      4.6,
			AgeRating:   "0+",
		},
	} {
		t.Run(want.PackageName, func(t *testing.T) {
			got, err := rustore.Parse(bytes.NewReader(savedPage(t, want.PackageName)), want.PackageName)
			if err != nil {
				t.Fatal(err)
			}
			if got.CategoryOriginal == nil || *got.CategoryOriginal != want.Category {
				t.Fatalf("original category = %v, want %q", got.CategoryOriginal, want.Category)
			}
			switch want.Category {
			case "Общение":
				want.Category = "Связь"
			case "Полезные инструменты":
				want.Category = "Инструменты"
			}
			got.Metadata = model.Metadata{} // additional fields checked separately below
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("card = %+v, want %+v", got, want)
			}
		})
	}
}

func TestParseRejectsInvalidPages(t *testing.T) {
	const packageName = "ru.ozon.app.android"
	page := string(savedPage(t, packageName))
	replace := func(old, new string) string {
		t.Helper()
		if !strings.Contains(page, old) {
			t.Fatalf("saved page no longer contains %q", old)
		}
		return strings.Replace(page, old, new, 1)
	}
	for _, tc := range []struct {
		name, page, packageName string
	}{
		{"empty HTML", "", packageName},
		{"invalid package name", page, "../ozon"},
		{"different application", page, "com.example.other"},
		{"missing heading", replace("<h1", "<h2"), packageName},
		{"broken JSON-LD", replace(`"@context":"https://schema.org"`, `"@context":`), packageName},
		{"missing rating", replace(`itemProp="ratingValue"`, `data-ignored-rating="true"`), packageName},
		{"invalid rating", replace(`itemProp="ratingValue">4,4`, `itemProp="ratingValue">6,1`), packageName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card, err := rustore.Parse(strings.NewReader(tc.page), tc.packageName)
			if !errors.Is(err, rustore.ErrInvalidPage) || !reflect.DeepEqual(card, model.App{}) {
				t.Fatalf("Parse returned card=%+v error=%v; want empty card and ErrInvalidPage", card, err)
			}
		})
	}
}

func TestParseReaderErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reader io.Reader
	}{
		{"nil reader", nil},
		{"oversized page", strings.NewReader(strings.Repeat(" ", (8<<20)+1))},
		{"read failure", failingReader{err: io.ErrUnexpectedEOF}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card, err := rustore.Parse(tc.reader, "ru.ozon.app.android")
			if !errors.Is(err, rustore.ErrInvalidPage) || !reflect.DeepEqual(card, model.App{}) {
				t.Fatalf("Parse returned card=%+v error=%v; want empty card and ErrInvalidPage", card, err)
			}
			if tc.name == "read failure" && !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("read error was lost: %v", err)
			}
		})
	}
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestParseUnavailableSavedPage(t *testing.T) {
	const id = "com.axlebolt.standoff2"
	page := string(savedPage(t, id+".unavailable"))
	for _, tc := range []struct {
		name, page string
		want       error
	}{
		{"unavailable", page, app.ErrNotFound},
		{"different package", strings.ReplaceAll(page, "/catalog/app/"+id, "/catalog/app/com.example.other"), rustore.ErrInvalidPage},
		{"missing stub button", strings.ReplaceAll(page, "HiddenAppRequestBtn", "OtherButton"), rustore.ErrInvalidPage},
		{"different availability", strings.ReplaceAll(page, "https://schema.org/OutOfStock", "https://schema.org/InStock"), rustore.ErrInvalidPage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card, err := rustore.Parse(strings.NewReader(tc.page), id)
			if !reflect.DeepEqual(card, model.App{}) || !errors.Is(err, tc.want) {
				t.Fatalf("card=%+v err=%v, want %v", card, err, tc.want)
			}
		})
	}
}

func TestParseHiddenCardWithInStockOffer(t *testing.T) {
	const id = "com.playrix.homescapes"
	data, err := os.ReadFile("testdata/" + id + ".html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	for _, tc := range []struct {
		name, page string
		want       error
	}{
		{"hidden app", page, app.ErrNotFound},
		{"missing button", strings.Replace(page, "HiddenAppRequestBtn", "OtherButton", 1), rustore.ErrInvalidPage},
		{"missing notice", strings.Replace(page, "appUnavailableText", "otherText", 1), rustore.ErrInvalidPage},
		{"unrelated notice", strings.Replace(page, `data-testid="main-info"`, `data-testid="similar-apps"`, 1), rustore.ErrInvalidPage},
		{"other package", strings.ReplaceAll(page, id, "com.example.other"), rustore.ErrInvalidPage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card, err := rustore.Parse(strings.NewReader(tc.page), id)
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(card, model.App{}) {
				t.Fatalf("card=%+v err=%v, want %v", card, err, tc.want)
			}
		})
	}
}

func TestParseVisibleNoRatingsOverridesJSONLD(t *testing.T) {
	const id = "com.rollingpanda.dreamhomescapes.decorationgame"
	data, err := os.ReadFile("testdata/dream-homescapes.html")
	if err != nil {
		t.Fatal(err)
	}
	card, err := rustore.Parse(bytes.NewReader(data), id)
	if err != nil || card.Rating != 0 || card.RatingsCount == nil || *card.RatingsCount != 0 || card.PackageName != id || card.Developer != "Rolling Panda Arts" {
		t.Fatalf("card=%+v err=%v", card, err)
	}
	for _, invalid := range []string{
		strings.Replace(string(data), "Нет оценок", "3 оценки", 1),
		strings.Replace(string(data), `data-testid="main-info"`, `data-testid="similar-apps"`, 1),
		strings.Replace(string(data), ">0,0<", ">4,5<", 1),
	} {
		if _, err := rustore.Parse(strings.NewReader(invalid), id); !errors.Is(err, rustore.ErrInvalidPage) {
			t.Fatalf("expected invalid rating markup, got %v", err)
		}
	}
}

func TestRuStoreMetadata(t *testing.T) {
	const id = "ru.ozon.app.android"
	card, err := rustore.Parse(bytes.NewReader(savedPage(t, id)), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(card.Screenshots) != 7 || !strings.HasPrefix(card.Screenshots[0], "https://static.rustore.ru/") ||
		card.DeveloperEmail == nil || *card.DeveloperEmail != "help@ozon.ru" ||
		card.UpdatedAt == nil || *card.UpdatedAt != "2026-11-03" || card.Version == nil || *card.Version != "19.42.0" ||
		card.SizeBytes == nil || *card.SizeBytes != 116546905 || card.SizePrecision == nil || *card.SizePrecision != model.Exact ||
		card.RatingsCount == nil || *card.RatingsCount != 182315 ||
		card.Downloads == nil || *card.Downloads != (model.Downloads{Value: 70000000, Precision: model.AtLeast}) {
		t.Fatalf("unexpected RuStore metadata: %+v", card.Metadata)
	}
}

func TestRuStoreUpperBoundAndNoRatings(t *testing.T) {
	const id = "mobi.avva.lider"
	page := append(savedPage(t, id), []byte(`<a href="mailto:unrelated@example.org">Contact</a>`)...)
	card, err := rustore.Parse(bytes.NewReader(page), id)
	if err != nil {
		t.Fatal(err)
	}
	if card.DeveloperEmail != nil || card.RatingsCount == nil || *card.RatingsCount != 0 ||
		card.Downloads == nil || *card.Downloads != (model.Downloads{Value: 1000, Precision: model.AtMost}) {
		t.Fatalf("unexpected fields: %+v", card.Metadata)
	}
}

func TestRuStoreOptionalRatingCount(t *testing.T) {
	const id = "ru.ozon.app.android"
	page := string(savedPage(t, id))
	for _, count := range []string{`"182315"`, `"unavailable"`} {
		input := strings.Replace(page, `"ratingCount":182315`, `"ratingCount":`+count, 1)
		card, err := rustore.Parse(strings.NewReader(input), id)
		if err != nil || card.Rating != 4.4 {
			t.Fatalf("ratingCount=%s: rating=%v, err=%v", count, card.Rating, err)
		}
		if count == `"182315"` && (card.RatingsCount == nil || *card.RatingsCount != 182315) ||
			count == `"unavailable"` && card.RatingsCount != nil {
			t.Fatalf("ratingCount=%s: count=%v", count, card.RatingsCount)
		}
	}
}
