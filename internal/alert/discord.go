package alert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"price-monitor/internal/detector"
	"price-monitor/internal/storage"
	"price-monitor/internal/utils"
	"time"
)

type DiscordNotifier struct {
	webhookMap  map[string]string
	logger      *utils.Logger
	rateLimiter chan struct{}
}

func NewDiscordNotifier(webhookMap map[string]string, logger *utils.Logger) *DiscordNotifier {
	if webhookMap == nil || len(webhookMap) == 0 {
		logger.Warn("Discord webhook map not set - alerts will be logged only")
	}

	return &DiscordNotifier{
		webhookMap:  webhookMap,
		logger:      logger,
		rateLimiter: make(chan struct{}, 10), // Rate limit to 10 concurrent requests
	}
}

func (d *DiscordNotifier) SendAlert(product *storage.Product, priceInfo *storage.PriceInfo, result *detector.DetectionResult) error {
	if d.webhookMap == nil || len(d.webhookMap) == 0 {
		d.logger.Info("🚨 ALERT: %s - $%.2f (was $%.2f) - Discount: %d%% - %s",
			product.Title, priceInfo.Current, priceInfo.Regular, result.DiscountPercent, product.URL)
		return nil
	}

	// Get appropriate webhook URL based on discount percentage
	webhookURL := d.getWebhookForDiscount(result.DiscountPercent)
	if webhookURL == "" {
		d.logger.Warn("No webhook configured for %d%% discount", result.DiscountPercent)
		return nil
	}

	embed := d.buildEmbed(product, priceInfo, result)
	webhook := DiscordWebhook{
		Embeds: []Embed{embed},
	}

	payload, err := json.Marshal(webhook)
	if err != nil {
		return fmt.Errorf("marshaling webhook: %w", err)
	}

	resp, err := http.Post(webhookURL, "application/json", bytes.NewBuffer(payload))
	if err != nil {
		return fmt.Errorf("sending webhook: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		d.logger.Info("Alert sent for %s - %s (%d%% off)", product.ID, product.Title, result.DiscountPercent)
		return nil
	}

	return fmt.Errorf("HTTP %d error", resp.StatusCode)
}

func (d *DiscordNotifier) buildEmbed(product *storage.Product, priceInfo *storage.PriceInfo, result *detector.DetectionResult) Embed {
	// Color based on discount percentage
	var color int
	switch {
	case result.DiscountPercent >= 90:
		color = 0x8B00FF // Purple for 90%+
	case result.DiscountPercent >= 80:
		color = 0xFF0000 // Red for 80%+
	case result.DiscountPercent >= 70:
		color = 0xFF4500 // Orange-red for 70%+
	case result.DiscountPercent >= 60:
		color = 0xFF8C00 // Dark orange for 60%+
	case result.DiscountPercent >= 50:
		color = 0xFFA500 // Orange for 50%+
	default:
		color = 0xFFD700 // Gold for less than 50%
	}

	var discountText string
	if priceInfo.Regular > 0 {
		discount := ((priceInfo.Regular - priceInfo.Current) / priceInfo.Regular) * 100
		discountText = fmt.Sprintf("%.0f%% off", discount)
	}

	fields := []Field{
		{Name: "Current Price", Value: fmt.Sprintf("$%.2f", priceInfo.Current), Inline: true},
		{Name: "Regular Price", Value: fmt.Sprintf("$%.2f", priceInfo.Regular), Inline: true},
	}

	if discountText != "" {
		fields = append(fields, Field{Name: "Discount", Value: discountText, Inline: true})
	}

	if priceInfo.PreviousPrice > 0 && priceInfo.PreviousPrice != priceInfo.Current {
		fields = append(fields, Field{Name: "Previous Price", Value: fmt.Sprintf("$%.2f", priceInfo.PreviousPrice), Inline: true})
	}

	embed := Embed{
		Title:  product.Title,
		URL:    product.URL,
		Color:  color,
		Fields: fields,
		Footer: Footer{
			Text: fmt.Sprintf("%s • %s", product.Site, time.Now().Format("Jan 2, 3:04 PM")),
		},
	}

	// Add product image if available
	if product.ImageURL != "" {
		embed.Image = EmbedImage{
			URL: product.ImageURL,
		}
	}

	return embed
}

func (d *DiscordNotifier) getWebhookForDiscount(discount int) string {
	// Route to appropriate webhook based on discount percentage ranges
	switch {
	case discount >= 90:
		return d.webhookMap["90_percent_discount"]
	case discount >= 80:
		return d.webhookMap["80_percent_discount"]
	case discount >= 70:
		return d.webhookMap["70_percent_discount"]
	case discount >= 60:
		return d.webhookMap["60_percent_discount"]
	case discount >= 50:
		return d.webhookMap["50_percent_discount"]
	default:
		// For discounts below 50%, you might want a default webhook
		// or just return empty string to skip the alert
		d.logger.Debug("Discount %d%% is below 50%%, no webhook configured", discount)
		return ""
	}
}
