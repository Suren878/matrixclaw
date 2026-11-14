package agent_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/agent/agenttest"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
)

func TestClientsAreToldTheModelThinksAndWhichToolItCallsBeforeTheReplyEnds(t *testing.T) {
	f := agenttest.NewFixture()
	f.Tools.Funcs["read"] = func(tools.Call) tools.Result { return tools.Result{Content: "a.go"} }
	turn := 0
	model := agenttest.ModelFunc(func(ctx context.Context, _ providers.Request) (providers.Response, error) {
		turn++
		if turn > 1 {
			return providers.Response{Text: "Done."}, nil
		}
		for _, stream := range []func() error{
			func() error { return providers.StreamReasoning(ctx, "Need the file.\nRead ") },
			func() error { return providers.StreamReasoning(ctx, "main.go first.") },
			func() error { return providers.StreamToolCall(ctx, "read") },
		} {
			if err := stream(); err != nil {
				return providers.Response{}, err
			}
		}
		return providers.Response{ToolCalls: []providers.ToolCall{call("c1", "read")}}, nil
	})

	run(t, f, model)

	var seen []string
	for _, event := range f.Sink.Events {
		if event.Kind == agent.EventActivity {
			seen = append(seen, string(event.Activity)+":"+event.ToolName+":"+event.Reasoning)
		}
	}
	if strings.Join(seen, "|") != "thinking::Need the file.\nRead|calling_tool:read:|::" {
		t.Fatalf("activity events = %q", seen)
	}
}
