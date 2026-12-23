package rustore

import (
	"reflect"
	"testing"

	"app-grabber-backend/internal/model"
)

func TestParseDownloads(t *testing.T) {
	for input, want := range map[string]*model.Downloads{
		"до 1 тыс":     {Value: 1000, Precision: model.AtMost},
		"20 млн +":     {Value: 20000000, Precision: model.AtLeast},
		"от 7 тыс.":    {Value: 7000, Precision: model.AtLeast},
		"1,5 млн":      {Value: 1500000, Precision: model.Approximate},
		"2 003":        {Value: 2003, Precision: model.Exact},
		"0":            {Value: 0, Precision: model.Exact},
		"до 1 тыс +":   nil,
		"7-12 тыс":     nil,
		"2 тыс оценок": nil,
		"-5":           nil,
		"":             nil,
	} {
		if got := parseDownloads(input); !reflect.DeepEqual(got, want) {
			t.Errorf("parseDownloads(%q) = %+v, want %+v", input, got, want)
		}
	}
}
