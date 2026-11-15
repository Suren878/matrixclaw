package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Suren878/matrixclaw/internal/agent/prompt"
	"github.com/Suren878/matrixclaw/internal/agent/todo"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// checkCompletion keeps the run going when it replies without tools while work
// is left: open items on its chain's todo list, files it changed without a
// successful check since, a failing goal check, or a Stop hook that blocks. The
// first two speak once per run, goal checks up to goalHoldLimit times and Stop
// hooks up to stopHookLimit times, and only while budget remains
// and the model can use tools; the reply is kept and the next reply without
// tools completes the run. It reports whether it took over the step.
func (r *run) checkCompletion(ctx context.Context, gen generation, response providers.Response) (stepResult, bool) {
	if r.exhausted(r.checkSpend(ctx)) != "" || !ToolUseAllowed(r.task.Model) {
		return stepResult{}, false
	}
	note := r.openTodoNote(ctx)
	if note == "" {
		note = r.verifyNote()
	}
	if note == "" {
		var err error
		if note, err = r.goalNote(ctx); err != nil {
			return failedStep(err), true
		}
	}
	if note == "" {
		note = r.stopHookNote(ctx, response.Text)
	}
	if note == "" {
		return stepResult{}, false
	}
	r.state.Continuations = 0
	assistant := gen.assistant
	if err := r.finishTurn(ctx, &assistant, gen.saved, response, transcript.FinishReasonEndTurn); err != nil {
		return unfinishedTurn(ctx, gen, err), true
	}
	if err := r.appendEngineMessage(ctx, transcript.OriginEngineModel, note); err != nil {
		return failedStep(err), true
	}
	return stepResult{kind: stepContinue}, true
}

// openTodoNote points out the open items of the chain's todo list, once; a list
// that cannot be read holds nothing back.
func (r *run) openTodoNote(ctx context.Context) string {
	if r.state.TodoNudged {
		return ""
	}
	open, err := r.Todos.Open(ctx, r.task.SessionID, r.chain())
	if err != nil || len(open) == 0 {
		return ""
	}
	r.state.TodoNudged = true
	return fmt.Sprintf("Your todo list has %s open:\n%s\nContinue with them, or update the list with todo_write and explain why you are stopping.", quantity(int64(len(open)), "item"), todo.Text(open))
}

// verifyNote asks, once, for a check of files the run changed: the pending
// declared checks of the project's profile, or without one a build, test or
// lint command after the last change, when the run can run one.
func (r *run) verifyNote() string {
	if r.state.VerifyNudged || !r.hasTool(bashTool) {
		return ""
	}
	if profile := r.task.Checks; len(profile.Checks) > 0 {
		var lines []string
		for _, check := range profile.Checks {
			if slices.Contains(r.state.Pending, check.Name) {
				lines = append(lines, "- "+prompt.CheckLine(check))
			}
		}
		if len(lines) == 0 {
			return ""
		}
		r.state.VerifyNudged = true
		return fmt.Sprintf("You changed files these checks of the project (%s) cover and have not run them successfully since:\n%s\nRun each with bash exactly as written, in its directory, without piping it into another command. If one cannot run here, say why in your reply.", profile.Path, strings.Join(lines, "\n"))
	}
	if !r.state.Unverified {
		return ""
	}
	r.state.VerifyNudged = true
	return "You changed files after the last successful build, test or lint command of this run. Run the checks that cover your changes now; if they cannot run here, say why in your reply."
}

// goalHoldLimit is how many replies of a run failing goal checks may hold back.
const goalHoldLimit = 5

// goalNote runs the session goal's check through the Verifier and returns the
// note that holds the reply back; a note that does not hold is journaled for
// the user. A check that cannot run holds nothing back.
func (r *run) goalNote(ctx context.Context) (string, error) {
	if r.Verifier == nil || r.state.GoalHolds >= goalHoldLimit {
		return "", nil
	}
	verdict, err := r.Verifier.Verify(ctx, r.task.SessionID, r.task.RunID)
	if err != nil || verdict.Note == "" {
		return "", nil
	}
	if verdict.Hold {
		r.state.GoalHolds++
		return verdict.Note, nil
	}
	return "", r.appendEngineMessage(ctx, transcript.OriginEngine, verdict.Note)
}

func (r *run) hasTool(name string) bool {
	for _, tool := range r.tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}
