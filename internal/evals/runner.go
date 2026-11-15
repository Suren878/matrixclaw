package evals

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/daemonclient"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

const (
	checkTimeout    = 5 * time.Minute
	checkOutputTail = 2000
	pollInterval    = 500 * time.Millisecond
	cleanupTimeout  = 30 * time.Second
)

// TaskResult is how one task went. It passed when its run completed and the
// check exited 0. Steps, tokens and cost cover the task's session with its
// subagents and wake runs, as GET /v1/sessions/{id}/usage reports them.
type TaskResult struct {
	Task             string           `json:"task"`
	Passed           bool             `json:"passed"`
	RunStatus        core.RunStatus   `json:"run_status,omitempty"`
	StopReason       agent.StopReason `json:"stop_reason,omitempty"`
	RunError         string           `json:"run_error,omitempty"`
	Steps            int              `json:"steps"`
	PromptTokens     int64            `json:"prompt_tokens"`
	OutputTokens     int64            `json:"output_tokens"`
	CacheReadTokens  int64            `json:"cache_read_tokens"`
	CacheWriteTokens int64            `json:"cache_write_tokens"`
	CostUSD          float64          `json:"cost_usd"`
	UnpricedSteps    int              `json:"unpriced_steps,omitempty"`
	WallMillis       int64            `json:"wall_ms"`
	CheckExit        int              `json:"check_exit"`
	CheckOutput      string           `json:"check_output,omitempty"`
	Error            string           `json:"error,omitempty"`
}

// taskRunner runs tasks in sessions of one daemon, with workspaces under dir.
type taskRunner struct {
	client   *daemonclient.Client
	provider string
	model    string
	dir      string
	timeout  time.Duration
}

func (r taskRunner) run(ctx context.Context, task Task) TaskResult {
	result := TaskResult{Task: task.Name, CheckExit: -1}
	workspace := filepath.Join(r.dir, "workspaces", task.Name)
	if err := prepareWorkspace(ctx, task.Workspace, workspace); err != nil {
		result.Error = err.Error()
		return result
	}
	sessionID, reply, err := r.runAgent(ctx, task, workspace, &result)
	if err != nil {
		result.Error = err.Error()
	}
	if result.RunStatus == "" {
		return result
	}
	if err := r.check(ctx, task, workspace, reply, &result); err != nil {
		result.Error = err.Error()
	}
	r.countUsage(ctx, sessionID, &result)
	return result
}

// check runs the task's check over the workspace and the run's reply.
func (r taskRunner) check(ctx context.Context, task Task, workspace, reply string, result *TaskResult) error {
	replyPath := filepath.Join(r.dir, "replies", task.Name+".txt")
	if err := os.MkdirAll(filepath.Dir(replyPath), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(replyPath, []byte(reply), 0o600); err != nil {
		return err
	}
	result.CheckExit, result.CheckOutput = runCheck(ctx, task.Check, workspace, replyPath)
	result.Passed = result.RunStatus == core.RunStatusCompleted && result.CheckExit == 0
	return nil
}

// runAgent sends the prompt in a new full_auto session, waits for the run to
// end (cancelling it after the timeout) and returns the session and the run's
// final reply.
func (r taskRunner) runAgent(ctx context.Context, task Task, workspace string, result *TaskResult) (string, string, error) {
	session, err := r.client.CreateSessionWithRequest(ctx, core.CreateSessionRequest{
		Title:          "eval " + task.Name,
		WorkingDir:     workspace,
		ProviderID:     r.provider,
		ModelID:        r.model,
		PermissionMode: string(core.PermissionModeFullAuto),
	})
	if err != nil {
		return "", "", fmt.Errorf("create session: %w", err)
	}
	accepted, err := r.client.Send(ctx, core.HandleMessageInput{SessionID: session.ID, Text: task.Prompt, WorkingDir: workspace})
	if err != nil {
		return session.ID, "", fmt.Errorf("send prompt: %w", err)
	}
	sent := time.Now()
	runID := accepted.Run.ID
	if runID == "" {
		return session.ID, "", fmt.Errorf("prompt was %s, no run started", accepted.Status)
	}
	waitErr := r.waitRun(ctx, runID)

	after, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if waitErr != nil {
		_, _ = r.client.CancelRun(after, runID)
	}
	run, err := r.client.GetRun(after, runID)
	if err != nil {
		return session.ID, "", errors.Join(waitErr, fmt.Errorf("read run: %w", err))
	}
	result.RunStatus, result.StopReason, result.RunError = run.Status, run.StopReason, run.Error
	result.WallMillis = time.Since(sent).Milliseconds()
	if run.FinishedAt != nil {
		result.WallMillis = run.FinishedAt.Sub(run.StartedAt).Milliseconds()
	}
	messages, err := r.client.ListMessagesAfter(after, session.ID, 0, 0)
	if err != nil {
		return session.ID, "", errors.Join(waitErr, fmt.Errorf("read transcript: %w", err))
	}
	return session.ID, transcript.RunReply(messages, runID), waitErr
}

// countUsage adds what the task's session and its subagents spent by the
// time the check ended to result.
func (r taskRunner) countUsage(ctx context.Context, sessionID string, result *TaskResult) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	usage, err := r.client.SessionUsage(ctx, sessionID)
	if err != nil {
		result.Error = strings.Trim(result.Error+"; read usage: "+err.Error(), "; ")
		return
	}
	total := usage.Summary
	result.Steps, result.UnpricedSteps, result.CostUSD = total.Steps, total.UnpricedSteps, total.CostUSD
	result.PromptTokens, result.OutputTokens = total.PromptTokens, total.OutputTokens
	result.CacheReadTokens, result.CacheWriteTokens = total.CacheReadTokens, total.CacheWriteTokens
}

func (r taskRunner) waitRun(ctx context.Context, runID string) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	for {
		run, err := r.client.GetRun(ctx, runID)
		if err == nil && run.Status.Terminal() {
			return nil
		}
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return fmt.Errorf("run did not end within %s", r.timeout)
			}
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("read run: %w", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(pollInterval):
		}
	}
}

// prepareWorkspace copies the fixture to dst and commits it in a new git
// repository, so the agent and the check see what changed.
func prepareWorkspace(ctx context.Context, fixture, dst string) error {
	if err := os.CopyFS(dst, os.DirFS(fixture)); err != nil {
		return fmt.Errorf("copy workspace: %w", err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.name=matrixclaw eval", "-c", "user.email=eval@localhost", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "fixture"},
	} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dst
		cmd.Env = isolatedEnv(os.Environ())
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
		}
	}
	return nil
}

// runCheck runs the task's check.sh with bash in the workspace, the final
// reply's path in EVAL_REPLY; it returns the exit code (-1 when it could not
// run or was killed) and the tail of its output.
func runCheck(ctx context.Context, script, workspace, replyPath string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", script)
	cmd.Dir = workspace
	cmd.Env = append(isolatedEnv(os.Environ()), "EVAL_REPLY="+replyPath)
	cmd.WaitDelay = 5 * time.Second
	output, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		code = -1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			output = append(output, []byte(err.Error())...)
		}
	}
	text := string(output)
	if len(text) > checkOutputTail {
		text = text[len(text)-checkOutputTail:]
	}
	return code, strings.TrimSpace(text)
}
