package core_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

func pricedLLMs(price providers.Rates, usage providers.Usage, onRequest func(providers.Request)) recoveryLLMs {
	return recoveryLLMs{
		price: &providers.ModelPrice{Rates: price},
		runtime: generationRuntimeFunc(func(_ context.Context, request providers.Request) (providers.Response, error) {
			if onRequest != nil {
				onRequest(request)
			}
			return providers.Response{Text: "Done.", Provider: "recovery-test", Model: "test-model", Usage: usage}, nil
		}),
	}
}

func TestAStepKeepsThePriceItWasRecordedAtAndUsageSumsTheCost(t *testing.T) {
	t.Parallel()
	db, cleanup := newCrashRecoveryStore(t)
	defer cleanup()
	app := core.New(core.Config{Store: db, RunStarter: &recordingRunStarter{}})
	usage := providers.Usage{PromptTokens: 1_000_000, CacheReadTokens: 800_000, OutputTokens: 100_000}
	app.SetSessionLLMs(pricedLLMs(providers.Rates{Input: 2, CachedInput: 0.2, CacheWrite: 2, Output: 10}, usage, nil))
	session, first := saveCrashRecoveryRun(t, db, "priced", core.RunStatusAccepted, false)
	if err := app.ExecuteRun(context.Background(), first.ID); err != nil {
		t.Fatal(err)
	}

	// The price doubles; the first step keeps the price it was recorded at.
	app.SetSessionLLMs(pricedLLMs(providers.Rates{Input: 4, CachedInput: 0.4, CacheWrite: 4, Output: 20}, usage, nil))
	second, err := app.AcceptRun(context.Background(), core.HandleMessageInput{SessionID: session.ID, Text: "again"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.ExecuteRun(context.Background(), second.Run.ID); err != nil {
		t.Fatal(err)
	}

	report, err := app.Usage(context.Background(), core.UsageFilter{SessionID: session.ID})
	if err != nil {
		t.Fatal(err)
	}
	// 200k uncached at 2 + 800k cached at 0.2 + 100k out at 10, then twice that.
	firstCost, firstSaved := 0.4+0.16+1.0, 800_000*1.8/1e6
	if len(report.Records) != 2 || !near(report.Records[0].CostUSD, firstCost) || !near(report.Records[1].CostUSD, 2*firstCost) {
		t.Fatalf("records = %+v", report.Records)
	}
	if !near(report.Summary.CostUSD, 3*firstCost) || !near(report.Summary.CacheSavingsUSD, 3*firstSaved) || report.Summary.UnpricedSteps != 0 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	if len(report.Models) != 1 || report.Models[0].Provider != "recovery-test" || report.Models[0].Runs != 2 || len(report.Days) != 1 {
		t.Fatalf("models = %+v days = %+v", report.Models, report.Days)
	}
	if !near(report.Spend.SessionSpentUSD, 3*firstCost) || !near(report.Spend.DaySpentUSD, 3*firstCost) || report.Spend.RootSessionID != session.ID {
		t.Fatalf("spend = %+v", report.Spend)
	}
}

func TestAStepOfAModelWithoutAPriceHasAnUnknownCost(t *testing.T) {
	t.Parallel()
	app, db, cleanup := newCrashRecoveryCore(t)
	defer cleanup()
	app.SetSessionLLMs(recoveryLLMs{runtime: generationRuntimeFunc(func(context.Context, providers.Request) (providers.Response, error) {
		return providers.Response{Text: "Done.", Model: "test-model", Usage: providers.Usage{PromptTokens: 10, OutputTokens: 2}}, nil
	})})
	session, run := saveCrashRecoveryRun(t, db, "unpriced", core.RunStatusAccepted, false)
	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}

	report, err := app.Usage(context.Background(), core.UsageFilter{SessionID: session.ID})
	if err != nil {
		t.Fatal(err)
	}
	if report.Summary.CostUSD != 0 || report.Summary.UnpricedSteps != 1 || report.Summary.PromptTokens != 10 {
		t.Fatalf("summary = %+v, want tokens with an unknown cost", report.Summary)
	}
}

func TestSubagentSpendCountsAgainstTheParentsLimitAndStopsItsRun(t *testing.T) {
	t.Parallel()
	app, db, cleanup := newCrashRecoveryCore(t)
	defer cleanup()
	var requests []providers.Request
	app.SetSessionLLMs(pricedLLMs(providers.Rates{Input: 1, Output: 1}, providers.Usage{PromptTokens: 100, OutputTokens: 10}, func(request providers.Request) {
		requests = append(requests, request)
	}))
	parent, run := saveCrashRecoveryRun(t, db, "spend_parent", core.RunStatusAccepted, false)
	ctx := context.Background()
	now := time.Now().UTC()
	child := core.Session{ID: "session_spend_child", Title: "child", Kind: core.SessionKindAssistant, ParentSessionID: parent.ID, Hidden: true, Status: core.SessionStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := db.CreateSession(ctx, child); err != nil {
		t.Fatal(err)
	}
	childRun := core.Run{ID: "run_spend_child", SessionID: child.ID, UserMessageID: "msg_spend_child", Status: core.RunStatusCompleted, StartedAt: now, UpdatedAt: now}
	if err := db.AcceptMessage(ctx, transcript.Message{ID: childRun.UserMessageID, SessionID: child.ID, RunID: childRun.ID, Role: transcript.MessageRoleUser, CreatedAt: now, UpdatedAt: now}, childRun); err != nil {
		t.Fatal(err)
	}
	spent := 1.5
	if err := db.SaveRunStep(ctx, core.RunStep{RunID: childRun.ID, Model: "test-model", PromptTokens: 1000, CostUSD: &spent, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	limit := 1.0
	if _, err := app.UpdateSessionBudget(ctx, parent.ID, core.SessionBudget{SpendUSD: &limit}); err != nil {
		t.Fatal(err)
	}

	if err := app.ExecuteRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}

	stopped, err := db.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.Status != core.RunStatusCompleted || stopped.StopReason != agent.StopBudgetExhausted || len(requests) != 1 || requests[0].ToolChoice != providers.ToolChoiceNone {
		t.Fatalf("run = %s/%s after %d requests, want the final turn at the spend limit", stopped.Status, stopped.StopReason, len(requests))
	}
	messages, err := db.ListMessages(ctx, parent.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var notice string
	for _, message := range messages {
		if message.Origin == transcript.OriginEngine && strings.Contains(message.Content, "spend limit") {
			notice = message.Content
		}
	}
	if !strings.Contains(notice, "$1.50 of its $1.00 spend limit") || !strings.Contains(notice, "/budget spend") {
		t.Fatalf("notice = %q", notice)
	}
	budget, err := app.SessionBudget(ctx, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if budget.Spend.RootSessionID != parent.ID || budget.Spend.SessionLimitUSD != 1 || budget.Spend.SessionSpentUSD < 1.5 {
		t.Fatalf("child's spend = %+v, want the parent's", budget.Spend)
	}
}

func TestTheDailySpendLimitCoversEverySession(t *testing.T) {
	t.Parallel()
	app, db, cleanup := newCrashRecoveryCore(t)
	defer cleanup()
	app.SetSessionLLMs(pricedLLMs(providers.Rates{Input: 1, Output: 1}, providers.Usage{PromptTokens: 100, OutputTokens: 10}, nil))
	app.SetTuning(core.Tuning{Spend: core.SpendLimits{Day: 0.5}})
	_, earlier := saveCrashRecoveryRun(t, db, "day_earlier", core.RunStatusCompleted, false)
	spent := 0.6
	if err := db.SaveRunStep(context.Background(), core.RunStep{RunID: earlier.ID, Model: "test-model", CostUSD: &spent, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	_, run := saveCrashRecoveryRun(t, db, "day_next", core.RunStatusAccepted, false)

	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}

	stopped, err := db.GetRun(context.Background(), run.ID)
	if err != nil || stopped.StopReason != agent.StopBudgetExhausted {
		t.Fatalf("run = %+v, %v; want it stopped at the daily limit", stopped, err)
	}
	report, err := app.Usage(context.Background(), core.UsageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Spend.DayLimitUSD != 0.5 || report.Spend.DaySpentUSD < 0.6 || report.Records != nil || report.Summary.Runs != 2 {
		t.Fatalf("daemon usage = %+v", report)
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
