package scraper

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"price-monitor/config"
	"price-monitor/internal/alert"
	"price-monitor/internal/detector"
	"price-monitor/internal/scraper/sites"
	"price-monitor/internal/storage"
	"price-monitor/internal/utils"
)

type Monitor struct {
	config     config.SiteConfig
	redis      *storage.RedisClient
	detector   *detector.Detector
	notifier   *alert.DiscordNotifier
	logger     *utils.Logger
	parser     sites.SiteParser
	httpClient *utils.HTTPClient
	testMode   bool

	lastDiscovery    time.Time
	lastAlertCleanup time.Time
	mu               sync.RWMutex
}

func NewMonitor(cfg config.SiteConfig, redis *storage.RedisClient, det *detector.Detector, notifier *alert.DiscordNotifier, logger *utils.Logger, testMode bool) *Monitor {
	parser := sites.GetParser(cfg.Parser)
	httpClient, _ := utils.NewHTTPClient(logger)

	return &Monitor{
		config:     cfg,
		redis:      redis,
		detector:   det,
		notifier:   notifier,
		logger:     logger,
		parser:     parser,
		httpClient: httpClient,
		testMode:   testMode,
	}
}

func (m *Monitor) Run(ctx context.Context) {
	m.logger.InfoSite(m.config.Name, "Starting monitor...")

	// Check if this site uses continuous discovery (like BestBuy)
	if m.parser.UseContinuousDiscovery() {
		m.logger.InfoSite(m.config.Name, "🔄 Using continuous discovery mode")
		m.runContinuousDiscovery(ctx)
		return
	}

	// Traditional product-based monitoring
	m.runProductMonitoring(ctx)
}

// runContinuousDiscovery - For sites like BestBuy that monitor by re-querying categories
func (m *Monitor) runContinuousDiscovery(ctx context.Context) {
	if m.testMode {
		m.logger.InfoSite(m.config.Name, "🧪 TEST MODE: Limited category scanning")
	}
	m.logger.InfoSite(m.config.Name, "Interval: Re-query every %s", m.config.CheckInterval)

	// Run initial discovery
	m.logger.InfoSite(m.config.Name, "Running initial query...")
	if err := m.discover(); err != nil {
		m.logger.ErrorSite(m.config.Name, "Initial discovery failed: %v", err)
		return
	}

	// Continuous loop
	for {
		select {
		case <-ctx.Done():
			m.logger.InfoSite(m.config.Name, "Stopping monitor")
			return
		case <-time.After(m.config.CheckInterval):
			m.logger.InfoSite(m.config.Name, "⏰ Re-querying categories...")
			startTime := time.Now()

			if err := m.discover(); err != nil {
				m.logger.ErrorSite(m.config.Name, "Query failed: %v", err)
			} else {
				duration := time.Since(startTime)
				count, _ := m.redis.GetProductCount(m.config.Name)
				m.logger.InfoSite(m.config.Name, "✓ Discovery complete in %s (%d deals tracked)",
					duration.Round(time.Second), count)

				// Now check all discovered products for price errors
				m.logger.InfoSite(m.config.Name, "🔎 Checking %d products for deals...", count)
				checked, alerted := m.checkAllProducts()
				m.logger.InfoSite(m.config.Name, "✓ Checked %d products, sent %d alerts", checked, alerted)
			}
		}
	}
} // runProductMonitoring - Traditional mode for sites like CycleGear
func (m *Monitor) runProductMonitoring(ctx context.Context) {
	// First-time discovery if needed
	count, err := m.redis.GetProductCount(m.config.Name)
	if err != nil || count == 0 {
		m.logger.InfoSite(m.config.Name, "No products found, running initial discovery...")
		if err := m.discover(); err != nil {
			m.logger.ErrorSite(m.config.Name, "Initial discovery failed: %v", err)
			return
		}
		m.setLastDiscovery(time.Now())
	}

	count, _ = m.redis.GetProductCount(m.config.Name)
	m.logger.InfoSite(m.config.Name, "Monitoring %d products", count)

	if m.config.DiscoveryEnabled && m.config.DiscoveryInterval > 0 {
		m.logger.InfoSite(m.config.Name, "Auto-discovery enabled: runs every %s (mode: %s)",
			m.config.DiscoveryInterval, m.config.DiscoveryMode)
	}

	if m.config.AlertCleanupInterval > 0 {
		m.logger.InfoSite(m.config.Name, "Alert cleanup enabled: runs every %s",
			m.config.AlertCleanupInterval)
		m.setLastAlertCleanup(time.Now()) // Initialize
	}

	// Main monitoring loop
	for {
		select {
		case <-ctx.Done():
			m.logger.InfoSite(m.config.Name, "Stopping monitor")
			return

		default:
			select {
			case <-ctx.Done():
				m.logger.InfoSite(m.config.Name, "Stopping monitor")
				return
			case <-time.After(m.config.CheckInterval):
				// Continue to next iteration
			}

			// STEP 1: Check if it's time for discovery
			if m.shouldRunDiscovery() {
				m.logger.InfoSite(m.config.Name, "⏰ Discovery interval reached, running product discovery...")
				if err := m.discover(); err != nil {
					m.logger.ErrorSite(m.config.Name, "Scheduled discovery failed: %v", err)
				} else {
					m.setLastDiscovery(time.Now())
					newCount, _ := m.redis.GetProductCount(m.config.Name)
					m.logger.InfoSite(m.config.Name, "✅ Discovery complete: now tracking %d products", newCount)
				}
			}

			// STEP 2: Check if it's time for alert cleanup
			if m.shouldRunAlertCleanup() {
				m.logger.InfoSite(m.config.Name, "🧹 Alert cleanup interval reached, cleaning old alerts...")
				if err := m.cleanupOldAlerts(); err != nil {
					m.logger.ErrorSite(m.config.Name, "Alert cleanup failed: %v", err)
				} else {
					m.setLastAlertCleanup(time.Now())
				}
			}

			// STEP 3: Run product monitoring cycle
			m.logger.InfoSite(m.config.Name, "Starting product check cycle...")
			startTime := time.Now()
			checked, alerted := m.checkAllProducts()
			duration := time.Since(startTime)

			m.logger.InfoSite(m.config.Name, "✓ Checked %d products in %s (%d alerts)",
				checked, duration.Round(time.Second), alerted)

			// STEP 4: Wait for next check interval
			m.logger.InfoSite(m.config.Name, "Waiting %s until next check...", m.config.CheckInterval)
		}
	}
}

// shouldRunDiscovery checks if it's time to run discovery
func (m *Monitor) shouldRunDiscovery() bool {
	if !m.config.DiscoveryEnabled || m.config.DiscoveryInterval <= 0 {
		return false
	}

	m.mu.RLock()
	lastDiscovery := m.lastDiscovery
	m.mu.RUnlock()

	if lastDiscovery.IsZero() {
		return false
	}

	return time.Since(lastDiscovery) >= m.config.DiscoveryInterval
}

// shouldRunAlertCleanup checks if it's time to clean up old alerts
func (m *Monitor) shouldRunAlertCleanup() bool {
	if m.config.AlertCleanupInterval <= 0 {
		return false
	}

	m.mu.RLock()
	lastCleanup := m.lastAlertCleanup
	m.mu.RUnlock()

	if lastCleanup.IsZero() {
		return false
	}

	return time.Since(lastCleanup) >= m.config.AlertCleanupInterval
}

func (m *Monitor) setLastDiscovery(t time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastDiscovery = t
}

func (m *Monitor) setLastAlertCleanup(t time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastAlertCleanup = t
}

// cleanupOldAlerts removes alert timestamps older than alert_cleanup_interval
func (m *Monitor) cleanupOldAlerts() error {
	m.logger.InfoSite(m.config.Name, "🧹 Cleaning up alert timestamps older than %s...", m.config.AlertCleanupInterval)

	deletedCount, err := m.redis.CleanupOldAlerts(m.config.Name, m.config.AlertCleanupInterval)
	if err != nil {
		return fmt.Errorf("cleanup failed: %w", err)
	}

	m.logger.InfoSite(m.config.Name, "✅ Alert cleanup complete: removed %d old alert timestamps", deletedCount)
	return nil
}

// discover calls the site-specific discovery method
// For continuous discovery sites (like BestBuy), passes detector/notifier/redis for immediate alerting
func (m *Monitor) discover() error {
	m.logger.InfoSite(m.config.Name, "🔍 Starting product discovery...")

	// For continuous discovery sites, enable immediate alerting during discovery
	var detector, notifier, redis interface{}
	if m.parser.UseContinuousDiscovery() {
		detector = m.detector
		notifier = m.notifier
		redis = m.redis
	}

	products, err := m.parser.DiscoverProducts(m.httpClient, m.logger, detector, notifier, redis, m.config, m.testMode)
	if err != nil {
		return fmt.Errorf("discovery failed: %w", err)
	}

	if len(products) == 0 {
		return fmt.Errorf("no products discovered")
	}

	m.logger.InfoSite(m.config.Name, "Discovered %d products", len(products))

	return m.storeProducts(products)
}

func (m *Monitor) storeProducts(products []storage.Product) error {
	for i := range products {
		products[i].Site = m.config.Name
	}

	switch m.config.DiscoveryMode {
	case "replace":
		m.logger.InfoSite(m.config.Name, "Discovery mode: REPLACE - clearing existing products (preserving alert history)")

		if err := m.redis.ClearSiteProducts(m.config.Name); err != nil {
			m.logger.WarnSite(m.config.Name, "Failed to clear existing products: %v", err)
		}

		if err := m.redis.AddProductBatch(m.config.Name, products); err != nil {
			return fmt.Errorf("storing products: %w", err)
		}

		m.logger.InfoSite(m.config.Name, "✅ Replaced with %d new products (alert deduplication preserved)", len(products))

	case "append":
		fallthrough
	default:
		m.logger.InfoSite(m.config.Name, "Discovery mode: APPEND - adding new products only")
		existingCount, _ := m.redis.GetProductCount(m.config.Name)

		if err := m.redis.AddProductBatch(m.config.Name, products); err != nil {
			return fmt.Errorf("storing products: %w", err)
		}

		newCount, _ := m.redis.GetProductCount(m.config.Name)
		added := newCount - existingCount
		m.logger.InfoSite(m.config.Name, "✅ Added %d new products (was: %d, now: %d)",
			added, existingCount, newCount)
	}

	return nil
}

func (m *Monitor) checkAllProducts() (int, int) {
	count, err := m.redis.GetProductCount(m.config.Name)
	if err != nil {
		m.logger.ErrorSite(m.config.Name, "Failed to get product count: %v", err)
		return 0, 0
	}

	var wg sync.WaitGroup
	jobs := make(chan string, 1000)
	checked := int64(0)
	alerted := int64(0)
	failed := int64(0)

	countInt := int(count)
	progressTicker := time.NewTicker(5 * time.Second)
	defer progressTicker.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		startTime := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-progressTicker.C:
				currentChecked := atomic.LoadInt64(&checked)
				currentAlerted := atomic.LoadInt64(&alerted)
				currentFailed := atomic.LoadInt64(&failed)

				if currentChecked > 0 {
					elapsed := time.Since(startTime).Seconds()
					if elapsed < 1 {
						elapsed = 1
					}
					rate := int(float64(currentChecked) / elapsed)
					remaining := countInt - int(currentChecked)

					var eta time.Duration
					if rate > 0 {
						eta = time.Duration(remaining/rate) * time.Second
					}

					currentProgress := (int(currentChecked) * 100) / countInt
					errorRate := float64(currentFailed) / float64(currentChecked) * 100

					m.logger.InfoSite(m.config.Name, "Progress: %d%% (%d/%d checked, %d alerts, %d errors [%.1f%%], ~%d/s, ETA: %s)",
						currentProgress, currentChecked, countInt, currentAlerted, currentFailed, errorRate, rate, eta.Round(time.Second))
				}
			}
		}
	}()

	for i := 0; i < m.config.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			worker := NewWorker(m.config, m.redis, m.detector, m.notifier, m.logger, m.parser)
			for productID := range jobs {
				wasAlerted, hadError := worker.CheckProductWithError(productID)

				atomic.AddInt64(&checked, 1)
				if wasAlerted {
					atomic.AddInt64(&alerted, 1)
				}
				if hadError {
					atomic.AddInt64(&failed, 1)
				}
			}
		}()
	}

	productIDs, err := m.redis.GetProductIDs(m.config.Name)
	if err != nil {
		m.logger.ErrorSite(m.config.Name, "Failed to get product IDs: %v", err)
		close(jobs)
		wg.Wait()
		return 0, 0
	}

	testMode := m.testMode
	if testMode && len(productIDs) > 20 {
		m.logger.InfoSite(m.config.Name, "🧪 TEST MODE: Limiting to first 20 products (total available: %d)", len(productIDs))
		productIDs = productIDs[:20]
		countInt = 20
	}

	for _, id := range productIDs {
		jobs <- id
	}

	close(jobs)
	wg.Wait()

	return int(atomic.LoadInt64(&checked)), int(atomic.LoadInt64(&alerted))
}
