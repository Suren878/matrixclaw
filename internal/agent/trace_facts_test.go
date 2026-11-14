package agent_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent/agenttest"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
)

func TestAStepNamesItsReplyAndTheRetriesBeforeIt(t *testing.T) {
	f := agenttest.NewFixture()
	f.Tools.Funcs["slow"] = func(tools.Call) tools.Result {
		time.Sleep(20 * time.Millisecond)
		return tools.Result{Content: "done"}
	}
	model := agenttest.NewScriptedModel(
		agenttest.Turn{Err: &providers.APIError{Status: http.StatusTooManyRequests, Kind: providers.ErrorRateLimit}},
		calls(call("s1", "slow")),
		text("Finished."),
	)

	run(t, f, model)

	steps := f.Journal.Steps
	if len(steps) != 2 || steps[0].Retries != 1 || steps[0].RetryReason != string(providers.ErrorRateLimit) || steps[1].Retries != 0 {
		t.Fatalf("steps = %+v", steps)
	}
	reply, ok := f.Journal.Message(steps[0].MessageID)
	if !ok || len(reply.Parts) == 0 {
		t.Fatalf("step 1 names message %q, not journaled", steps[0].MessageID)
	}
	var duration int64 = -1
	for _, message := range f.Journal.Messages {
		for _, part := range message.Parts {
			if part.ToolResult != nil && part.ToolResult.ToolCallID == "s1" {
				duration = part.ToolResult.DurationMillis
			}
		}
	}
	if duration < 20 {
		t.Fatalf("tool result duration = %d ms, want at least 20", duration)
	}
}
