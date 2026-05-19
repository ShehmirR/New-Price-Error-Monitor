package sites

import (
	"price-monitor/internal/storage"
	"price-monitor/internal/utils"
)

// SiteParser interface - each site implements its own complete discovery and monitoring logic
type SiteParser interface {
	// DiscoverProducts handles ALL product discovery for this site.
	// For sites that support immediate alerting (like BestBuy), pass detector/notifier/redis
	// to enable real-time alerts during discovery. Pass nil to disable immediate alerting.
	// Config and testMode allow parsers to use dynamic settings instead of hardcoded values.
	DiscoverProducts(httpClient *utils.HTTPClient, logger *utils.Logger, detector, notifier, redis interface{}, config interface{}, testMode bool) ([]storage.Product, error)

	// CheckProduct fetches and parses a single product, returns price data.
	CheckProduct(product *storage.Product, httpClient *utils.HTTPClient, logger *utils.Logger) (*ProductCheckResult, error)

	// GetName returns the site name for logging/identification
	GetName() string

	// UseRedisRegularPriceFallback determines if this site should fallback to Redis
	// for regular price when not found on page
	UseRedisRegularPriceFallback() bool

	// UseContinuousDiscovery returns true if this site should skip individual product checks
	// and instead rely on continuous discovery (re-querying) for monitoring
	// Example: BestBuy queries categories repeatedly, doesn't check individual products
	UseContinuousDiscovery() bool
}

// ProductCheckResult contains the data from checking a product
type ProductCheckResult struct {
	CurrentPrice float64 // Current selling price (REQUIRED)
	RegularPrice float64 // Regular/MSRP price - 0 means not found on page
	Title        string  // Product title
	ImageURL     string  // Product image
	InStock      bool    // Stock availability status
	LastChecked  int64   // Unix timestamp of when this check occurred
}

// GetParser returns the appropriate parser for a site
func GetParser(parserType string) SiteParser {
	switch parserType {
	case "cyclegear":
		return &CycleGearParser{}
	case "bestbuy":
		return NewBestBuyParser()
	// case "carhartt":
	//     return &CarharttParser{}
	// case "amazon":
	//     return &AmazonParser{}
	// case "generic":
	//     return &GenericParser{}
	default:
		return &GenericParser{}
	}
}
