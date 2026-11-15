package prompt

import (
	"fmt"
	"strings"

	"github.com/Suren878/matrixclaw/internal/workspace"
)

// ProjectChecks lists the commands the project's check profile declares, for
// runs with bash; an invalid profile is named with its error.
func ProjectChecks(profile workspace.Checks, tools Tools) string {
	if profile.Path == "" || !tools.Has("bash") {
		return ""
	}
	if profile.Err != "" {
		return fmt.Sprintf("Project checks: %s is invalid, so it declares nothing: %s. Fix it only if the user asks.", profile.Path, profile.Err)
	}
	lines := []string{
		"Project checks (" + profile.Path + "):",
		"The project declares the commands that verify its changes. Use them instead of guessing: run a check exactly as written, in its directory (start with cd when you are elsewhere), with its timeout as bash's timeout, and without piping it into another command, so its exit code is the check's.",
	}
	for _, check := range profile.Checks {
		lines = append(lines, "- "+CheckLine(check))
	}
	if tools.Edits() {
		lines = append(lines, "Before you finish, run every check that covers a file you changed, and only those: a change no check covers, such as a docs-only edit, needs no check run. A reply is held back once while a covering check has not passed since the change.")
	}
	return strings.Join(lines, "\n")
}

// CheckLine describes one declared check: name, command, directory, timeout
// and the files it covers.
func CheckLine(check workspace.Check) string {
	line := fmt.Sprintf("%s: `%s` in %s", check.Name, check.Command, check.Dir)
	if check.Timeout > 0 {
		line += fmt.Sprintf(", timeout %d s", check.Timeout)
	}
	if len(check.Paths) == 0 {
		return line + "; covers every file but docs"
	}
	return line + "; covers " + strings.Join(check.Paths, ", ")
}
