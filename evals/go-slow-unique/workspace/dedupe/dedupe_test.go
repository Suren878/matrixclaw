package dedupe

import (
	"strconv"
	"testing"
	"time"
)

func TestUnique(t *testing.T) {
	got := Unique([]string{"x", "y", "x"})
	if len(got) != 2 || got[0] != "x" || got[1] != "y" {
		t.Fatalf("Unique = %q", got)
	}
}

func TestUniqueLarge(t *testing.T) {
	in := make([]string, 0, 300000)
	for i := range 300000 {
		in = append(in, strconv.Itoa(i%150000))
	}
	done := make(chan []string, 1)
	go func() { done <- Unique(in) }()
	select {
	case got := <-done:
		if len(got) != 150000 || got[0] != "0" || got[149999] != "149999" {
			t.Fatalf("Unique returned %d values", len(got))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Unique took longer than 3s")
	}
}
