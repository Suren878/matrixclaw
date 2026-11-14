package core

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent"
)

// Usage reports the steps filter picks: of a session with its subagents (with
// its runs and spend limits), or of the whole daemon (with today's spend).
func (c *Core) Usage(ctx context.Context, filter UsageFilter) (UsageReport, error) {
	filter.SessionID = strings.TrimSpace(filter.SessionID)
	var root *Session
	if filter.SessionID != "" {
		session, err := c.store.GetSession(ctx, filter.SessionID)
		if err != nil {
			return UsageReport{}, err
		}
		top, err := c.rootSession(ctx, session)
		if err != nil {
			return UsageReport{}, err
		}
		root = &top
	}
	steps, err := c.store.ListUsageSteps(ctx, filter)
	if err != nil {
		return UsageReport{}, err
	}
	spend, err := c.spendReport(ctx, root)
	if err != nil {
		return UsageReport{}, err
	}
	report := summarizeUsage(steps, c.location())
	report.SessionID, report.Spend = filter.SessionID, spend
	if filter.SessionID == "" {
		report.Records = nil
	}
	return report, nil
}

// maxUsageDays bounds how far back the daemon's usage report reaches.
const maxUsageDays = 366

// DaemonUsage reports every session's usage over the last days days, today
// included, in the daemon's timezone.
func (c *Core) DaemonUsage(ctx context.Context, days int) (UsageReport, error) {
	if days < 1 || days > maxUsageDays {
		return UsageReport{}, fmt.Errorf("%w: days must be between 1 and %d", ErrInvalidInput, maxUsageDays)
	}
	return c.Usage(ctx, UsageFilter{Since: c.dayStart(c.now()).AddDate(0, 0, 1-days)})
}

// summarizeUsage sums steps (oldest first) in total, by model, by day in loc
// and by run.
func summarizeUsage(steps []UsageStep, loc *time.Location) UsageReport {
	var report UsageReport
	runs := map[string]bool{}
	models := map[string]*UsageModel{}
	modelRuns := map[string]map[string]bool{}
	dayRuns := map[string]map[string]bool{}
	records := map[string]int{}
	for _, step := range steps {
		if !runs[step.RunID] {
			runs[step.RunID] = true
			report.Summary.Runs++
		}
		report.Summary.add(step)

		provider := cmp.Or(step.ProviderID, step.Provider)
		key := provider + "\x00" + step.Model
		model := models[key]
		if model == nil {
			model = &UsageModel{Provider: provider, Model: step.Model}
			models[key], modelRuns[key] = model, map[string]bool{}
		}
		model.countRun(modelRuns[key], step.RunID)
		model.add(step)

		day := step.CreatedAt.In(loc).Format(time.DateOnly)
		if len(report.Days) == 0 || report.Days[len(report.Days)-1].Day != day {
			report.Days = append(report.Days, UsageDay{Day: day})
			dayRuns[day] = map[string]bool{}
		}
		last := &report.Days[len(report.Days)-1]
		last.countRun(dayRuns[day], step.RunID)
		last.add(step)

		index, ok := records[step.RunID]
		if !ok {
			index = len(report.Records)
			records[step.RunID] = index
			report.Records = append(report.Records, UsageRecord{SessionID: step.SessionID, RunID: step.RunID, UsageTotals: UsageTotals{Runs: 1}})
		}
		record := &report.Records[index]
		record.Provider, record.Model, record.UpdatedAt = provider, step.Model, step.CreatedAt
		record.add(step)
	}
	for _, model := range models {
		report.Models = append(report.Models, *model)
	}
	slices.SortFunc(report.Models, func(a, b UsageModel) int {
		return cmp.Or(cmp.Compare(b.CostUSD, a.CostUSD), cmp.Compare(b.PromptTokens+b.OutputTokens, a.PromptTokens+a.OutputTokens), cmp.Compare(a.Provider+a.Model, b.Provider+b.Model))
	})
	return report
}

func (t *UsageTotals) add(step UsageStep) {
	t.Steps++
	t.PromptTokens += step.PromptTokens
	t.CacheReadTokens += step.CacheReadTokens
	t.CacheWriteTokens += step.CacheWriteTokens
	t.OutputTokens += step.OutputTokens
	t.ReasoningTokens += step.ReasoningTokens
	if step.CostUSD == nil {
		t.UnpricedSteps++
		return
	}
	t.CostUSD += *step.CostUSD
	if step.CacheSavingsUSD != nil {
		t.CacheSavingsUSD += *step.CacheSavingsUSD
	}
}

func (t *UsageTotals) countRun(seen map[string]bool, runID string) {
	if !seen[runID] {
		seen[runID] = true
		t.Runs++
	}
}

func (c *Core) RunSteps(ctx context.Context, runID string) ([]RunStep, error) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return nil, fmt.Errorf("%w: run id is required", ErrInvalidInput)
	}
	return c.store.ListRunSteps(ctx, runID)
}

// stepPricing names the configured providers whose models a run's steps
// come from: its own, its fallbacks' in order, and the compact model's for
// summaries when set.
type stepPricing struct {
	provider  string
	fallbacks []string
	compact   string
}

func (p stepPricing) providerOf(step agent.Step) string {
	switch {
	case step.StopReason == agent.CompactStopReason && p.compact != "":
		return p.compact
	case step.Fallback > 0 && step.Fallback <= len(p.fallbacks):
		return p.fallbacks[step.Fallback-1]
	default:
		return p.provider
	}
}

// sessionPricing is the pricing of a session's runs: its provider as the
// registry resolves it, and the compact model's when one is in use.
func (c *Core) sessionPricing(session Session, compact bool) stepPricing {
	llms := c.sessionLLMs()
	if llms == nil {
		return stepPricing{}
	}
	pricing := stepPricing{}
	if option, _, err := llms.Normalize(session.ProviderID, session.ModelID); err == nil {
		pricing.provider = option.ID
	}
	if compact {
		if option, _, err := llms.Normalize(c.Tuning().CompactProvider, c.Tuning().CompactModel); err == nil {
			pricing.compact = option.ID
		}
	}
	return pricing
}

// recordRunStep stores one generation of a run, priced at providerID's price
// for its model now; a step without usage or price has an unknown cost. A
// failed write is logged and never fails the run.
func (c *Core) recordRunStep(ctx context.Context, providerID string, step agent.Step) {
	runID := step.RunID
	if runID == "" || c.store == nil {
		return
	}
	at := c.now().UTC()
	row := RunStep{
		RunID:            runID,
		Model:            step.Model,
		Provider:         step.Provider,
		ProviderID:       providerID,
		PromptTokens:     step.Usage.PromptTokens,
		CacheReadTokens:  step.Usage.CacheReadTokens,
		CacheWriteTokens: step.Usage.CacheWriteTokens,
		OutputTokens:     step.Usage.OutputTokens,
		ReasoningTokens:  step.Usage.ReasoningTokens,
		StopReason:       step.StopReason,
		LatencyMillis:    step.Latency.Milliseconds(),
		ToolCalls:        step.ToolCalls,
		MessageID:        step.MessageID,
		Retries:          step.Retries,
		RetryReason:      step.RetryReason,
		CreatedAt:        at,
	}
	if llms := c.sessionLLMs(); llms != nil && providerID != "" && !step.Usage.IsZero() {
		if price, ok := llms.Price(providerID, step.Model, at); ok {
			cost := price.Cost(step.Usage, at)
			row.CostUSD, row.CacheSavingsUSD = &cost.Cost, &cost.CacheSavings
		}
	}
	if err := c.store.SaveRunStep(context.WithoutCancel(ctx), row); err != nil {
		log.Printf("core: record step of run %q: %v", runID, err)
	}
}

// FormatUSD renders an amount of dollars: cents, or four places below a cent.
func FormatUSD(amount float64) string {
	if amount != 0 && amount < 0.01 && amount > -0.01 {
		return fmt.Sprintf("$%.4f", amount)
	}
	return fmt.Sprintf("$%.2f", amount)
}
