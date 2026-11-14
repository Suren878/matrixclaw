package jobs

import (
	"errors"
	"strings"
	"sync"
)

var (
	mu     sync.Mutex
	stored []string
)

func fetch(name string) (string, error) {
	if name == "" {
		return "", errors.New("no name")
	}
	return strings.ToUpper(name), nil
}

func store(name, input string) error {
	mu.Lock()
	defer mu.Unlock()
	stored = append(stored, name+"="+input)
	return nil
}

// Stored lists the stored results.
func Stored() []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), stored...)
}
