package sites

// import (
// 	"fmt"
// 	"price-monitor/internal/storage"
// 	"price-monitor/internal/utils"
// 	"strings"

// 	"github.com/PuerkitoBio/goquery"
// )

// type CarharttParser struct{}

// func (p *CarharttParser) GetName() string {
// 	return "Carhartt"
// }

// // DiscoverProducts for Carhartt - simple sitemap
// func (p *CarharttParser) DiscoverProducts(httpClient *utils.HTTPClient, logger *utils.Logger) ([]storage.Product, error) {
// 	sitemapURL := "https://www.carhartt.com/sitemap.xml"

// 	logger.Info("[Carhartt] Fetching sitemap from %s", sitemapURL)

// 	resp, err := httpClient.GetWithRetry(sitemapURL, 3)
// 	if err != nil {
// 		return nil, fmt.Errorf("fetching sitemap: %w", err)
// 	}
// 	defer resp.Body.Close()

// 	doc, err := goquery.NewDocumentFromReader(resp.Body)
// 	if err != nil {
// 		return nil, fmt.Errorf("parsing sitemap: %w", err)
// 	}

// 	var products []storage.Product

// 	doc.Find("url > loc").Each(func(i int, s *goquery.Selection) {
// 		url := strings.TrimSpace(s.Text())

// 		// Only product URLs
// 		if !strings.Contains(url, "/product/") {
// 			return
// 		}

// 		// Extract product ID from URL
// 		parts := strings.Split(url, "/")
// 		var productID string
// 		if len(parts) > 0 {
// 			productID = parts[len(parts)-1]
// 		}

// 		products = append(products, storage.Product{
// 			ID:       productID,
// 			URL:      url,
// 			Title:    "", // Will be extracted on first page load
// 			Category: "Clothing",
// 		})
// 	})

// 	logger.Info("[Carhartt] Found %d products", len(products))
// 	return products, nil
// }

// func (p *CarharttParser) ParseProductPage(body []byte) (float64, float64, error) {
// 	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
// 	if err != nil {
// 		return 0, 0, err
// 	}

// 	// Carhartt-specific selectors
// 	var currentPrice float64
// 	priceText := doc.Find(".price-sales").First().Text()
// 	if priceText == "" {
// 		priceText = doc.Find(".product-price").First().Text()
// 	}

// 	currentPrice, err = utils.ParsePrice(priceText)
// 	if err != nil {
// 		return 0, 0, fmt.Errorf("parsing price: %w", err)
// 	}

// 	// Regular price
// 	regularPriceText := doc.Find(".price-standard").First().Text()
// 	regularPrice, _ := utils.ParsePrice(regularPriceText)
// 	if regularPrice == 0 {
// 		regularPrice = currentPrice
// 	}

// 	return currentPrice, regularPrice, nil
// }
