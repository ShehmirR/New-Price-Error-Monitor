package sites

import (
	"fmt"
	"io"
	"price-monitor/internal/storage"
	"price-monitor/internal/utils"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
)

type CycleGearParser struct{}

func (p *CycleGearParser) GetName() string {
	return "CycleGear"
}

func (p *CycleGearParser) UseRedisRegularPriceFallback() bool {
	return true
}

func (p *CycleGearParser) UseContinuousDiscovery() bool {
	return false // CycleGear monitors individual products
}

func (p *CycleGearParser) DiscoverProducts(httpClient *utils.HTTPClient, logger *utils.Logger, detector, notifier, redis interface{}, config interface{}, testMode bool) ([]storage.Product, error) {
	sitemapIndexURL := "https://www.cyclegear.com/sitemap.xml"

	logger.Debug("[CycleGear] Fetching sitemap index from %s", sitemapIndexURL)

	// Fetch the sitemap index
	resp, err := httpClient.Get(sitemapIndexURL)
	if err != nil {
		return nil, fmt.Errorf("fetching sitemap index: %w", err)
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("parsing sitemap index: %w", err)
	}

	// Extract product sitemap URLs
	var productSitemapURLs []string
	doc.Find("sitemap > loc").Each(func(i int, s *goquery.Selection) {
		url := strings.TrimSpace(s.Text())
		// Only get product sitemaps, skip motorcycles, navigation, etc.
		if strings.Contains(url, "sitemap_products.xml") {
			productSitemapURLs = append(productSitemapURLs, url)
		}
	})

	if len(productSitemapURLs) == 0 {
		return nil, fmt.Errorf("no product sitemaps found in index")
	}

	logger.Info("[CycleGear] Found %d product sitemap pages", len(productSitemapURLs))

	// Fetch and parse all product sitemaps concurrently
	return p.fetchAllProductSitemaps(productSitemapURLs, httpClient, logger)
}

func (p *CycleGearParser) fetchAllProductSitemaps(sitemapURLs []string, httpClient *utils.HTTPClient, logger *utils.Logger) ([]storage.Product, error) {
	var allProducts []storage.Product
	var mu sync.Mutex
	var wg sync.WaitGroup

	// Process sitemaps concurrently (limit to 5 at a time)
	semaphore := make(chan struct{}, 5)

	for _, sitemapURL := range sitemapURLs {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			products, err := p.fetchSingleSitemap(url, httpClient)
			if err != nil {
				logger.Warn("[CycleGear] Failed to fetch %s: %v", url, err)
				return
			}

			mu.Lock()
			allProducts = append(allProducts, products...)
			logger.Debug("[CycleGear] Processed %s: %d products (total: %d)", url, len(products), len(allProducts))
			mu.Unlock()
		}(sitemapURL)
	}

	wg.Wait()

	logger.Info("[CycleGear] Discovery complete: %d total products", len(allProducts))
	return allProducts, nil
}

func (p *CycleGearParser) fetchSingleSitemap(sitemapURL string, httpClient *utils.HTTPClient) ([]storage.Product, error) {
	resp, err := httpClient.Get(sitemapURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, err
	}

	var products []storage.Product

	// Parse each product URL
	doc.Find("url").Each(func(i int, urlNode *goquery.Selection) {
		loc := strings.TrimSpace(urlNode.Find("loc").Text())

		// Only product URLs
		if !strings.Contains(loc, "/parts/") &&
			!strings.Contains(loc, "/gear/") &&
			!strings.Contains(loc, "/accessories/") {
			return
		}

		product := p.extractProductFromNode(loc, urlNode)
		if product.ID != "" {
			products = append(products, product)
		}
	})

	return products, nil
}

func (p *CycleGearParser) extractProductFromNode(url string, urlNode *goquery.Selection) storage.Product {
	// Extract slug from URL as ID
	parts := strings.Split(url, "/")
	productSlug := ""
	if len(parts) > 0 {
		productSlug = parts[len(parts)-1]
	}

	// Extract title from image:title tag
	title := urlNode.Find("image\\:title").First().Text()
	if title == "" {
		// Fallback: make title from slug
		title = strings.ReplaceAll(productSlug, "-", " ")
		title = strings.Title(strings.ToLower(title))
	}

	// Extract image URL
	imageURL := urlNode.Find("image\\:loc").First().Text()

	// Determine category from URL
	category := "Unknown"
	if strings.Contains(url, "/parts/") {
		category = "Parts"
	} else if strings.Contains(url, "/gear/") {
		category = "Gear"
	} else if strings.Contains(url, "/accessories/") {
		category = "Accessories"
	}

	return storage.Product{
		ID:       productSlug,
		URL:      url,
		Title:    strings.TrimSpace(title),
		Category: category,
		ImageURL: strings.TrimSpace(imageURL),
	}
}

// ========================================
// PHASE 2: MONITORING (Run per product)
// ========================================

// CheckProduct handles the site-specific logic for checking a single CycleGear product
func (p *CycleGearParser) CheckProduct(product *storage.Product, httpClient *utils.HTTPClient, logger *utils.Logger) (*ProductCheckResult, error) {
	logger.Debug("[CycleGear] Checking product: %s", product.ID)

	// CycleGear-specific: Simple GET request (no special anti-bot needed currently)
	resp, err := httpClient.Get(product.URL)
	if err != nil {
		return nil, fmt.Errorf("fetching product page: %w", err)
	}
	defer resp.Body.Close()

	// Read response
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}

	// Parse HTML
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(bodyBytes)))
	if err != nil {
		return nil, fmt.Errorf("parsing HTML: %w", err)
	}

	// STEP 1: Extract current price (REQUIRED - must be on page)
	currentPrice, err := p.extractCurrentPrice(doc)
	if err != nil || currentPrice <= 0 {
		return nil, fmt.Errorf("current price not found or invalid: %w", err)
	}

	// STEP 2: Extract regular price (optional - may not be on page)
	regularPrice := p.extractRegularPrice(doc)

	// Debug: Log extracted prices
	if regularPrice > 0 {
		logger.Debug("[CycleGear] Prices for %s: current=$%.2f, regular=$%.2f (discount: %.1f%%)",
			product.ID, currentPrice, regularPrice, ((regularPrice-currentPrice)/regularPrice)*100)
	} else {
		logger.Debug("[CycleGear] Prices for %s: current=$%.2f, regular=NOT_FOUND",
			product.ID, currentPrice)
	}

	// Check stock status
	inStock := p.checkStockStatus(doc)

	// Update title if it's better than what we have
	pageTitle := p.extractTitle(doc)
	if pageTitle != "" && pageTitle != product.Title {
		logger.Debug("[CycleGear] Updated title for %s: %s", product.ID, pageTitle)
	}

	return &ProductCheckResult{
		CurrentPrice: currentPrice,
		RegularPrice: regularPrice, // 0 means not found on page
		Title:        pageTitle,
		InStock:      inStock,
		LastChecked:  time.Now().Unix(),
	}, nil
}

// CycleGear-specific price extraction logic
func (p *CycleGearParser) extractCurrentPrice(doc *goquery.Document) (float64, error) {
	// Priority-first selectors for the displayed/current price
	selectors := []string{
		".js-SkuSelector-priceRetail",               // CycleGear SKU selector (example given)
		".product-show-details-pricing__price .mny", // mny wrapper
		".product-show-details-pricing__pricing-container-price-and-tooltips .mny",
		".product-price .current-price",
		"span[itemprop='price']",
		".price-sales",
		"[data-price-type='sale']",
		".product-sales-price",
	}

	for _, selector := range selectors {
		sel := doc.Find(selector).First()
		if sel.Length() == 0 {
			continue
		}

		// Sometimes the price is split into multiple nodes (<span>$</span>175<sup>.00</sup>)
		// goquery.Text() will concatenate them, which ParsePrice can handle.
		priceText := strings.TrimSpace(sel.Text())
		if priceText == "" {
			continue
		}
		if price, err := utils.ParsePrice(priceText); err == nil && price > 0 {
			return price, nil
		}
	}

	return 0, fmt.Errorf("no current price found on page")
}

func (p *CycleGearParser) extractRegularPrice(doc *goquery.Document) float64 {
	// Selectors for the "was"/original/list price when present
	selectors := []string{
		".js-SkuSelector-priceWas", // CycleGear "was" selector from sample
		".product-show-details-pricing__price-was",
		".product-show-details-pricing__price-was span",
		".product-price .original-price",
		"[data-price-type='list']",
		"span[itemprop='highPrice']",
	}

	for _, selector := range selectors {
		sel := doc.Find(selector).First()
		if sel.Length() == 0 {
			continue
		}
		priceText := strings.TrimSpace(sel.Text())
		if priceText == "" {
			continue
		}
		if price, err := utils.ParsePrice(priceText); err == nil && price > 0 {
			return price
		}
	}

	// Return 0 to indicate "not found on page"
	// Worker will handle Redis fallback if UseRedisRegularPriceFallback() == true
	return 0
}

func (p *CycleGearParser) extractTitle(doc *goquery.Document) string {
	title := doc.Find("h1.product-header__name").First().Text()
	if title == "" {
		title = doc.Find(".product-header__name").First().Text()
	}
	if title == "" {
		title = doc.Find("h1[data-qa='product-name']").First().Text()
	}
	return strings.TrimSpace(title)
}

func (p *CycleGearParser) checkStockStatus(doc *goquery.Document) bool {
	// Method 1: Check for the "Out of Stock" sash in the sku-selector__sashes div
	sashText := strings.ToLower(strings.TrimSpace(doc.Find(".sku-selector__sashes .sku-selector__sash").Text()))
	if sashText != "" {
		if strings.Contains(sashText, "out of stock") {
			return false
		}
	}

	// Method 2: Check data-availability attribute (most reliable)
	availabilitySpan := doc.Find(".js-SkuSelector-skuAvailability").First()
	if availabilitySpan.Length() > 0 {
		availability, exists := availabilitySpan.Attr("data-availability")
		if exists {
			if availability == "in_stock" {
				return true
			}
			if availability == "out_of_stock" || availability == "unavailable" {
				return false
			}
		}
	}

	// Default: if we can't determine and we have a valid price, assume in stock
	return true
}
