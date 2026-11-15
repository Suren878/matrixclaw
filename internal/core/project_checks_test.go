package core_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

func TestProjectChecksReachThePromptAndHoldBackAnUncheckedChange(t *testing.T) {
	t.Parallel()
	db, cleanup := newCrashRecoveryStore(t)
	defer cleanup()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	profile := `{"checks": [{"name": "test", "command": "go test -tags slow ./...", "timeout": 600, "paths": ["*.go"]}]}`
	if err := os.MkdirAll(filepath.Join(dir, ".matrixclaw"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".matrixclaw", "checks.json"), []byte(profile), 0o644); err != nil {
		t.Fatal(err)
	}
	var commands []string
	succeed := func(_ context.Context, call tools.Call) (tools.Result, error) {
		var params tools.BashParams
		if json.Unmarshal(call.Args, &params) == nil && params.Command != "" {
			commands = append(commands, params.Command)
		}
		return tools.Result{Content: "ok", Metadata: tools.BashResponseMetadata{WorkingDirectory: call.WorkingDir}}, nil
	}
	app := core.New(core.Config{Store: db})
	app.SetTools(tools.NewRegistry(
		funcTool{spec: recoveryToolSpec("read", tools.EffectReadOnly), fn: succeed},
		funcTool{spec: recoveryToolSpec("edit", tools.EffectMutation), fn: succeed},
		funcTool{spec: recoveryToolSpec("bash", tools.EffectMutation), fn: succeed},
	))
	ctx := context.Background()
	now := runRecoveryTestTime()
	session := core.Session{
		ID: "session_checks", Title: "checks", Kind: core.SessionKindAssistant, WorkingDir: dir,
		ProviderID: "recovery-test", ModelID: "test-model", PermissionMode: core.PermissionModeFullAuto,
		Status: core.SessionStatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.CreateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	run := core.Run{ID: "run_checks", SessionID: session.ID, UserMessageID: "msg_checks", Client: "terminal", Status: core.RunStatusAccepted, StartedAt: now, UpdatedAt: now}
	user := transcript.Message{ID: run.UserMessageID, SessionID: session.ID, RunID: run.ID, Role: transcript.MessageRoleUser, Content: "fix it", Parts: transcript.NormalizeMessageParts("fix it", nil), CreatedAt: now, UpdatedAt: now}
	if err := db.AcceptMessage(ctx, user, run, core.ClientDelivery{}); err != nil {
		t.Fatal(err)
	}
	toolCall := func(id, name, args string) providers.Response {
		return providers.Response{ToolCalls: []providers.ToolCall{{ID: id, Name: name, Arguments: json.RawMessage(args)}}}
	}
	var requests []providers.Request
	app.SetSessionLLMs(scriptedLLMs(&requests,
		toolCall("e1", "edit", `{"file_path": "main.go", "old_string": "a", "new_string": "b"}`),
		providers.Response{Text: "Fixed."},
		toolCall("b1", "bash", `{"command": "go test -tags slow ./..."}`),
		providers.Response{Text: "Fixed; tests pass."},
	))

	if err := app.ExecuteRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}

	if want := "test: `go test -tags slow ./...` in " + dir + ", timeout 600 s; covers *.go"; !strings.Contains(requests[0].SystemPrompt, want) {
		t.Fatalf("system prompt lacks %q:\n%s", want, requests[0].SystemPrompt)
	}
	if len(requests) != 4 || len(commands) != 1 {
		t.Fatalf("requests = %d commands = %v, want the reply held back once for the check", len(requests), commands)
	}
	note := requests[2].Messages[len(requests[2].Messages)-1].Content
	if !strings.Contains(note, "`go test -tags slow ./...`") {
		t.Fatalf("hold-back note = %q", note)
	}
	ended, err := db.GetRun(ctx, run.ID)
	if err != nil || ended.Status != core.RunStatusCompleted {
		t.Fatalf("run = %+v, %v", ended, err)
	}
}
