package scraper

import (
	"time"

	"price-monitor/config"
	"price-monitor/internal/alert"
	"price-monitor/internal/detector"
	"price-monitor/internal/scraper/sites"
	"price-monitor/internal/storage"
	"price-monitor/internal/utils"
)

type Worker struct {
	config     config.SiteConfig
	redis      *storage.RedisClient
	detector   *detector.Detector
	notifier   *alert.DiscordNotifier
	logger     *utils.Logger
	parser     sites.SiteParser
	httpClient *utils.HTTPClient
}

func NewWorker(cfg config.SiteConfig, redis *storage.RedisClient, det *detector.Detector, notifier *alert.DiscordNotifier, logger *utils.Logger, parser sites.SiteParser) *Worker {
	httpClient, _ := utils.NewHTTPClient(logger)
	httpClient.SetMaxRetries(cfg.MaxRetries)
	httpClient.SetRetryDelay(100 * time.Millisecond) // Minimal retry delay
	httpClient.SetTimeout(cfg.RequestTimeout)

	return &Worker{
		config:     cfg,
		redis:      redis,
		detector:   det,
		notifier:   notifier,
		logger:     logger,
		parser:     parser,
		httpClient: httpClient,
	}
}

func (w *Worker) CheckProductWithError(productID string) (bool, bool) {
	product, err := w.redis.GetProduct(w.config.Name, productID)
	if err != nil {
		w.logger.DebugSite(w.config.Name, "Failed to get product %s: %v", productID, err)
		return false, true
	}

	checkResult, checkErr := w.parser.CheckProduct(product, w.httpClient, w.logger)
	if checkErr != nil {
		w.logger.DebugSite(w.config.Name, "Failed to check %s: %v", productID, checkErr)
		return false, true
	}

	if checkResult.CurrentPrice <= 0 {
		w.logger.WarnSite(w.config.Name, "Invalid current price for %s: $%.2f", productID, checkResult.CurrentPrice)
		return false, true
	}

	if checkResult.RegularPrice > 0 {
		w.logger.DebugSite(w.config.Name, "Both prices from page for %s: current=$%.2f, regular=$%.2f",
			productID, checkResult.CurrentPrice, checkResult.RegularPrice)
		return w.runDetectionAndAlert(product, productID, checkResult), false
	}

	w.logger.DebugSite(w.config.Name, "Regular price missing from page for %s, checking Redis", productID)

	if !w.parser.UseRedisRegularPriceFallback() {
		w.logger.DebugSite(w.config.Name, "Redis fallback disabled for %s, skipping", productID)
		_ = w.redis.UpdatePrice(w.config.Name, productID, checkResult.CurrentPrice, 0)
		return false, false
	}

	priceInfo, err := w.redis.GetPriceInfo(w.config.Name, productID)
	if err != nil {
		w.logger.DebugSite(w.config.Name, "Failed to get price info from Redis for %s: %v", productID, err)
		return false, true
	}

	if priceInfo.Regular <= 0 {
		w.logger.DebugSite(w.config.Name, "First observation for %s, setting baseline: regular=$%.2f (from current)",
			productID, checkResult.CurrentPrice)
		_ = w.redis.UpdatePrice(w.config.Name, productID, checkResult.CurrentPrice, checkResult.CurrentPrice)
		return false, false
	}

	checkResult.RegularPrice = priceInfo.Regular
	w.logger.DebugSite(w.config.Name, "Using Redis baseline for %s: regular=$%.2f, current=$%.2f",
		productID, checkResult.RegularPrice, checkResult.CurrentPrice)
	return w.runDetectionAndAlert(product, productID, checkResult), false
}

// Keep old method for backward compatibility
func (w *Worker) CheckProduct(productID string) bool {
	alerted, _ := w.CheckProductWithError(productID)
	return alerted
}

func (w *Worker) runDetectionAndAlert(product *storage.Product, productID string, checkResult *sites.ProductCheckResult) bool {
	// Get existing price info for comparison
	priceInfo, err := w.redis.GetPriceInfo(w.config.Name, productID)
	if err != nil {
		w.logger.DebugSite(w.config.Name, "Failed to get existing price info for %s: %v", productID, err)
		priceInfo = &storage.PriceInfo{}
	}

	newPriceInfo := &storage.PriceInfo{
		Current:       checkResult.CurrentPrice,
		Regular:       checkResult.RegularPrice,
		PreviousPrice: priceInfo.Current,
		LastUpdated:   time.Now(),
	}

	// Get price history
	history, _ := w.redis.GetPriceHistory(w.config.Name, productID, 30)

	// Run detection
	detectionResult := w.detector.Detect(product, newPriceInfo, history)

	if detectionResult.IsError {
		return w.handleAlert(product, newPriceInfo, detectionResult, productID)
	}

	// No alert needed
	w.logger.DebugSite(w.config.Name, "No alert for %s (discount below threshold) | %s", productID, detectionResult.Reasons)
	return false
}

func (w *Worker) handleAlert(product *storage.Product, priceInfo *storage.PriceInfo, result *detector.DetectionResult, productID string) bool {
	// Check deduplication (this will now work across discovery cycles!)
	lastAlert, _ := w.redis.GetLastAlert(w.config.Name, productID)
	if lastAlert != nil {
		timeSinceAlert := time.Since(*lastAlert)

		// Use the dedupe window from config (default 24h)
		dedupeWindow := 24 * time.Hour

		if timeSinceAlert <= dedupeWindow {
			w.logger.DebugSite(w.config.Name, "Alert suppressed for %s (deduplication - last alert %s ago, window: %s)",
				productID, timeSinceAlert.Round(time.Minute), dedupeWindow)
			return false
		}
	}

	// Send alert
	if w.notifier != nil {
		if err := w.notifier.SendAlert(product, priceInfo, result); err != nil {
			w.logger.ErrorSite(w.config.Name, "Failed to send alert for %s: %v", productID, err)
			return false
		}
	}

	// Record alert with proper expiry
	w.redis.SetLastAlert(w.config.Name, productID)

	w.logger.InfoSite(w.config.Name, "🚨 Alert sent for %s - $%.2f (was $%.2f) - Discount: %d%%",
		productID, priceInfo.Current, priceInfo.Regular, result.DiscountPercent)

	return true
}
