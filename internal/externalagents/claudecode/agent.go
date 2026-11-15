package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/Suren878/matrixclaw/internal/externalagents"
)

const AgentID = "claude-code"

// CredentialPaths is where the Claude Code CLI keeps its login.
func CredentialPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil
	}
	return []string{filepath.Join(home, ".claude", ".credentials.json")}
}

func (r *Runtime) ID() string {
	return AgentID
}

func (r *Runtime) DisplayName() string {
	return "Claude Code"
}

func (r *Runtime) Models(context.Context) []string {
	return models()
}

func models() []string {
	return []string{
		"sonnet",
		"opus",
		"claude-opus-5-5",
		"claude-sonnet-5-5",
		"claude-haiku-5-5",
		"claude-fable-5-2",
	}
}

func (r *Runtime) Available(ctx context.Context) externalagents.Availability {
	resolved, version, err := r.binary.Probe(ctx)
	detail := ""
	if err != nil {
		detail = "claude binary not found"
		if strings.Contains(err.Error(), ".app bundle") {
			detail = err.Error()
		}
	}
	return externalagents.Availability{
		Installed: err == nil,
		Enabled:   r.enabled && err == nil,
		Mode:      "cli",
		Path:      resolved,
		Version:   version,
		Detail:    detail,
	}
}
