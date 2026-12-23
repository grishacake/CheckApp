package model

type App struct {
	PackageName string  `json:"package_name"`
	StoreURL    string  `json:"store_url"`
	Name        string  `json:"name"`
	Developer   string  `json:"developer"`
	IconURL     string  `json:"icon_url"`
	Category    string  `json:"category"`
	Rating      float64 `json:"rating"`
	AgeRating   string  `json:"age_rating"`
	Metadata

	// Legacy cards can still be shown in history or during a store outage.
	Legacy bool `json:"-"`
}

// Missing optional values are null. In particular, zero ratings is a known count.
type Metadata struct {
	Screenshots       []string   `json:"screenshots"`
	DeveloperEmail    *string    `json:"developer_email"`
	UpdatedAt         *string    `json:"updated_at"`
	Version           *string    `json:"version"`
	SizeBytes         *int64     `json:"size_bytes"`
	SizePrecision     *Precision `json:"size_precision"`
	RatingsCount      *int64     `json:"ratings_count"`
	Downloads         *Downloads `json:"downloads"`
	CategoryID        *string    `json:"category_id"`
	CategoryOriginal  *string    `json:"category_original"`
	AgeGroup          *string    `json:"age_group"`
	AgeRatingOriginal *string    `json:"age_rating_original"`
}

type Precision string

const (
	Exact       Precision = "exact"
	Approximate Precision = "approximate"
	AtLeast     Precision = "at_least"
	AtMost      Precision = "at_most"
)

type Downloads struct {
	Value     int64     `json:"value"`
	Precision Precision `json:"precision"`
}
