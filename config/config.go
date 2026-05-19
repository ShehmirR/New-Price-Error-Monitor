package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	RedisURL          string            `yaml:"redis_url"`
	LogLevel          string            `yaml:"log_level"`
	DiscordWebhookURL map[string]string `yaml:"discord_webhook_url"`
	EnableDiscord     bool              `yaml:"enable_discord"`
	TestMode          bool              `yaml:"test_mode"`
	Detection         DetectionConfig   `yaml:"detection"`
	Alerts            AlertConfig       `yaml:"alerts"`
	Sites             []SiteConfig      `yaml:"sites"`
}

type SiteConfig struct {
	Name                 string        `yaml:"name"`
	Domain               string        `yaml:"domain"`
	Workers              int           `yaml:"workers"`
	CheckInterval        time.Duration `yaml:"check_interval"`
	RateLimit            int           `yaml:"rate_limit"`
	RequestTimeout       time.Duration `yaml:"request_timeout"`
	MaxRetries           int           `yaml:"max_retries"`
	SitemapURL           string        `yaml:"sitemap_url"`
	Parser               string        `yaml:"parser"`
	DiscoveryMode        string        `yaml:"discovery_mode"`
	DiscoveryInterval    time.Duration `yaml:"discovery_interval"`
	DiscoveryEnabled     bool          `yaml:"discovery_enabled"`
	AlertCleanupInterval time.Duration `yaml:"alert_cleanup_interval"` // Per-site cleanup
}

type DetectionConfig struct {
	MinAbsolutePrice    float64 `yaml:"min_absolute_price"`
	MinDiscountPercent  float64 `yaml:"min_discount_percent"`
	MinOriginalPrice    float64 `yaml:"min_original_price"`
	PennyPricingTrigger float64 `yaml:"penny_pricing_trigger"`
	HighValueThreshold  float64 `yaml:"high_value_threshold"`
}

type AlertConfig struct {
	DedupeWindow       time.Duration `yaml:"dedupe_window"`
	MaxAlertsPerMinute int           `yaml:"max_alerts_per_minute"`
	AlertRetryAttempts int           `yaml:"alert_retry_attempts"`
}

func Load() (*Config, error) {
	f, err := os.Open("config/config.yaml")
	if err != nil {
		return nil, fmt.Errorf("open config: %w", err)
	}
	defer f.Close()

	var cfg Config
	decoder := yaml.NewDecoder(f)
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}

	return &cfg, nil
}
