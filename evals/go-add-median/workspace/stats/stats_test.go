package stats

import "testing"

func TestMean(t *testing.T) {
	got, err := Mean([]float64{1, 2, 3, 6})
	if err != nil || got != 3 {
		t.Fatalf("Mean = %v, %v", got, err)
	}
	if _, err := Mean(nil); err != ErrEmpty {
		t.Fatalf("Mean(nil) error = %v", err)
	}
}
