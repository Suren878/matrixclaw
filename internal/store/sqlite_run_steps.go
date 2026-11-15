package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/core"
)

// SaveRunStep appends step as the next step number of its run.
func (s *SQLiteStore) SaveRunStep(ctx context.Context, step core.RunStep) error {
	if step.RunID == "" {
		return core.ErrInvalidInput
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO run_steps(run_id, step, model, provider, provider_id, prompt_tokens, cache_read_tokens, cache_write_tokens,
    output_tokens, reasoning_tokens, cost_usd, cache_savings_usd, stop_reason, latency_ms, tool_calls,
    message_id, retries, retry_reason, created_at)
VALUES(?, (SELECT COALESCE(MAX(step), 0) + 1 FROM run_steps WHERE run_id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		step.RunID, step.RunID, step.Model, step.Provider, step.ProviderID,
		step.PromptTokens, step.CacheReadTokens, step.CacheWriteTokens,
		step.OutputTokens, step.ReasoningTokens, nullableFloat(step.CostUSD), nullableFloat(step.CacheSavingsUSD),
		step.StopReason, step.LatencyMillis, step.ToolCalls,
		step.MessageID, step.Retries, step.RetryReason, formatTime(step.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("store: save run step: %w", err)
	}
	return nil
}

func (s *SQLiteStore) ListRunSteps(ctx context.Context, runID string) ([]core.RunStep, error) {
	return queryAll(ctx, s.db, "run steps", scanRunStep, `
SELECT run_id, step, model, provider, provider_id, prompt_tokens, cache_read_tokens, cache_write_tokens,
       output_tokens, reasoning_tokens, cost_usd, cache_savings_usd, stop_reason, latency_ms, tool_calls,
       message_id, retries, retry_reason, created_at
FROM run_steps
WHERE run_id = ?
ORDER BY step`, runID)
}

func scanRunStep(row rowScanner) (core.RunStep, error) {
	var step core.RunStep
	var cost, savings sql.NullFloat64
	var createdAt string
	if err := row.Scan(&step.RunID, &step.Step, &step.Model, &step.Provider, &step.ProviderID,
		&step.PromptTokens, &step.CacheReadTokens, &step.CacheWriteTokens,
		&step.OutputTokens, &step.ReasoningTokens, &cost, &savings, &step.StopReason,
		&step.LatencyMillis, &step.ToolCalls, &step.MessageID, &step.Retries, &step.RetryReason, &createdAt); err != nil {
		return core.RunStep{}, err
	}
	step.CostUSD, step.CacheSavingsUSD = scannedFloat(cost), scannedFloat(savings)
	step.CreatedAt = mustParseTime(createdAt)
	return step, nil
}

// usageQuery wraps a SELECT over run_steps s joined to runs r (sel, up to its
// FROM) in the scope filter picks: a session's tree through parent_session_id
// and steps since a time; fallback rows, which generated nothing, are left
// out. Stored times are UTC with a Z, so a bound without
// the zone compares right to the nanosecond.
func usageQuery(sel string, filter core.UsageFilter) (string, []any) {
	query := sel + " FROM run_steps s JOIN runs r ON r.id = s.run_id"
	var args []any
	if filter.SessionID != "" {
		query = `WITH RECURSIVE tree(id) AS (
    SELECT ? UNION SELECT c.id FROM sessions c JOIN tree t ON c.parent_session_id = t.id
)
` + query + " JOIN tree ON tree.id = r.session_id"
		args = append(args, filter.SessionID)
	}
	query += " WHERE s.stop_reason <> ?"
	args = append(args, agent.FallbackStopReason)
	if !filter.Since.IsZero() {
		query += " AND s.created_at >= ?"
		args = append(args, filter.Since.UTC().Format("2006-01-02T15:04:05.999999999"))
	}
	return query, args
}

// ListUsageSteps lists the steps filter picks, oldest first.
func (s *SQLiteStore) ListUsageSteps(ctx context.Context, filter core.UsageFilter) ([]core.UsageStep, error) {
	query, args := usageQuery(`
SELECT r.session_id, s.run_id, s.provider_id, s.provider, s.model,
       s.prompt_tokens, s.cache_read_tokens, s.cache_write_tokens, s.output_tokens, s.reasoning_tokens,
       s.cost_usd, s.cache_savings_usd, s.created_at`, filter)
	return queryAll(ctx, s.db, "usage steps", scanUsageStep, query+"\nORDER BY s.created_at, s.run_id, s.step", args...)
}

func scanUsageStep(row rowScanner) (core.UsageStep, error) {
	var step core.UsageStep
	var cost, savings sql.NullFloat64
	var createdAt string
	if err := row.Scan(&step.SessionID, &step.RunID, &step.ProviderID, &step.Provider, &step.Model,
		&step.PromptTokens, &step.CacheReadTokens, &step.CacheWriteTokens, &step.OutputTokens, &step.ReasoningTokens,
		&cost, &savings, &createdAt); err != nil {
		return core.UsageStep{}, err
	}
	step.CostUSD, step.CacheSavingsUSD = scannedFloat(cost), scannedFloat(savings)
	step.CreatedAt = mustParseTime(createdAt)
	return step, nil
}

// SpentUSD sums the priced cost of the steps filter picks.
func (s *SQLiteStore) SpentUSD(ctx context.Context, filter core.UsageFilter) (float64, error) {
	query, args := usageQuery("SELECT COALESCE(SUM(s.cost_usd), 0)", filter)
	var spent float64
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&spent); err != nil {
		return 0, fmt.Errorf("store: sum spend: %w", err)
	}
	return spent, nil
}

func nullableFloat(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func scannedFloat(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	return &value.Float64
}
