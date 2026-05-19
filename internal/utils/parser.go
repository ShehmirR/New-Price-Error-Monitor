package utils

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

var priceRegex = regexp.MustCompile(`[\d,]+\.?\d*`)

// ParsePrice extracts a float price from a string
func ParsePrice(s string) (float64, error) {
	// Remove currency symbols and whitespace
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "$", "")
	s = strings.ReplaceAll(s, ",", "")

	match := priceRegex.FindString(s)
	if match == "" {
		return 0, fmt.Errorf("no price found in string: %s", s)
	}

	return strconv.ParseFloat(match, 64)
}

// ExtractMetaPrice gets price from meta tags
func ExtractMetaPrice(doc *goquery.Document) (float64, error) {
	// Try og:price:amount
	if price, exists := doc.Find("meta[property='og:price:amount']").Attr("content"); exists {
		return ParsePrice(price)
	}

	// Try product:price:amount
	if price, exists := doc.Find("meta[property='product:price:amount']").Attr("content"); exists {
		return ParsePrice(price)
	}

	return 0, fmt.Errorf("no meta price found")
}
