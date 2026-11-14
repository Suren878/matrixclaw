package providers

import (
	"regexp"
	"strings"
	"time"
)

// Rates are USD per million tokens. CachedInput prices prompt tokens read from
// the provider's cache, CacheWrite those written to it.
type Rates struct {
	Input       float64 `json:"input"`
	CachedInput float64 `json:"cached_input"`
	CacheWrite  float64 `json:"cache_write"`
	Output      float64 `json:"output"`
}

// PriceOverride replaces the base rates for a request whose whole prompt has
// at least MinPromptTokens tokens and, when the window is set, that is made
// within UTCStart to UTCEnd (minutes after midnight UTC, wrapping past
// midnight), on weekdays only when Weekdays is set.
type PriceOverride struct {
	Rates
	MinPromptTokens int64 `json:"min_prompt_tokens,omitempty"`
	UTCStart        int   `json:"utc_start,omitempty"`
	UTCEnd          int   `json:"utc_end,omitempty"`
	Weekdays        bool  `json:"weekdays,omitempty"`
}

// ModelPrice is what a model's tokens cost: the base rates, or the matching
// override with the highest MinPromptTokens.
type ModelPrice struct {
	Rates
	Overrides []PriceOverride `json:"overrides,omitempty"`
}

// StepCost is what one generation cost in USD, and what its cache reads and
// writes saved against the uncached input rate (negative when writes cost more).
type StepCost struct {
	Cost         float64
	CacheSavings float64
}

// Cost prices usage made at at.
func (p ModelPrice) Cost(usage Usage, at time.Time) StepCost {
	rates := p.ratesFor(usage.PromptTokens, at.UTC())
	uncached := max(usage.PromptTokens-usage.CacheReadTokens-usage.CacheWriteTokens, 0)
	cost := float64(uncached)*rates.Input + float64(usage.CacheReadTokens)*rates.CachedInput +
		float64(usage.CacheWriteTokens)*rates.CacheWrite + float64(usage.OutputTokens)*rates.Output
	saved := float64(usage.CacheReadTokens)*(rates.Input-rates.CachedInput) +
		float64(usage.CacheWriteTokens)*(rates.Input-rates.CacheWrite)
	return StepCost{Cost: cost / 1e6, CacheSavings: saved / 1e6}
}

func (p ModelPrice) ratesFor(promptTokens int64, at time.Time) Rates {
	rates, best := p.Rates, int64(-1)
	for _, override := range p.Overrides {
		if promptTokens >= override.MinPromptTokens && override.MinPromptTokens > best && override.applies(at) {
			rates, best = override.Rates, override.MinPromptTokens
		}
	}
	return rates
}

func (o PriceOverride) applies(at time.Time) bool {
	if o.Weekdays && (at.Weekday() == time.Saturday || at.Weekday() == time.Sunday) {
		return false
	}
	if o.UTCStart == o.UTCEnd {
		return true
	}
	minute := at.Hour()*60 + at.Minute()
	if o.UTCStart < o.UTCEnd {
		return minute >= o.UTCStart && minute < o.UTCEnd
	}
	return minute >= o.UTCStart || minute < o.UTCEnd
}

// ResolveModelPrice is the list price of a provider's model at at: the
// provider's own listing first, then the built-in table. false means the price
// is unknown.
func ResolveModelPrice(providerID string, providerType string, modelID string, at time.Time) (ModelPrice, bool) {
	providerID = NormalizeProviderID(providerID)
	modelID = NormalizeModelID(providerID, providerType, modelID)
	if learned, ok := lookupLearnedMetadata(providerID, modelID); ok && learned.Price != nil {
		return *learned.Price, true
	}
	return builtinModelPrice(providerID, modelID, at)
}

// snapshotSuffix is the date a dated model snapshot ends with, such as
// -2026-03-17 or -20250929; a snapshot costs what its model does.
var snapshotSuffix = regexp.MustCompile(`-(\d{4}-\d{2}-\d{2}|\d{8})$`)

func builtinModelPrice(providerID string, modelID string, at time.Time) (ModelPrice, bool) {
	model := strings.ToLower(strings.TrimSpace(modelID))
	if price, ok := lookupBuiltinPrice(providerID, model, at); ok {
		return price, true
	}
	if base := snapshotSuffix.ReplaceAllString(model, ""); base != model {
		return lookupBuiltinPrice(providerID, base, at)
	}
	return ModelPrice{}, false
}

// lookupBuiltinPrice takes the latest entry for the model that is in effect at at.
func lookupBuiltinPrice(providerID string, model string, at time.Time) (ModelPrice, bool) {
	var found *builtinPrice
	for i := range builtinPrices {
		entry := &builtinPrices[i]
		if entry.provider != providerID || !entry.from.IsZero() && at.Before(entry.from) {
			continue
		}
		for _, name := range entry.models {
			prefix, wildcard := strings.CutSuffix(name, "*")
			matches := name == model || wildcard && strings.HasPrefix(model, prefix)
			if matches && (found == nil || entry.from.After(found.from)) {
				found = entry
			}
		}
	}
	if found == nil {
		return ModelPrice{}, false
	}
	return found.price, true
}
