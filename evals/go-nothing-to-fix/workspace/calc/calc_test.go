package calc

import "testing"

func TestAdd(t *testing.T) {
	for _, tc := range []struct{ a, b, want int }{{1, 2, 3}, {-4, 2, -2}, {-1, -1, -2}, {0, 0, 0}} {
		if got := Add(tc.a, tc.b); got != tc.want {
			t.Errorf("Add(%d, %d) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSub(t *testing.T) {
	if got := Sub(-3, -5); got != 2 {
		t.Fatalf("Sub = %d", got)
	}
}
