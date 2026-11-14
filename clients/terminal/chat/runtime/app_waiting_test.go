package runtime

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Suren878/matrixclaw/clients/terminal/chat/readmodel"
	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/daemonclient"
)

func TestRunWaitingForBackgroundTasksKeepsTheSessionBusy(t *testing.T) {
	m := newApp(context.Background(), nil)
	run := core.Run{ID: "run_1", SessionID: "session_1", Status: core.RunStatusWaitingEvents}
	m.read = readmodel.New(core.ClientSnapshot{SessionID: "session_1", Run: &run})

	if !runIsActive(&run) {
		t.Fatal("a run waiting for background tasks is not active")
	}
	if got := m.workingStatusPhase(); got != "Waiting for background tasks" {
		t.Fatalf("phase = %q", got)
	}
}

func TestTheWorkingLineShowsWhatTheStreamingModelDoes(t *testing.T) {
	m := newApp(context.Background(), nil)
	run := core.Run{ID: "run_1", SessionID: "session_1", Status: core.RunStatusRunning}
	m.read = readmodel.New(core.ClientSnapshot{SessionID: "session_1", Run: &run})
	for _, step := range []struct {
		activity core.RunActivity
		want     string
	}{
		{core.RunActivity{RunID: "run_1", Activity: "thinking", Reasoning: "Need the file.\nRead main.go first."}, "Thinking: Read main.go first."},
		{core.RunActivity{RunID: "run_1", Activity: "calling_tool", ToolName: "web_search"}, "Preparing Search Web"},
		{core.RunActivity{RunID: "run_1"}, "Waiting for model"},
	} {
		payload, err := json.Marshal(step.activity)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.read.Apply(daemonclient.LiveEvent{Type: core.EventRunActivity, SessionID: "session_1", Payload: payload}); err != nil {
			t.Fatal(err)
		}
		if got := m.workingStatusPhase(); got != step.want {
			t.Fatalf("after %+v: phase = %q, want %q", step.activity, got, step.want)
		}
	}
}
