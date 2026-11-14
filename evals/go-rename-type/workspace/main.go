package main

import (
	"fmt"

	"example.com/shop/inventory"
)

func main() {
	var store inventory.Store
	store.Add(inventory.NewItem("apple", 50, 3))
	store.Add(inventory.Item{Name: "pear", PriceCents: 80, Quantity: 1})
	fmt.Println(inventory.Report(&store))
}
