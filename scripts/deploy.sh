#!/bin/bash

# Deployment script for EC2
# Usage: ./scripts/deploy.sh

set -e

echo "==================================="
echo "Price Monitor - Deployment Script"
echo "==================================="

# Check if running on EC2
if [ ! -f /etc/ec2_version ] && [ ! -d /var/lib/cloud ]; then
    echo "Warning: This doesn't appear to be an EC2 instance"
    read -p "Continue anyway? (y/n) " -n 1 -r
    echo
    if [[ ! $REPLY =~ ^[Yy]$ ]]; then
        exit 1
    fi
fi

# Install dependencies
echo "Installing system dependencies..."
sudo apt-get update
sudo apt-get install -y redis-server golang-go

# Enable and start Redis
echo "Configuring Redis..."
sudo systemctl enable redis-server
sudo systemctl start redis-server

# Build the application
echo "Building application..."
make build

# Create environment file if it doesn't exist
if [ ! -f .env ]; then
    echo "Creating .env file..."
    cp .env.example .env
    echo "Please edit .env file with your configuration"
fi

# Install systemd service
echo "Installing systemd service..."
sudo cp scripts/systemd/price-monitor.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable price-monitor

echo ""
echo "==================================="
echo "Deployment complete!"
echo "==================================="
echo ""
echo "Next steps:"
echo "1. Edit .env file with your settings"
echo "2. Start the service: sudo systemctl start price-monitor"
echo "3. Check status: sudo systemctl status price-monitor"
echo "4. View logs: sudo journalctl -u price-monitor -f"
echo ""
