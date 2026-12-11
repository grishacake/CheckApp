package appgallery

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestParseAppGalleryLink(t *testing.T) {
	for _, tc := range []struct{ link, id string }{
		{"https://appgallery.huawei.com/app/C110741745", "C110741745"},
		{"https://appgallery.huawei.com/#/app/C110741745?source=share", "C110741745"},
		{"appgallery.huawei.ru/app/C110741745/?source=share", "C110741745"},
		{"https://appgallery.cloud.huawei.com/marketshare/app/C109725825", "C109725825"},
		{"", ""},
		{"https://appgallery.huawei.com.evil.example/app/C110741745", ""},
		{"https://example@appgallery.huawei.com/app/C110741745", ""},
		{"https://appgallery.huawei.com:8443/app/C110741745", ""},
		{"https://appgallery.cloud.huawei.com/app/C110741745", ""},
		{"https://appgallery.huawei.com/app/ru.gosuslugi.school", ""},
		{"https://appgallery.huawei.com/app/C110741745/download", ""},
	} {
		id, err := parseAppID(tc.link)
		if id != tc.id || (tc.id == "" && !errors.Is(err, ErrInvalidLink)) || (tc.id != "" && err != nil) {
			t.Errorf("parseAppID(%q) = %q, %v; want ID %q", tc.link, id, err, tc.id)
		}
	}
}

func TestParseSavedAppGalleryPreviews(t *testing.T) {
	// The fixtures contain the Open Graph metadata from the Huawei share pages.
	for _, tc := range []struct{ id, name, iconPath string }{
		{"C110741745", "Госуслуги Моя школа", "/10169/2446d86193b14fd5bd312da9e8c24267.webp"},
		{"C109725825", "Metrorower", "/65/e648fc0279214586a68d90973bfa9d30.webp"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			file, err := os.Open("testdata/" + tc.id + ".html")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			preview, err := parsePreview(file, tc.id)
			if err != nil {
				t.Fatal(err)
			}
			want := Preview{
				AppID:    tc.id,
				Name:     tc.name,
				IconURL:  "https://appimg-dra.dbankcdn.com/application/icon144" + tc.iconPath,
				StoreURL: cardURL + tc.id,
			}
			if preview != want {
				t.Fatalf("preview = %+v, want %+v", preview, want)
			}
		})
	}
}

func TestParseRejectsInvalidPreview(t *testing.T) {
	for name, html := range map[string]string{
		"empty body":  "",
		"unsafe icon": `<meta property="og:title" content="Example"><meta property="og:image" content="data:,icon">`,
		"large body":  strings.Repeat(" ", maxPreviewHTML+1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parsePreview(strings.NewReader(html), "C110741745"); err == nil {
				t.Fatal("expected invalid preview error")
			}
		})
	}
}
