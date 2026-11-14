// Package xdg resolves the XDG base directories MatrixClaw keeps its files in.
package xdg

import (
	"os"
	"path/filepath"
	"strings"
)

// StateHome is $XDG_STATE_HOME, else ~/.local/state, else the temp dir.
func StateHome() string {
	if value := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); value != "" {
		return value
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".local", "state")
	}
	return os.TempDir()
}

// AuthDir is where MatrixClaw keeps login tokens: $MATRIXCLAW_AUTH_DIR, else
// the auth directory under StateHome.
func AuthDir() string {
	if dir := strings.TrimSpace(os.Getenv("MATRIXCLAW_AUTH_DIR")); dir != "" {
		return dir
	}
	return filepath.Join(StateHome(), "matrixclaw", "auth")
}
