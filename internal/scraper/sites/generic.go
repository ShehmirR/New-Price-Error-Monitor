package sites

import (
	"fmt"
	"price-monitor/internal/storage"
	"price-monitor/internal/utils"
)

// GenericParser is a fallback for undefined sites
type GenericParser struct{}

func (p *GenericParser) GetName() string {
	return "Generic"
}

func (p *GenericParser) DiscoverProducts(httpClient *utils.HTTPClient, logger *utils.Logger, detector, notifier, redis interface{}, config interface{}, testMode bool) ([]storage.Product, error) {
	return nil, fmt.Errorf("generic parser has no discovery method - please implement site-specific parser")
}

func (p *GenericParser) CheckProduct(product *storage.Product, httpClient *utils.HTTPClient, logger *utils.Logger) (*ProductCheckResult, error) {
	return nil, fmt.Errorf("generic parser cannot check products - please implement site-specific parser")
}

func (p *GenericParser) UseRedisRegularPriceFallback() bool {
	return false
}

func (p *GenericParser) UseContinuousDiscovery() bool {
	return false
}
