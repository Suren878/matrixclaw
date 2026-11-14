// Package jobs runs named jobs: fetch their input, then store the result.
package jobs

import "fmt"

// Run fetches the job's input and stores its result.
func Run(name string) error {
	input, err := fetch(name)
	if err != nil {
		return fmt.Errorf("job %s: %w", name, err)
	}
	return store(name, input)
}
