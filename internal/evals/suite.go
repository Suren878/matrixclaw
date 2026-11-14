// Package evals runs suites of agent tasks against an isolated daemon and
// reports how the native agent did (docs/EVALS.md).
package evals

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Task is one task directory: prompt.md is sent to the agent, a copy of
// workspace/ is its working directory, and check.sh decides pass or fail.
type Task struct {
	Name      string
	Prompt    string
	Workspace string
	Check     string
}

// LoadSuite reads the tasks in dir, in name order; names, when given, picks
// those tasks only.
func LoadSuite(dir string, names []string) ([]Task, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var tasks []Task
	for _, entry := range entries {
		if !entry.IsDir() || (len(names) > 0 && !slices.Contains(names, entry.Name())) {
			continue
		}
		task, err := loadTask(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	for _, name := range names {
		if !slices.ContainsFunc(tasks, func(task Task) bool { return task.Name == name }) {
			return nil, fmt.Errorf("task %q not found in %s", name, dir)
		}
	}
	if len(tasks) == 0 {
		return nil, fmt.Errorf("no tasks in %s", dir)
	}
	return tasks, nil
}

func loadTask(dir string) (Task, error) {
	task := Task{
		Name:      filepath.Base(dir),
		Workspace: filepath.Join(dir, "workspace"),
		Check:     filepath.Join(dir, "check.sh"),
	}
	prompt, err := os.ReadFile(filepath.Join(dir, "prompt.md"))
	if err != nil {
		return Task{}, fmt.Errorf("task %s: %w", task.Name, err)
	}
	task.Prompt = strings.TrimSpace(string(prompt))
	if task.Prompt == "" {
		return Task{}, fmt.Errorf("task %s: prompt.md is empty", task.Name)
	}
	for _, path := range []string{task.Workspace, task.Check} {
		if _, err := os.Stat(path); err != nil {
			return Task{}, fmt.Errorf("task %s: %w", task.Name, err)
		}
	}
	return task, nil
}
