package controlplane

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/core"
)

func traceDaemon(t *testing.T) *fakeDaemon {
	start := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	cost := 0.0042
	trace := core.RunTrace{
		Run:    core.Run{ID: "r2", SessionID: "s1", Status: core.RunStatusCompleted, StopReason: "budget_exhausted", StartedAt: start},
		Totals: core.UsageTotals{Steps: 2, CostUSD: cost, UnpricedSteps: 1},
		Steps: []core.TraceStep{
			{RunStep: core.RunStep{Step: 1, Model: "gpt-5.4-mini", ProviderID: "openai", PromptTokens: 12_000, OutputTokens: 300, CostUSD: &cost, StopReason: "tool_use", LatencyMillis: 2100, Retries: 1, RetryReason: "rate_limit"},
				StartedAt: start.Add(time.Second), Reply: "Reading the files.",
				Calls: []core.TraceCall{{ID: "c1", Name: "read", Status: "success", DurationMillis: 12, Input: `{"path":"a.go"}`, Result: "package a"}, {ID: "c2", Name: "bash", Status: "error", DurationMillis: 2300}}},
			{RunStep: core.RunStep{Step: 2, Model: "gpt-5.4-mini", StopReason: "end_turn", LatencyMillis: 900}, StartedAt: start.Add(time.Minute)},
		},
		Notes:     []core.TraceNote{{At: start.Add(30 * time.Second), Text: "You repeated the same call 3 times.", Visible: true}},
		Subagents: []core.TraceSubagent{{TaskID: "task_1", AgentName: "explore", Status: core.TaskStatusCompleted, ChildRunID: "r_child", CostUSD: 0.03}},
	}
	return newFakeDaemon(t).
		on("GET /v1/sessions/{id}/usage", func(*http.Request) any {
			return core.UsageResponse{Usage: core.UsageReport{Records: []core.UsageRecord{
				{SessionID: "s1", RunID: "r1", UsageTotals: core.UsageTotals{Steps: 3}},
				{SessionID: "s_child", RunID: "r_child", UsageTotals: core.UsageTotals{Steps: 1}},
				{SessionID: "s1", RunID: "r2", UsageTotals: core.UsageTotals{Steps: 2}},
			}}}
		}).
		on("GET /v1/runs/{id}/trace", func(r *http.Request) any {
			if r.PathValue("id") != "r2" {
				return core.ErrNotFound
			}
			return core.RunTraceResponse{Trace: trace}
		})
}

func TestTraceShowsTheLatestRunsStepsNotesAndSubagentsInOrder(t *testing.T) {
	picker := screenOf[PickerData](t, traceDaemon(t).run("/trace"))

	var lines []string
	for _, item := range picker.Items {
		lines = append(lines, item.Title+" | "+item.Info)
	}
	want := []string{
		"Step 1 · gpt-5.4-mini | 2.1s · 12k in / 300 out · $0.0042 · 1 retry (rate_limit) · read ✓ 12ms · bash ✗ 2.3s",
		"Note | You repeated the same call 3 times.",
		"Step 2 · gpt-5.4-mini | 900ms · 0 in / 0 out · price unknown · end_turn",
		"Subagent explore | completed · $0.03",
		"Earlier runs | ",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("trace items:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(picker.Meta, "completed (budget_exhausted) · 2 steps · $0.0042, plus 1 step whose price is unknown") {
		t.Fatalf("meta = %q", picker.Meta)
	}
	if picker.Items[3].Command != traceRun.command("r_child") {
		t.Fatalf("subagent opens %q", picker.Items[3].Command)
	}
}

func TestTraceStepShowsItsCallsWithInputAndResult(t *testing.T) {
	info := screenOf[InfoData](t, traceDaemon(t).run(traceStep.command("r2", "1")))

	for _, want := range []string{"Started: +1.0s into the run, took 2.1s", "Retries: 1 retry (rate_limit)", "Reply\nReading the files.", "read ✓ 12ms\n  {\"path\":\"a.go\"}\n  → package a", "bash ✗ 2.3s"} {
		if !strings.Contains(info.Text, want) {
			t.Errorf("step text lacks %q:\n%s", want, info.Text)
		}
	}
}

func TestTraceRunsListsOnlyTheSessionsOwnRunsNewestFirst(t *testing.T) {
	picker := screenOf[PickerData](t, traceDaemon(t).run("/trace runs"))

	if len(picker.Items) != 2 || picker.Items[0].ID != "r2" || picker.Items[1].ID != "r1" {
		t.Fatalf("runs = %+v", picker.Items)
	}
}
