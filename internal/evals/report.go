package evals

import (
	"fmt"
	"io"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent"
	agentcontext "github.com/Suren878/matrixclaw/internal/agent/context"
	"github.com/Suren878/matrixclaw/internal/core"
)

// Group names what a result measured: its label, else provider/model.
// Results of one group are aggregated together.
func (r Result) Group() string {
	if r.Label != "" {
		return r.Label
	}
	return r.Provider + "/" + r.Model
}

// WriteTasks prints one line per task of result.
func WriteTasks(w io.Writer, result Result) {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "TASK\tRESULT\tRUN\tSTOP\tSTEPS\tPROMPT\tCACHE READ\tCACHE WRITE\tOUTPUT\tCOST\tTIME")
	for _, task := range result.Tasks {
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			task.Task, passWord(task.Passed), orDash(string(task.RunStatus)), orDash(string(task.StopReason)), task.Steps,
			agentcontext.FormatShortNumber(int(task.PromptTokens)), agentcontext.FormatShortNumber(int(task.CacheReadTokens)), agentcontext.FormatShortNumber(int(task.CacheWriteTokens)), agentcontext.FormatShortNumber(int(task.OutputTokens)),
			cost(task.CostUSD, task.UnpricedSteps), wallTime(task.WallMillis))
	}
	_ = table.Flush()
}

type groupSummary struct {
	name                                           string
	tasks, passed, loops, budgets, steps, unpriced int
	prompt, cacheRead, cacheWrite, output, wallMs  int64
	costUSD                                        float64
	byTask                                         map[string][2]int // passed, runs
}

func summarize(results []Result) []*groupSummary {
	var groups []*groupSummary
	for _, result := range results {
		index := slices.IndexFunc(groups, func(g *groupSummary) bool { return g.name == result.Group() })
		if index < 0 {
			groups = append(groups, &groupSummary{name: result.Group(), byTask: map[string][2]int{}})
			index = len(groups) - 1
		}
		group := groups[index]
		for _, task := range result.Tasks {
			group.tasks++
			counts := group.byTask[task.Task]
			counts[1]++
			if task.Passed {
				group.passed++
				counts[0]++
			}
			group.byTask[task.Task] = counts
			switch task.StopReason {
			case agent.StopLoopDetected:
				group.loops++
			case agent.StopBudgetExhausted:
				group.budgets++
			}
			group.steps += task.Steps
			group.prompt += task.PromptTokens
			group.cacheRead += task.CacheReadTokens
			group.cacheWrite += task.CacheWriteTokens
			group.output += task.OutputTokens
			group.wallMs += task.WallMillis
			group.costUSD += task.CostUSD
			group.unpriced += task.UnpricedSteps
		}
	}
	return groups
}

// WriteSummary prints one line per group: tasks run, passes, loop-guard and
// budget stops, and totals of steps, tokens, cost and run time.
func WriteSummary(w io.Writer, results []Result) {
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "RUN\tTASKS\tPASSED\tRATE\tLOOP STOPS\tBUDGET STOPS\tSTEPS\tPROMPT\tCACHE READ\tCACHE WRITE\tOUTPUT\tCOST\tTIME")
	for _, group := range summarize(results) {
		rate := 0
		if group.tasks > 0 {
			rate = group.passed * 100 / group.tasks
		}
		_, _ = fmt.Fprintf(table, "%s\t%d\t%d\t%d%%\t%d\t%d\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			group.name, group.tasks, group.passed, rate, group.loops, group.budgets, group.steps,
			agentcontext.FormatShortNumber(int(group.prompt)), agentcontext.FormatShortNumber(int(group.cacheRead)), agentcontext.FormatShortNumber(int(group.cacheWrite)), agentcontext.FormatShortNumber(int(group.output)),
			cost(group.costUSD, group.unpriced), wallTime(group.wallMs))
	}
	_ = table.Flush()
}

// WriteComparison prints each task's passes per group, as passed/runs.
func WriteComparison(w io.Writer, results []Result) {
	groups := summarize(results)
	var tasks []string
	for _, result := range results {
		for _, task := range result.Tasks {
			if !slices.Contains(tasks, task.Task) {
				tasks = append(tasks, task.Task)
			}
		}
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprint(table, "TASK")
	for _, group := range groups {
		_, _ = fmt.Fprint(table, "\t"+group.name)
	}
	_, _ = fmt.Fprintln(table)
	for _, task := range tasks {
		_, _ = fmt.Fprint(table, task)
		for _, group := range groups {
			cell := "-"
			if counts, ok := group.byTask[task]; ok {
				cell = fmt.Sprintf("%d/%d", counts[0], counts[1])
			}
			_, _ = fmt.Fprint(table, "\t"+cell)
		}
		_, _ = fmt.Fprintln(table)
	}
	_ = table.Flush()
}

func passWord(passed bool) string {
	if passed {
		return "pass"
	}
	return "FAIL"
}

func orDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

// cost is an amount in dollars, "unknown" when no step had a price and with
// "+ unknown" when some had none.
func cost(usd float64, unpriced int) string {
	switch {
	case unpriced == 0:
		return core.FormatUSD(usd)
	case usd == 0:
		return "unknown"
	default:
		return core.FormatUSD(usd) + " + unknown"
	}
}

func wallTime(ms int64) string {
	return (time.Duration(ms) * time.Millisecond).Round(time.Second).String()
}
