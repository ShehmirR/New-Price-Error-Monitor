# Price Error Monitor

A scalable, modular price monitoring system for e-commerce sites. Detects pricing errors and sends real-time Discord alerts.

## Features

- 🚀 **Scalable**: Handle millions of products with concurrent workers
- 🔒 **TLS Fingerprinting**: Uses `tls-client` for advanced bot detection bypass
- 📊 **Redis Storage**: Fast, efficient product and price history storage
- 🎯 **Smart Detection**: Confidence-based error detection with configurable rules
- 🔔 **Discord Alerts**: Real-time notifications with rate limiting
- �� **Configurable Logging**: Debug, Info, Warn, Error levels
- 🏗️ **Modular Design**: Easy to add new sites and features

## Architecture

```
Monitor Process
├── Site Monitors (concurrent goroutines)
│   └── Worker Pools (100+ goroutines/site)
├── Redis (product catalog, prices, history)
└── Discord Webhooks (rate-limited alerts)
```

## Quick Start

### Prerequisites

- Go 1.21+
- Redis 7.0+ (local or Docker)
- (Optional) Discord webhook URL

### Installation

```bash
# Clone the repository
cd price-monitor

# Install dependencies
make install

# Copy environment file
cp .env.example .env

# Edit .env with your settings (optional Discord webhook)
nano .env
```

### Running Locally

```bash
# Start Redis (if using Docker)
make docker-redis

# Build and run
make run

# Or run directly
go run cmd/monitor/main.go
```

### Configuration

Edit `config/sites.yaml` to configure:
- Sites to monitor
- Worker counts
- Check intervals
- Rate limits
- Detection rules

Edit `.env` for:
- Redis URL
- Discord webhook
- Log level (debug, info, warn, error)

## Project Structure

```
price-monitor/
├── cmd/monitor/          # Main application entry point
├── config/               # Configuration files
├── internal/
│   ├── alert/           # Discord notification system
│   ├── detector/        # Price error detection logic
│   ├── scraper/         # Site monitoring & workers
│   │   └── sites/       # Site-specific parsers
│   ├── storage/         # Redis client & models
│   └── utils/           # HTTP client, parser, logger
├── logs/                # Application logs
└── scripts/             # Deployment scripts
```

## Logging

Logging levels can be set via `.env` file or `LOG_LEVEL` environment variable:

```bash
# Set log level
export LOG_LEVEL=debug

# Run with debug logging
LOG_LEVEL=debug make run
```

Available levels:
- `debug` - Detailed debugging information (HTTP requests, price changes)
- `info` - General operational messages (default)
- `warn` - Warning messages (rate limits, retries)
- `error` - Error messages (failures, exceptions)

## Testing

```bash
# Run all tests
make test

# Run specific package tests
go test -v ./internal/detector

# Run with coverage
go test -cover ./...
```

## Adding New Sites

1. Create a new parser in `internal/scraper/sites/`:

```go
type MySiteParser struct{}

func (p *MySiteParser) ParseSitemap(body io.Reader) ([]storage.Product, error) {
    // Parse sitemap XML
}

func (p *MySiteParser) ParseProductPage(body io.Reader) (float64, float64, error) {
    // Parse product page for prices
}
```

2. Register parser in `sites/site.go`:

```go
case "mysite":
    return &MySiteParser{}
```

3. Add site to `config/sites.yaml`:

```yaml
sites:
  - name: "MySite"
    domain: "mysite.com"
    workers: 100
    check_interval: 90s
    parser: "mysite"
```

## Deployment

### EC2 Deployment

```bash
# Copy to EC2
scp -r price-monitor ubuntu@your-ec2-ip:~/

# SSH to EC2
ssh ubuntu@your-ec2-ip

# Install dependencies
cd price-monitor
make install

# Build
make build

# Set up systemd service
sudo cp scripts/systemd/price-monitor.service /etc/systemd/system/
sudo systemctl enable price-monitor
sudo systemctl start price-monitor
```

### Environment Variables

```bash
# Production settings
export REDIS_URL="localhost:6379"
export DISCORD_WEBHOOK_URL="https://discord.com/api/webhooks/..."
export LOG_LEVEL="info"
```

## Performance

Target performance (per MVP spec):
- **Products**: 50k+ products across multiple sites
- **Scan Time**: 2-3 minutes full scan
- **Alert Latency**: <10 seconds
- **Memory**: <2GB
- **CPU**: 40-70% on t3.medium

## Development

```bash
# Format code
go fmt ./...

# Run linter
go vet ./...

# Clean build artifacts
make clean
```

## License

MIT License - See LICENSE file for details

## Contributing

1. Fork the repository
2. Create a feature branch
3. Make your changes
4. Add tests
5. Submit a pull request

## Support

For issues and questions, please open a GitHub issue.
