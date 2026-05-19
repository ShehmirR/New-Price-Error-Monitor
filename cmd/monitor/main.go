package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"price-monitor/config"
	"price-monitor/internal/alert"
	"price-monitor/internal/detector"
	"price-monitor/internal/scraper"
	"price-monitor/internal/storage"
	"price-monitor/internal/utils"
)

func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Initialize logger with log level from config
	logger := utils.NewLogger(cfg.LogLevel)
	logger.Info("Starting Price Error Monitor...")
	logger.Info("Log level: %s", cfg.LogLevel)

	// Load proxies (required before creating HTTP clients)
	if err := utils.LoadProxies("config/proxies.txt"); err != nil {
		logger.Warn("Failed to load proxies: %v (continuing without proxies)", err)
	} else {
		logger.Info("Loaded %d proxies", utils.GetProxyCount())
	}

	// Initialize Redis
	redis, err := storage.NewRedisClient(cfg.RedisURL)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	defer redis.Close()
	logger.Info("Connected to Redis")

	// Initialize detector
	det := detector.New(cfg.Detection)

	// Initialize Discord notifier only if enabled
	var notifier *alert.DiscordNotifier
	if cfg.EnableDiscord {
		if cfg.DiscordWebhookURL == nil || len(cfg.DiscordWebhookURL) == 0 {
			log.Fatalf("discord enabled but discord_webhook_url is empty (set in config/config.yaml)")
		}
		notifier = alert.NewDiscordNotifier(cfg.DiscordWebhookURL, logger)
		logger.Info("Discord notifier enabled with %d webhook channels", len(cfg.DiscordWebhookURL))
	} else {
		logger.Info("Discord notifier disabled (enable_discord=false)")
		notifier = nil
	}

	// Create context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Start monitors for each site
	for _, siteCfg := range cfg.Sites {
		monitor := scraper.NewMonitor(siteCfg, redis, det, notifier, logger, cfg.TestMode)
		go monitor.Run(ctx)
	}

	if cfg.TestMode {
		logger.Info("🧪 TEST MODE ENABLED - Limiting to 20 products per site")
	}
	logger.Info("Started %d site monitors", len(cfg.Sites))

	// Wait for interrupt signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	logger.Info("Shutting down gracefully...")
	cancel()
}
