// Package config reads key=value configuration files.
package config

import (
	"bufio"
	"io"
	"strings"
)

// Parse reads key=value lines; blank lines and lines starting with # are
// skipped.
func Parse(r io.Reader) (map[string]string, error) {
	values := map[string]string{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value := parseLine(line)
		values[key] = value
	}
	return values, scanner.Err()
}

func parseLine(line string) (string, string) {
	parts := strings.SplitN(line, "=", 2)
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
}
