package providers

import "time"

// builtinPrice is a provider's list price for its models from a date on (zero:
// always). A name ending in * matches every model it starts.
type builtinPrice struct {
	provider string
	models   []string
	from     time.Time
	price    ModelPrice
}

// rates builds Rates; cache writes cost the input rate where a provider lists
// no write price.
func rates(input, cachedInput, cacheWrite, output float64) Rates {
	return Rates{Input: input, CachedInput: cachedInput, CacheWrite: cacheWrite, Output: output}
}

func flat(r Rates) ModelPrice { return ModelPrice{Rates: r} }

// longContext prices the whole request at long once its prompt has at least
// minPrompt tokens.
func longContext(r Rates, minPrompt int64, long Rates) ModelPrice {
	return ModelPrice{Rates: r, Overrides: []PriceOverride{{Rates: long, MinPromptTokens: minPrompt}}}
}

// deepSeekPeak is DeepSeek's peak price: 01:00-04:00 and 06:00-10:00 UTC,
// Monday to Friday. Chinese public holidays, billed off-peak, count as peak here.
func deepSeekPeak(offPeak Rates, peak Rates) ModelPrice {
	return ModelPrice{Rates: offPeak, Overrides: []PriceOverride{
		{Rates: peak, UTCStart: 60, UTCEnd: 240, Weekdays: true},
		{Rates: peak, UTCStart: 360, UTCEnd: 600, Weekdays: true},
	}}
}

func day(year int, month time.Month, d int) time.Time {
	return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
}

// builtinPrices are Standard-tier list prices read from each provider's
// pricing page, named above its rows, on 2026-11-14.
var builtinPrices = []builtinPrice{
	// developers.openai.com/api/docs/pricing
	{provider: "openai", models: []string{"gpt-6-astra"}, price: flat(rates(10, 1, 12.5, 50))},
	{provider: "openai", models: []string{"gpt-6.1-sol"}, price: flat(rates(2, 0.1, 2.5, 10))},
	{provider: "openai", models: []string{"gpt-6.1-terra"}, price: flat(rates(1, 0.05, 1.25, 5))},
	{provider: "openai", models: []string{"gpt-6-sol"}, price: flat(rates(2, 0.2, 2.5, 10))},
	{provider: "openai", models: []string{"gpt-6-luna"}, price: flat(rates(0.1, 0.01, 0.125, 0.5))},
	{provider: "openai", models: []string{"gpt-5.6-terra"}, price: flat(rates(2, 0.2, 2.5, 12))},
	{provider: "openai", models: []string{"gpt-5.6-luna"}, price: flat(rates(0.2, 0.02, 0.25, 1.2))},
	{provider: "openai", models: []string{"gpt-5.5"}, price: longContext(rates(5, 0.5, 5, 30), 272_001, rates(10, 1, 10, 45))},
	{provider: "openai", models: []string{"gpt-5.4"}, price: longContext(rates(2.5, 0.25, 2.5, 15), 272_001, rates(5, 0.5, 5, 22.5))},
	{provider: "openai", models: []string{"gpt-5.4-mini"}, price: flat(rates(0.75, 0.075, 0.75, 4.5))},
	{provider: "openai", models: []string{"gpt-5.4-nano"}, price: flat(rates(0.2, 0.02, 0.2, 1.25))},
	{provider: "openai", models: []string{"gpt-5.3-codex", "gpt-5.2"}, price: flat(rates(1.75, 0.175, 1.75, 14))},
	{provider: "openai", models: []string{"gpt-5.1", "gpt-5"}, price: flat(rates(1.25, 0.125, 1.25, 10))},
	{provider: "openai", models: []string{"gpt-5-mini"}, price: flat(rates(0.25, 0.025, 0.25, 2))},
	{provider: "openai", models: []string{"gpt-5-nano"}, price: flat(rates(0.05, 0.005, 0.05, 0.4))},
	{provider: "openai", models: []string{"gpt-4.1", "o3"}, price: flat(rates(2, 0.5, 2, 8))},
	{provider: "openai", models: []string{"gpt-4.1-mini"}, price: flat(rates(0.4, 0.1, 0.4, 1.6))},
	{provider: "openai", models: []string{"gpt-4o"}, price: flat(rates(2.5, 1.25, 2.5, 10))},
	{provider: "openai", models: []string{"gpt-4o-mini"}, price: flat(rates(0.15, 0.075, 0.15, 0.6))},

	// platform.claude.com/docs/en/about-claude/pricing, 5-minute cache writes
	{provider: "anthropic", models: []string{"claude-fable-5-2", "claude-mythos-5-2"}, price: flat(rates(8, 0.2, 10, 40))},
	{provider: "anthropic", models: []string{"claude-fable-5-1", "claude-mythos-5-1"}, price: flat(rates(10, 0.25, 12.5, 50))},
	{provider: "anthropic", models: []string{"claude-fable-5", "claude-mythos-5"}, price: flat(rates(10, 1, 12.5, 50))},
	{provider: "anthropic", models: []string{"claude-opus-5-5"}, price: flat(rates(4, 0.2, 5, 20))},
	{provider: "anthropic", models: []string{"claude-opus-5", "claude-opus-4-8", "claude-opus-4-7", "claude-opus-4-6", "claude-opus-4-5"}, price: flat(rates(5, 0.5, 6.25, 25))},
	{provider: "anthropic", models: []string{"claude-opus-4-1", "claude-opus-4"}, price: flat(rates(15, 1.5, 18.75, 75))},
	{provider: "anthropic", models: []string{"claude-sonnet-5-5"}, price: flat(rates(2, 0.1, 2.5, 10))},
	{provider: "anthropic", models: []string{"claude-sonnet-5"}, price: flat(rates(2, 0.2, 2.5, 10))},
	{provider: "anthropic", models: []string{"claude-sonnet-4-6", "claude-sonnet-4-5", "claude-sonnet-4"}, price: flat(rates(3, 0.3, 3.75, 15))},
	{provider: "anthropic", models: []string{"claude-haiku-5-5"}, price: longContext(rates(0.1, 0.01, 0.125, 0.5), 100_001, rates(0.5, 0.05, 0.625, 2.5))},
	{provider: "anthropic", models: []string{"claude-haiku-4-5"}, price: flat(rates(1, 0.1, 1.25, 5))},

	// ai.google.dev/gemini-api/docs/pricing, paid tier, text input
	{provider: "gemini", models: []string{"gemini-4-carbon", "gemini-4-argon"}, price: flat(rates(2, 0.1, 2, 10))},
	{provider: "gemini", models: []string{"gemini-4-carbon", "gemini-4-argon"}, from: day(2026, time.December, 1), price: flat(rates(4, 0.2, 4, 20))},
	{provider: "gemini", models: []string{"gemini-4-hydrogen"}, price: flat(rates(1.5, 0.075, 1.5, 7.5))},
	{provider: "gemini", models: []string{"gemini-3.8-flash", "gemini-3.6-flash"}, price: flat(rates(0.75, 0.075, 0.75, 3.75))},
	{provider: "gemini", models: []string{"gemini-3.8-flash", "gemini-3.6-flash"}, from: day(2027, time.January, 1), price: flat(rates(1.5, 0.15, 1.5, 7.5))},
	{provider: "gemini", models: []string{"gemini-3.5-flash-lite", "gemini-2.5-flash"}, price: flat(rates(0.3, 0.03, 0.3, 2.5))},
	{provider: "gemini", models: []string{"gemini-3.1-pro-preview"}, price: longContext(rates(2, 0.2, 2, 12), 200_001, rates(4, 0.4, 4, 18))},
	{provider: "gemini", models: []string{"gemini-3-flash-preview"}, price: flat(rates(0.5, 0.05, 0.5, 3))},
	{provider: "gemini", models: []string{"gemini-3.1-flash-lite"}, price: flat(rates(0.25, 0.025, 0.25, 1.5))},
	{provider: "gemini", models: []string{"gemini-2.5-pro"}, price: longContext(rates(1.25, 0.125, 1.25, 10), 200_001, rates(2.5, 0.25, 2.5, 15))},
	// From December 1, 2026 gemini-2.5-pro is routed to and billed as gemini-3.8-flash.
	{provider: "gemini", models: []string{"gemini-2.5-pro"}, from: day(2026, time.December, 1), price: flat(rates(0.75, 0.075, 0.75, 3.75))},
	{provider: "gemini", models: []string{"gemini-2.5-pro"}, from: day(2027, time.January, 1), price: flat(rates(1.5, 0.15, 1.5, 7.5))},
	{provider: "gemini", models: []string{"gemini-2.5-flash-lite"}, price: flat(rates(0.1, 0.01, 0.1, 0.4))},
	// Gemma is free of charge and not offered on the paid tier.
	{provider: "gemini", models: []string{"gemma-*"}, price: flat(Rates{})},

	// api-docs.deepseek.com/quick_start/pricing
	{provider: "deepseek", models: []string{"deepseek-flash", "deepseek-v4-flash"}, price: deepSeekPeak(rates(0.15, 0.003, 0.15, 0.6), rates(0.3, 0.006, 0.3, 1.2))},
	{provider: "deepseek", models: []string{"deepseek-v4-pro"}, price: deepSeekPeak(rates(0.66, 0.022, 0.66, 1.98), rates(1.32, 0.044, 1.32, 3.96))},

	// docs.x.ai/docs/models
	{provider: "xai", models: []string{"grok-4.7", "grok-4.6"}, price: longContext(rates(2, 0.5, 2, 6), 200_000, rates(4, 1, 4, 12))},
	{provider: "xai", models: []string{"grok-4.5", "grok-4.5-latest", "grok-build-latest"}, price: longContext(rates(2, 0.3, 2, 6), 200_000, rates(4, 0.6, 4, 12))},
	{provider: "xai", models: []string{
		"grok-4.3", "grok-4.3-latest",
		"grok-4.20", "grok-4.20-0309", "grok-4.20-reasoning", "grok-4.20-0309-reasoning",
		"grok-4.20-non-reasoning", "grok-4.20-0309-non-reasoning",
		"grok-4.20-multi-agent", "grok-4.20-multi-agent-0309",
	}, price: longContext(rates(1.25, 0.2, 1.25, 2.5), 200_000, rates(2.5, 0.4, 2.5, 5))},
	{provider: "xai", models: []string{"grok-build-0.1", "grok-code-fast-1", "grok-code-fast"}, price: longContext(rates(1, 0.2, 1, 2), 200_000, rates(2, 0.4, 2, 4))},

	// docs.z.ai/guides/overview/pricing
	{provider: "zai", models: []string{"glm-5.3", "glm-5.2", "glm-5.1"}, price: flat(rates(1.4, 0.26, 1.4, 4.4))},
	{provider: "zai", models: []string{"glm-5.3-flash"}, price: flat(rates(0.15, 0.03, 0.15, 0.5))},
	{provider: "zai", models: []string{"glm-5.3-flashx"}, price: flat(rates(0.37, 0.075, 0.37, 1.25))},
	{provider: "zai", models: []string{"glm-5"}, price: flat(rates(1, 0.2, 1, 3.2))},
	{provider: "zai", models: []string{"glm-4.7", "glm-4.6", "glm-4.5"}, price: flat(rates(0.6, 0.11, 0.6, 2.2))},
	{provider: "zai", models: []string{"glm-4.7-flashx"}, price: flat(rates(0.07, 0.01, 0.07, 0.4))},
	{provider: "zai", models: []string{"glm-4.5-x"}, price: flat(rates(2.2, 0.45, 2.2, 8.9))},
	{provider: "zai", models: []string{"glm-4.5-air"}, price: flat(rates(0.2, 0.03, 0.2, 1.1))},
	{provider: "zai", models: []string{"glm-4.5-airx"}, price: flat(rates(1.1, 0.22, 1.1, 4.5))},
	{provider: "zai", models: []string{"glm-4.7-flash", "glm-4.5-flash"}, price: flat(Rates{})},
}
