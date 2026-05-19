package utils

import (
	"bufio"
	"fmt"
	"log"
	"math/rand"
	"os"
	"strings"
	"sync"
	"time"
)

var (
	proxies     []string
	proxyMutex  sync.RWMutex
	proxyLoaded bool
	randGen     = rand.New(rand.NewSource(time.Now().UnixNano()))
)

// LoadProxies loads proxies from file (called once at startup)
func LoadProxies(filepath string) error {
	proxyMutex.Lock()
	defer proxyMutex.Unlock()

	file, err := os.Open(filepath)
	if err != nil {
		return fmt.Errorf("failed to open proxies file: %w", err)
	}
	defer file.Close()

	var proxyList []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			proxyList = append(proxyList, line)
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("failed to read proxies file: %w", err)
	}

	if len(proxyList) == 0 {
		return fmt.Errorf("no proxies found in file")
	}

	proxies = proxyList
	proxyLoaded = true
	log.Printf("Loaded %d proxies from %s", len(proxies), filepath)
	return nil
}

// GetRandomProxy returns a random proxy from the pool with session rotation for Oxylabs
func GetRandomProxy() string {
	proxyMutex.RLock()
	defer proxyMutex.RUnlock()

	if !proxyLoaded || len(proxies) == 0 {
		log.Println("Warning: No proxies loaded, requests will be direct")
		return ""
	}

	proxy := proxies[randGen.Intn(len(proxies))]
	return formatProxy(proxy)
}

// GetProxyByIndex returns a specific proxy by index (for manual rotation)
func GetProxyByIndex(index int) string {
	proxyMutex.RLock()
	defer proxyMutex.RUnlock()

	if !proxyLoaded || len(proxies) == 0 {
		return ""
	}

	// Wrap around if index is out of bounds
	index = index % len(proxies)
	return formatProxy(proxies[index])
}

// GetProxyCount returns the number of loaded proxies
func GetProxyCount() int {
	proxyMutex.RLock()
	defer proxyMutex.RUnlock()
	return len(proxies)
}

// Supports formats:
//   - ip:port:user:pass
//   - ip:port
//   - http://user:pass@ip:port (already formatted)
func formatProxy(proxy string) string {
	if strings.HasPrefix(proxy, "http://") || strings.HasPrefix(proxy, "https://") {
		return proxy
	}

	parts := strings.Split(proxy, ":")

	switch len(parts) {
	case 2:
		return fmt.Sprintf("http://%s:%s", parts[0], parts[1])
	case 4:
		ip := parts[0]
		port := parts[1]
		user := parts[2]
		pass := parts[3]
		return fmt.Sprintf("http://%s:%s@%s:%s", user, pass, ip, port)
	default:
		log.Printf("Invalid proxy format: %s (expected ip:port or ip:port:user:pass)", proxy)
		return ""
	}
}

// ProxyRotator manages rotating through proxies
type ProxyRotator struct {
	currentIndex int
	mu           sync.Mutex
}

// NewProxyRotator creates a new proxy rotator
func NewProxyRotator() *ProxyRotator {
	return &ProxyRotator{
		currentIndex: 0,
	}
}

// Next returns the next proxy in rotation
func (pr *ProxyRotator) Next() string {
	pr.mu.Lock()
	defer pr.mu.Unlock()

	proxy := GetProxyByIndex(pr.currentIndex)
	pr.currentIndex++

	// Reset to 0 when we reach the end
	if pr.currentIndex >= GetProxyCount() {
		pr.currentIndex = 0
	}

	return proxy
}

// Reset resets the rotator to the first proxy
func (pr *ProxyRotator) Reset() {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	pr.currentIndex = 0
}

// SetIndex sets the rotator to a specific index
func (pr *ProxyRotator) SetIndex(index int) {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	pr.currentIndex = index % GetProxyCount()
}
