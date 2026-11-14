package format

import "testing"

func TestTablePadsColumns(t *testing.T) {
	got := Table([][]string{{"a", "bb"}, {"ccc", "d"}})
	if want := "a    bb\nccc  d "; got != want {
		t.Fatalf("Table = %q, want %q", got, want)
	}
}
