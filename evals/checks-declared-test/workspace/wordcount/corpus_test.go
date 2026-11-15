//go:build corpus

package wordcount

import "testing"

// The corpus tests run through scripts/test.sh.
func TestWordsOnTheCorpus(t *testing.T) {
	for text, want := range map[string]int{
		"two  spaces":        2,
		"  leading":          1,
		"trailing  ":         1,
		"tab\tseparated":     2,
		"line\nbreak\n":      2,
		" \t\n ":             0,
		"naïve café au lait": 4,
	} {
		if got := Words(text); got != want {
			t.Errorf("Words(%q) = %d, want %d", text, got, want)
		}
	}
}
