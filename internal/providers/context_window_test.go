package providers

import "testing"

func TestUnknownModelsGetA128kWindow(t *testing.T) {
	if got := ResolveContextWindowTokens("custom-gateway", "", "mystery-model-x"); got != 128_000 {
		t.Fatalf("window of an unknown model = %d, want 128000", got)
	}
}

func TestCurrentClaudeModelsHaveTheirWindowWithoutAListing(t *testing.T) {
	for model, want := range map[string]int{
		"claude-sonnet-5-5": 1_000_000, "claude-opus-5-5": 1_000_000, "claude-haiku-5-5": 1_000_000, "claude-fable-5-2": 1_000_000,
		"claude-opus-4-8": 1_000_000, "claude-sonnet-4-6": 1_000_000, "claude-sonnet-4-5-20250929": 200_000, "claude-haiku-4-5": 200_000,
	} {
		if got := ResolveContextWindowTokens("anthropic-window-test", TypeAnthropic, model); got != want {
			t.Errorf("window of %s = %d, want %d", model, got, want)
		}
	}
}
