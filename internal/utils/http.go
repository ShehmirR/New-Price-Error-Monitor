package utils

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	http "github.com/bogdanfinn/fhttp"
	tls_client "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
)

type HTTPClient struct {
	client       tls_client.HttpClient
	logger       *Logger
	proxyRotator *ProxyRotator
	uaRotator    *UserAgentRotator
	currentProxy string
	currentUA    string
	mu           sync.RWMutex
	rotationMode string
	maxRetries   int
	retryDelay   time.Duration
	timeout      time.Duration
}

func NewHTTPClient(logger *Logger) (*HTTPClient, error) {
	options := []tls_client.HttpClientOption{
		tls_client.WithTimeoutSeconds(10),
		tls_client.WithClientProfile(profiles.Chrome_133),
	}

	client, err := tls_client.NewHttpClient(tls_client.NewNoopLogger(), options...)
	if err != nil {
		return nil, fmt.Errorf("creating TLS client: %w", err)
	}

	httpClient := &HTTPClient{
		client:       client,
		logger:       logger,
		proxyRotator: NewProxyRotator(),
		uaRotator:    NewUserAgentRotator(),
		rotationMode: "random",
		currentUA:    GetRandomUserAgent(),
		maxRetries:   1,                      // Only 1 retry on failure
		retryDelay:   100 * time.Millisecond, // Minimal delay
		timeout:      10 * time.Second,       // Fast fail
	}

	if GetProxyCount() > 0 {
		proxyURL := GetRandomProxy()
		if proxyURL != "" {
			httpClient.currentProxy = proxyURL
			client.SetProxy(proxyURL)
			logger.Debug("Using proxy: %s", maskProxy(proxyURL))
		}
	}

	return httpClient, nil
}

func (c *HTTPClient) Get(url string) (*http.Response, error) {
	defer func() {
		if r := recover(); r != nil {
			c.logger.Warn("Recovered from panic in HTTP Get: %v", r)
		}
	}()

	var lastErr error

	c.mu.RLock()
	maxRetries := c.maxRetries
	retryDelay := c.retryDelay
	timeout := c.timeout
	c.mu.RUnlock()

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			c.RotateProxy()
			c.RotateUserAgent()
			time.Sleep(retryDelay)
		}

		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			lastErr = fmt.Errorf("creating request: %w", err)
			continue
		}

		c.mu.RLock()
		currentUA := c.currentUA
		c.mu.RUnlock()

		if req.URL != nil && req.URL.Host != "" {
			req.Host = req.URL.Host
			req.Header.Set("Host", req.URL.Host)
		}
		req.Header.Set("User-Agent", currentUA)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		req.Header.Set("Accept-Language", GetRandomAcceptLanguage())
		req.Header.Set("Accept-Encoding", "gzip, deflate, br")
		req.Header.Set("Sec-Fetch-Dest", "document")
		req.Header.Set("Sec-Fetch-Mode", "navigate")
		req.Header.Set("Sec-Fetch-Site", "none")
		req.Header.Set("Priority", "u=0, i")

		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		req = req.WithContext(ctx)

		resp, err := c.client.Do(req)

		if err != nil {
			cancel()
			lastErr = fmt.Errorf("request failed: %w", err)
			continue
		}

		// Check for blocks/errors that need rotation
		if resp.StatusCode == 403 || resp.StatusCode == 429 || resp.StatusCode >= 500 {
			resp.Body.Close()
			cancel()
			lastErr = fmt.Errorf("HTTP %d (will rotate)", resp.StatusCode)
			continue
		}

		if resp.StatusCode == 404 {
			resp.Body.Close()
			cancel()
			return nil, fmt.Errorf("HTTP 404 (product not found)")
		}

		if resp.StatusCode >= 400 {
			resp.Body.Close()
			cancel()
			lastErr = fmt.Errorf("HTTP %d error", resp.StatusCode)
			continue
		}

		resp.Body = &bodyCloser{
			ReadCloser: resp.Body,
			cancel:     cancel,
		}

		return resp, nil
	}

	return nil, fmt.Errorf("request failed after %d attempts: %w", maxRetries+1, lastErr)
}

func (c *HTTPClient) SetTimeout(timeout time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timeout = timeout
}

func (c *HTTPClient) SetMaxRetries(retries int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.maxRetries = retries
}

func (c *HTTPClient) SetRetryDelay(delay time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.retryDelay = delay
}

func (c *HTTPClient) SetRotationMode(mode string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rotationMode = mode
}

func (c *HTTPClient) RotateProxy() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.rotationMode == "random" {
		c.currentProxy = GetRandomProxy()
	} else {
		c.currentProxy = c.proxyRotator.Next()
	}

	if c.currentProxy != "" {
		c.client.SetProxy(c.currentProxy)
	}
}

func (c *HTTPClient) RotateUserAgent() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.rotationMode == "random" {
		c.currentUA = GetRandomUserAgent()
	} else {
		c.currentUA = c.uaRotator.Next()
	}
}

func (c *HTTPClient) GetCurrentProxy() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.currentProxy
}

func (c *HTTPClient) GetCurrentUserAgent() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.currentUA
}

type bodyCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (bc *bodyCloser) Close() error {
	err := bc.ReadCloser.Close()
	bc.cancel()
	return err
}

func maskProxy(proxy string) string {
	if proxy == "" {
		return "direct"
	}
	if len(proxy) > 20 {
		return proxy[:20] + "...****"
	}
	return "****"
}
