package sites

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"price-monitor/config"
	"price-monitor/internal/alert"
	"price-monitor/internal/detector"
	"price-monitor/internal/storage"
	"price-monitor/internal/utils"
	"strings"
	"sync"
)

type BestBuyParser struct {
	apiKeys       []string
	currentKeyIdx int
	keyCallCounts map[string]int
	keyDailyLimit int
	mu            sync.Mutex
}

// BestBuy API response structures
type BestBuyAPIResponse struct {
	From         int              `json:"from"`
	To           int              `json:"to"`
	CurrentPage  int              `json:"currentPage"`
	Total        int              `json:"total"`
	TotalPages   int              `json:"totalPages"`
	QueryTime    string           `json:"queryTime"`
	TotalTime    string           `json:"totalTime"`
	Partial      bool             `json:"partial"`
	CanonicalURL string           `json:"canonicalUrl"`
	Products     []BestBuyProduct `json:"products"`
}

type BestBuyProduct struct {
	SKU            string  `json:"sku"`
	Name           string  `json:"name"`
	URL            string  `json:"url"`
	Image          string  `json:"image"`
	RegularPrice   float64 `json:"regularPrice"`
	SalePrice      float64 `json:"salePrice"`
	OnSale         bool    `json:"onSale"`
	PercentSavings string  `json:"percentSavings"`
	DollarSavings  float64 `json:"dollarSavings"`
	UPC            string  `json:"upc"`
}

func NewBestBuyParser() *BestBuyParser {
	apiKeys := []string{
		"qhqws47nyvgze2mq3qx4jadt", //50,000 daily limit each
		"Q7rwdCDZnWPly3KzbG1KNR5F",
		"bsxgt8s4ytx7ywvg33c8tdzy",
		"08JJS1ffSirGzNn7hMjRcjBN",
		"bvn7tg3ftneqbun2h67ae7nu",
		"zbjjfx6y76g5mmp3znsetnqn",
		"0j7iapqW9cMtP87GqDaxc2Um",
		"xlTM7AGGKuDAXQEGNYD9xlY7",
		"xZzirguQPULirOqbS2fmmGuG",
		"Wh7VlBmPrUz0MoDD7PvT0072",
		"dqgzhcnnktw2a8yjruguxey4",
		"2yuv3ct5kfrcs4ruwyfrygkj",
		"AgbY1k7GZzwXhlq3K2c9Kbwk",
		"NPTjtN6valvL9JVAFbuNIORc",
		"fjsprJXl4QzVRV7f5MolEhhD",
		"ye723adnkr5x3qafvvvgc7r3",
		"A0iJvovzx1h8jN9IXhGSCwjm",
		"8ccddf4rtjz5k5btqam84qak",
		"Qz8N1LwVD3CRuf1qPZhkMXX4",
		"uGV5YibQ4AjP08YuJ5hL5ir1",
		"3AsycyCu2CRRwvvnLtHYuBMV",
		"7ksBhjryZ5hxofJSEk2VBO7u",
		"qUh3qMK14GdwAs9bO59QRSCJ",
		"a6xexy2znvn29m9mjfzfkhp5",
		"cgmundjynjkgp6qrfttc3dud",
		"NpgbAqwb0Db95tUNo2QGmstW",
		"pkmc82zrzpe4meju3wzrcg5s",
		"7Ob7hGyGMBma1ilGiq7tc2XZ",
		"KY5OMGMTVB6KlMDolGR0GHsV",
		"qIbqoull72xm69GsEk5m8KnM",
		"PrMnGciaOjAm4BpX0oxci8AB",
		"yvivBJReHwD4dRg4xKA8NBDj",
		"8wd6evarbuf826pkknt76e39",
		"Xe11XlW47Ed3PSEniOCbEMQE",
		"3z6a6dd2jyfjtrpkhdbsaayk",
		"tda21Z9pyCFomCJM211gkCrY",
		"3n4psbfccx9vgy86jmbget6k",
		"SX0IBs6F16Dd4PvF2O7jy9c7",
	}

	keyCallCounts := make(map[string]int)
	for _, key := range apiKeys {
		keyCallCounts[key] = 0
	}

	return &BestBuyParser{
		apiKeys:       apiKeys,
		currentKeyIdx: 0,
		keyCallCounts: keyCallCounts,
		keyDailyLimit: 50000,
	}
}

func (p *BestBuyParser) GetName() string {
	return "BestBuy"
}

func (p *BestBuyParser) UseRedisRegularPriceFallback() bool {
	return false // API provides both prices
}

func (p *BestBuyParser) UseContinuousDiscovery() bool {
	return true // BestBuy monitors by re-querying categories, not individual products
}

// getNextAPIKey rotates through API keys when one hits the rate limit
func (p *BestBuyParser) getNextAPIKey() string {
	p.mu.Lock()
	defer p.mu.Unlock()

	// Find a key that hasn't hit the limit
	startIdx := p.currentKeyIdx
	for {
		currentKey := p.apiKeys[p.currentKeyIdx]
		if p.keyCallCounts[currentKey] < p.keyDailyLimit {
			return currentKey
		}

		// Try next key
		p.currentKeyIdx = (p.currentKeyIdx + 1) % len(p.apiKeys)

		// If we've checked all keys, return current one anyway (will log error)
		if p.currentKeyIdx == startIdx {
			return currentKey
		}
	}
}

// incrementKeyCount increments the call count for an API key
func (p *BestBuyParser) incrementKeyCount(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.keyCallCounts[key]++
}

// rotateAPIKey moves to the next API key
func (p *BestBuyParser) rotateAPIKey() {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Rotate to next key that hasnt hit limit
	for i := 0; i < len(p.apiKeys); i++ {
		p.currentKeyIdx = (p.currentKeyIdx + 1) % len(p.apiKeys)
		currentKey := p.apiKeys[p.currentKeyIdx]
		if p.keyCallCounts[currentKey] < p.keyDailyLimit {
			break
		}
	}
}

// DiscoverProducts - Query categories for deals
// If detector/notifier/redis are provided, will immediately check and alert on deals found
func (p *BestBuyParser) DiscoverProducts(httpClient *utils.HTTPClient, logger *utils.Logger, detector, notifier, redis interface{}, configInterface interface{}, testMode bool) ([]storage.Product, error) {
	if detector != nil && notifier != nil && redis != nil {
		logger.Info("[BestBuy] Querying categories with immediate alerting...")
	} else {
		logger.Info("[BestBuy] Querying categories for deals...")
	}

	categoryIDs, err := p.loadCategoryIDs()
	if err != nil {
		return nil, fmt.Errorf("loading category IDs: %w", err)
	}

	// Test mode: limit categories
	if testMode && len(categoryIDs) > 20 {
		logger.Info("[BestBuy] 🧪 TEST MODE: Limiting to 20 categories (total: %d)", len(categoryIDs))
		categoryIDs = categoryIDs[:20]
	} else {
		logger.Info("[BestBuy] Loaded %d category IDs", len(categoryIDs))
	}

	products, alerts, err := p.queryDealsFromCategories(categoryIDs, httpClient, logger, detector, notifier, redis, configInterface)
	if alerts > 0 {
		logger.Info("[BestBuy] ✅ Sent %d immediate alerts", alerts)
	}
	return products, err
}

func (p *BestBuyParser) loadCategoryIDs() ([]string, error) {
	data, err := os.ReadFile("config/categories/bestbuy.txt")
	if err != nil {
		return nil, fmt.Errorf("reading category file: %w", err)
	}

	lines := strings.Split(string(data), "\n")
	var categoryIDs []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			categoryIDs = append(categoryIDs, line)
		}
	}

	return categoryIDs, nil
}

func (p *BestBuyParser) queryDealsFromCategories(categoryIDs []string, httpClient *utils.HTTPClient, logger *utils.Logger, detector interface{}, notifier interface{}, redis interface{}, configInterface interface{}) ([]storage.Product, int, error) {
	var allProducts []storage.Product
	var mu sync.Mutex
	var wg sync.WaitGroup

	totalCategories := len(categoryIDs)
	processedCount := 0
	errorCount := 0
	totalAlerts := 0

	// Get config values or use defaults
	workers := 10
	maxRetries := 3

	if cfg, ok := configInterface.(config.SiteConfig); ok {
		workers = cfg.Workers
		maxRetries = cfg.MaxRetries
	}

	logger.Info("[BestBuy] Starting to query %d categories (%d concurrent workers)...", totalCategories, workers)

	// Process categories concurrently
	semaphore := make(chan struct{}, workers)

	for i, categoryID := range categoryIDs {
		wg.Add(1)
		go func(catID string, idx int) {
			defer wg.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			// Create NEW HTTP client for each category with unique proxy/fingerprint
			uniqueClient, err := utils.NewHTTPClient(logger)
			if err != nil {
				logger.Warn("[BestBuy] Failed to create unique HTTP client for category %s: %v", catID, err)
				return
			}

			logger.Debug("[BestBuy] [%d/%d] Querying category %s with unique proxy %s", idx+1, totalCategories, catID, uniqueClient.GetCurrentProxy())

			products, alerts, err := p.queryDealsForCategory(catID, uniqueClient, logger, detector, notifier, redis, maxRetries)

			mu.Lock()
			processedCount++
			totalAlerts += alerts
			if err != nil {
				errorCount++
				logger.Debug("[BestBuy] [%d/%d] Category %s error: %v", idx+1, totalCategories, catID, err)
			} else if len(products) > 0 {
				allProducts = append(allProducts, products...)
			} else {
				logger.Debug("[BestBuy] [%d/%d] Category %s: 0 deals", idx+1, totalCategories, catID)
			}

			// Progress update every 10 categories
			if processedCount%10 == 0 {
				logger.Info("[BestBuy] Progress: %d/%d categories checked, %d deals found, %d alerts sent, %d errors",
					processedCount, totalCategories, len(allProducts), totalAlerts, errorCount)
			}
			mu.Unlock()
		}(categoryID, i)
	}

	wg.Wait()

	logger.Info("[BestBuy] ✓ Complete: %d deals from %d categories, %d alerts sent (%d errors)",
		len(allProducts), totalCategories, totalAlerts, errorCount)
	return allProducts, totalAlerts, nil
}

func (p *BestBuyParser) queryDealsForCategory(categoryID string, httpClient *utils.HTTPClient, logger *utils.Logger, detector interface{}, notifier interface{}, redis interface{}, maxRetries int) ([]storage.Product, int, error) {
	for attempt := 0; attempt < maxRetries; attempt++ {
		apiKey := p.getNextAPIKey()

		apiURL := fmt.Sprintf(
			"https://api.bestbuy.com/v1/products(onSale=true&onlineAvailability=true&percentSavings>70&(categoryPath.id=%s))?apiKey=%s&sort=name.asc&show=url,name,image,regularPrice,onSale,salePrice,upc,percentSavings,dollarSavings&pageSize=100&format=json",
			url.QueryEscape(categoryID),
			apiKey,
		)

		logger.Debug("[BestBuy] API call attempt %d for category %s", attempt+1, categoryID)

		resp, err := httpClient.Get(apiURL)
		if err != nil {
			// logger.Warn("[BestBuy] HTTP error for category %s (attempt %d): %v", categoryID, attempt+1, err)
			// Rotate API key on HTTP error
			httpClient.RotateProxy()
			httpClient.RotateUserAgent()
			p.rotateAPIKey()
			continue
		}

		// Handle gzip decompression if needed
		var reader io.Reader = resp.Body
		if resp.Header.Get("Content-Encoding") == "gzip" {
			gzReader, err := gzip.NewReader(resp.Body)
			if err != nil {
				resp.Body.Close()
				logger.Warn("[BestBuy] Failed to create gzip reader for category %s: %v", categoryID, err)
				continue
			}
			defer gzReader.Close()
			reader = gzReader
		}

		bodyBytes, err := io.ReadAll(reader)
		resp.Body.Close()
		if err != nil {
			logger.Warn("[BestBuy] Failed to read response for category %s: %v", categoryID, err)
			continue
		}

		logger.Debug("[BestBuy] Response status for %s: %d, body length: %d bytes",
			categoryID, resp.StatusCode, len(bodyBytes))

		// Check for 403 rate limit - Python checks errorCode and errorMessage
		var errorCheck map[string]interface{}
		if err := json.Unmarshal(bodyBytes, &errorCheck); err == nil {
			if errorCode, ok := errorCheck["errorCode"].(string); ok && errorCode == "403" {
				logger.Warn("[BestBuy] ⚠️  API key rate-limited, rotating to next key (attempt %d/%d)", attempt+1, maxRetries)
				httpClient.RotateProxy()
				httpClient.RotateUserAgent()
				p.rotateAPIKey()
				continue
			}
			if errorMsg, ok := errorCheck["errorMessage"].(string); ok && strings.Contains(strings.ToLower(errorMsg), "daily") {
				logger.Warn("[BestBuy] ⚠️  Daily limit reached, rotating key (attempt %d/%d)", attempt+1, maxRetries)

				p.mu.Lock()
				p.keyCallCounts[apiKey] = p.keyDailyLimit
				p.mu.Unlock()

				httpClient.RotateProxy()
				httpClient.RotateUserAgent()
				p.rotateAPIKey()
				continue
			}
			// Log any other error
			if errorCode, ok := errorCheck["errorCode"].(string); ok {
				logger.Warn("[BestBuy] API error for %s: code=%s, msg=%v (attempt %d/%d)",
					categoryID, errorCode, errorCheck["errorMessage"], attempt+1, maxRetries)
				// Rotate on any error code
				httpClient.RotateProxy()
				httpClient.RotateUserAgent()
				p.rotateAPIKey()
				continue
			}
		}

		// Parse API response
		var apiResponse BestBuyAPIResponse
		if err := json.Unmarshal(bodyBytes, &apiResponse); err != nil {
			logger.Warn("[BestBuy] JSON parse error for category %s: %v (body preview: %s)",
				categoryID, err, string(bodyBytes[:min(200, len(bodyBytes))]))
			continue
		}

		p.incrementKeyCount(apiKey)

		// Convert to storage.Product and immediately check/alert if detector provided
		var products []storage.Product
		alertsSent := 0

		for _, deal := range apiResponse.Products {
			sku := deal.UPC // Python uses UPC as the SKU tracker key
			if sku == "" {
				sku = deal.SKU
			}

			product := storage.Product{
				ID:       sku,
				URL:      deal.URL,
				Title:    deal.Name,
				Category: categoryID,
				ImageURL: deal.Image,
				Site:     "BestBuy",
			}
			products = append(products, product)

			// Immediately check and alert if detector/notifier provided
			if detector != nil && notifier != nil && redis != nil {
				// Check deal immediately
				if p.checkAndAlertDeal(&product, deal, detector, notifier, redis, logger) {
					alertsSent++
				}
			}
		}

		return products, alertsSent, nil
	}

	logger.Warn("[BestBuy] Category %s max retries exceeded", categoryID)
	return nil, 0, fmt.Errorf("max retries exceeded")
}

// checkAndAlertDeal - Immediately check and alert on a deal found in API response
func (p *BestBuyParser) checkAndAlertDeal(product *storage.Product, deal BestBuyProduct, detectorInterface interface{}, notifierInterface interface{}, redisInterface interface{}, logger *utils.Logger) bool {
	// Calculate discount percent from string
	var discountPercent float64
	if deal.PercentSavings != "" {
		fmt.Sscanf(deal.PercentSavings, "%f", &discountPercent)
	}

	logger.Debug("[BestBuy] Checking deal %s: $%.2f -> $%.2f (%.0f%% off)",
		product.Title, deal.RegularPrice, deal.SalePrice, discountPercent)

	// Basic validation - must have valid prices and discount
	if deal.RegularPrice <= 0 || deal.SalePrice <= 0 {
		logger.Debug("[BestBuy] Skipping %s: invalid prices (regular=%.2f, sale=%.2f)",
			product.ID, deal.RegularPrice, deal.SalePrice)
		return false
	}

	if discountPercent < 50 {
		logger.Debug("[BestBuy] Skipping %s: discount %.0f%% below threshold",
			product.ID, discountPercent)
		return false
	}

	// Type assert to concrete types
	det, ok1 := detectorInterface.(*detector.Detector)
	notif, ok2 := notifierInterface.(*alert.DiscordNotifier)
	redisClient, ok3 := redisInterface.(*storage.RedisClient)

	if !ok1 || !ok2 || !ok3 {
		logger.Warn("[BestBuy] Type assertion failed for %s (ok1=%v, ok2=%v, ok3=%v)",
			product.ID, ok1, ok2, ok3)
		return false
	}

	// Check deduplication first (cheaper than detection)
	lastAlert, _ := redisClient.GetLastAlert(product.Site, product.ID)
	if lastAlert != nil {
		// Already alerted within dedupe window
		logger.Debug("[BestBuy] Skipping %s: already alerted recently", product.ID)
		return false
	}

	// Create PriceInfo for detection
	priceInfo := &storage.PriceInfo{
		Current: deal.SalePrice,
		Regular: deal.RegularPrice,
	}

	// Run detection
	detectionResult := det.Detect(product, priceInfo, nil)
	if detectionResult == nil || !detectionResult.IsError {
		logger.Debug("[BestBuy] Not a qualifying deal for %s (IsError=%v)",
			product.ID, detectionResult != nil && detectionResult.IsError)
		return false
	}

	// Send alert immediately
	if err := notif.SendAlert(product, priceInfo, detectionResult); err != nil {
		logger.Warn("[BestBuy] Failed to send alert for %s: %v", product.ID, err)
		return false
	}

	// Mark as alerted
	if err := redisClient.SetLastAlert(product.Site, product.ID); err != nil {
		logger.Warn("[BestBuy] Failed to mark alerted for %s: %v", product.ID, err)
	}

	logger.Info("[BestBuy] 🚨 ALERT sent for %s: $%.2f (was $%.2f, %.0f%% off)",
		product.Title, deal.SalePrice, deal.RegularPrice, discountPercent)

	return true
}

func (p *BestBuyParser) CheckProduct(product *storage.Product, httpClient *utils.HTTPClient, logger *utils.Logger) (*ProductCheckResult, error) {
	logger.Error("[BestBuy] ❌ CheckProduct() called but should NEVER run - BestBuy uses continuous discovery only")
	return nil, fmt.Errorf("BestBuy does not use individual product checking - uses continuous discovery")
}
