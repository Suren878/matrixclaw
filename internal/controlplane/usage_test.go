package controlplane

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/providers"
)

func TestUsageCommandShowsCostByModelAndDayAgainstTheLimits(t *testing.T) {
	daemon := newFakeDaemon(t).on("GET /v1/sessions/{id}/usage", func(*http.Request) any {
		return core.UsageResponse{Usage: core.UsageReport{
			Summary: core.UsageTotals{Runs: 2, Steps: 5, PromptTokens: 12_000, CacheReadTokens: 9_000, OutputTokens: 800, CostUSD: 1.234, CacheSavingsUSD: 0.4, UnpricedSteps: 1},
			Models: []core.UsageModel{
				{Provider: "openai", Model: "gpt-5.4-mini", UsageTotals: core.UsageTotals{Steps: 4, PromptTokens: 11_000, OutputTokens: 700, CostUSD: 1.234}},
				{Provider: "local", Model: "qwen", UsageTotals: core.UsageTotals{Steps: 1, PromptTokens: 1000, OutputTokens: 100, UnpricedSteps: 1}},
			},
			Days:  []core.UsageDay{{Day: "2026-11-14", UsageTotals: core.UsageTotals{Steps: 5, CostUSD: 1.234, UnpricedSteps: 1}}},
			Spend: core.SpendReport{SessionSpentUSD: 1.234, SessionLimitUSD: 5, DaySpentUSD: 3.5},
		}}
	})

	text := screenOf[InfoData](t, daemon.run("/usage")).Text

	for _, want := range []string{
		"Cost: $1.23, plus 1 step whose price is unknown",
		"Cache saved: $0.40, 75% of the prompt read from cache",
		"Session limit: $1.23 of $5.00",
		"Today, all sessions: $3.50, no limit",
		"openai · gpt-5.4-mini: $1.23 · 4 steps · 11k in / 700 out",
		"local · qwen: unknown, no price for the models used · 1 step",
		"2026-11-14: $1.23, plus 1 step whose price is unknown · 5 steps",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("usage text lacks %q:\n%s", want, text)
		}
	}
}

func TestUsageDaysShowsEverySessionOverTwoWeeks(t *testing.T) {
	var days string
	daemon := newFakeDaemon(t).on("GET /v1/usage", func(r *http.Request) any {
		days = r.URL.Query().Get("days")
		return core.UsageResponse{Usage: core.UsageReport{Summary: core.UsageTotals{Steps: 3, CostUSD: 0.004}, Spend: core.SpendReport{DaySpentUSD: 0.004, DayLimitUSD: 20}}}
	})

	info := screenOf[InfoData](t, daemon.run("/usage days"))

	if days != "14" || !strings.Contains(info.Text, "Cost: $0.0040") || !strings.Contains(info.Text, "Today: $0.0040 of $20.00") {
		t.Fatalf("days = %q, info = %+v", days, info)
	}
}

func TestContextInfoShowsCachedPromptTokens(t *testing.T) {
	for _, tc := range []struct {
		usage providers.Usage
		want  string
	}{
		{providers.Usage{PromptTokens: 12_000, OutputTokens: 800}, "Last provider usage: 12k in / 800 out"},
		{providers.Usage{PromptTokens: 12_000, CacheReadTokens: 9_000, CacheWriteTokens: 1_500, OutputTokens: 800}, "Last provider usage: 12k in (9.0k cached, 1.5k written) / 800 out"},
		{providers.Usage{ProviderRaw: []byte(`{}`)}, "Last provider usage: reported"},
	} {
		usage := tc.usage
		daemon := newFakeDaemon(t).on("GET /v1/sessions/{id}/context", func(*http.Request) any {
			return core.SessionContextResponse{Context: core.ContextReport{SessionID: "s1", LastProviderUsage: &usage}}
		})

		if result := daemon.run("/context info"); !isScreen[InfoData](result) || !strings.Contains(screenOf[InfoData](t, result).Text, tc.want) {
			t.Errorf("context info=%+v, want line %q", screenOf[InfoData](t, result), tc.want)
		}
	}
}
