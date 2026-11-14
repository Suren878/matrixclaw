package providers

import (
	"strings"
	"testing"
)

func TestClaudeModelsOfferTheEffortsTheirThinkingTakes(t *testing.T) {
	for model, want := range map[string]string{
		"claude-3-5-sonnet-20241022": "",
		"claude-3-7-sonnet-20250219": "low,medium,high",
		"claude-sonnet-4-20250514":   "low,medium,high",
		"claude-haiku-4-5":           "low,medium,high",
		"claude-sonnet-4-6":          "low,medium,high",
		"claude-opus-4-7":            "low,medium,high,xhigh",
		"claude-opus-5-5":            "low,medium,high,xhigh",
		"claude-fable-5-2":           "low,medium,high,xhigh",
		"glm-4.6":                    "",
	} {
		if got := strings.Join(ReasoningEffortsForModel("anthropic", TypeAnthropic, model), ","); got != want {
			t.Errorf("%s efforts = %q, want %q", model, got, want)
		}
	}
}
