package metadata

import (
	"math"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app-grabber-backend/internal/model"

	"github.com/tidwall/gjson"
)

func Text(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func Email(value string) *string {
	value = strings.TrimSpace(value)
	addr, err := mail.ParseAddress(value)
	if err != nil || addr.Address != value {
		return nil
	}
	return &value
}

func Count(s string) *int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

// Screenshots preserves the store order. Never download the images on the server.
func Screenshots(links []string) []string {
	var result []string
	seen := make(map[string]bool)
	for _, raw := range links {
		raw = strings.TrimSpace(raw)
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || seen[raw] {
			continue
		}
		seen[raw] = true
		result = append(result, raw)
	}
	return result
}

func Date(s string) *string {
	for _, layout := range []string{time.DateOnly, time.RFC3339} {
		if d, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return Text(d.UTC().Format(time.DateOnly))
		}
	}
	return nil
}

var sizePattern = regexp.MustCompile(`(?i)^([0-9]+(?:[.,][0-9]+)?)\s*([KMG]I?B)$`)

// SetSize distinguishes integer byte counts from rounded display sizes.
func SetSize(m *model.Metadata, raw string) {
	raw = strings.TrimSpace(raw)
	precision := model.Exact
	if n := Count(raw); n != nil {
		m.SizeBytes, m.SizePrecision = n, &precision
		return
	}
	parts := sizePattern.FindStringSubmatch(raw)
	if parts == nil {
		return
	}
	scale := map[byte]float64{'K': 1 << 10, 'M': 1 << 20, 'G': 1 << 30}
	n, err := strconv.ParseFloat(strings.ReplaceAll(parts[1], ",", "."), 64)
	n = math.Round(n * scale[strings.ToUpper(parts[2])[0]])
	if err != nil || n >= math.MaxInt64 {
		return
	}
	size := int64(n)
	precision = model.Approximate
	m.SizeBytes, m.SizePrecision = &size, &precision
}

// JSONLD is applied only to the validated application node. Ignore reviews,
// videos, recommendations and other entities elsewhere in the document.
func JSONLD(node gjson.Result) model.Metadata {
	m := model.Metadata{
		RatingsCount: Count(node.Get("aggregateRating.ratingCount").String()),
		UpdatedAt:    Date(node.Get("dateModified").String()),
	}
	for _, path := range []string{"softwareVersion", "version"} {
		if v := node.Get(path); v.Type == gjson.String || v.Type == gjson.Number {
			if m.Version = Text(v.String()); m.Version != nil {
				break
			}
		}
	}
	for _, path := range []string{"author.email", "publisher.email"} {
		if m.DeveloperEmail = Email(node.Get(path).String()); m.DeveloperEmail != nil {
			break
		}
	}
	var links []string
	for _, shot := range node.Get("screenshot").Array() {
		if shot.IsObject() {
			shot = shot.Get("url")
		}
		links = append(links, shot.String())
	}
	m.Screenshots = Screenshots(links)
	SetSize(&m, node.Get("fileSize").String())
	return m
}
