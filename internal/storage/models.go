package storage

import "time"

type Product struct {
	ID       string // Unique product ID within the site (e.g., SKU, product URL path)
	SiteID   string // Global unique ID across all sites (format: "site:id")
	URL      string
	Title    string
	Category string
	Site     string // Site name (e.g., "cyclegear")
	ImageURL string
}

type PriceInfo struct {
	Current       float64
	Regular       float64
	PreviousPrice float64 // Last known price
	LastUpdated   time.Time
}

type PriceHistory struct {
	Timestamp time.Time
	Price     float64
}

type ProductData struct {
	Product   Product
	PriceInfo PriceInfo
	LastAlert *time.Time
}

// SiteStats holds statistics for a site
type SiteStats struct {
	Name         string
	ProductCount int64
	LastScan     time.Time
	ErrorCount   int64
	AlertCount   int64
}
