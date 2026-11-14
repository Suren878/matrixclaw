package sessionllm

import (
	"testing"
	"time"

	"github.com/Suren878/matrixclaw/internal/providers"
)

func TestTheUsersPriceWinsForTheModelThenForEveryModel(t *testing.T) {
	registry := New("local", []ProviderSpec{
		{ID: "local", Name: "Local", Type: providers.TypeOpenAICompat, BaseURL: "http://127.0.0.1:8000/v1", Model: "qwen", Prices: map[string]providers.Rates{
			"*":       {},
			"premium": {Input: 1, CachedInput: 0.1, CacheWrite: 1, Output: 2},
		}},
		{ID: "openai", Model: "gpt-5.4-mini"},
	})
	now := time.Now()
	if price, ok := registry.Price("local", "Premium", now); !ok || price.Input != 1 {
		t.Fatalf("premium = %+v, %v; want its own price", price, ok)
	}
	if price, ok := registry.Price("local", "qwen", now); !ok || price.Rates != (providers.Rates{}) {
		t.Fatalf("qwen = %+v, %v; want the provider-wide zero price", price, ok)
	}
	if price, ok := registry.Price("openai", "gpt-5.4-mini", now); !ok || price.Input != 0.75 {
		t.Fatalf("openai = %+v, %v; want the built-in price", price, ok)
	}
	if _, ok := registry.Price("unknown", "gpt-5.4-mini", now); ok {
		t.Fatal("an unconfigured provider has a price")
	}
}
