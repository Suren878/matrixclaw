package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/store"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

func createTestRun(t *testing.T, st *store.SQLiteStore, sessionID string, runID string) {
	t.Helper()
	acceptTestRun(t, st, core.Run{ID: runID, SessionID: sessionID, UserMessageID: "msg_" + runID, Status: core.RunStatusCompleted, StartedAt: testEpoch, UpdatedAt: testEpoch})
}

func acceptTestRun(t *testing.T, st *store.SQLiteStore, run core.Run) {
	t.Helper()
	user := transcript.Message{ID: run.UserMessageID, SessionID: run.SessionID, RunID: run.ID, Role: transcript.MessageRoleUser, CreatedAt: run.StartedAt, UpdatedAt: run.StartedAt}
	if err := st.AcceptMessage(context.Background(), user, run); err != nil {
		t.Fatal(err)
	}
}

func TestRunStepsAreNumberedAndKeepTheirCostAndTraceFacts(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	createTestSession(t, st, "s1")
	createTestRun(t, st, "s1", "r1")
	cost, savings := 0.0123, 0.004
	for _, step := range []core.RunStep{
		{RunID: "r1", Model: "m-a", Provider: "p", ProviderID: "pid", PromptTokens: 100, CacheReadTokens: 80, CacheWriteTokens: 10, OutputTokens: 5,
			CostUSD: &cost, CacheSavingsUSD: &savings, StopReason: "tool_use", ToolCalls: 2, LatencyMillis: 900, MessageID: "msg_1", Retries: 2, RetryReason: "rate_limit", CreatedAt: testEpoch},
		{RunID: "r1", Model: "m-b", Provider: "p", PromptTokens: 120, OutputTokens: 7, StopReason: "end_turn", CreatedAt: testEpoch.Add(time.Second)},
	} {
		if err := st.SaveRunStep(ctx, step); err != nil {
			t.Fatal(err)
		}
	}

	steps, err := st.ListRunSteps(ctx, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[0].Step != 1 || steps[0].ToolCalls != 2 || steps[0].LatencyMillis != 900 || steps[0].CacheWriteTokens != 10 ||
		steps[0].ProviderID != "pid" || steps[0].CostUSD == nil || *steps[0].CostUSD != cost || *steps[0].CacheSavingsUSD != savings ||
		steps[0].MessageID != "msg_1" || steps[0].Retries != 2 || steps[0].RetryReason != "rate_limit" ||
		steps[1].Step != 2 || steps[1].CostUSD != nil || steps[1].CacheSavingsUSD != nil || !steps[1].CreatedAt.Equal(testEpoch.Add(time.Second)) {
		t.Fatalf("steps=%+v", steps)
	}
}

func TestUsageStepsCoverASessionWithItsSubagentsAndASince(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	createTestSession(t, st, "parent")
	createTestSession(t, st, "other")
	for _, child := range []core.Session{
		{ID: "child", ParentSessionID: "parent"},
		{ID: "grandchild", ParentSessionID: "child"},
	} {
		child.Title, child.Kind, child.Status, child.CreatedAt, child.UpdatedAt = child.ID, core.SessionKindAssistant, core.SessionStatusActive, testEpoch, testEpoch
		if err := st.CreateSession(ctx, child); err != nil {
			t.Fatal(err)
		}
	}
	price := func(v float64) *float64 { return &v }
	for i, row := range []struct {
		session string
		cost    *float64
	}{{"parent", price(1)}, {"child", price(0.5)}, {"grandchild", price(0.25)}, {"parent", nil}, {"other", price(8)}} {
		runID := fmt.Sprintf("r%d", i)
		createTestRun(t, st, row.session, runID)
		if err := st.SaveRunStep(ctx, core.RunStep{RunID: runID, Model: "m", PromptTokens: 10, CostUSD: row.cost, CreatedAt: testEpoch.Add(time.Duration(i) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}

	tree, err := st.ListUsageSteps(ctx, core.UsageFilter{SessionID: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 4 || tree[0].SessionID != "parent" || tree[2].SessionID != "grandchild" || tree[3].CostUSD != nil {
		t.Fatalf("tree steps = %+v", tree)
	}
	for _, tc := range []struct {
		filter core.UsageFilter
		want   float64
	}{
		{core.UsageFilter{SessionID: "parent"}, 1.75},
		{core.UsageFilter{SessionID: "child"}, 0.75},
		{core.UsageFilter{Since: testEpoch.Add(2 * time.Hour)}, 8.25},
		{core.UsageFilter{SessionID: "parent", Since: testEpoch.Add(time.Hour)}, 0.75},
	} {
		if got, err := st.SpentUSD(ctx, tc.filter); err != nil || got != tc.want {
			t.Errorf("spent %+v = %v, %v; want %v", tc.filter, got, err, tc.want)
		}
	}
}
