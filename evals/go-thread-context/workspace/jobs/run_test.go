package jobs

import "testing"

func TestRunStoresTheResult(t *testing.T) {
	if err := Run("x"); err != nil {
		t.Fatal(err)
	}
	got := Stored()
	if got[len(got)-1] != "x=X" {
		t.Fatalf("stored = %v", got)
	}
}

func TestRunWithoutNameFails(t *testing.T) {
	if err := Run(""); err == nil {
		t.Fatal("no error")
	}
}
