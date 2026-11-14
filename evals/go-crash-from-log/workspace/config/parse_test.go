package config

import (
	"strings"
	"testing"
)

func TestParseSkipsCommentsAndBlankLines(t *testing.T) {
	got, err := Parse(strings.NewReader("# db\n\nhost = localhost\n"))
	if err != nil || len(got) != 1 || got["host"] != "localhost" {
		t.Fatalf("Parse = %v, %v", got, err)
	}
}
