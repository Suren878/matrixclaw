package controlplane

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/Suren878/matrixclaw/internal/core"
)

// usageDays is how many days /usage days covers.
const usageDays = 14

// /usage alone is the session's usage.
var (
	_        = verb(CommandUsage, "", 0)
	usageDay = verb(CommandUsage, "days", 0)
)

func (d *Dispatcher) handleUsage(ctx context.Context, r Route) (Result, error) {
	if r.Is(usageDay) {
		report, err := d.daemon.Usage(ctx, usageDays)
		if err != nil {
			return Result{}, err
		}
		return Result{Screen: daemonUsageInfo(report)}, nil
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
	return Result{Screen: sessionUsageInfo(report)}, nil
}

// sessionUsageInfo is a session's usage with its subagents: totals, tokens,
// by model and by day, and where it stands against the spend limits.
func sessionUsageInfo(report core.UsageReport) InfoData {
	rows := usageTotalsRows(report.Summary)
	rows = append(rows, usageTokenRows(report.Summary)...)
	rows = append(rows, InfoRow{Label: "Session limit", Value: spendAgainst(report.Spend.SessionSpentUSD, report.Spend.SessionLimitUSD)})
	rows = append(rows, InfoRow{Label: "Today, all sessions", Value: spendAgainst(report.Spend.DaySpentUSD, report.Spend.DayLimitUSD)})
	text := []string{infoLines(rows)}
	if section := usageModelLines(report.Models); section != "" {
		text = append(text, "By model\n"+section)
	}
	if section := usageDayLines(report.Days); section != "" {
		text = append(text, "By day\n"+section)
	}
	text = append(text, "Includes the session's subagents. /usage days shows every session by day; /budget spend sets the session limit.")
	return InfoData{Title: "Usage", Text: strings.Join(text, "\n\n"), Rows: rows}
}

// daemonUsageInfo is every session's usage over the last days, by day and by model.
func daemonUsageInfo(report core.UsageReport) InfoData {
	rows := usageTotalsRows(report.Summary)
	rows = append(rows, InfoRow{Label: "Today", Value: spendAgainst(report.Spend.DaySpentUSD, report.Spend.DayLimitUSD)})
	text := []string{infoLines(rows)}
	if section := usageDayLines(report.Days); section != "" {
		text = append(text, "By day\n"+section)
	}
	if section := usageModelLines(report.Models); section != "" {
		text = append(text, "By model\n"+section)
	}
	return InfoData{Title: fmt.Sprintf("Usage, last %d days", usageDays), Text: strings.Join(text, "\n\n"), Rows: rows}
}

func usageTotalsRows(totals core.UsageTotals) []InfoRow {
	rows := []InfoRow{
		{Label: "Cost", Value: usageCost(totals)},
		{Label: "Runs", Value: count(totals.Runs, "run") + ", " + count(totals.Steps, "step")},
	}
	if totals.CacheReadTokens > 0 || totals.CacheWriteTokens > 0 {
		rows = append(rows, InfoRow{Label: "Cache saved", Value: core.FormatUSD(totals.CacheSavingsUSD) + ", " + cacheHitLabel(totals) + " of the prompt read from cache"})
	}
	return rows
}

func usageTokenRows(totals core.UsageTotals) []InfoRow {
	return []InfoRow{
		{Label: "Prompt", Value: usageTokenLabel(totals.PromptTokens)},
		{Label: "Cache read", Value: usageTokenLabel(totals.CacheReadTokens)},
		{Label: "Cache write", Value: usageTokenLabel(totals.CacheWriteTokens)},
		{Label: "Output", Value: usageTokenLabel(totals.OutputTokens)},
		{Label: "Reasoning", Value: usageTokenLabel(totals.ReasoningTokens)},
	}
}

// usageCost is what the priced steps cost and how many steps had no price.
func usageCost(totals core.UsageTotals) string {
	switch totals.UnpricedSteps {
	case 0:
		return core.FormatUSD(totals.CostUSD)
	case totals.Steps:
		return "unknown, no price for the models used"
	default:
		return core.FormatUSD(totals.CostUSD) + ", plus " + count(totals.UnpricedSteps, "step") + " whose price is unknown"
	}
}

func usageModelLines(models []core.UsageModel) string {
	lines := make([]string, 0, len(models))
	for _, model := range models {
		name := strings.Trim(model.Provider+" · "+model.Model, " ·")
		lines = append(lines, fmt.Sprintf("%s: %s · %s · %s in / %s out", name, usageCost(model.UsageTotals), count(model.Steps, "step"),
			formatShortNumber(int(model.PromptTokens)), formatShortNumber(int(model.OutputTokens))))
	}
	return strings.Join(lines, "\n")
}

func usageDayLines(days []core.UsageDay) string {
	lines := make([]string, 0, len(days))
	for _, day := range days {
		lines = append(lines, day.Day+": "+usageCost(day.UsageTotals)+" · "+count(day.Steps, "step"))
	}
	return strings.Join(lines, "\n")
}

// count is n of unit, plural unless one.
func count(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

func spendAgainst(spent float64, limit float64) string {
	if limit <= 0 {
		return core.FormatUSD(spent) + ", no limit"
	}
	return core.FormatUSD(spent) + " of " + core.FormatUSD(limit)
}

func infoLines(rows []InfoRow) string {
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, row.Label+": "+row.Value)
	}
	return strings.Join(lines, "\n")
}

// cacheHitLabel is the share of prompt tokens the provider read from its cache.
func cacheHitLabel(totals core.UsageTotals) string {
	if totals.PromptTokens <= 0 {
		return "n/a"
	}
	return fmt.Sprintf("%d%%", totals.CacheReadTokens*100/totals.PromptTokens)
}

func usageTokenLabel(value int64) string {
	return formatShortNumber(int(value)) + " tokens"
}
