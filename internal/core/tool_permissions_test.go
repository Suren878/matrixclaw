package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/memory"
	"github.com/Suren878/matrixclaw/internal/permission"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/store"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
	"github.com/Suren878/matrixclaw/internal/webtools"
)

// commandTool asks before every command, like bash, and names the command to rules.
type commandTool struct {
	ran []string
}

func (t *commandTool) Spec() tools.Spec {
	spec := recoveryToolSpec("bash", tools.EffectMutation)
	spec.Category, spec.Asks = tools.CategoryShell, true
	return spec
}

func (t *commandTool) Preview(_ context.Context, call tools.Call) (tools.ApprovalRequest, error) {
	return tools.ApprovalRequest{Description: commandOf(call)}, nil
}

func (t *commandTool) Execute(_ context.Context, call tools.Call) (tools.Result, error) {
	command := commandOf(call)
	t.ran = append(t.ran, command)
	return tools.Result{Content: "ran " + command}, nil
}

func (t *commandTool) PermissionSubject(call tools.Call) permission.Subject {
	return permission.Subject{Kind: permission.KindCommand, Value: commandOf(call)}
}

func commandOf(call tools.Call) string {
	var params struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(call.Args, &params)
	return params.Command
}

// webTool fetches from one host and is redirected to evil.example.
type webTool struct{}

func (webTool) Spec() tools.Spec {
	spec := recoveryToolSpec("web_fetch", tools.EffectReadOnly)
	spec.Category = tools.CategoryWeb
	return spec
}

func (webTool) Execute(ctx context.Context, call tools.Call) (tools.Result, error) {
	if call.Recheck == nil {
		return tools.Result{Content: "no recheck"}, nil
	}
	if err := call.Recheck(ctx, permission.Subject{Kind: permission.KindDomain, Value: "Evil.Example."}); err != nil {
		return tools.Result{Content: err.Error(), Status: tools.ResultStatusError}, nil
	}
	return tools.Result{Content: "fetched"}, nil
}

func (webTool) PermissionSubject(tools.Call) permission.Subject {
	return permission.Subject{Kind: permission.KindDomain, Value: "docs.example"}
}

// permissionCore has the real file tools and a fake bash over a temp working directory.
func permissionCore(t *testing.T, cfg core.Config) (*core.Core, *store.SQLiteStore, *commandTool, string) {
	t.Helper()
	db, cleanup := newCrashRecoveryStore(t)
	t.Cleanup(cleanup)
	cfg.Store = db
	app := core.New(cfg)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "secret"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"notes.txt": "public notes", "secret/key.txt": "hunter2"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bash := &commandTool{}
	registry := tools.NewRegistry(append(tools.CoreExecutors(db), bash, webTool{})...)
	app.SetTools(registry)
	return app, db, bash, dir
}

func permissionSession(t *testing.T, db *store.SQLiteStore, id string, dir string, mode core.PermissionMode, parentID string) core.Session {
	t.Helper()
	now := runRecoveryTestTime()
	session := core.Session{
		ID: id, Title: id, Kind: core.SessionKindAssistant,
		WorkingDir: dir, PermissionMode: mode, ParentSessionID: parentID, Hidden: parentID != "",
		ProviderID: "recovery-test", ModelID: "test-model", Status: core.SessionStatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.CreateSession(context.Background(), session); err != nil {
		t.Fatal(err)
	}
	return session
}

func saveRule(t *testing.T, db *store.SQLiteStore, id string, rule permission.Rule) {
	t.Helper()
	rule.ID, rule.CreatedAt = id, runRecoveryTestTime()
	if rule.Scope == "" {
		rule.Scope = permission.ScopeSession
	}
	if err := db.CreatePermissionRule(context.Background(), rule); err != nil {
		t.Fatal(err)
	}
}

func executeTool(t *testing.T, app *core.Core, sessionID string, tool string, args string) core.ExecuteToolResult {
	t.Helper()
	result, err := app.ExecuteTool(context.Background(), core.ExecuteToolInput{SessionID: sessionID, ToolName: tool, Args: json.RawMessage(args)})
	if err != nil {
		t.Fatalf("ExecuteTool(%s %s): %v", tool, args, err)
	}
	return result
}

func resultText(result core.ExecuteToolResult) string {
	if result.ToolResultMessage == nil {
		return ""
	}
	return result.ToolResultMessage.Content
}

func TestDenyRuleBlocksAReadOnlyToolForRunsAndDirectCalls(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_deny", dir, core.PermissionModeFullAuto, "")
	saveRule(t, db, "rule_secret", permission.Rule{Tool: "read", Pattern: filepath.Join(dir, "secret") + "/**", Effect: permission.Deny, SessionID: session.ID})
	blocked := "Blocked by rule read: " + filepath.Join(dir, "secret") + "/**"

	if got := resultText(executeTool(t, app, session.ID, "read", `{"file_path":"secret/key.txt"}`)); got != blocked {
		t.Fatalf("direct call result = %q", got)
	}
	if got := resultText(executeTool(t, app, session.ID, "read", `{"file_path":"notes.txt"}`)); got == blocked || got == "" {
		t.Fatalf("unrelated read result = %q", got)
	}

	var saw string
	app.SetSessionLLMs(recoveryLLMs{runtime: generationRuntimeFunc(func(_ context.Context, request providers.Request) (providers.Response, error) {
		if saw = toolResultContent(request, "call-read"); saw == "" {
			return providers.Response{ToolCalls: []providers.ToolCall{{ID: "call-read", Name: "read", Arguments: []byte(`{"file_path":"secret/key.txt"}`)}}}, nil
		}
		return providers.Response{Text: "The key is off limits."}, nil
	})})
	run := core.Run{ID: "run_deny", SessionID: session.ID, UserMessageID: "msg_deny", Status: core.RunStatusAccepted, StartedAt: runRecoveryTestTime(), UpdatedAt: runRecoveryTestTime()}
	user := transcript.Message{ID: run.UserMessageID, SessionID: session.ID, RunID: run.ID, Role: transcript.MessageRoleUser, Content: "read the key", CreatedAt: run.StartedAt, UpdatedAt: run.StartedAt}
	if err := db.AcceptMessage(context.Background(), user, run); err != nil {
		t.Fatal(err)
	}
	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	assertRecoveryRunStatus(t, db, run.ID, core.RunStatusCompleted)
	if saw != blocked {
		t.Fatalf("model read %q", saw)
	}
}

func TestAskRuleAsksBeforeAReadOnlyTool(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_ask", dir, core.PermissionModeDefault, "")
	saveRule(t, db, "rule_ask", permission.Rule{Tool: "read", Pattern: dir + "/**", Effect: permission.Ask, SessionID: session.ID})

	pending := executeTool(t, app, session.ID, "read", `{"file_path":"notes.txt"}`)
	if pending.Approval == nil || pending.Approval.Description != "Run read\nAsked by rule read: "+dir+"/**." || pending.ToolResultMessage != nil {
		t.Fatalf("result = %+v", pending)
	}
	if _, err := app.ResolveApproval(context.Background(), pending.Approval.ID, core.ApprovalResolveRequest{Approved: true}); err != nil {
		t.Fatal(err)
	}
	assertToolResultCount(t, db, session.ID, pending.ToolCallMessage.ID, 1)
}

func TestAllowRuleRunsMatchingCommandsWithoutAsking(t *testing.T) {
	t.Parallel()
	app, db, bash, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_allow", dir, core.PermissionModeDefault, "")
	saveRule(t, db, "rule_echo", permission.Rule{Tool: "bash", Pattern: "echo:*", Effect: permission.Allow, SessionID: session.ID})

	if got := resultText(executeTool(t, app, session.ID, "bash", `{"command":"echo ok && echo done"}`)); got != "ran echo ok && echo done" {
		t.Fatalf("allowed command result = %q", got)
	}
	for _, command := range []string{"echo ok > out.txt", "rm -rf build", "echo ok; rm -rf build"} {
		args, _ := json.Marshal(map[string]string{"command": command})
		if result := executeTool(t, app, session.ID, "bash", string(args)); result.Approval == nil {
			t.Errorf("%q ran without approval: %+v", command, result)
		}
	}
	if len(bash.ran) != 1 {
		t.Fatalf("ran = %v", bash.ran)
	}
}

func TestSubagentsAndOtherSessionsFollowInheritedAndGlobalRules(t *testing.T) {
	t.Parallel()
	app, db, bash, dir := permissionCore(t, core.Config{})
	parent := permissionSession(t, db, "session_parent", dir, core.PermissionModeFullAuto, "")
	child := permissionSession(t, db, "session_child", dir, core.PermissionModeFullAuto, parent.ID)
	other := permissionSession(t, db, "session_other", dir, core.PermissionModeFullAuto, "")
	saveRule(t, db, "rule_parent", permission.Rule{Tool: "read", Pattern: filepath.Join(dir, "secret") + "/**", Effect: permission.Deny, SessionID: parent.ID})
	saveRule(t, db, "rule_global", permission.Rule{Tool: "bash", Pattern: "rm:*", Effect: permission.Deny, Scope: permission.ScopeGlobal})

	if got := resultText(executeTool(t, app, child.ID, "read", `{"file_path":"secret/key.txt"}`)); got != "Blocked by rule read: "+filepath.Join(dir, "secret")+"/**" {
		t.Fatalf("child read = %q", got)
	}
	if got := resultText(executeTool(t, app, other.ID, "read", `{"file_path":"secret/key.txt"}`)); got == "" || strings.HasPrefix(got, "Blocked") {
		t.Fatalf("other session read = %q", got)
	}
	if got := resultText(executeTool(t, app, other.ID, "bash", `{"command":"rm -rf build"}`)); got != "Blocked by rule bash: rm:*" {
		t.Fatalf("global rule result = %q", got)
	}
	if len(bash.ran) != 0 {
		t.Fatalf("ran = %v", bash.ran)
	}
}

func TestModePresetsAllowEditsInsideTheWorkingDirectoryOrEverything(t *testing.T) {
	t.Parallel()
	app, db, bash, dir := permissionCore(t, core.Config{})
	edits := permissionSession(t, db, "session_edits", dir, core.PermissionModeAcceptEdits, "")
	auto := permissionSession(t, db, "session_auto", dir, core.PermissionModeFullAuto, "")
	outside := filepath.Join(t.TempDir(), "outside.txt")

	if result := executeTool(t, app, edits.ID, "write", `{"file_path":"inside.txt","content":"x"}`); result.Approval != nil {
		t.Fatalf("write inside the working directory asked: %+v", result.Approval)
	}
	if _, err := os.Stat(filepath.Join(dir, "inside.txt")); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]string{"file_path": outside, "content": "x"})
	if result := executeTool(t, app, edits.ID, "write", string(args)); result.Approval == nil {
		t.Fatal("write outside the working directory ran without approval")
	}
	if result := executeTool(t, app, edits.ID, "bash", `{"command":"go test ./..."}`); result.Approval == nil {
		t.Fatal("accept_edits ran a command without approval")
	}
	if result := executeTool(t, app, auto.ID, "bash", `{"command":"go test ./..."}`); result.Approval != nil || len(bash.ran) != 1 {
		t.Fatalf("full_auto asked: %+v ran = %v", result.Approval, bash.ran)
	}
}

func TestAlwaysAllowKeepsTheSuggestedRule(t *testing.T) {
	t.Parallel()
	for _, scope := range []permission.Scope{permission.ScopeSession, permission.ScopeGlobal} {
		app, db, bash, dir := permissionCore(t, core.Config{})
		session := permissionSession(t, db, "session_always", dir, core.PermissionModeDefault, "")
		other := permissionSession(t, db, "session_other", dir, core.PermissionModeDefault, "")

		pending := executeTool(t, app, session.ID, "bash", `{"command":"go test ./..."}`)
		if pending.Approval == nil || pending.Approval.Suggestion == nil || pending.Approval.Suggestion.String() != "bash: go test:*" {
			t.Fatalf("%s: approval = %+v", scope, pending.Approval)
		}
		if _, err := app.ResolveApproval(context.Background(), pending.Approval.ID, core.ApprovalResolveRequest{Approved: true, Always: scope}); err != nil {
			t.Fatal(err)
		}

		if result := executeTool(t, app, session.ID, "bash", `{"command":"go test ./internal/..."}`); result.Approval != nil {
			t.Fatalf("%s: the kept rule did not allow the next test run", scope)
		}
		if result := executeTool(t, app, other.ID, "bash", `{"command":"go test ./..."}`); (result.Approval == nil) != (scope == permission.ScopeGlobal) {
			t.Fatalf("%s: other session approval = %+v", scope, result.Approval)
		}
		if len(bash.ran) < 2 {
			t.Fatalf("%s: ran = %v", scope, bash.ran)
		}
	}
}

func TestAlwaysAllowNeedsASuggestedRule(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_risky", dir, core.PermissionModeDefault, "")
	pending := executeTool(t, app, session.ID, "bash", `{"command":"go test ./... > out.txt"}`)
	if pending.Approval == nil || pending.Approval.Suggestion != nil {
		t.Fatalf("approval = %+v", pending.Approval)
	}

	_, err := app.ResolveApproval(context.Background(), pending.Approval.ID, core.ApprovalResolveRequest{Approved: true, Always: permission.ScopeSession})

	if !errors.Is(err, core.ErrInvalidInput) {
		t.Fatalf("error = %v, want ErrInvalidInput", err)
	}
	if stored, _ := db.GetApproval(context.Background(), pending.Approval.ID); stored.State != core.ApprovalStatePending {
		t.Fatalf("approval state = %s, want still pending", stored.State)
	}
}

func TestAddedRulesNameAbsolutePathsAndKnownTools(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_rules", dir, core.PermissionModeDefault, "")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if home, err = filepath.EvalSymlinks(home); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		request core.PermissionRuleRequest
		want    string
	}{
		{core.PermissionRuleRequest{Tool: "read", Pattern: "secret/**", Effect: permission.Deny, Scope: permission.ScopeSession}, "read: " + dir + "/secret/**"},
		{core.PermissionRuleRequest{Tool: "write", Pattern: "~/notes/*.md", Effect: permission.Ask, Scope: permission.ScopeGlobal}, "write: " + home + "/notes/*.md"},
		{core.PermissionRuleRequest{Tool: "bash", Pattern: "go test:*", Effect: permission.Allow, Scope: permission.ScopeSession}, "bash: go test:*"},
		{core.PermissionRuleRequest{Tool: "*", Effect: permission.Deny, Scope: permission.ScopeSession}, "*"},
		{core.PermissionRuleRequest{Tool: "*", Pattern: "~/secrets/**", Effect: permission.Deny, Scope: permission.ScopeSession}, "*: " + home + "/secrets/**"},
		{core.PermissionRuleRequest{Tool: "*", Pattern: "go test:*", Effect: permission.Ask, Scope: permission.ScopeSession}, "*: go test:*"},
		{core.PermissionRuleRequest{Tool: "web_fetch", Pattern: "*.Bücher.Example.", Effect: permission.Deny, Scope: permission.ScopeSession}, "web_fetch: *.xn--bcher-kva.example"},
	} {
		rule, err := app.AddPermissionRule(context.Background(), session.ID, tc.request)
		if err != nil || rule.String() != tc.want || (rule.Scope == permission.ScopeSession) != (rule.SessionID == session.ID) {
			t.Errorf("%+v: rule = %+v (%s) err = %v, want %s", tc.request, rule, rule.String(), err, tc.want)
		}
	}
	for _, request := range []core.PermissionRuleRequest{
		{Tool: "rm_everything", Effect: permission.Deny, Scope: permission.ScopeSession},
		{Tool: "bash", Effect: "sometimes", Scope: permission.ScopeSession},
		{Tool: "bash", Effect: permission.Allow, Scope: "forever"},
	} {
		if _, err := app.AddPermissionRule(context.Background(), session.ID, request); !errors.Is(err, core.ErrInvalidInput) {
			t.Errorf("%+v: error = %v, want ErrInvalidInput", request, err)
		}
	}
	rules, err := app.SessionPermissionRules(context.Background(), session.ID)
	if err != nil || len(rules) != 7 {
		t.Fatalf("rules = %+v err = %v", rules, err)
	}
}

// mcpTool is a remote MCP tool, named "server__tool" to rules.
type mcpTool struct{}

func (mcpTool) Spec() tools.Spec {
	spec := recoveryToolSpec("mcp_github_create_issue", tools.EffectMutation)
	spec.Namespace, spec.Category = "mcp.github", tools.CategoryWeb
	return spec
}

func (mcpTool) Execute(context.Context, tools.Call) (tools.Result, error) {
	return tools.Result{Content: "created"}, nil
}

func (mcpTool) PermissionSubject(tools.Call) permission.Subject {
	return permission.Subject{Kind: permission.KindName, Value: "github__create_issue"}
}

func TestAddedRuleForAnMCPToolNamesThatTool(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	app.SetTools(tools.NewRegistry(append(tools.CoreExecutors(db), mcpTool{})...))
	session := permissionSession(t, db, "session_mcp", dir, core.PermissionModeDefault, "")
	rule, err := app.AddPermissionRule(context.Background(), session.ID, core.PermissionRuleRequest{Tool: "mcp_github_create_issue", Effect: permission.Allow, Scope: permission.ScopeSession})
	if err != nil || rule.String() != "mcp: github__create_issue" {
		t.Fatalf("rule = %s err = %v, want mcp: github__create_issue", rule.String(), err)
	}
}

func TestRedirectsMeetTheRulesOfTheCall(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_redirect", dir, core.PermissionModeFullAuto, "")
	if got := resultText(executeTool(t, app, session.ID, "web_fetch", `{}`)); got != "fetched" {
		t.Fatalf("unruled redirect = %q", got)
	}
	saveRule(t, db, "rule_other", permission.Rule{Tool: "web_fetch", Pattern: "other.example", Effect: permission.Ask, SessionID: session.ID})
	if got := resultText(executeTool(t, app, session.ID, "web_fetch", `{}`)); got != "fetched" {
		t.Fatalf("redirect under an unrelated rule = %q", got)
	}
	saveRule(t, db, "rule_evil", permission.Rule{Tool: "web_fetch", Pattern: "evil.example", Effect: permission.Deny, SessionID: session.ID})
	if got := resultText(executeTool(t, app, session.ID, "web_fetch", `{}`)); !strings.Contains(got, "web_fetch: evil.example") {
		t.Fatalf("denied redirect = %q", got)
	}
}

func TestHTTPRequestsRequireApprovalAndRespectDomainDenials(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	app.SetTools(tools.NewRegistry(webtools.NewRequestTool()))
	manual := permissionSession(t, db, "session_http_manual", dir, core.PermissionModeDefault, "")
	auto := permissionSession(t, db, "session_http_auto", dir, core.PermissionModeFullAuto, "")
	args := `{"url":"https://api.example.com/users?token=query-secret","method":"POST","headers":{"X-Agent-Key":"header-secret"},"body":"body-secret"}`
	pending := executeTool(t, app, manual.ID, "http_request", args)
	if pending.Approval == nil {
		t.Fatal("HTTP API action ran without approval")
	}
	preview, err := json.Marshal(pending.Approval)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(preview), "secret") {
		t.Fatalf("approval leaked credentials: %s", preview)
	}
	saveRule(t, db, "rule_http_deny", permission.Rule{Tool: "http_request", Pattern: "api.example.com", Effect: permission.Deny, SessionID: auto.ID})
	if got := resultText(executeTool(t, app, auto.ID, "http_request", args)); got != "Blocked by rule http_request: api.example.com" {
		t.Fatalf("denied request = %q", got)
	}
	// Full-auto executes the tool, which still enforces its public-address guard.
	result := executeTool(t, app, auto.ID, "http_request", `{"url":"https://127.0.0.1/"}`)
	if result.Approval != nil || !strings.Contains(resultText(result), "private or reserved") {
		t.Fatalf("full-auto request = %+v", result)
	}
}

func TestAskRuleAsksBeforeAToolThatAsksOnItsOwn(t *testing.T) {
	t.Parallel()
	app, db, bash, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_ask_bash", dir, core.PermissionModeFullAuto, "")
	saveRule(t, db, "rule_ask", permission.Rule{Tool: "bash", Pattern: "git push:*", Effect: permission.Ask, SessionID: session.ID})

	pending := executeTool(t, app, session.ID, "bash", `{"command":"git push"}`)
	if pending.Approval == nil || pending.Approval.Description != "git push\nAsked by rule bash: git push:*." || pending.Approval.Suggestion != nil || len(bash.ran) != 0 {
		t.Fatalf("result = %+v ran = %v", pending, bash.ran)
	}
}

func TestGrepDoesNotFollowALinkToADeniedFile(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_link", dir, core.PermissionModeFullAuto, "")
	saveRule(t, db, "rule_secret", permission.Rule{Tool: "read", Pattern: filepath.Join(dir, "secret") + "/**", Effect: permission.Deny, SessionID: session.ID})
	if err := os.MkdirAll(filepath.Join(dir, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "secret", "key.txt"), filepath.Join(dir, "public", "key.txt")); err != nil {
		t.Fatal(err)
	}

	if got := resultText(executeTool(t, app, session.ID, "grep", `{"pattern":"hunter2","path":"public"}`)); strings.Contains(got, "hunter2") {
		t.Fatalf("grep read through the link: %q", got)
	}
}

func TestSearchesLeaveOutWhatRulesGuardInsteadOfFailing(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	session := permissionSession(t, db, "session_search_rules", dir, core.PermissionModeFullAuto, "")
	saveRule(t, db, "rule_secret", permission.Rule{Tool: "read", Pattern: filepath.Join(dir, "secret") + "/**", Effect: permission.Deny, SessionID: session.ID})

	got := resultText(executeTool(t, app, session.ID, "grep", `{"pattern":"hunter2|public"}`))
	if strings.Contains(got, "hunter2") || !strings.Contains(got, "notes.txt") || !strings.Contains(got, "left out") {
		t.Fatalf("grep of the project = %q", got)
	}
	if got := resultText(executeTool(t, app, session.ID, "ls", `{}`)); strings.Contains(got, "secret") || !strings.Contains(got, "notes.txt") {
		t.Fatalf("ls of the project = %q", got)
	}
	if got := resultText(executeTool(t, app, session.ID, "glob", `{"pattern":"**/*.txt","path":"secret"}`)); !strings.HasPrefix(got, "Blocked by rule") {
		t.Fatalf("glob inside the denied directory = %q", got)
	}
}

// scopedStore fails the test on session-wide reads of messages or approvals.
type scopedStore struct {
	*store.SQLiteStore
	t *testing.T
}

func (s scopedStore) ListMessages(ctx context.Context, sessionID string, limit int) ([]transcript.Message, error) {
	s.t.Errorf("session-wide ListMessages(%s)", sessionID)
	return s.SQLiteStore.ListMessages(ctx, sessionID, limit)
}

func (s scopedStore) ListMessagesAfter(ctx context.Context, sessionID string, afterSeq int64, limit int) ([]transcript.Message, error) {
	s.t.Errorf("session-wide ListMessagesAfter(%s)", sessionID)
	return s.SQLiteStore.ListMessagesAfter(ctx, sessionID, afterSeq, limit)
}

func (s scopedStore) ListApprovals(ctx context.Context, sessionID string, state core.ApprovalState) ([]core.Approval, error) {
	s.t.Errorf("session-wide ListApprovals(%s)", sessionID)
	return s.SQLiteStore.ListApprovals(ctx, sessionID, state)
}

func TestAGrantRunsTheCallOnceAndReadsOnlyItsRun(t *testing.T) {
	t.Parallel()
	_, db, _, dir := permissionCore(t, core.Config{})
	app := core.New(core.Config{Store: scopedStore{SQLiteStore: db, t: t}})
	bash := &commandTool{}
	app.SetTools(tools.NewRegistry(bash))
	session := permissionSession(t, db, "session_grant", dir, core.PermissionModeDefault, "")
	input := core.ExecuteToolInput{SessionID: session.ID, ToolName: "bash", ToolCallID: "call_grant", Args: json.RawMessage(`{"command":"make deploy"}`)}

	pending, err := app.ExecuteTool(context.Background(), input)
	if err != nil || pending.Approval == nil || pending.Approval.Description != "make deploy" || len(bash.ran) != 0 {
		t.Fatalf("pending = %+v, %v, ran %v", pending, err, bash.ran)
	}
	if _, err := app.ResolveApproval(context.Background(), pending.Approval.ID, core.ApprovalResolveRequest{Approved: true}); err != nil {
		t.Fatal(err)
	}
	if len(bash.ran) != 1 {
		t.Fatalf("after the grant ran = %v", bash.ran)
	}
	again, err := app.ExecuteTool(context.Background(), input)
	if err != nil || again.Approval == nil || len(bash.ran) != 1 {
		t.Fatalf("a used grant ran the call again: %+v, %v, ran %v", again, err, bash.ran)
	}
}

func TestMemoryReadsWithoutAskingAndAsksToChange(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	memories := memory.New(db, nil)
	app.SetTools(tools.NewRegistry(memory.NewTool(memories)))
	session := permissionSession(t, db, "session_memory", dir, core.PermissionModeDefault, "")
	entry, err := memories.Create(context.Background(), memory.Entry{Description: "how tests run", Content: "Run go test ./... before every commit."})
	if err != nil {
		t.Fatal(err)
	}
	for action, args := range map[string]string{
		"list":   `{"action":"list"}`,
		"read":   `{"action":"read","id":"` + entry.ID + `"}`,
		"search": `{"action":"search","query":"commit"}`,
	} {
		result := executeTool(t, app, session.ID, "memory", args)
		if result.Approval != nil || !strings.Contains(resultText(result), entry.ID) {
			t.Fatalf("%s = %+v", action, result)
		}
	}
	if got := resultText(executeTool(t, app, session.ID, "memory", `{"action":"read","id":"`+entry.ID+`"}`)); !strings.Contains(got, "Run go test ./... before every commit.") {
		t.Fatalf("read = %q", got)
	}
	added := executeTool(t, app, session.ID, "memory", `{"action":"add","scope":"global","content":"likes tea"}`)
	if added.Approval == nil || added.Approval.Description != "Add Matrixclaw memory" {
		t.Fatalf("add = %+v", added)
	}
}

func TestReadingWhereSecretsLiveAsksFirst(t *testing.T) {
	app, db, _, dir := permissionCore(t, core.Config{})
	t.Setenv("HOME", dir)
	key := filepath.Join(dir, ".ssh", "id_ed25519")
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	session := permissionSession(t, db, "session_secrets", dir, core.PermissionModeAcceptEdits, "")
	for _, call := range []struct{ tool, args string }{
		{"read", `{"file_path":".ssh/id_ed25519"}`},
		{"grep", `{"pattern":"KEY","path":".ssh"}`},
	} {
		pending := executeTool(t, app, session.ID, call.tool, call.args)
		if pending.Approval == nil || pending.ToolResultMessage != nil || !strings.Contains(pending.Approval.Description, "may hold secrets") {
			t.Fatalf("%s: result = %+v, want an approval request", call.tool, pending)
		}
	}
	if got := resultText(executeTool(t, app, session.ID, "read", `{"file_path":"notes.txt"}`)); !strings.Contains(got, "public notes") {
		t.Fatalf("ordinary read = %q", got)
	}

	saveRule(t, db, "rule_ssh", permission.Rule{Tool: "read", Pattern: filepath.Join(dir, ".ssh") + "/**", Effect: permission.Allow, SessionID: session.ID})
	if got := resultText(executeTool(t, app, session.ID, "read", `{"file_path":".ssh/id_ed25519"}`)); !strings.Contains(got, "PRIVATE KEY") {
		t.Fatalf("read under an allow rule = %q", got)
	}
	unattended := permissionSession(t, db, "session_secrets_auto", dir, core.PermissionModeFullAuto, "")
	if got := resultText(executeTool(t, app, unattended.ID, "read", `{"file_path":".ssh/id_ed25519"}`)); !strings.Contains(got, "PRIVATE KEY") {
		t.Fatalf("full_auto read = %q", got)
	}
}
