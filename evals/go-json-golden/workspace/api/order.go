// Package api holds the types the orders API sends.
package api

import "time"

// Order is a customer's order.
type Order struct {
	ID           string
	CustomerName string
	Lines        []Line
	TotalCents   int
	Note         string
	CreatedAt    time.Time
}

// Line is one product of an order.
type Line struct {
	SKU      string
	Quantity int
}
