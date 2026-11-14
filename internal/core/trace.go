package core

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// traceSnippet bounds the text a trace quotes of a reply, call or note.
const traceSnippet = 240

// RunTrace is what a run did, read from its run, run_steps, messages and
// tasks: each step with the calls it made, the engine's notes, the summaries
// written and the subagents started.
type RunTrace struct {
	Run         Run               `json:"run"`
	Totals      UsageTotals       `json:"totals"`
	Steps       []TraceStep       `json:"steps"`
	Notes       []TraceNote       `json:"notes,omitempty"`
	Compactions []TraceCompaction `json:"compactions,omitempty"`
	Subagents   []TraceSubagent   `json:"subagents,omitempty"`
}

// TraceStep is one model generation, or a fallback row naming the model a run
// left: Reply quotes what it streamed and Calls are the tool calls journaled
// after it, in call order.
type TraceStep struct {
	RunStep
	StartedAt time.Time   `json:"started_at"`
	Reply     string      `json:"reply,omitempty"`
	Calls     []TraceCall `json:"calls,omitempty"`
}

// TraceCall is one tool call: Status is its result's (success, error,
// neutral), "deferred" while held behind an approval, or "" without a result.
type TraceCall struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Input          string    `json:"input,omitempty"`
	Status         string    `json:"status,omitempty"`
	DurationMillis int64     `json:"duration_ms,omitempty"`
	Result         string    `json:"result,omitempty"`
	StartedAt      time.Time `json:"started_at"`
}

// TraceNote is an engine note on the run (context notes left out): loop-guard
// warnings, budget and output-limit notes, completion checks. Visible ones
// are shown to the user.
type TraceNote struct {
	At      time.Time `json:"at"`
	Text    string    `json:"text"`
	Visible bool      `json:"visible,omitempty"`
}

// TraceCompaction is a summary boundary the run wrote, with the prompt
// estimates around it.
type TraceCompaction struct {
	At           time.Time `json:"at"`
	TokensBefore int       `json:"tokens_before,omitempty"`
	TokensAfter  int       `json:"tokens_after,omitempty"`
}

// TraceSubagent is a subagent the run started; CostUSD covers its session
// with the subagents it started in turn.
type TraceSubagent struct {
	TaskID     string     `json:"task_id"`
	AgentName  string     `json:"agent_name,omitempty"`
	Status     TaskStatus `json:"status"`
	ChildRunID string     `json:"child_run_id,omitempty"`
	CostUSD    float64    `json:"cost_usd"`
}

// RunTrace reads what run runID did.
func (c *Core) RunTrace(ctx context.Context, runID string) (RunTrace, error) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return RunTrace{}, fmt.Errorf("%w: run id is required", ErrInvalidInput)
	}
	run, err := c.store.GetRun(ctx, runID)
	if err != nil {
		return RunTrace{}, err
	}
	steps, err := c.store.ListRunSteps(ctx, run.ID)
	if err != nil {
		return RunTrace{}, err
	}
	messages, err := c.store.ListRunMessages(ctx, run.SessionID, run.ID)
	if err != nil {
		return RunTrace{}, err
	}
	tasks, err := c.store.ListTasks(ctx, TaskFilter{SessionID: run.SessionID, RunID: run.ID, Kind: TaskKindSubagent})
	if err != nil {
		return RunTrace{}, err
	}
	trace := RunTrace{Run: run, Steps: make([]TraceStep, 0, len(steps))}
	for _, step := range steps {
		trace.Totals.add(UsageStep{
			PromptTokens: step.PromptTokens, CacheReadTokens: step.CacheReadTokens, CacheWriteTokens: step.CacheWriteTokens,
			OutputTokens: step.OutputTokens, ReasoningTokens: step.ReasoningTokens, CostUSD: step.CostUSD, CacheSavingsUSD: step.CacheSavingsUSD,
		})
		trace.Steps = append(trace.Steps, TraceStep{RunStep: step, StartedAt: step.CreatedAt.Add(-time.Duration(step.LatencyMillis) * time.Millisecond)})
	}
	if len(steps) > 0 {
		trace.Totals.Runs = 1
	}
	trace.readMessages(messages)
	for _, task := range tasks {
		subagent := TraceSubagent{TaskID: task.ID, AgentName: task.AgentName, Status: task.Status, ChildRunID: task.ChildRunID}
		if task.ChildSessionID != "" {
			if subagent.CostUSD, err = c.store.SpentUSD(ctx, UsageFilter{SessionID: task.ChildSessionID}); err != nil {
				return RunTrace{}, err
			}
		}
		trace.Subagents = append(trace.Subagents, subagent)
	}
	return trace, nil
}

// readMessages files the run's messages: replies on their steps, each tool
// call on the last step recorded before it was journaled (summaries make no
// calls), its result on the call, engine notes and summary boundaries apart.
func (t *RunTrace) readMessages(messages []transcript.Message) {
	type callAt struct{ step, call int }
	calls := map[string]callAt{}
	byID := map[string]transcript.Message{}
	for _, message := range messages {
		byID[message.ID] = message
	}
	for i := range t.Steps {
		if reply, ok := byID[t.Steps[i].MessageID]; ok {
			t.Steps[i].Reply = clipTrace(reply.Content)
		}
	}
	for _, message := range messages {
		switch {
		case message.Compaction != nil:
			t.Compactions = append(t.Compactions, TraceCompaction{At: message.CreatedAt, TokensBefore: message.Compaction.TokensBefore, TokensAfter: message.Compaction.TokensAfter})
		case message.Origin.IsEngine() && !agent.IsContextNote(message):
			t.Notes = append(t.Notes, TraceNote{At: message.CreatedAt, Text: clipTrace(message.Content), Visible: message.Origin == transcript.OriginEngine})
		}
		for _, part := range message.Parts {
			switch {
			case part.ToolCall != nil:
				index := t.stepBefore(message.CreatedAt)
				if index < 0 {
					continue
				}
				call := TraceCall{ID: part.ToolCall.ID, Name: part.ToolCall.Name, Input: clipTrace(part.ToolCall.Input), StartedAt: message.CreatedAt}
				if part.ToolCall.Deferred {
					call.Status = "deferred"
				}
				step := &t.Steps[index]
				calls[call.ID] = callAt{step: index, call: len(step.Calls)}
				step.Calls = append(step.Calls, call)
			case part.ToolResult != nil:
				if at, ok := calls[part.ToolResult.ToolCallID]; ok {
					call := &t.Steps[at.step].Calls[at.call]
					call.Status = cmp.Or(part.ToolResult.Status, string(tools.ResultStatusSuccess))
					call.DurationMillis = part.ToolResult.DurationMillis
					call.Result = clipTrace(part.ToolResult.Content)
				}
			}
		}
	}
}

// stepBefore is the index of the last generation, not a summary, review or
// fallback row, recorded at or before at; -1 when there is none.
func (t *RunTrace) stepBefore(at time.Time) int {
	found := -1
	for i, step := range t.Steps {
		switch step.StopReason {
		case agent.CompactStopReason, ReviewStopReason, agent.FallbackStopReason:
			continue
		}
		if !step.CreatedAt.After(at) {
			found = i
		}
	}
	return found
}

func clipTrace(text string) string {
	text = strings.TrimSpace(text)
	if runes := []rune(text); len(runes) > traceSnippet {
		return string(runes[:traceSnippet]) + "…"
	}
	return text
}
