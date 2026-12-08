package core_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
)

// remoteTool is an MCP server's mutating tool with a large definition.
type remoteTool struct{ id string }

func (r remoteTool) Spec() tools.Spec {
	return tools.Spec{
		ID: r.id, Description: "Change " + r.id + ".\n" + strings.Repeat("Detailed usage notes. ", 400),
		Effect: tools.EffectMutation, Asks: true, Namespace: "mcp.docs", Category: tools.CategoryWeb,
		InputJSONSchema: json.RawMessage(`{"type":"object"}`),
	}
}

func (r remoteTool) Execute(context.Context, tools.Call) (tools.Result, error) {
	return tools.Result{Content: r.id + " ran"}, nil
}

func TestALoadedMCPToolJoinsTheEndOfTheToolListAndAsksLikeAnyOther(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	executors := append(tools.CoreExecutors(nil), core.ToolSearchExecutors(app)...)
	executors = append(executors, remoteTool{"mcp_docs_alpha"}, remoteTool{"mcp_docs_beta"}, remoteTool{"mcp_docs_gamma"})
	app.SetTools(tools.NewRegistry(executors...))
	app.SetTuning(core.Tuning{ToolSearchPercent: 1})
	var offered [][]string
	var search string
	app.SetSessionLLMs(recoveryLLMs{runtime: generationRuntimeFunc(func(_ context.Context, request providers.Request) (providers.Response, error) {
		var names []string
		for _, tool := range request.Tools {
			names = append(names, tool.Name)
			if tool.Name == "tool_search" {
				search = tool.Description
			}
		}
		offered = append(offered, names)
		switch len(offered) {
		case 1:
			return providers.Response{ToolCalls: []providers.ToolCall{{ID: "call-search", Name: "tool_search", Arguments: []byte(`{"query":"beta"}`)}}}, nil
		case 2:
			return providers.Response{ToolCalls: []providers.ToolCall{{ID: "call-beta", Name: "mcp_docs_beta", Arguments: []byte(`{}`)}}}, nil
		}
		return providers.Response{Text: "Done."}, nil
	})})
	session := permissionSession(t, db, "session_defer", dir, core.PermissionModeDefault, "")
	run := acceptRun(t, db, session, "defer")
	ctx := context.Background()

	if err := app.ExecuteRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(offered[0], "mcp_docs_beta") || !slices.Contains(offered[0], "tool_search") || !strings.Contains(search, "- mcp_docs_beta: Change mcp_docs_beta.") {
		t.Fatalf("first request tools = %v, tool_search = %.200q", offered[0], search)
	}
	if want := append(slices.Clone(offered[0]), "mcp_docs_beta"); !slices.Equal(offered[1], want) {
		t.Fatalf("after loading: %v, want the first list with beta appended", offered[1])
	}
	assertRecoveryRunStatus(t, db, run.ID, core.RunStatusWaitingApproval)
	approvals, err := db.ListApprovals(ctx, session.ID, core.ApprovalStatePending)
	if err != nil || len(approvals) != 1 || approvals[0].ToolName != "mcp_docs_beta" {
		t.Fatalf("approvals = %+v, %v", approvals, err)
	}
	if _, err := app.ResolveApproval(ctx, approvals[0].ID, core.ApprovalResolveRequest{Approved: true}); err != nil {
		t.Fatal(err)
	}
	if err := app.ExecuteRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	assertRecoveryRunStatus(t, db, run.ID, core.RunStatusCompleted)
	if !slices.Equal(offered[2], offered[1]) {
		t.Fatalf("resumed run tools = %v, want %v", offered[2], offered[1])
	}

	next := acceptRun(t, db, session, "defer_next")
	if err := app.ExecuteRun(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	if last := offered[len(offered)-1]; !slices.Equal(last, offered[1]) {
		t.Fatalf("next run tools = %v, want the loaded list %v", last, offered[1])
	}
}

func TestMCPToolsWithinTheirShareOfTheWindowAreOfferedWhole(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	app.SetTools(tools.NewRegistry(append(append(tools.CoreExecutors(nil), core.ToolSearchExecutors(app)...), remoteTool{"mcp_docs_alpha"})...))
	var offered []string
	app.SetSessionLLMs(recoveryLLMs{runtime: generationRuntimeFunc(func(_ context.Context, request providers.Request) (providers.Response, error) {
		for _, tool := range request.Tools {
			offered = append(offered, tool.Name)
		}
		return providers.Response{Text: "Done."}, nil
	})})
	run := acceptRun(t, db, permissionSession(t, db, "session_whole", dir, core.PermissionModeDefault, ""), "whole")
	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(offered, "mcp_docs_alpha") || slices.Contains(offered, "tool_search") {
		t.Fatalf("tools = %v", offered)
	}
}

func TestPlanModeBlocksALoadedMCPToolAsItBlocksAnOfferedOne(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	app.SetTools(tools.NewRegistry(append(append(tools.CoreExecutors(nil), core.ToolSearchExecutors(app)...), remoteTool{"mcp_docs_alpha"}, remoteTool{"mcp_docs_beta"})...))
	app.SetTuning(core.Tuning{ToolSearchPercent: 1})
	var results []string
	calls := 0
	app.SetSessionLLMs(recoveryLLMs{runtime: generationRuntimeFunc(func(_ context.Context, request providers.Request) (providers.Response, error) {
		calls++
		if last := request.Messages[len(request.Messages)-1]; last.Role == "tool" {
			results = append(results, last.Content)
		}
		switch calls {
		case 1:
			return providers.Response{ToolCalls: []providers.ToolCall{{ID: "call-load", Name: "tool_search", Arguments: []byte(`{"names":["mcp_docs_alpha"]}`)}}}, nil
		case 2:
			return providers.Response{ToolCalls: []providers.ToolCall{{ID: "call-alpha", Name: "mcp_docs_alpha", Arguments: []byte(`{}`)}}}, nil
		}
		return providers.Response{Text: "Done."}, nil
	})})
	session := permissionSession(t, db, "session_plan_defer", dir, core.PermissionModePlan, "")
	run := acceptRun(t, db, session, "plan_defer")
	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	assertRecoveryRunStatus(t, db, run.ID, core.RunStatusCompleted)
	if len(results) != 2 || !strings.Contains(results[0], "mcp_docs_alpha") || !strings.HasPrefix(results[1], "Plan mode is on") {
		t.Fatalf("results = %q", results)
	}
}

func TestARunWithMCPResourcesIsToldWhenToReadThem(t *testing.T) {
	t.Parallel()
	app, db, _, dir := permissionCore(t, core.Config{})
	app.SetTools(tools.NewRegistry(outputTool{spec: recoveryToolSpec("list_mcp_resources", tools.EffectReadOnly)}))
	var system string
	app.SetSessionLLMs(recoveryLLMs{runtime: generationRuntimeFunc(func(_ context.Context, request providers.Request) (providers.Response, error) {
		system = request.SystemPrompt
		return providers.Response{Text: "Done."}, nil
	})})
	run := acceptRun(t, db, permissionSession(t, db, "session_resources", dir, core.PermissionModeDefault, ""), "resources")

	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(system, "MCP resources:\n- list_mcp_resources lists") {
		t.Fatalf("system prompt lacks the resources guidance:\n%s", system)
	}
}

func TestAChildDefersMCPToolsAndLoadsThemWithToolSearch(t *testing.T) {
	t.Parallel()
	app, db, cleanup := newCrashRecoveryCore(t)
	defer cleanup()
	executors := append(core.AgentToolExecutors(app), core.ToolSearchExecutors(app)...)
	app.SetTools(tools.NewRegistry(append(executors, remoteTool{"mcp_docs_alpha"}, remoteTool{"mcp_docs_beta"})...))
	app.SetTuning(core.Tuning{ToolSearchPercent: 1})
	var mu sync.Mutex
	var child [][]string
	app.SetSessionLLMs(recoveryLLMs{runtime: generationRuntimeFunc(func(_ context.Context, request providers.Request) (providers.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case childTask(request) != "":
			child = append(child, toolNames(request))
			if len(child) == 1 {
				return providers.Response{ToolCalls: []providers.ToolCall{{ID: "child-load", Name: "tool_search", Arguments: []byte(`{"names":["mcp_docs_beta"]}`)}}}, nil
			}
			return providers.Response{Text: "child done"}, nil
		case len(toolResults(request)) == 0:
			return providers.Response{ToolCalls: []providers.ToolCall{{ID: "call-child", Name: "agent", Arguments: []byte(`{"description":"Docs","prompt":"docs task"}`)}}}, nil
		default:
			return providers.Response{Text: "Parent done."}, nil
		}
	})})
	_, run := saveCrashRecoveryRun(t, db, "child_defer", core.RunStatusAccepted, false)
	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(child) != 2 || slices.Contains(child[0], "mcp_docs_beta") || !slices.Contains(child[0], "tool_search") || !slices.Contains(child[1], "mcp_docs_beta") {
		t.Fatalf("child tools per request = %v, want beta deferred, then loaded", child)
	}
}
