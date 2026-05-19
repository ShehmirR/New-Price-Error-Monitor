package utils

import (
	"math/rand"
	"sync"
)

var (
	userAgents = []string{
		// Safari (macOS)
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Safari/605.1.15",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.6 Safari/605.1.15",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_7_1) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15",

		// Safari (iOS)
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1",
		"Mozilla/5.0 (iPad; CPU OS 17_6_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.6 Mobile/15E148 Safari/604.1",

		// Chrome (macOS)
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/129.0.0.0 Safari/537.36",

		// Chrome (Windows)
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/129.0.0.0 Safari/537.36",

		// Firefox (macOS)
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:131.0) Gecko/20100101 Firefox/131.0",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:130.0) Gecko/20100101 Firefox/130.0",

		// Firefox (Windows)
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:131.0) Gecko/20100101 Firefox/131.0",

		// Edge (Windows)
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36 Edg/130.0.0.0",
	}

	acceptLanguages = []string{
		"en-US,en;q=0.9",
		"en-US,en;q=0.9,es;q=0.8",
		"en-GB,en;q=0.9",
		"en-US,en;q=0.8",
	}

	uaMutex sync.RWMutex
)

// GetRandomUserAgent returns a random user agent
func GetRandomUserAgent() string {
	uaMutex.RLock()
	defer uaMutex.RUnlock()
	return userAgents[rand.Intn(len(userAgents))]
}

// GetUserAgentByIndex returns a specific user agent by index
func GetUserAgentByIndex(index int) string {
	uaMutex.RLock()
	defer uaMutex.RUnlock()
	index = index % len(userAgents)
	return userAgents[index]
}

// GetUserAgentCount returns the number of available user agents
func GetUserAgentCount() int {
	uaMutex.RLock()
	defer uaMutex.RUnlock()
	return len(userAgents)
}

// GetRandomAcceptLanguage returns a random Accept-Language header
func GetRandomAcceptLanguage() string {
	return acceptLanguages[rand.Intn(len(acceptLanguages))]
}

// UserAgentRotator manages rotating through user agents
type UserAgentRotator struct {
	currentIndex int
	mu           sync.Mutex
}

// NewUserAgentRotator creates a new user agent rotator
func NewUserAgentRotator() *UserAgentRotator {
	return &UserAgentRotator{
		currentIndex: 0,
	}
}

// Next returns the next user agent in rotation
func (uar *UserAgentRotator) Next() string {
	uar.mu.Lock()
	defer uar.mu.Unlock()

	ua := GetUserAgentByIndex(uar.currentIndex)
	uar.currentIndex++

	if uar.currentIndex >= GetUserAgentCount() {
		uar.currentIndex = 0
	}

	return ua
}

// Random returns a random user agent
func (uar *UserAgentRotator) Random() string {
	return GetRandomUserAgent()
}

// Reset resets the rotator to the first user agent
func (uar *UserAgentRotator) Reset() {
	uar.mu.Lock()
	defer uar.mu.Unlock()
	uar.currentIndex = 0
}

// SetIndex sets the rotator to a specific index
func (uar *UserAgentRotator) SetIndex(index int) {
	uar.mu.Lock()
	defer uar.mu.Unlock()
	uar.currentIndex = index % GetUserAgentCount()
}

// HeaderSet contains a complete set of headers for a browser
type HeaderSet struct {
	UserAgent      string
	AcceptLanguage string
	Accept         string
	SecFetchDest   string
	SecFetchMode   string
	SecFetchSite   string
	Priority       string
}

// GetSafariHeaders returns Safari-like headers
func GetSafariHeaders() HeaderSet {
	return HeaderSet{
		UserAgent:      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Safari/605.1.15",
		AcceptLanguage: "en-US,en;q=0.9",
		Accept:         "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		SecFetchDest:   "document",
		SecFetchMode:   "navigate",
		SecFetchSite:   "none",
		Priority:       "u=0, i",
	}
}

// GetChromeHeaders returns Chrome-like headers
func GetChromeHeaders() HeaderSet {
	return HeaderSet{
		UserAgent:      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36",
		AcceptLanguage: "en-US,en;q=0.9",
		Accept:         "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8",
		SecFetchDest:   "document",
		SecFetchMode:   "navigate",
		SecFetchSite:   "none",
		Priority:       "u=0, i",
	}
}

// GetRandomHeaders returns a random browser's header set
func GetRandomHeaders() HeaderSet {
	browsers := []func() HeaderSet{GetSafariHeaders, GetChromeHeaders}
	return browsers[rand.Intn(len(browsers))]()
}
