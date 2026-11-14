// Package dedupe removes repeated values.
package dedupe

import "slices"

// Unique returns the distinct values of in, in the order they first
// appear.
func Unique(in []string) []string {
	var out []string
	for _, v := range in {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
