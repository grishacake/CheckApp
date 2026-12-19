package metadata

import (
	"reflect"
	"testing"

	"app-grabber-backend/internal/model"

	"github.com/tidwall/gjson"
)

func TestNormalizeLabels(t *testing.T) {
	for _, in := range []struct{ category, age string }{
		{"Путешествия и места", "3+"}, {"Travel & Local", "Everyone"}, {"TRAVEL  &  Local", "Для всех"},
	} {
		card := model.App{Category: in.category, AgeRating: in.age}
		NormalizeLabels(&card)
		NormalizeLabels(&card)
		if card.Category != "Путешествия и места" || card.CategoryID == nil || *card.CategoryID != "travel_and_local" ||
			card.CategoryOriginal == nil || *card.CategoryOriginal != in.category ||
			card.AgeGroup == nil || *card.AgeGroup != "family" || card.AgeRatingOriginal == nil || *card.AgeRatingOriginal != in.age {
			t.Errorf("normalization lost labels: %+v", card)
		}
	}
	unknown := model.App{Category: "Travel Games", AgeRating: "Unrated"}
	NormalizeLabels(&unknown)
	if unknown.CategoryID != nil || unknown.AgeGroup != nil || unknown.Category != "Travel Games" {
		t.Fatalf("unexpected mapping: %+v", unknown)
	}
}

func TestJSONLDOptionalFields(t *testing.T) {
	m := JSONLD(gjson.Parse(`{
		"screenshot":["https://cdn.example.com/one",{"url":"https://cdn.example.com/two"},
			"https://cdn.example.com/one","javascript:bad","https://account@example.com/three",null],
		"aggregateRating":{"reviewCount":50,"ratingCount":"0"},
		"publisher":{"email":"support@example.org"},
		"softwareVersion":" 01.10-beta ", "dateModified":"2026-12-18T01:00:00+03:00",
		"fileSize":"1,5 MB"
	}`))
	if !reflect.DeepEqual(m.Screenshots, []string{"https://cdn.example.com/one", "https://cdn.example.com/two"}) ||
		m.RatingsCount == nil || *m.RatingsCount != 0 || m.DeveloperEmail == nil || *m.DeveloperEmail != "support@example.org" ||
		m.Version == nil || *m.Version != "01.10-beta" || m.UpdatedAt == nil || *m.UpdatedAt != "2026-12-17" ||
		m.SizeBytes == nil || *m.SizeBytes != 1572864 || m.SizePrecision == nil || *m.SizePrecision != model.Approximate {
		t.Fatalf("unexpected metadata: %+v", m)
	}
}

func TestOptionalValuesAreNotGuessed(t *testing.T) {
	for _, input := range []string{
		`{}`,
		`{"aggregateRating":{"reviewCount":18},"fileSize":"Varies","softwareVersion":[],"screenshot":["http://example.org"]}`,
		`{"aggregateRating":{"ratingCount":-3},"fileSize":"-2 MB","author":{"email":"invalid"},"dateModified":"2026-02-29"}`,
		`{"fileSize":"99999999999999999999 GB","screenshot":null,"dateModified":"soon","version":" "}`,
	} {
		if got := JSONLD(gjson.Parse(input)); !reflect.DeepEqual(got, model.Metadata{}) {
			t.Errorf("%s: unexpected metadata: %+v", input, got)
		}
	}
}
