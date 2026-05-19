package detector

import (
	"fmt"
	"price-monitor/config"
	"price-monitor/internal/storage"
)

type Detector struct {
	config config.DetectionConfig
}

type DetectionResult struct {
	IsError         bool
	DiscountPercent int
	Reasons         []string
}

func New(cfg config.DetectionConfig) *Detector {
	return &Detector{config: cfg}
}

func (d *Detector) Detect(product *storage.Product, priceInfo *storage.PriceInfo, history []storage.PriceHistory) *DetectionResult {
	result := &DetectionResult{
		Reasons: []string{},
	}

	current := priceInfo.Current
	regular := priceInfo.Regular

	// Validation: Skip if current price is invalid
	if current <= 0 {
		return result
	}

	// Validation: Skip if price suspiciously high (likely scraping error)
	if current > d.config.HighValueThreshold {
		return result
	}

	// Validation: Regular price must exist and be greater than current
	if regular <= 0 || regular <= current {
		return result
	}

	// Calculate discount percentage from regular price
	discountPct := ((regular - current) / regular) * 100

	// Check if discount meets threshold (default 50%)
	if discountPct >= d.config.MinDiscountPercent {
		result.IsError = true
		result.DiscountPercent = int(discountPct)
		result.Reasons = append(result.Reasons,
			fmt.Sprintf("%.0f%% off (Regular: $%.2f → Current: $%.2f)",
				discountPct, regular, current))
		return result
	}

	return result
}
