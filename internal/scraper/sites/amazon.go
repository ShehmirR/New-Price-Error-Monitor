package sites

import (
	"bufio"
	"fmt"
	"os"
	"price-monitor/internal/storage"
	"price-monitor/internal/utils"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

type AmazonParser struct{}

func (p *AmazonParser) GetName() string {
	return "Amazon"
}

// DiscoverProducts for Amazon - uses multiple methods
// 1. Load ASINs from file
// 2. Could also: crawl bestsellers, use API, etc.
func (p *AmazonParser) DiscoverProducts(httpClient *utils.HTTPClient, logger *utils.Logger) ([]storage.Product, error) {
	logger.Info("[Amazon] Starting custom product discovery...")

	// Method 1: Load from file
	products, err := p.loadASINsFromFile("data/amazon_asins.txt", logger)
	if err == nil && len(products) > 0 {
		logger.Info("[Amazon] Loaded %d products from file", len(products))
		return products, nil
	}

	// Method 2: Discover from bestseller pages
	logger.Info("[Amazon] File not found, trying bestseller discovery...")
	products, err = p.discoverFromBestsellers(httpClient, logger)
	if err != nil {
		return nil, fmt.Errorf("all discovery methods failed: %w", err)
	}

	logger.Info("[Amazon] Discovered %d products from bestsellers", len(products))
	return products, nil
}

func (p *AmazonParser) loadASINsFromFile(filepath string, logger *utils.Logger) ([]storage.Product, error) {
	file, err := os.Open(filepath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var products []storage.Product
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Format: ASIN or ASIN,Category
		parts := strings.Split(line, ",")
		asin := strings.TrimSpace(parts[0])
		category := "Unknown"
		if len(parts) > 1 {
			category = strings.TrimSpace(parts[1])
		}

		if len(asin) == 10 { // ASINs are 10 characters
			products = append(products, storage.Product{
				ID:       asin,
				URL:      fmt.Sprintf("https://www.amazon.com/dp/%s", asin),
				Title:    fmt.Sprintf("Amazon Product %s", asin), // Will be updated on first check
				Category: category,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return products, nil
}

func (p *AmazonParser) discoverFromBestsellers(httpClient *utils.HTTPClient, logger *utils.Logger) ([]storage.Product, error) {
	// Amazon bestseller categories
	categories := map[string]string{
		"Electronics":    "https://www.amazon.com/Best-Sellers-Electronics/zgbs/electronics",
		"Books":          "https://www.amazon.com/Best-Sellers-Books/zgbs/books",
		"Home & Kitchen": "https://www.amazon.com/Best-Sellers-Home-Kitchen/zgbs/home-garden",
		// Add more categories as needed
	}

	var allProducts []storage.Product

	for categoryName, categoryURL := range categories {
		logger.Debug("[Amazon] Crawling %s bestsellers...", categoryName)

		resp, err := httpClient.GetWithRetry(categoryURL, 3)
		if err != nil {
			logger.Warn("[Amazon] Failed to fetch %s: %v", categoryName, err)
			continue
		}

		doc, err := goquery.NewDocumentFromReader(resp.Body)
		resp.Body.Close()
		if err != nil {
			continue
		}

		// Extract ASINs from page
		doc.Find("[data-asin]").Each(func(i int, s *goquery.Selection) {
			asin, exists := s.Attr("data-asin")
			if !exists || asin == "" || len(asin) != 10 {
				return
			}

			title := s.Find("span.a-size-base-plus, span.a-size-medium").First().Text()
			if title == "" {
				title = fmt.Sprintf("Amazon Product %s", asin)
			}

			allProducts = append(allProducts, storage.Product{
				ID:       asin,
				URL:      fmt.Sprintf("https://www.amazon.com/dp/%s", asin),
				Title:    strings.TrimSpace(title),
				Category: categoryName,
			})
		})

		logger.Debug("[Amazon] Found %d products in %s", len(allProducts), categoryName)
	}

	return allProducts, nil
}

func (p *AmazonParser) ParseProductPage(body []byte) (float64, float64, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if err != nil {
		return 0, 0, err
	}

	var currentPrice float64

	// Try multiple Amazon price selectors
	priceSelectors := []string{
		"span.a-price.a-text-price.a-size-medium span.a-offscreen",
		"span#priceblock_dealprice",
		"span#priceblock_ourprice",
		"span.a-price span.a-offscreen",
		".a-price .a-offscreen",
	}

	for _, selector := range priceSelectors {
		priceText := doc.Find(selector).First().Text()
		if priceText != "" {
			if price, err := utils.ParsePrice(priceText); err == nil && price > 0 {
				currentPrice = price
				break
			}
		}
	}

	if currentPrice == 0 {
		return 0, 0, fmt.Errorf("no price found")
	}

	// Try to find list/regular price
	var regularPrice float64
	regularSelectors := []string{
		"span.a-price.a-text-price span.a-offscreen",
		"span.a-text-strike",
		"span[data-a-strike='true']",
	}

	for _, selector := range regularSelectors {
		priceText := doc.Find(selector).Eq(1).Text() // Usually second occurrence
		if priceText != "" {
			if price, err := utils.ParsePrice(priceText); err == nil && price > 0 {
				regularPrice = price
				break
			}
		}
	}

	if regularPrice == 0 {
		regularPrice = currentPrice
	}

	return currentPrice, regularPrice, nil
}
