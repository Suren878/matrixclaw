package providers

import (
	"math"
	"testing"
	"time"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestStepCostPricesEachKindOfTokenAndTheCacheSavings(t *testing.T) {
	price := ModelPrice{Rates: Rates{Input: 3, CachedInput: 0.3, CacheWrite: 3.75, Output: 15}}
	usage := Usage{PromptTokens: 1_000_000, CacheReadTokens: 600_000, CacheWriteTokens: 100_000, OutputTokens: 200_000, ReasoningTokens: 50_000}

	got := price.Cost(usage, time.Now())

	// 300k uncached at 3, 600k read at 0.3, 100k written at 3.75, 200k out at 15.
	if want := 0.9 + 0.18 + 0.375 + 3.0; !near(got.Cost, want) {
		t.Fatalf("cost = %v, want %v", got.Cost, want)
	}
	// Reads saved 600k * 2.7, writes cost 100k * 0.75 more.
	if want := 1.62 - 0.075; !near(got.CacheSavings, want) {
		t.Fatalf("cache savings = %v, want %v", got.CacheSavings, want)
	}
}

func TestALongPromptIsPricedAtTheLongContextRatesWhole(t *testing.T) {
	price, ok := ResolveModelPrice("xai", "", "grok-4.3", time.Now())
	if !ok {
		t.Fatal("grok-4.3 has no built-in price")
	}
	short := price.Cost(Usage{PromptTokens: 199_999, OutputTokens: 1000}, time.Now())
	long := price.Cost(Usage{PromptTokens: 200_000, OutputTokens: 1000}, time.Now())
	if !near(short.Cost, (199_999*1.25+1000*2.5)/1e6) || !near(long.Cost, (200_000*2.5+1000*5)/1e6) {
		t.Fatalf("short = %v, long = %v", short.Cost, long.Cost)
	}
}

func TestDeepSeekPeakHoursCostDoubleOnWeekdaysOnly(t *testing.T) {
	usage := Usage{PromptTokens: 1_000_000}
	cost := func(at time.Time) float64 {
		price, ok := ResolveModelPrice("deepseek", "", "deepseek-v4-flash", at)
		if !ok {
			t.Fatal("deepseek-v4-flash has no built-in price")
		}
		return price.Cost(usage, at).Cost
	}
	wednesday := time.Date(2026, time.November, 11, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		at   time.Time
		want float64
	}{
		{wednesday.Add(30 * time.Minute), 0.15},
		{wednesday.Add(2 * time.Hour), 0.3},
		{wednesday.Add(5 * time.Hour), 0.15},
		{wednesday.Add(9*time.Hour + 59*time.Minute), 0.3},
		{wednesday.Add(10 * time.Hour), 0.15},
		{wednesday.AddDate(0, 0, 3).Add(2 * time.Hour), 0.15},
	} {
		if got := cost(tc.at); !near(got, tc.want) {
			t.Errorf("%s: cost = %v, want %v", tc.at.Format(time.RFC3339), got, tc.want)
		}
	}
}

func TestAScheduledPriceChangeAppliesFromItsDate(t *testing.T) {
	before, _ := ResolveModelPrice("gemini", "", "models/gemini-4-carbon", time.Date(2026, time.November, 30, 23, 0, 0, 0, time.UTC))
	after, _ := ResolveModelPrice("gemini", "", "models/gemini-4-carbon", time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC))
	if before.Input != 2 || after.Input != 4 {
		t.Fatalf("input before = %v, after = %v; want 2 then 4", before.Input, after.Input)
	}
}

func TestBuiltinPricesAnswerOnlyForTheirProvider(t *testing.T) {
	now := time.Now()
	if price, ok := ResolveModelPrice("openai", "", "gpt-5.4-mini-2026-03-17", now); !ok || price.Input != 0.75 {
		t.Fatalf("dated snapshot = %+v, %v; want gpt-5.4-mini's price", price, ok)
	}
	if price, ok := ResolveModelPrice("gemini", "", "gemma-4-31b-it", now); !ok || price.Rates != (Rates{}) {
		t.Fatalf("gemma = %+v, %v; want free", price, ok)
	}
	for _, tc := range []struct{ provider, providerType, model string }{
		{"my-gateway", TypeOpenAICompat, "gpt-5.4-mini"},
		{"openai-codex", "", "gpt-5.4"},
		{"openai", "", "gpt-unlisted"},
		{"zai", "", "glm-5-turbo"},
	} {
		if price, ok := ResolveModelPrice(tc.provider, tc.providerType, tc.model, now); ok {
			t.Errorf("%s %s = %+v, want unknown", tc.provider, tc.model, price)
		}
	}
}

func TestAListedPriceBeatsTheBuiltinOne(t *testing.T) {
	listed := ModelPrice{Rates: Rates{Input: 1, CachedInput: 0.1, CacheWrite: 1, Output: 2}}
	RegisterModelMetadata("openai", "gpt-5.4-nano", ModelMetadataRegistration{Price: &listed})
	t.Cleanup(func() {
		learnedMetadata.Lock()
		delete(learnedMetadata.values["openai"], "gpt-5.4-nano")
		learnedMetadata.Unlock()
	})
	if price, ok := ResolveModelPrice("openai", "", "gpt-5.4-nano", time.Now()); !ok || price.Input != 1 {
		t.Fatalf("price = %+v, %v; want the listing's", price, ok)
	}
}
