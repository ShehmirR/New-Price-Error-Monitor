package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"price-monitor/internal/utils"

	http "github.com/bogdanfinn/fhttp"
	tls_client "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
)

type ProxyResult struct {
	Proxy    string
	Success  bool
	Duration time.Duration
	Error    string
	Status   int
	IP       string // Add this
}

func main() {
	// Default test URL
	// testURL := "https://api64.ipify.org?format=json"
	testURL := "https://api.bestbuy.com/v1/products(onSale=true&onlineAvailability=true&percentSavings%3E70&(categoryPath.id=abcat0100000))?apiKey=08JJS1ffSirGzNn7hMjRcjBN&sort=name.asc&show=url,name,image,regularPrice,onSale,salePrice,upc,percentSavings,dollarSavings&pageSize=100&format=json"

	// Allow custom URL from command line
	if len(os.Args) > 1 {
		testURL = os.Args[1]
	}

	testProxies(testURL)
}

// testProxies tests all proxies in proxies.txt against a URL
func testProxies(testURL string) {
	fmt.Printf("🧪 Testing proxies against: %s\n", testURL)
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Load proxies
	if err := utils.LoadProxies("config/proxies.txt"); err != nil {
		log.Fatalf("Failed to load proxies: %v", err)
	}

	proxyCount := utils.GetProxyCount()
	fmt.Printf("Loaded %d proxies\n\n", proxyCount)

	var (
		wg            sync.WaitGroup
		working       int64
		failed        int64
		totalDuration int64
	)

	results := make(chan ProxyResult, proxyCount)
	startTime := time.Now()

	// Test each proxy concurrently (limit to 20 at a time)
	semaphore := make(chan struct{}, 20)

	for i := 0; i < proxyCount; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			proxy := utils.GetProxyByIndex(index)
			result := testSingleProxy(proxy, testURL)
			results <- result

			if result.Success {
				atomic.AddInt64(&working, 1)
				atomic.AddInt64(&totalDuration, int64(result.Duration))
			} else {
				atomic.AddInt64(&failed, 1)
			}
		}(i)
	}

	// Wait for all tests to complete
	go func() {
		wg.Wait()
		close(results)
	}()

	// Collect and display results
	var workingProxies []ProxyResult
	var failedProxies []ProxyResult

	for result := range results {
		if result.Success {
			workingProxies = append(workingProxies, result)
			fmt.Printf("✅ [%3dms] %s (IP: %s)\n", result.Duration.Milliseconds(), maskProxy(result.Proxy), result.IP)
		} else {
			failedProxies = append(failedProxies, result)
			fmt.Printf("❌ [FAIL]  %s - %s\n", maskProxy(result.Proxy), result.Error)
		}
	}

	// Summary
	elapsed := time.Since(startTime)
	workingCount := atomic.LoadInt64(&working)
	failedCount := atomic.LoadInt64(&failed)
	avgDuration := time.Duration(0)

	if workingCount > 0 {
		avgDuration = time.Duration(atomic.LoadInt64(&totalDuration) / workingCount)
	}

	fmt.Println("\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("📊 SUMMARY\n")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("Total Proxies:   %d\n", proxyCount)
	fmt.Printf("✅ Working:      %d (%.1f%%)\n", workingCount, float64(workingCount)/float64(proxyCount)*100)
	fmt.Printf("❌ Failed:       %d (%.1f%%)\n", failedCount, float64(failedCount)/float64(proxyCount)*100)
	fmt.Printf("⏱️  Avg Response: %s\n", avgDuration.Round(time.Millisecond))
	fmt.Printf("⏱️  Total Time:   %s\n", elapsed.Round(time.Second))
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Show top 10 fastest working proxies
	if len(workingProxies) > 0 {
		fmt.Printf("\n🚀 TOP 10 FASTEST PROXIES\n")
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

		// Sort by duration
		sortProxiesBySpeed(workingProxies)

		count := 10
		if len(workingProxies) < count {
			count = len(workingProxies)
		}

		for i := 0; i < count; i++ {
			p := workingProxies[i]
			fmt.Printf("%2d. [%3dms] %s (IP: %s)\n", i+1, p.Duration.Milliseconds(), maskProxy(p.Proxy), p.IP)
		}
	}

	// Show failure reasons breakdown
	if len(failedProxies) > 0 {
		fmt.Printf("\n❌ FAILURE BREAKDOWN\n")
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

		errorCounts := make(map[string]int)
		for _, p := range failedProxies {
			errorCounts[p.Error]++
		}

		for err, count := range errorCounts {
			fmt.Printf("  • %s: %d\n", err, count)
		}
	}

	fmt.Println()
}

func testSingleProxy(proxy, testURL string) ProxyResult {
	result := ProxyResult{
		Proxy:   proxy,
		Success: false,
	}

	// Create TLS client with proxy
	options := []tls_client.HttpClientOption{
		tls_client.WithTimeoutSeconds(10),
		tls_client.WithClientProfile(profiles.Safari_Ipad_15_6),
	}

	client, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(), options...)
	if err != nil {
		result.Error = fmt.Sprintf("client error: %v", err)
		return result
	}

	if proxy != "" {
		if err := client.SetProxy(proxy); err != nil {
			result.Error = fmt.Sprintf("proxy error: %v", err)
			return result
		}
	}

	// Create request
	req, err := http.NewRequest("GET", testURL, nil)
	if err != nil {
		result.Error = fmt.Sprintf("request error: %v", err)
		return result
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Safari/605.1.15")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")

	// Make request with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req = req.WithContext(ctx)

	start := time.Now()
	resp, err := client.Do(req)
	duration := time.Since(start)

	if err != nil {
		result.Error = fmt.Sprintf("connection failed: %v", err)
		return result
	}
	defer resp.Body.Close()

	result.Duration = duration
	result.Status = resp.StatusCode

	// Read and parse IP response
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		body, err := io.ReadAll(resp.Body)
		if err == nil {
			var ipResp struct {
				IP string `json:"ip"`
			}
			if err := json.Unmarshal(body, &ipResp); err == nil {
				result.IP = ipResp.IP
			}
		}
		result.Success = true
	} else {
		result.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	return result
}

func maskProxy(proxy string) string {
	if proxy == "" {
		return "direct"
	}
	// Show first 30 chars
	if len(proxy) > 35 {
		return proxy[:35] + "..."
	}
	return proxy
}

func sortProxiesBySpeed(proxies []ProxyResult) {
	// Simple bubble sort by duration
	for i := 0; i < len(proxies); i++ {
		for j := i + 1; j < len(proxies); j++ {
			if proxies[i].Duration > proxies[j].Duration {
				proxies[i], proxies[j] = proxies[j], proxies[i]
			}
		}
	}
}
