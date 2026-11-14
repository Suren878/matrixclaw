package core

import "time"

// UsageStep is one run_steps row as usage reads it; CostUSD and
// CacheSavingsUSD are nil when the model's price was unknown.
type UsageStep struct {
	SessionID        string
	RunID            string
	ProviderID       string
	Provider         string
	Model            string
	PromptTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	OutputTokens     int64
	ReasoningTokens  int64
	CostUSD          *float64
	CacheSavingsUSD  *float64
	CreatedAt        time.Time
}

// UsageFilter picks the steps of a session with its subagents (empty: of every
// session) made at or after Since (zero: ever).
type UsageFilter struct {
	SessionID string
	Since     time.Time
}

// UsageTotals sums steps. CostUSD and CacheSavingsUSD cover the steps whose
// price was known; UnpricedSteps had none and are left out of them.
type UsageTotals struct {
	Runs             int     `json:"runs"`
	Steps            int     `json:"steps"`
	PromptTokens     int64   `json:"prompt_tokens,omitempty"`
	CacheReadTokens  int64   `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int64   `json:"cache_write_tokens,omitempty"`
	OutputTokens     int64   `json:"output_tokens,omitempty"`
	ReasoningTokens  int64   `json:"reasoning_tokens,omitempty"`
	CostUSD          float64 `json:"cost_usd"`
	CacheSavingsUSD  float64 `json:"cache_savings_usd,omitempty"`
	UnpricedSteps    int     `json:"unpriced_steps,omitempty"`
}

// UsageRecord sums the steps of one run; Provider and Model are the last step's.
type UsageRecord struct {
	SessionID string    `json:"session_id"`
	RunID     string    `json:"run_id"`
	Provider  string    `json:"provider,omitempty"`
	Model     string    `json:"model,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	UsageTotals
}

// UsageModel sums the steps of one model; Provider is the configured
// provider, or the adapter type for steps recorded without one.
type UsageModel struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	UsageTotals
}

// UsageDay sums the steps of one day in the daemon's timezone (YYYY-MM-DD).
type UsageDay struct {
	Day string `json:"day"`
	UsageTotals
}

// UsageReport is the usage of a session with its subagents, or of the whole
// daemon: totals, by model (costliest first) and by day (oldest first). Records
// lists the runs of a session's report, oldest first.
type UsageReport struct {
	SessionID string        `json:"session_id,omitempty"`
	Summary   UsageTotals   `json:"summary"`
	Models    []UsageModel  `json:"models,omitempty"`
	Days      []UsageDay    `json:"days,omitempty"`
	Records   []UsageRecord `json:"records,omitempty"`
	Spend     SpendReport   `json:"spend"`
}

// SpendLimits cap what models may cost in USD: Session for a top-level session
// with its subagents, Day for the daemon per day. 0 is unlimited.
type SpendLimits struct {
	Session float64 `json:"session_usd,omitempty"`
	Day     float64 `json:"day_usd,omitempty"`
}

// SpendReport is what counts against the spend limits now: the top-level
// session's spend (RootSessionID, with its subagents) and the daemon's today.
type SpendReport struct {
	RootSessionID   string  `json:"root_session_id,omitempty"`
	SessionSpentUSD float64 `json:"session_spent_usd"`
	SessionLimitUSD float64 `json:"session_limit_usd,omitempty"`
	Day             string  `json:"day"`
	DaySpentUSD     float64 `json:"day_spent_usd"`
	DayLimitUSD     float64 `json:"day_limit_usd,omitempty"`
}
