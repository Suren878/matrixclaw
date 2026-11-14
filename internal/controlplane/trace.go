package controlplane

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/core"
)

// traceRunsShown bounds the runs /trace runs lists.
const traceRunsShown = 20

var (
	traceRoot = verb(CommandTrace, "", 0)
	traceRuns = verb(CommandTrace, "runs", 0)
	traceRun  = verb(CommandTrace, "run", 1)
	traceStep = verb(CommandTrace, "step", 2)
)

func (d *Dispatcher) handleTrace(ctx context.Context, r Route) (Result, error) {
	switch r.Verb {
	case traceRun:
		return d.showTrace(ctx, r.Args[0])
	case traceStep:
		trace, err := d.daemon.RunTrace(ctx, r.Args[0])
		if err != nil {
			return Result{}, err
		}
		number, err := strconv.Atoi(r.Args[1])
		if err != nil || number < 1 || number > len(trace.Steps) {
			return textResult("That run has no step " + r.Args[1] + "."), nil
		}
		return Result{Screen: traceStepInfo(trace, trace.Steps[number-1])}, nil
	}
	_, session, err := d.currentSession(ctx)
	if err != nil {
		return Result{}, err
	}
	if session == nil {
		return textResult("Select or create a session first."), nil
	}
	report, err := d.daemon.SessionUsage(ctx, session.ID)
	if err != nil {
		return Result{}, err
	}
	var runs []core.UsageRecord
	for _, record := range slices.Backward(report.Records) {
		if record.SessionID == session.ID && len(runs) < traceRunsShown {
			runs = append(runs, record)
		}
	}
	if len(runs) == 0 {
		return textResult("This session has no run with model steps yet."), nil
	}
	if r.Is(traceRoot) {
		return d.showTrace(ctx, runs[0].RunID)
	}
	picker := NewPickerData(PickerTrace, "Runs").Command(traceRuns.command())
	for _, run := range runs {
		picker.Row(run.RunID, run.UpdatedAt.UTC().Format("Jan 2 15:04 UTC"), count(run.Steps, "step")+" · "+usageCost(run.UsageTotals), traceRun.command(run.RunID))
	}
	return Result{Screen: picker.Build()}, nil
}

func (d *Dispatcher) showTrace(ctx context.Context, runID string) (Result, error) {
	trace, err := d.daemon.RunTrace(ctx, runID)
	if err != nil {
		return Result{}, err
	}
	return Result{Screen: tracePicker(trace)}, nil
}

// traceEntry is one line of a run's trace, placed by when it happened.
type traceEntry struct {
	at   time.Time
	item PickerItem
}

// tracePicker lists a run's steps, engine notes and summary boundaries in
// time order, then its subagents; a step opens its calls.
func tracePicker(trace core.RunTrace) PickerData {
	run := trace.Run
	var entries []traceEntry
	for _, step := range trace.Steps {
		entries = append(entries, traceEntry{at: step.StartedAt, item: PickerItem{
			ID:      "step-" + strconv.Itoa(step.Step),
			Title:   traceStepTitle(step),
			Info:    traceStepInfoLine(step),
			Command: traceStep.command(run.ID, strconv.Itoa(step.Step)),
		}})
	}
	for i, note := range trace.Notes {
		entries = append(entries, traceEntry{at: note.At, item: PickerItem{ID: "note-" + strconv.Itoa(i), Title: "Note", Info: firstLine(note.Text), Disabled: true}})
	}
	for i, compaction := range trace.Compactions {
		info := fmt.Sprintf("%s → %s tokens", formatShortNumber(compaction.TokensBefore), formatShortNumber(compaction.TokensAfter))
		entries = append(entries, traceEntry{at: compaction.At, item: PickerItem{ID: "compaction-" + strconv.Itoa(i), Title: "Summary boundary", Info: info, Disabled: true}})
	}
	slices.SortStableFunc(entries, func(a, b traceEntry) int { return a.at.Compare(b.at) })
	picker := NewPickerData(PickerTrace, "Trace").Command(traceRun.command(run.ID)).Meta(traceMeta(trace))
	for _, entry := range entries {
		picker.Item(entry.item)
	}
	for _, subagent := range trace.Subagents {
		title := "Subagent " + cmp.Or(subagent.AgentName, subagent.TaskID)
		info := string(subagent.Status) + " · " + core.FormatUSD(subagent.CostUSD)
		if subagent.ChildRunID == "" {
			picker.Static(subagent.TaskID, title, info)
			continue
		}
		picker.Action(subagent.TaskID, title, info, traceRun.command(subagent.ChildRunID))
	}
	picker.Action("runs", "Earlier runs", "", traceRuns.command())
	return picker.Build()
}

func traceMeta(trace core.RunTrace) string {
	status := string(trace.Run.Status)
	if trace.Run.StopReason != "" {
		status += " (" + string(trace.Run.StopReason) + ")"
	}
	parts := []string{status, count(trace.Totals.Steps, "step"), usageCost(trace.Totals)}
	if trace.Run.FinishedAt != nil {
		parts = append(parts, traceDuration(trace.Run.FinishedAt.Sub(trace.Run.StartedAt)))
	}
	if trace.Run.Error != "" {
		parts = append(parts, "error: "+firstLine(trace.Run.Error))
	}
	return strings.Join(parts, " · ")
}

func traceStepTitle(step core.TraceStep) string {
	switch step.StopReason {
	case agent.CompactStopReason:
		return "Summary · " + step.Model
	case core.ReviewStopReason:
		return "Review · " + step.Model
	case agent.FallbackStopReason:
		return "Fallback · left " + step.Model
	}
	return fmt.Sprintf("Step %d · %s", step.Step, step.Model)
}

// traceStepInfoLine sums a step up: time, tokens, cost, stop reason, retries
// and its calls with their status and time.
func traceStepInfoLine(step core.TraceStep) string {
	parts := []string{
		traceDuration(time.Duration(step.LatencyMillis) * time.Millisecond),
		formatShortNumber(int(step.PromptTokens)) + " in / " + formatShortNumber(int(step.OutputTokens)) + " out",
		traceStepCost(step),
	}
	if step.StopReason != "" && len(step.Calls) == 0 {
		parts = append(parts, step.StopReason)
	}
	if step.Retries > 0 {
		parts = append(parts, traceRetries(step))
	}
	for _, call := range step.Calls {
		parts = append(parts, traceCallLabel(call))
	}
	return strings.Join(parts, " · ")
}

// traceStepInfo shows one step whole: model, time, tokens, cost, retries, the
// reply it streamed and each call with its input and result.
func traceStepInfo(trace core.RunTrace, step core.TraceStep) InfoData {
	rows := []InfoRow{
		{Label: "Model", Value: strings.Trim(step.ProviderID+" · "+step.Model, " ·")},
		{Label: "Started", Value: "+" + traceDuration(step.StartedAt.Sub(trace.Run.StartedAt)) + " into the run, took " + traceDuration(time.Duration(step.LatencyMillis)*time.Millisecond)},
		{Label: "Prompt", Value: fmt.Sprintf("%s tokens (%s cached, %s written)", formatShortNumber(int(step.PromptTokens)), formatShortNumber(int(step.CacheReadTokens)), formatShortNumber(int(step.CacheWriteTokens)))},
		{Label: "Output", Value: fmt.Sprintf("%s tokens (%s reasoning)", formatShortNumber(int(step.OutputTokens)), formatShortNumber(int(step.ReasoningTokens)))},
		{Label: "Cost", Value: traceStepCost(step)},
		{Label: "Stop reason", Value: cmp.Or(step.StopReason, "none")},
	}
	if step.Retries > 0 {
		rows = append(rows, InfoRow{Label: "Retries", Value: traceRetries(step)})
	}
	text := []string{infoLines(rows)}
	if step.Reply != "" {
		text = append(text, "Reply\n"+step.Reply)
	}
	for _, call := range step.Calls {
		lines := []string{traceCallLabel(call)}
		if call.Input != "" {
			lines = append(lines, "  "+call.Input)
		}
		if call.Result != "" {
			lines = append(lines, "  → "+firstLine(call.Result))
		}
		text = append(text, strings.Join(lines, "\n"))
	}
	return InfoData{Title: traceStepTitle(step), Text: strings.Join(text, "\n\n"), Rows: rows}
}

func traceStepCost(step core.TraceStep) string {
	if step.CostUSD == nil {
		return "price unknown"
	}
	return core.FormatUSD(*step.CostUSD)
}

func traceRetries(step core.TraceStep) string {
	text := strconv.Itoa(step.Retries) + " retries"
	if step.Retries == 1 {
		text = "1 retry"
	}
	if step.RetryReason != "" {
		text += " (" + step.RetryReason + ")"
	}
	return text
}

// traceCallLabel is a call's name, how it ended and how long it ran.
func traceCallLabel(call core.TraceCall) string {
	mark := map[string]string{"success": "✓", "error": "✗", "neutral": "–", "deferred": "held"}[call.Status]
	if mark == "" {
		mark = "no result"
	}
	label := call.Name + " " + mark
	if call.DurationMillis > 0 {
		label += " " + traceDuration(time.Duration(call.DurationMillis)*time.Millisecond)
	}
	return label
}

// traceDuration is d to the millisecond under a second, else to a tenth.
func traceDuration(d time.Duration) string {
	switch {
	case d < 0:
		return "0s"
	case d < time.Second:
		return strconv.FormatInt(d.Milliseconds(), 10) + "ms"
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	default:
		return d.Round(time.Second).String()
	}
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}
