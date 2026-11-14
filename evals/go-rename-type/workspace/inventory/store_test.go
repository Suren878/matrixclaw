package inventory

import "testing"

func TestReportSumsEveryItem(t *testing.T) {
	var s Store
	s.Add(NewItem("tea", 250, 2))
	s.Add(Item{Name: "cup", PriceCents: 100, Quantity: 1})
	want := "tea x2 = 5.00\ncup x1 = 1.00\ntotal 6.00"
	if got := Report(&s); got != want {
		t.Fatalf("Report = %q, want %q", got, want)
	}
}
