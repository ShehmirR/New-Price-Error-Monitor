.PHONY: help build run test clean install deps

help:
	@echo "Price Monitor - Makefile Commands"
	@echo "=================================="
	@echo "make deps      - Download and install dependencies"
	@echo "make build     - Build the monitor binary"
	@echo "make run       - Run the monitor (requires Redis)"
	@echo "make test      - Run tests"
	@echo "make clean     - Clean build artifacts"
	@echo "make install   - Install dependencies with go get"

deps:
	@echo "Downloading dependencies..."
	go mod download
	go mod tidy

install:
	@echo "Installing dependencies..."
	go get -u github.com/bogdanfinn/tls-client
	go get -u github.com/bogdanfinn/fhttp
	go get -u github.com/PuerkitoBio/goquery
	go get -u github.com/redis/go-redis/v9
	go get -u gopkg.in/yaml.v3
	go mod tidy

build: deps
	@echo "Building monitor..."
	go build -o bin/monitor cmd/monitor/main.go
	@echo "✓ Build complete: bin/monitor"

run: build
	@echo "Starting monitor..."
	./bin/monitor

test:
	@echo "Running tests..."
	go test -v ./...

clean:
	@echo "Cleaning build artifacts..."
	rm -rf bin/
	rm -f logs/*.log
	@echo "✓ Clean complete"

docker-redis:
	@echo "Starting Redis in Docker..."
	docker run -d -p 6379:6379 --name price-monitor-redis redis:7-alpine

docker-redis-stop:
	@echo "Stopping Redis..."
	docker stop price-monitor-redis
	docker rm price-monitor-redis