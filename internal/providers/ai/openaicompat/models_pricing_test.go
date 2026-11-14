package openaicompat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/providers"
)

func TestListModelsLearnsTheListingsPrices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[
			{"id":"vendor/priced","pricing":{"prompt":"0.000003","completion":"0.000015","input_cache_read":"0.0000003","input_cache_write":"0.00000375",
				"overrides":[{"min_prompt_tokens":200000,"prompt":"0.000006","completion":"0.0000225","input_cache_read":"0.0000006","input_cache_write":"0.0000075"}]}},
			{"id":"vendor/free:free","pricing":{"prompt":"0","completion":"0"}},
			{"id":"router/auto","pricing":{"prompt":"-1","completion":"-1"}},
			{"id":"vendor/unpriced"}
		]}`))
	}))
	defer server.Close()
	if _, err := ListModels(context.Background(), providers.RuntimeConfig{ProviderID: "priced-router", APIKey: "test", BaseURL: server.URL}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()

	price, ok := providers.ResolveModelPrice("priced-router", providers.TypeOpenAICompat, "vendor/priced", now)
	if !ok {
		t.Fatal("listed price not learned")
	}
	short := price.Cost(providers.Usage{PromptTokens: 100_000, CacheReadTokens: 50_000, OutputTokens: 10_000}, now).Cost
	long := price.Cost(providers.Usage{PromptTokens: 200_000}, now).Cost
	if short < 0.315-1e-9 || short > 0.315+1e-9 || long < 1.2-1e-9 || long > 1.2+1e-9 {
		t.Fatalf("short = %v, want 0.315; long = %v, want 1.2", short, long)
	}
	if free, ok := providers.ResolveModelPrice("priced-router", providers.TypeOpenAICompat, "vendor/free:free", now); !ok || free.Rates != (providers.Rates{}) {
		t.Fatalf("free model = %+v, %v; want a zero price", free, ok)
	}
	for _, model := range []string{"router/auto", "vendor/unpriced"} {
		if _, ok := providers.ResolveModelPrice("priced-router", providers.TypeOpenAICompat, model, now); ok {
			t.Errorf("%s has a price, want unknown", model)
		}
	}
}
