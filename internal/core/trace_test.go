package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
)

func TestARunsTracePutsEachCallOnTheStepThatMadeIt(t *testing.T) {
	t.Parallel()
	app, db, cleanup := newCrashRecoveryCore(t)
	defer cleanup()
	app.SetTools(tools.NewRegistry(
		funcTool{spec: recoveryToolSpec("slow_read", tools.EffectReadOnly), fn: func(context.Context, tools.Call) (tools.Result, error) {
			time.Sleep(15 * time.Millisecond)
			return tools.Result{Content: "contents"}, nil
		}},
		funcTool{spec: recoveryToolSpec("broken", tools.EffectReadOnly), fn: func(context.Context, tools.Call) (tools.Result, error) {
			return tools.Result{Content: "no such file", Status: tools.ResultStatusError}, nil
		}},
	))
	turn := 0
	usage := providers.Usage{PromptTokens: 1000, OutputTokens: 10}
	app.SetSessionLLMs(recoveryLLMs{price: &providers.ModelPrice{Rates: providers.Rates{Input: 1, Output: 1}}, runtime: generationRuntimeFunc(func(context.Context, providers.Request) (providers.Response, error) {
		turn++
		switch turn {
		case 1:
			return providers.Response{Text: "Reading.", Model: "test-model", Usage: usage, ToolCalls: []providers.ToolCall{
				{ID: "c1", Name: "slow_read", Arguments: []byte(`{}`)}, {ID: "c2", Name: "broken", Arguments: []byte(`{}`)},
			}}, nil
		case 2:
			return providers.Response{Model: "test-model", Usage: usage, ToolCalls: []providers.ToolCall{{ID: "c3", Name: "slow_read", Arguments: []byte(`{"again":true}`)}}}, nil
		default:
			return providers.Response{Text: "Done.", Model: "test-model", Usage: usage}, nil
		}
	})})
	_, run := saveCrashRecoveryRun(t, db, "trace", core.RunStatusAccepted, false)
	if err := app.ExecuteRun(context.Background(), run.ID); err != nil {
		t.Fatal(err)
	}

	trace, err := app.RunTrace(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}

	if trace.Run.Status != core.RunStatusCompleted || len(trace.Steps) != 3 || trace.Totals.Steps != 3 || !near(trace.Totals.CostUSD, 3*1010/1e6) {
		t.Fatalf("trace = %+v", trace)
	}
	first, second, last := trace.Steps[0], trace.Steps[1], trace.Steps[2]
	if first.Reply != "Reading." || len(first.Calls) != 2 || first.Calls[0].Name != "slow_read" || first.Calls[0].Status != "success" ||
		first.Calls[0].DurationMillis < 15 || first.Calls[1].Status != "error" || first.Calls[1].Result != "no such file" {
		t.Fatalf("first step = %+v", first)
	}
	if len(second.Calls) != 1 || second.Calls[0].ID != "c3" || len(last.Calls) != 0 || last.Reply != "Done." {
		t.Fatalf("second = %+v, last = %+v", second, last)
	}
	if len(trace.Notes) != 0 {
		t.Fatalf("notes = %+v, want none: the context note is not a note on the run", trace.Notes)
	}
	if first.StartedAt.After(first.CreatedAt) || first.CostUSD == nil {
		t.Fatalf("first step timing or cost = %+v", first.RunStep)
	}
}
