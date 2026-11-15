package evals_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/daemoncmd"
	"github.com/Suren878/matrixclaw/internal/evals"
	"github.com/Suren878/matrixclaw/internal/sandbox"
	"github.com/Suren878/matrixclaw/internal/setup"
)

// runAsDaemon makes this test binary the matrixclawd the harness starts.
const runAsDaemon = "EVALS_TEST_RUN_DAEMON"

func TestMain(m *testing.M) {
	if os.Getenv(runAsDaemon) == "1" || (len(os.Args) > 1 && os.Args[1] == sandbox.HelperCommand) {
		os.Exit(daemoncmd.RunCLI(context.Background(), os.Stdout, os.Stderr, "matrixclawd", os.Args[1:], nil))
	}
	os.Exit(m.Run())
}

// scriptedModel is an OpenAI-compatible endpoint: a prompt naming hello.txt
// gets a write call, one asking for a helper an agent call that names it,
// and once a tool result is there a reply; any other prompt gets a reply
// that changes nothing.
func scriptedModel(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"scripted"}]}`))
			return
		}
		var body struct {
			Messages json.RawMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		conversation := body.Messages
		delta, finish := `{"content":"Nothing to change here."}`, "stop"
		switch {
		case bytes.Contains(conversation, []byte(`"role":"tool"`)):
			delta = `{"content":"Created hello.txt."}`
		case bytes.Contains(conversation, []byte("Create hello.txt")):
			delta = `{"tool_calls":[{"index":0,"id":"call-write","type":"function","function":{"name":"write","arguments":"{\"file_path\":\"hello.txt\",\"content\":\"hi\\n\"}"}}]}`
			finish = "tool_calls"
		case bytes.Contains(conversation, []byte("Hand the file to a helper")):
			delta = `{"tool_calls":[{"index":0,"id":"call-agent","type":"function","function":{"name":"agent","arguments":"{\"description\":\"Write\",\"prompt\":\"Create hello.txt containing hi.\"}"}}]}`
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":%s,\"finish_reason\":%q}]}\n\n", delta, finish)
		_, _ = fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":10,\"prompt_tokens_details\":{\"cached_tokens\":40}}}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	return server
}

func writeTask(t *testing.T, suite, name, prompt, check string) {
	t.Helper()
	dir := filepath.Join(suite, name)
	files := map[string]string{
		"prompt.md":           prompt,
		"check.sh":            check,
		"workspace/README.md": "fixture\n",
	}
	for path, content := range files {
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestASuiteRunsOnAnIsolatedDaemonAndReportsEachTask(t *testing.T) {
	// Given a live install the environment points at, and a two-task suite.
	live := t.TempDir()
	t.Setenv("MATRIXCLAW_SETUP_PATH", filepath.Join(live, "setup.json"))
	t.Setenv("MATRIXCLAW_DB_PATH", filepath.Join(live, "matrixclaw.db"))
	t.Setenv(runAsDaemon, "1")
	suite := t.TempDir()
	writeTask(t, suite, "create-file", "Create hello.txt containing hi.",
		"grep -qx hi hello.txt && grep -q 'Created hello.txt' \"$EVAL_REPLY\"\n")
	writeTask(t, suite, "untouched", "Is there anything to fix?",
		"echo 'hello.txt is missing' >&2; test -f hello.txt\n")
	writeTask(t, suite, "delegated", "Hand the file to a helper.", "grep -qx hi hello.txt\n")
	tasks, err := evals.LoadSuite(suite, nil)
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	model := scriptedModel(t)

	// When the suite runs.
	var progress bytes.Buffer
	result, err := evals.Run(context.Background(), evals.Options{
		Suite: suite,
		Tasks: tasks,
		Daemon: evals.DaemonConfig{
			Binary:   self,
			Dir:      t.TempDir(),
			Provider: setup.ProviderConfig{ID: "scripted", Name: "Scripted", Type: "openai-compatible", BaseURL: model.URL + "/v1", Model: "scripted", Prices: map[string]setup.PriceConfig{"*": {Input: 1, Output: 2}}},
		},
		Model:    "scripted",
		Timeout:  time.Minute,
		Jobs:     2,
		Progress: &progress,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Then the task the agent solved passes with its run's steps and tokens,
	if len(result.Tasks) != 3 || result.Provider != "scripted" || result.Model != "scripted" {
		t.Fatalf("result = %+v", result)
	}
	solved := result.Tasks[0]
	if !solved.Passed || solved.Task != "create-file" || solved.RunStatus != core.RunStatusCompleted || solved.StopReason != agent.StopDone ||
		solved.Steps != 2 || solved.PromptTokens != 200 || solved.CacheReadTokens != 80 || solved.OutputTokens != 20 || solved.CostUSD != 0.00024 || solved.CheckExit != 0 {
		t.Fatalf("solved task = %+v", solved)
	}
	// the one it did not solve fails with the check's output,
	unsolved := result.Tasks[2]
	if unsolved.Passed || unsolved.RunStatus != core.RunStatusCompleted || unsolved.Steps != 1 || unsolved.CheckExit != 1 || unsolved.CheckOutput != "hello.txt is missing" {
		t.Fatalf("unsolved task = %+v", unsolved)
	}
	// a task that delegates counts its subagent's steps and cost too,
	if delegated := result.Tasks[1]; !delegated.Passed || delegated.Steps != 4 || delegated.PromptTokens != 400 || math.Abs(delegated.CostUSD-0.00048) > 1e-12 {
		t.Fatalf("delegated task = %+v", delegated)
	}
	if !strings.Contains(progress.String(), "pass create-file") || !strings.Contains(progress.String(), "FAIL untouched") {
		t.Fatalf("progress = %q", progress.String())
	}
	// and the live install was never touched.
	if entries, _ := os.ReadDir(live); len(entries) != 0 {
		t.Fatalf("live directory has %d entries", len(entries))
	}
}

func TestARunThatOutlivesItsTimeoutIsCanceledAndFails(t *testing.T) {
	t.Setenv(runAsDaemon, "1")
	suite := t.TempDir()
	writeTask(t, suite, "slow", "Anything.", "true\n")
	tasks, err := evals.LoadSuite(suite, nil)
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"stalled"}]}`))
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	t.Cleanup(stalled.Close)

	result, err := evals.Run(context.Background(), evals.Options{
		Tasks: tasks,
		Daemon: evals.DaemonConfig{
			Binary:   self,
			Dir:      t.TempDir(),
			Provider: setup.ProviderConfig{ID: "stalled", Name: "Stalled", Type: "openai-compatible", BaseURL: stalled.URL + "/v1", Model: "stalled"},
		},
		Model:   "stalled",
		Timeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	task := result.Tasks[0]
	if task.Passed || task.RunStatus != core.RunStatusCanceled || !strings.Contains(task.Error, "did not end within 2s") {
		t.Fatalf("task = %+v", task)
	}
}

func TestTheCodexProviderIsRefusedBeforeAnythingStarts(t *testing.T) {
	dir := t.TempDir()
	_, err := evals.StartDaemon(context.Background(), evals.DaemonConfig{Binary: "/nonexistent", Dir: dir, Provider: setup.ProviderConfig{ID: "openai-codex"}})
	if err == nil || !strings.Contains(err.Error(), "openai-codex") {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("scratch directory has %d entries", len(entries))
	}
}
