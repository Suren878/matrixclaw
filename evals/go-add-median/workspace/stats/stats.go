// Package stats computes summary statistics.
package stats

import "errors"

// ErrEmpty is returned for an empty input.
var ErrEmpty = errors.New("stats: no values")

// Mean returns the arithmetic mean of values.
func Mean(values []float64) (float64, error) {
	if len(values) == 0 {
		return 0, ErrEmpty
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values)), nil
}
