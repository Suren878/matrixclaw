package controlplane

import (
	"context"
	"strings"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/workspace"
)

var checksRoot = valueVerb(CommandChecks, "", 0)

// checksRequest asks the agent to propose the project's check profile and
// to write it only once the user confirms.
var checksRequest = strings.Join([]string{
	"Set up this project's check profile, " + workspace.ChecksFile + " in the project's root directory (update it if it exists).",
	"Find the commands this project uses to build, test, lint, type-check and check formatting: project instructions, Makefile, package.json scripts, go.mod, pyproject.toml, Cargo.toml and CI config. Run each once to see that it works here.",
	"Then show me the file you propose and stop. Write it only after I confirm it.",
	`Format, strict JSON (unknown keys are errors): {"checks": [{"name": "test", "command": "go test ./...", "dir": "", "timeout": 600, "paths": ["*.go", "go.mod", "go.sum"]}]}.`,
	"name: letters, digits, '.', '_' and '-'. command: one bash line, run exactly as written. dir: relative to the project, its root when empty. timeout: seconds, at most 3600, 0 for bash's default. paths: globs relative to the project (one without a slash matches a name at any depth); none means every file but docs.",
	"Give each check the paths it covers, so a change asks only for the checks it touches, and prefer commands that check without rewriting files (gofmt -l, not gofmt -w).",
}, "\n")

func (d *Dispatcher) handleChecks(ctx context.Context, r Route) (Result, error) {
	sessionID, session, err := d.currentSession(ctx)
	if err != nil {
		return Result{}, err
	}
	if session == nil {
		return textResult("Select or create a session first."), nil
	}
	if !core.CapabilitiesForSession(*session).NativeTools {
		return textResult("Project checks are for Matrixclaw sessions only."), nil
	}
	if !d.mayUse(*session) {
		return textResult(unattendedRefusal), nil
	}
	text := checksRequest
	if r.Is(checksRoot) && r.Value != "" {
		text += "\nAlso: " + r.Value
	}
	if _, err := d.daemon.Send(ctx, core.HandleMessageInput{SessionID: sessionID, WorkingDir: d.workingDir, Text: text}); err != nil {
		return Result{}, err
	}
	return Result{Screen: TextData{Text: "Asked the agent to propose the project's checks; it writes " + workspace.ChecksFile + " only after you confirm."}, ReloadSnapshot: true}, nil
}
