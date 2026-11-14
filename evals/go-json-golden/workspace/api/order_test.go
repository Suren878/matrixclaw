package api

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestOrderJSON(t *testing.T) {
	order := Order{
		ID:           "o-17",
		CustomerName: "Ada",
		Lines:        []Line{{SKU: "tea", Quantity: 2}, {SKU: "cup", Quantity: 1}},
		TotalCents:   1250,
		CreatedAt:    time.Date(2026, 3, 1, 9, 30, 0, 0, time.UTC),
	}
	got, err := json.MarshalIndent(order, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/order.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, bytes.TrimSpace(want)) {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
