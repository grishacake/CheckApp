package apkpure

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"strings"

	"app-grabber-backend/internal/app"
	"app-grabber-backend/internal/applink"
	"app-grabber-backend/internal/metadata"
	"app-grabber-backend/internal/model"

	"github.com/PuerkitoBio/goquery"
	"github.com/tidwall/gjson"
)

var ErrInvalidPage = errors.New("invalid APKPure card")

const maxPageSize = 8 << 20

type mobileApplication struct {
	raw       json.RawMessage
	Type      string `json:"@type"`
	URL       string `json:"url"`
	Name      string `json:"name"`
	Category  string `json:"applicationSubCategory"`
	AgeRating string `json:"contentRating"`
	Publisher struct {
		Name string `json:"name"`
	} `json:"publisher"`
	Rating *struct {
		Value json.Number `json:"ratingValue"`
		Best  json.Number `json:"bestRating"`
	} `json:"aggregateRating"`
}

// Parse reads the catalog card and checks that its canonical URL matches the requested package.
func Parse(r io.Reader, packageName string) (model.App, error) {
	if !app.ValidPackageName(packageName) {
		return model.App{}, fmt.Errorf("%w: invalid package name", ErrInvalidPage)
	}
	if r == nil {
		return model.App{}, fmt.Errorf("%w: missing HTML reader", ErrInvalidPage)
	}
	body, err := io.ReadAll(io.LimitReader(r, maxPageSize+1))
	if err != nil {
		return model.App{}, fmt.Errorf("read APKPure page: %w", err)
	}
	if len(body) > maxPageSize {
		return model.App{}, fmt.Errorf("%w: page exceeds size limit", ErrInvalidPage)
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return model.App{}, fmt.Errorf("%w: read HTML: %w", ErrInvalidPage, err)
	}
	canonical := doc.Find("link[rel=canonical]")
	storeURL, _ := canonical.Attr("href")
	link, ok := applink.Parse(storeURL)
	if canonical.Length() != 1 || !ok || link.Store != "apkpure" || link.PackageName != packageName || !httpsURL(storeURL) {
		return model.App{}, fmt.Errorf("%w: unexpected canonical URL", ErrInvalidPage)
	}
	heading := doc.Find(".app-info h1, .head-app-info h1").First()
	name := strings.TrimSpace(heading.Text())
	if name == "" {
		return model.App{}, fmt.Errorf("%w: application name missing", ErrInvalidPage)
	}
	details, err := findApplication(doc, storeURL, name)
	if err != nil {
		return model.App{}, err
	}

	icon, _ := heading.Closest(".app-info, .head-app-info").Find(".app-icon img, img.app-icon-img").First().Attr("src")
	card := model.App{
		PackageName: packageName,
		StoreURL:    storeURL,
		Name:        name,
		Developer:   strings.TrimSpace(details.Publisher.Name),
		IconURL:     strings.TrimSpace(icon),
		Category:    strings.TrimSpace(details.Category),
		AgeRating:   strings.TrimSpace(details.AgeRating),
	}
	if card.AgeRating == "" {
		card.AgeRating = strings.TrimSpace(doc.Find(`.content-ratting .desc, li[data-dt-desc="ratting"] .desc, [data-title="Content Rating"] + .additional-info`).First().Text())
	}
	if card.Developer == "" || card.Category == "" || !httpsURL(card.IconURL) {
		return model.App{}, fmt.Errorf("%w: application metadata missing", ErrInvalidPage)
	}
	if details.Rating != nil {
		value, valueErr := details.Rating.Value.Float64()
		best, bestErr := details.Rating.Best.Float64()
		if valueErr != nil || bestErr != nil || best <= 0 || value < 0 || value > best {
			return model.App{}, fmt.Errorf("%w: invalid rating", ErrInvalidPage)
		}
		// Normalize the source rating to the API's 0–5 scale.
		card.Rating = math.Round(value/best*50) / 10
	}
	card.Metadata = readMetadata(doc, gjson.ParseBytes(details.raw))
	metadata.NormalizeLabels(&card)
	return card, nil
}

func findApplication(doc *goquery.Document, storeURL, name string) (mobileApplication, error) {
	var application mobileApplication
	for _, script := range doc.Find(`script[type="application/ld+json"]`).EachIter() {
		raw := strings.TrimSpace(script.Text())
		nodes := []json.RawMessage{json.RawMessage(raw)}
		if strings.HasPrefix(raw, "[") {
			if json.Unmarshal([]byte(raw), &nodes) != nil {
				continue
			}
		} else {
			var graph struct {
				Nodes []json.RawMessage `json:"@graph"`
			}
			if json.Unmarshal([]byte(raw), &graph) == nil && len(graph.Nodes) > 0 {
				nodes = graph.Nodes
			}
		}
		for _, node := range nodes {
			var entry mobileApplication
			if json.Unmarshal(node, &entry) != nil || entry.Type != "MobileApplication" || strings.TrimSpace(entry.Name) == "" {
				continue
			}
			// JSON-LD may use a shorter title than the visible heading.
			// Older cards have no URL, so keep the exact name check for them.
			if entry.URL != "" {
				if entry.URL != storeURL {
					continue
				}
			} else if strings.TrimSpace(entry.Name) != name {
				continue
			}
			if application.Name != "" {
				return mobileApplication{}, fmt.Errorf("%w: ambiguous metadata", ErrInvalidPage)
			}
			entry.raw = node
			application = entry
		}
	}
	if application.Name == "" {
		return mobileApplication{}, fmt.Errorf("%w: application metadata missing", ErrInvalidPage)
	}
	return application, nil
}

func httpsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func readMetadata(doc *goquery.Document, node gjson.Result) model.Metadata {
	m := metadata.JSONLD(node)
	if m.UpdatedAt == nil {
		// APKPure publishes the date of this release as datePublished.
		m.UpdatedAt = metadata.Date(node.Get("datePublished").String())
	}
	if m.SizeBytes == nil {
		// Older .com pages only list the size on the main download button.
		button := strings.TrimSpace(doc.Find(".main-download-box .dt-main-download-btn .text").First().Text())
		if _, size, ok := strings.Cut(button, "("); ok && strings.HasSuffix(size, ")") {
			metadata.SetSize(&m, strings.TrimSuffix(size, ")"))
		}
	}
	m.Screenshots = withoutPosters(doc, m.Screenshots)
	for _, stat := range node.Get("interactionStatistic").Array() {
		switch stat.Get("interactionType").String() {
		case "http://schema.org/DownloadAction", "https://schema.org/DownloadAction", "DownloadAction":
			if n := metadata.Count(stat.Get("userInteractionCount").String()); n != nil {
				m.Downloads = &model.Downloads{Value: *n, Precision: model.Approximate}
				return m
			}
		}
	}
	return m
}

// Some APKPure galleries include the video poster as an ImageObject.
// Exclude only an identified poster, not the first screenshot of every app.
func withoutPosters(doc *goquery.Document, links []string) []string {
	posters := make(map[string]bool)
	for _, img := range doc.Find(`img[alt$=" poster"]`).EachIter() {
		for _, attr := range []string{"src", "data-original"} {
			if raw, ok := img.Attr(attr); ok {
				base, _, _ := strings.Cut(raw, "?")
				posters[base] = true
			}
		}
	}
	var screenshots []string
	for _, link := range links {
		base, _, _ := strings.Cut(link, "?")
		if !posters[base] {
			screenshots = append(screenshots, link)
		}
	}
	return screenshots
}
