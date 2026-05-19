package storage

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type RedisClient struct {
	client *redis.Client
	ctx    context.Context
}

func NewRedisClient(url string) (*RedisClient, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parsing redis URL: %w", err)
	}

	// Optimize connection pool for high concurrency
	opt.PoolSize = 100    // Increase pool size for 50 sites
	opt.MinIdleConns = 10 // Keep connections ready
	opt.MaxRetries = 3    // Retry failed commands
	opt.PoolTimeout = 4 * time.Second
	opt.ReadTimeout = 3 * time.Second
	opt.WriteTimeout = 3 * time.Second

	client := redis.NewClient(opt)
	ctx := context.Background()

	// Test connection
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("connecting to redis: %w", err)
	}

	return &RedisClient{
		client: client,
		ctx:    ctx,
	}, nil
}

func (r *RedisClient) Close() error {
	return r.client.Close()
}

// Redis Key Schema (optimized for millions of products across 50 sites):
//
// Site-specific product lists (FAST site isolation):
//   site:{siteName}:products           → Set of product IDs for this site
//   site:{siteName}:stats              → Hash of site statistics
//
// Product data (per site, optimized for concurrent access):
//   product:{siteName}:{id}:info       → Hash{title, url, category, image}
//   product:{siteName}:{id}:price      → Hash{current, regular, previous, updated}
//   product:{siteName}:{id}:history    → SortedSet<timestamp, price> (auto-cleanup)
//   product:{siteName}:{id}:alert      → String (timestamp of last alert)
//
// Global indexes (for cross-site analytics):
//   global:products                    → Set of all SiteIDs (site:id)
//   global:siteindex:{siteID}          → String pointing to siteName:id
//   global:sites                       → Set of all site names

// ============================================
// BATCH OPERATIONS (Critical for performance)
// ============================================

// AddProductBatch adds multiple products in optimized pipelines
func (r *RedisClient) AddProductBatch(site string, products []Product) error {
	if len(products) == 0 {
		return nil
	}

	// Process in chunks of 500 to avoid pipeline overflow
	// This prevents Redis memory spikes and network timeouts
	chunkSize := 500
	for i := 0; i < len(products); i += chunkSize {
		end := i + chunkSize
		if end > len(products) {
			end = len(products)
		}
		chunk := products[i:end]

		if err := r.addProductChunk(site, chunk); err != nil {
			return fmt.Errorf("adding chunk at offset %d: %w", i, err)
		}
	}

	return nil
}

func (r *RedisClient) addProductChunk(site string, products []Product) error {
	pipe := r.client.Pipeline()
	siteKey := fmt.Sprintf("site:%s:products", site)

	for _, product := range products {
		if product.SiteID == "" {
			product.SiteID = fmt.Sprintf("%s:%s", site, product.ID)
		}

		// Add to site-specific set (O(1) per add)
		pipe.SAdd(r.ctx, siteKey, product.ID)

		// Store product info as hash (single key, multiple fields)
		infoKey := fmt.Sprintf("product:%s:%s:info", site, product.ID)
		pipe.HSet(r.ctx, infoKey, map[string]interface{}{
			"title":    product.Title,
			"url":      product.URL,
			"category": product.Category,
			"site":     product.Site,
			"image":    product.ImageURL,
			"site_id":  product.SiteID,
		})

		// Add to global index
		pipe.SAdd(r.ctx, "global:products", product.SiteID)
		pipe.Set(r.ctx, fmt.Sprintf("global:siteindex:%s", product.SiteID),
			fmt.Sprintf("%s:%s", site, product.ID), 0)
	}

	// Add site to global sites set
	pipe.SAdd(r.ctx, "global:sites", site)

	// Execute pipeline (single network roundtrip for all commands)
	_, err := pipe.Exec(r.ctx)
	return err
}

// ============================================
// EFFICIENT RETRIEVAL (Avoid loading all IDs)
// ============================================

// GetProductIDs returns all product IDs for a site
// WARNING: For millions of products, use GetProductIDsBatch instead
func (r *RedisClient) GetProductIDs(site string) ([]string, error) {
	key := fmt.Sprintf("site:%s:products", site)
	return r.client.SMembers(r.ctx, key).Result()
}

// GetProductIDsBatch iterates product IDs in batches (MEMORY EFFICIENT)
// Use this for sites with 100k+ products
func (r *RedisClient) GetProductIDsBatch(site string, batchSize int64, callback func([]string) error) error {
	key := fmt.Sprintf("site:%s:products", site)
	var cursor uint64

	for {
		// SSCAN doesn't load entire set into memory
		keys, newCursor, err := r.client.SScan(r.ctx, key, cursor, "*", batchSize).Result()
		if err != nil {
			return err
		}

		if len(keys) > 0 {
			if err := callback(keys); err != nil {
				return err
			}
		}

		cursor = newCursor
		if cursor == 0 {
			break // Completed full iteration
		}
	}

	return nil
}

// ============================================
// OPTIMIZED SINGLE OPERATIONS
// ============================================

func (r *RedisClient) AddProduct(site string, product Product) error {
	if product.SiteID == "" {
		product.SiteID = fmt.Sprintf("%s:%s", site, product.ID)
	}

	pipe := r.client.Pipeline()

	// Add to site-specific product set
	siteKey := fmt.Sprintf("site:%s:products", site)
	pipe.SAdd(r.ctx, siteKey, product.ID)

	// Store product info
	infoKey := fmt.Sprintf("product:%s:%s:info", site, product.ID)
	pipe.HSet(r.ctx, infoKey, map[string]interface{}{
		"title":    product.Title,
		"url":      product.URL,
		"category": product.Category,
		"site":     product.Site,
		"image":    product.ImageURL,
		"site_id":  product.SiteID,
	})

	// Add to global index
	pipe.SAdd(r.ctx, "global:products", product.SiteID)
	pipe.Set(r.ctx, fmt.Sprintf("global:siteindex:%s", product.SiteID),
		fmt.Sprintf("%s:%s", site, product.ID), 0)
	pipe.SAdd(r.ctx, "global:sites", site)

	_, err := pipe.Exec(r.ctx)
	return err
}

func (r *RedisClient) GetProduct(site, productID string) (*Product, error) {
	key := fmt.Sprintf("product:%s:%s:info", site, productID)
	data, err := r.client.HGetAll(r.ctx, key).Result()
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("product not found")
	}

	return &Product{
		ID:       productID,
		SiteID:   data["site_id"],
		Title:    data["title"],
		URL:      data["url"],
		Category: data["category"],
		Site:     data["site"],
		ImageURL: data["image"],
	}, nil
}

func (r *RedisClient) GetProductBySiteID(siteID string) (*Product, error) {
	indexKey := fmt.Sprintf("global:siteindex:%s", siteID)
	mapping, err := r.client.Get(r.ctx, indexKey).Result()
	if err != nil {
		return nil, fmt.Errorf("product not found in global index: %w", err)
	}

	parts := splitSiteID(mapping)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid site mapping: %s", mapping)
	}

	return r.GetProduct(parts[0], parts[1])
}

// ============================================
// PRICE OPERATIONS (Most frequent operations)
// ============================================

func (r *RedisClient) GetPriceInfo(site, productID string) (*PriceInfo, error) {
	key := fmt.Sprintf("product:%s:%s:price", site, productID)
	data, err := r.client.HGetAll(r.ctx, key).Result()
	if err != nil {
		return nil, err
	}

	if len(data) == 0 {
		return &PriceInfo{}, nil
	}

	current, _ := strconv.ParseFloat(data["current"], 64)
	regular, _ := strconv.ParseFloat(data["regular"], 64)
	previous, _ := strconv.ParseFloat(data["previous"], 64)

	var lastUpdated time.Time
	if updatedStr := data["updated"]; updatedStr != "" {
		if timestamp, err := strconv.ParseInt(updatedStr, 10, 64); err == nil {
			lastUpdated = time.Unix(timestamp, 0)
		}
	}

	return &PriceInfo{
		Current:       current,
		Regular:       regular,
		PreviousPrice: previous,
		LastUpdated:   lastUpdated,
	}, nil
}

func (r *RedisClient) UpdatePrice(site, productID string, current, regular float64) error {
	now := time.Now()

	// Get previous price
	prevPriceInfo, _ := r.GetPriceInfo(site, productID)
	previousPrice := prevPriceInfo.Current

	pipe := r.client.Pipeline()

	// Update price hash (atomic multi-field update)
	priceKey := fmt.Sprintf("product:%s:%s:price", site, productID)
	pipe.HSet(r.ctx, priceKey, map[string]interface{}{
		"current":  current,
		"regular":  regular,
		"previous": previousPrice,
		"updated":  now.Unix(),
	})

	// Add to history (sorted set with auto-cleanup)
	historyKey := fmt.Sprintf("product:%s:%s:history", site, productID)
	pipe.ZAdd(r.ctx, historyKey, redis.Z{
		Score:  float64(now.Unix()),
		Member: current,
	})

	// Auto-cleanup: keep only last 30 days
	cutoff := now.AddDate(0, 0, -30).Unix()
	pipe.ZRemRangeByScore(r.ctx, historyKey, "0", strconv.FormatInt(cutoff, 10))

	_, err := pipe.Exec(r.ctx)
	return err
}

// ============================================
// ALERT DEDUPLICATION
// ============================================

func (r *RedisClient) GetLastAlert(site, productID string) (*time.Time, error) {
	key := fmt.Sprintf("product:%s:%s:alert", site, productID)
	timestamp, err := r.client.Get(r.ctx, key).Int64()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	t := time.Unix(timestamp, 0)
	return &t, nil
}

func (r *RedisClient) SetLastAlert(site, productID string) error {
	key := fmt.Sprintf("product:%s:%s:alert", site, productID)
	// Set with 24h expiry to auto-cleanup old alerts
	return r.client.Set(r.ctx, key, time.Now().Unix(), 24*time.Hour).Err()
}

// ============================================
// HISTORY & ANALYTICS
// ============================================

func (r *RedisClient) GetPriceHistory(site, productID string, days int) ([]PriceHistory, error) {
	key := fmt.Sprintf("product:%s:%s:history", site, productID)
	cutoff := time.Now().AddDate(0, 0, -days).Unix()

	results, err := r.client.ZRangeByScoreWithScores(r.ctx, key, &redis.ZRangeBy{
		Min: strconv.FormatInt(cutoff, 10),
		Max: "+inf",
	}).Result()
	if err != nil {
		return nil, err
	}

	history := make([]PriceHistory, len(results))
	for i, z := range results {
		price, _ := strconv.ParseFloat(fmt.Sprint(z.Member), 64)
		history[i] = PriceHistory{
			Timestamp: time.Unix(int64(z.Score), 0),
			Price:     price,
		}
	}

	return history, nil
}

// ============================================
// STATISTICS (O(1) operations)
// ============================================

func (r *RedisClient) GetProductCount(site string) (int64, error) {
	key := fmt.Sprintf("site:%s:products", site)
	return r.client.SCard(r.ctx, key).Result()
}

func (r *RedisClient) GetGlobalProductCount() (int64, error) {
	return r.client.SCard(r.ctx, "global:products").Result()
}

func (r *RedisClient) GetAllSites() ([]string, error) {
	return r.client.SMembers(r.ctx, "global:sites").Result()
}

func (r *RedisClient) UpdateSiteStats(site string, stats SiteStats) error {
	key := fmt.Sprintf("site:%s:stats", site)
	return r.client.HSet(r.ctx, key, map[string]interface{}{
		"product_count": stats.ProductCount,
		"last_scan":     stats.LastScan.Unix(),
		"error_count":   stats.ErrorCount,
		"alert_count":   stats.AlertCount,
	}).Err()
}

func (r *RedisClient) GetSiteStats(site string) (*SiteStats, error) {
	key := fmt.Sprintf("site:%s:stats", site)
	data, err := r.client.HGetAll(r.ctx, key).Result()
	if err != nil || len(data) == 0 {
		return nil, err
	}

	productCount, _ := strconv.ParseInt(data["product_count"], 10, 64)
	lastScanTS, _ := strconv.ParseInt(data["last_scan"], 10, 64)
	errorCount, _ := strconv.ParseInt(data["error_count"], 10, 64)
	alertCount, _ := strconv.ParseInt(data["alert_count"], 10, 64)

	return &SiteStats{
		Name:         site,
		ProductCount: productCount,
		LastScan:     time.Unix(lastScanTS, 0),
		ErrorCount:   errorCount,
		AlertCount:   alertCount,
	}, nil
}

func (r *RedisClient) ClearSiteProducts(site string) error {
	ctx := context.Background()

	// Get all product IDs
	productIDs, err := r.GetProductIDs(site)
	if err != nil {
		return fmt.Errorf("getting product IDs: %w", err)
	}

	if len(productIDs) == 0 {
		return nil
	}

	pipe := r.client.Pipeline()

	// Delete product data but KEEP alert timestamps
	for _, id := range productIDs {
		infoKey := fmt.Sprintf("product:%s:%s:info", site, id)
		priceKey := fmt.Sprintf("product:%s:%s:price", site, id)
		historyKey := fmt.Sprintf("product:%s:%s:history", site, id)

		// Delete product info, price, and history
		pipe.Del(ctx, infoKey)
		pipe.Del(ctx, priceKey)
		pipe.Del(ctx, historyKey)

		// DO NOT delete alert key - this prevents re-pinging
		// alertKey := fmt.Sprintf("product:%s:%s:alert", site, id)
		// pipe.Del(ctx, alertKey) // COMMENTED OUT
	}

	// Clear the product set
	siteKey := fmt.Sprintf("site:%s:products", site)
	pipe.Del(ctx, siteKey)

	_, err = pipe.Exec(ctx)
	return err
}

// CleanupOldAlerts removes alert timestamps older than the specified duration
// Call this periodically if you want to clean up old alert data
func (r *RedisClient) CleanupOldAlerts(site string, olderThan time.Duration) (int, error) {
	ctx := context.Background()

	pattern := fmt.Sprintf("product:%s:*:alert", site)

	var cursor uint64
	var deletedCount int
	cutoffTime := time.Now().Add(-olderThan).Unix()

	for {
		keys, newCursor, err := r.client.Scan(ctx, cursor, pattern, 100).Result()
		if err != nil {
			return deletedCount, err
		}

		pipe := r.client.Pipeline()
		batchDeleted := 0

		for _, key := range keys {
			timestamp, err := r.client.Get(ctx, key).Int64()
			if err == redis.Nil {
				continue
			}
			if err != nil {
				continue
			}

			if timestamp < cutoffTime {
				pipe.Del(ctx, key)
				batchDeleted++
			}
		}

		if batchDeleted > 0 {
			pipe.Exec(ctx)
			deletedCount += batchDeleted
		}

		cursor = newCursor
		if cursor == 0 {
			break
		}
	}

	return deletedCount, nil
}

// ============================================
// CLEANUP OPERATIONS
// ============================================

func (r *RedisClient) DeleteProduct(site, productID string) error {
	product, err := r.GetProduct(site, productID)
	if err != nil {
		return err
	}

	pipe := r.client.Pipeline()

	// Remove from site set
	siteKey := fmt.Sprintf("site:%s:products", site)
	pipe.SRem(r.ctx, siteKey, productID)

	// Delete all product data
	pipe.Del(r.ctx, fmt.Sprintf("product:%s:%s:info", site, productID))
	pipe.Del(r.ctx, fmt.Sprintf("product:%s:%s:price", site, productID))
	pipe.Del(r.ctx, fmt.Sprintf("product:%s:%s:history", site, productID))
	pipe.Del(r.ctx, fmt.Sprintf("product:%s:%s:alert", site, productID))

	// Remove from global index
	pipe.SRem(r.ctx, "global:products", product.SiteID)
	pipe.Del(r.ctx, fmt.Sprintf("global:siteindex:%s", product.SiteID))

	_, err = pipe.Exec(r.ctx)
	return err
}

// Helper function
func splitSiteID(siteID string) []string {
	for i, c := range siteID {
		if c == ':' {
			return []string{siteID[:i], siteID[i+1:]}
		}
	}
	return []string{siteID}
}
