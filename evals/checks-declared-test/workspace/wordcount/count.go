// Package wordcount counts words in text.
package wordcount

import "strings"

// Words is the number of words in text: runs of characters between spaces.
func Words(text string) int {
	if text == "" {
		return 0
	}
	return len(strings.Split(text, " "))
}
