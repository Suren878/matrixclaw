package controlplane

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/Suren878/matrixclaw/internal/memory"
)

// A scope to list is the value of /memory.
var _ = valueVerb(CommandMemory, "", 0)

func (d *Dispatcher) handleMemory(ctx context.Context, r Route) (Result, error) {
	if r.Verb.words != "" {
		return d.handleMemorySuggestions(ctx, r)
	}
	filter := memory.Filter{
		Scope:      memoryScopeArg(r.Value),
		WorkingDir: d.workingDir,
		Limit:      50,
	}
	entries, err := d.daemon.ListMemories(ctx, filter)
	if err != nil {
		return Result{}, err
	}
	return Result{Screen: memoryInfoData(entries)}, nil
}

func memoryScopeArg(args string) memory.Scope {
	switch memory.Scope(strings.ToLower(strings.TrimSpace(args))) {
	case memory.ScopeGlobal:
		return memory.ScopeGlobal
	case memory.ScopeUser:
		return memory.ScopeUser
	case memory.ScopeProject:
		return memory.ScopeProject
	default:
		return ""
	}
}

func memoryInfoData(entries []memory.Entry) InfoData {
	rows := make([]InfoRow, 0, len(entries)+1)
	rows = append(rows, InfoRow{Label: "Entries", Value: fmt.Sprintf("%d", len(entries))})
	for _, entry := range entries {
		rows = append(rows, InfoRow{Label: memoryLabel(entry), Value: memoryText(entry)})
	}
	return InfoData{
		Title: "Memory",
		Text:  memoryInfoText(entries),
		Rows:  rows,
	}
}

func memoryInfoText(entries []memory.Entry) string {
	if len(entries) == 0 {
		return "No memory entries."
	}
	lines := []string{"Memory:"}
	for _, entry := range entries {
		lines = append(lines, fmt.Sprintf("- %s: %s", memoryLabel(entry), memoryText(entry)))
	}
	return strings.Join(lines, "\n")
}

// memoryLabel is an entry's scope and key.
func memoryLabel(entry memory.Entry) string {
	label := cmp.Or(strings.TrimSpace(string(entry.Scope)), string(memory.ScopeGlobal))
	if key := strings.TrimSpace(entry.Key); key != "" {
		label += "/" + key
	}
	return label
}

// memoryText is an entry's description, when it has one, and its content.
func memoryText(entry memory.Entry) string {
	if entry.Description == "" {
		return strings.TrimSpace(entry.Content)
	}
	return entry.Description + " — " + strings.TrimSpace(entry.Content)
}
