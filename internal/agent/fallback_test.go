package agent_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/agent/agenttest"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// namedModel is a scripted model that stamps its replies with provider and model.
type namedModel struct {
	*agenttest.ScriptedModel
	provider, model string
}

func (m namedModel) Identity() (string, string) { return m.provider, m.model }

func failing(err error) agenttest.Turn { return agenttest.Turn{Err: err} }

// by stamps turn with the model that answered it, as adapters do.
func by(model string, turn agenttest.Turn) agenttest.Turn {
	turn.Response.Model = model
	return turn
}

var expiredKey = providers.NewAPIError("anthropic", 401, "authentication_error", "invalid x-api-key", nil)

func fallbackTask(f *agenttest.Fixture, primary agent.Model, fallbacks ...agent.Model) agent.Task {
	task := f.Task(primary)
	for i, model := range fallbacks {
		task.Fallbacks = append(task.Fallbacks, agent.Fallback{Model: model, Label: []string{"OpenAI, model gpt-5.4-mini", "Z.AI, model glm-5"}[i]})
	}
	return task
}

func TestARunWhoseModelIsRefusedContinuesOnTheFallback(t *testing.T) {
	f := agenttest.NewFixture()
	f.Tools.Funcs["read"] = func(tools.Call) tools.Result { return tools.Result{Content: "a.go"} }
	primary := namedModel{agenttest.NewScriptedModel(by("claude-opus-5-5", calls(call("c1", "read"))), failing(expiredKey)), "anthropic-compatible", "claude-opus-5-5"}
	fallback := namedModel{agenttest.NewScriptedModel(by("gpt-5.4-mini", text("Done on the fallback."))), "openai-compatible", "gpt-5.4-mini"}

	outcome := runTask(t, f, fallbackTask(f, primary, fallback))

	if outcome.Status != agent.StatusCompleted || len(fallback.Requests()) != 1 {
		t.Fatalf("outcome = %+v, fallback requests = %d", outcome, len(fallback.Requests()))
	}
	var note string
	for _, message := range f.Journal.Messages {
		if message.Origin == transcript.OriginEngine {
			note = message.Content
		}
	}
	if !strings.Contains(note, "claude-opus-5-5 failed") || !strings.Contains(note, "continues on OpenAI, model gpt-5.4-mini") {
		t.Fatalf("note = %q", note)
	}
	var stops []string
	for _, step := range f.Journal.Steps {
		stops = append(stops, step.Model+":"+step.StopReason)
	}
	if strings.Join(stops, ",") != "claude-opus-5-5:tool_use,claude-opus-5-5:fallback,gpt-5.4-mini:end_turn" {
		t.Fatalf("run steps = %v", stops)
	}
}

func TestTheFallbackIsNotSentTheFailedModelsSignedReasoning(t *testing.T) {
	f := agenttest.NewFixture()
	f.Tools.Funcs["read"] = func(tools.Call) tools.Result { return tools.Result{Content: "a.go"} }
	signed := calls(call("c1", "read"))
	signed.Response.Reasoning = []providers.ReasoningBlock{{Text: "think", Signature: "sig"}}
	signed.Response.Provider, signed.Response.Model = "anthropic-compatible", "claude-opus-5-5"
	primary := namedModel{agenttest.NewScriptedModel(signed, failing(expiredKey)), "anthropic-compatible", "claude-opus-5-5"}
	fallback := namedModel{agenttest.NewScriptedModel(text("Done.")), "anthropic-compatible", "claude-sonnet-5-5"}

	runTask(t, f, fallbackTask(f, primary, fallback))

	if signedSent := primary.Requests()[1]; !hasReasoning(signedSent) {
		t.Fatal("the model that signed the reasoning was not sent it back")
	}
	if hasReasoning(fallback.Requests()[0]) {
		t.Fatal("the fallback was sent another model's signed reasoning")
	}
}

func hasReasoning(request providers.Request) bool {
	for _, message := range request.Messages {
		if len(message.Reasoning) > 0 {
			return true
		}
	}
	return false
}

func TestFallbacksAreTriedInOrderAndTheRunFailsWhenTheyAreUsedUp(t *testing.T) {
	f := agenttest.NewFixture()
	quota := providers.NewAPIError("openai", 429, "insufficient_quota", "You exceeded your current quota", nil)
	primary := namedModel{agenttest.NewScriptedModel(failing(expiredKey)), "anthropic-compatible", "claude-opus-5-5"}
	first := namedModel{agenttest.NewScriptedModel(failing(quota)), "openai-compatible", "gpt-5.4-mini"}
	second := namedModel{agenttest.NewScriptedModel(failing(expiredKey)), "openai-compatible", "glm-5"}

	outcome := runTask(t, f, fallbackTask(f, primary, first, second))

	if outcome.Status != agent.StatusFailed || !errors.Is(outcome.Err, expiredKey) || len(first.Requests()) != 1 || len(second.Requests()) != 1 {
		t.Fatalf("outcome = %+v, requests = %d, %d", outcome, len(first.Requests()), len(second.Requests()))
	}
}

func TestARequestTheProviderRejectsDoesNotFallBack(t *testing.T) {
	f := agenttest.NewFixture()
	invalid := providers.NewAPIError("anthropic", 400, "invalid_request_error", "messages: roles must alternate", nil)
	primary := namedModel{agenttest.NewScriptedModel(failing(invalid)), "anthropic-compatible", "claude-opus-5-5"}
	fallback := namedModel{agenttest.NewScriptedModel(text("Done.")), "openai-compatible", "gpt-5.4-mini"}

	outcome := runTask(t, f, fallbackTask(f, primary, fallback))

	if outcome.Status != agent.StatusFailed || len(fallback.Requests()) != 0 {
		t.Fatalf("outcome = %+v, fallback requests = %d", outcome, len(fallback.Requests()))
	}
}

func TestAResumedRunStaysOnItsFallback(t *testing.T) {
	f := agenttest.NewFixture()
	primary := namedModel{agenttest.NewScriptedModel(text("Primary.")), "anthropic-compatible", "claude-opus-5-5"}
	fallback := namedModel{agenttest.NewScriptedModel(text("Fallback.")), "openai-compatible", "gpt-5.4-mini"}
	task := fallbackTask(f, primary, fallback)
	task.Resume.Fallbacks = 1

	outcome := runTask(t, f, task)

	if len(primary.Requests()) != 0 || len(fallback.Requests()) != 1 || outcome.RunState.Fallbacks != 1 || outcome.RunState.Carried().Fallbacks != 0 {
		t.Fatalf("requests = %d, %d, state = %+v", len(primary.Requests()), len(fallback.Requests()), outcome.RunState)
	}
}

func TestASummaryTheModelFailsIsWrittenByTheFallback(t *testing.T) {
	f := agenttest.NewFixture()
	f.WithHistory(pastTurn(400_000)...)
	f.Window = 100_000
	primary := namedModel{agenttest.NewScriptedModel(failing(expiredKey)), "anthropic-compatible", "claude-opus-5-5"}
	fallback := namedModel{agenttest.NewScriptedModel(by("gpt-5.4-mini", text("SUMMARY")), by("gpt-5.4-mini", text("Done on the fallback."))), "openai-compatible", "gpt-5.4-mini"}

	outcome := runTask(t, f, fallbackTask(f, primary, fallback))

	if outcome.Status != agent.StatusCompleted || len(primary.Requests()) != 1 || len(fallback.Requests()) != 2 || !isSummaryRequest(fallback.Requests()[0]) {
		t.Fatalf("outcome = %+v, requests = %d, %d", outcome, len(primary.Requests()), len(fallback.Requests()))
	}
	if marks := boundaries(f.Journal.Messages); len(marks) != 1 || marks[0].Compaction.Summary != "SUMMARY" {
		t.Fatalf("boundaries = %+v", marks)
	}
	var stops []string
	for _, step := range f.Journal.Steps {
		stops = append(stops, fmt.Sprintf("%s:%s:%d", step.Model, step.StopReason, step.Fallback))
	}
	if strings.Join(stops, ",") != "claude-opus-5-5:fallback:0,gpt-5.4-mini:compact:1,gpt-5.4-mini:end_turn:1" {
		t.Fatalf("run steps = %v", stops)
	}
}

func TestManualCompactFallsBackWhenTheModelFails(t *testing.T) {
	f := agenttest.NewFixture()
	f.WithHistory(pastTurn(1_000)...)
	primary := namedModel{agenttest.NewScriptedModel(failing(expiredKey)), "anthropic-compatible", "claude-opus-5-5"}
	fallback := namedModel{agenttest.NewScriptedModel(text("SUMMARY")), "openai-compatible", "gpt-5.4-mini"}

	boundary, err := f.Engine().Compact(context.Background(), agent.CompactRequest{
		SessionID: agenttest.SessionID,
		Model:     primary,
		Fallbacks: []agent.Fallback{{Model: fallback, Label: "OpenAI, model gpt-5.4-mini"}},
	})

	if err != nil || boundary.Compaction == nil || boundary.Compaction.Summary != "SUMMARY" {
		t.Fatalf("boundary = %+v, err = %v", boundary, err)
	}
}

func TestAFallbackWithoutImageInputIsToldOfTheToolsImage(t *testing.T) {
	f := agenttest.NewFixture()
	f.Tools.Funcs["screenshot"] = func(tools.Call) tools.Result {
		return tools.Result{Content: "Taken.", Images: []transcript.ImagePart{{MIMEType: "image/png", DataBase64: "cG5n"}}}
	}
	primary := visionModel{agenttest.NewScriptedModel(calls(call("c1", "screenshot")), failing(expiredKey))}
	fallback := agenttest.NewScriptedModel(text("Done."))

	runTask(t, f, fallbackTask(f, primary, fallback))

	result, ok := toolResultOf(fallback.Requests()[0], "c1")
	if !ok || len(result.Images) != 0 || !strings.Contains(result.Content, "does not support image input") {
		t.Fatalf("tool result sent to the fallback = %+v", result)
	}
}

func TestToolsLoadedEarlierReachAFallbackThatTakesTools(t *testing.T) {
	f := agenttest.NewFixture()
	f.Tools.Funcs["mcp_docs_search"] = func(tools.Call) tools.Result { return tools.Result{Content: "found"} }
	f.Tools.Funcs["tool_search"] = func(tools.Call) tools.Result { return tools.Result{Content: "Loaded."} }
	f.Tools.Deferred = map[string]bool{"mcp_docs_search": true}
	f.WithHistory(
		transcript.Message{ID: "load_call", SessionID: agenttest.SessionID, RunID: "run_0", Role: transcript.MessageRoleAssistant, Parts: []transcript.MessagePart{{Kind: transcript.MessagePartKindToolCall, ToolCall: &transcript.ToolCallPart{ID: "load", Name: "tool_search", Input: `{"names":["mcp_docs_search"]}`, Finished: true}}}},
		transcript.Message{ID: "load_result", SessionID: agenttest.SessionID, RunID: "run_0", Role: transcript.MessageRoleTool, Parts: []transcript.MessagePart{{Kind: transcript.MessagePartKindToolResult, ToolResult: &transcript.ToolResultPart{ToolCallID: "load", Name: "tool_search", Content: "Loaded.", Load: []string{"mcp_docs_search"}}}}},
	)
	primary := toollessModel{agenttest.NewScriptedModel(failing(expiredKey))}
	fallback := agenttest.NewScriptedModel(text("Done."))

	runTask(t, f, fallbackTask(f, primary, fallback))

	var names []string
	for _, tool := range fallback.Requests()[0].Tools {
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "mcp_docs_search") {
		t.Fatalf("fallback tools = %v, want the tool loaded before", names)
	}
}
