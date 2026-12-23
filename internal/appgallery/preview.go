package appgallery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

var ErrInvalidLink = errors.New("invalid AppGallery link")

const (
	cardURL        = "https://appgallery.huawei.com/app/"
	shareURL       = "https://appgallery.cloud.huawei.com/marketshare/app/"
	maxPreviewHTML = 256 << 10
)

var appIDPattern = regexp.MustCompile(`^C[0-9]+$`)

type Preview struct {
	AppID    string `json:"app_id"`
	Name     string `json:"name"`
	IconURL  string `json:"icon_url"`
	StoreURL string `json:"store_url"`
}

type Client struct {
	HTTP *http.Client
}

func (c Client) Preview(ctx context.Context, link string) (Preview, error) {
	id, err := parseAppID(link)
	if err != nil {
		return Preview{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, shareURL+id, nil)
	if err != nil {
		return Preview{}, err
	}
	client := http.Client{}
	if c.HTTP != nil {
		client = *c.HTTP
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		// Huawei serves the preview in the redirect response body.
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req)
	if err != nil {
		return Preview{}, fmt.Errorf("load AppGallery preview: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusFound {
		return Preview{}, fmt.Errorf("AppGallery returned HTTP %d", resp.StatusCode)
	}
	return parsePreview(resp.Body, id)
}

func parseAppID(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Host != u.Hostname() {
		return "", ErrInvalidLink
	}
	path := u.Path
	var prefix string
	switch strings.ToLower(u.Hostname()) {
	case "appgallery.huawei.com", "appgallery.huawei.ru":
		prefix = "/app/"
		if path == "" || path == "/" {
			// AppGallery used fragment routing for older shared links.
			path, _, _ = strings.Cut(u.Fragment, "?")
		}
	case "appgallery.cloud.huawei.com":
		prefix = "/marketshare/app/"
	default:
		return "", ErrInvalidLink
	}
	id, ok := strings.CutPrefix(strings.TrimSuffix(path, "/"), prefix)
	if !ok || !appIDPattern.MatchString(id) {
		return "", ErrInvalidLink
	}
	return id, nil
}

func parsePreview(r io.Reader, id string) (Preview, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxPreviewHTML+1))
	if err != nil {
		return Preview{}, fmt.Errorf("read AppGallery preview: %w", err)
	}
	if len(body) > maxPreviewHTML {
		return Preview{}, errors.New("AppGallery preview exceeds size limit")
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return Preview{}, fmt.Errorf("parse AppGallery preview: %w", err)
	}
	name := strings.TrimSpace(doc.Find(`head meta[property="og:title"]`).First().AttrOr("content", ""))
	icon := strings.TrimSpace(doc.Find(`head meta[property="og:image"]`).First().AttrOr("content", ""))
	iconURL, err := url.Parse(icon)
	if name == "" || err != nil || iconURL.Scheme != "https" || iconURL.Hostname() == "" || iconURL.User != nil {
		return Preview{}, errors.New("missing or invalid AppGallery preview metadata")
	}
	return Preview{AppID: id, Name: name, IconURL: icon, StoreURL: cardURL + id}, nil
}
