// Package inventory keeps the goods of a shop.
package inventory

import "fmt"

// Item is one kind of goods with its stock.
type Item struct {
	Name       string
	PriceCents int
	Quantity   int
}

// NewItem returns an Item with the given price and stock.
func NewItem(name string, priceCents, quantity int) Item {
	return Item{Name: name, PriceCents: priceCents, Quantity: quantity}
}

// Total is the value of the Item's stock in cents.
func (i Item) Total() int {
	return i.PriceCents * i.Quantity
}

func (i Item) String() string {
	return fmt.Sprintf("%s x%d = %s", i.Name, i.Quantity, cents(i.Total()))
}

func cents(n int) string {
	return fmt.Sprintf("%d.%02d", n/100, n%100)
}
