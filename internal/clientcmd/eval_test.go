package clientcmd

import (
	"bytes"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/evals"
)

func TestEvalReportComparesRunsPerTask(t *testing.T) {
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json"), filepath.Join(dir, "c.json")}
	results := []evals.Result{
		{Provider: "p", Model: "small", Tasks: []evals.TaskResult{{Task: "fix", Passed: true, Steps: 3}, {Task: "loop", StopReason: agent.StopLoopDetected, Steps: 9}}},
		{Label: "candidate", Provider: "p", Model: "large", Tasks: []evals.TaskResult{{Task: "fix", Passed: true, Steps: 2}}},
		{Label: "candidate", Provider: "p", Model: "large", Tasks: []evals.TaskResult{{Task: "fix", Steps: 4}}},
	}
	for i, result := range results {
		if err := evals.WriteResult(files[i], result); err != nil {
			t.Fatal(err)
		}
	}

	var stdout, stderr bytes.Buffer
	if code := runEvalReportCommand(&stdout, &stderr, "matrixclaw", files); code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr.String())
	}

	for _, line := range []string{
		`p/small\s+2\s+1\s+50%\s+1\s+0\s+12\s`,
		`candidate\s+2\s+1\s+50%\s+0\s+0\s+6\s`,
		`fix\s+1/1\s+1/2\n`,
		`loop\s+0/1\s+-\n`,
	} {
		if !regexp.MustCompile(line).MatchString(stdout.String()) {
			t.Errorf("report has no line matching %q:\n%s", line, stdout.String())
		}
	}
}
