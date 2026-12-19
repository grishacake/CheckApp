package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"app-grabber-backend/internal/appgallery"
	"app-grabber-backend/internal/httpapi"
)

type appGalleryTransportFunc func(*http.Request) (*http.Response, error)

func (f appGalleryTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestAppGalleryPreviewHandler(t *testing.T) {
	const path = "/api/appgallery/preview"
	const link = "https://appgallery.huawei.com/#/app/C109725825"
	const page = `<meta property="og:title" content="Metrorower"><meta property="og:image" content="https://appimg-dra.dbankcdn.com/icon.webp">`
	validRequest := path + "?url=" + url.QueryEscape(link)
	for _, tc := range []struct {
		name, target, upstreamBody string
		upstreamStatus, wantStatus int
	}{
		{"share response", validRequest, page, http.StatusFound, http.StatusOK},
		{"empty share response", validRequest, "", http.StatusFound, http.StatusBadGateway},
		{"upstream unavailable", validRequest, "", http.StatusServiceUnavailable, http.StatusBadGateway},
		{"invalid link", path + "?url=example.com", "", 0, http.StatusBadRequest},
		{"missing url", path, "", 0, http.StatusBadRequest},
		{"repeated url", validRequest + "&url=example.com", "", 0, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := appgallery.Client{HTTP: &http.Client{Transport: appGalleryTransportFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.String() != "https://appgallery.cloud.huawei.com/marketshare/app/C109725825" {
					t.Fatalf("unexpected upstream URL %q", r.URL)
				}
				return &http.Response{
					StatusCode: tc.upstreamStatus,
					Header:     http.Header{"Location": {"https://appgallery.huawei.com/app/C109725825"}},
					Body:       io.NopCloser(strings.NewReader(tc.upstreamBody)),
				}, nil
			})}}
			w := httptest.NewRecorder()
			httpapi.AppGalleryPreviewHandler(client).ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.target, nil))
			if w.Code != tc.wantStatus || calls > 1 || (tc.upstreamStatus == 0) != (calls == 0) {
				t.Fatalf("HTTP %d, upstream calls %d, body %s", w.Code, calls, w.Body)
			}
			if tc.wantStatus == http.StatusOK {
				var preview appgallery.Preview
				if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil {
					t.Fatal(err)
				}
				if preview.AppID != "C109725825" || preview.Name != "Metrorower" || preview.IconURL == "" || preview.StoreURL == "" {
					t.Fatalf("unexpected preview %+v", preview)
				}
			}
		})
	}
}
