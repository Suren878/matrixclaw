package evals

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/Suren878/matrixclaw/internal/version"
)

// Result is one run of a suite with one model; the JSON result file.
type Result struct {
	Suite     string       `json:"suite"`
	Label     string       `json:"label,omitempty"`
	Provider  string       `json:"provider"`
	Model     string       `json:"model"`
	Daemon    version.Info `json:"daemon"`
	StartedAt time.Time    `json:"started_at"`
	Tasks     []TaskResult `json:"tasks"`
}

// Options is one run of Tasks with Model on a daemon started from Daemon,
// whose Dir also holds the workspaces. Jobs tasks run at once.
type Options struct {
	Suite    string
	Tasks    []Task
	Daemon   DaemonConfig
	Model    string
	Label    string
	Timeout  time.Duration
	Jobs     int
	Progress io.Writer
}

// Run starts the isolated daemon, runs every task and stops the daemon.
func Run(ctx context.Context, opts Options) (Result, error) {
	daemon, err := StartDaemon(ctx, opts.Daemon)
	if err != nil {
		return Result{}, err
	}
	result := Result{
		Suite:     opts.Suite,
		Label:     opts.Label,
		Provider:  opts.Daemon.Provider.ID,
		Model:     opts.Model,
		Daemon:    daemon.Version,
		StartedAt: time.Now().UTC(),
		Tasks:     make([]TaskResult, len(opts.Tasks)),
	}
	runner := taskRunner{
		client:   daemon.Client,
		provider: opts.Daemon.Provider.ID,
		model:    opts.Model,
		dir:      opts.Daemon.Dir,
		timeout:  opts.Timeout,
	}
	var progress sync.Mutex
	next := make(chan int)
	var workers sync.WaitGroup
	for range max(opts.Jobs, 1) {
		workers.Go(func() {
			for i := range next {
				task := runner.run(ctx, opts.Tasks[i])
				result.Tasks[i] = task
				progress.Lock()
				writeProgress(opts.Progress, task)
				progress.Unlock()
			}
		})
	}
	for i := range opts.Tasks {
		next <- i
	}
	close(next)
	workers.Wait()
	if err := daemon.Stop(); err != nil && opts.Progress != nil {
		_, _ = fmt.Fprintf(opts.Progress, "warning: %v\n", err)
	}
	return result, nil
}

func writeProgress(w io.Writer, task TaskResult) {
	if w == nil {
		return
	}
	detail := fmt.Sprintf("%s/%s, %d steps, %s", task.RunStatus, task.StopReason, task.Steps, wallTime(task.WallMillis))
	if task.Error != "" {
		detail += ": " + task.Error
	}
	_, _ = fmt.Fprintf(w, "%s %s (%s)\n", passWord(task.Passed), task.Task, detail)
}

// WriteResult saves result as indented JSON.
func WriteResult(path string, result Result) error {
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// ReadResult loads a result file.
func ReadResult(path string) (Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	var result Result
	if err := json.Unmarshal(data, &result); err != nil {
		return Result{}, fmt.Errorf("%s: %w", path, err)
	}
	return result, nil
}
