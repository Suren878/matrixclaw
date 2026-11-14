package anthropic

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Suren878/matrixclaw/internal/providers"
)

// interleavedThinkingBeta lets a budget-thinking model think between tool calls.
const interleavedThinkingBeta = "interleaved-thinking-2025-05-14"

// thinkingBudgets is the budget_tokens each reasoning effort asks of a model
// that thinks against a fixed budget.
var thinkingBudgets = map[string]int64{
	providers.ReasoningEffortLow:    2048,
	providers.ReasoningEffortMedium: 8192,
	providers.ReasoningEffortHigh:   16384,
}

const minThinkingBudget = 1024

// requestThinking asks the model to think at the runtime's reasoning effort:
// adaptive thinking with summarized text and the effort, or on older models a
// budget of at most three quarters of max_tokens.
func (r *Runtime) requestThinking(payload *anthropicRequest) {
	if r.effort == "" || r.thinkingRejected.Load() {
		return
	}
	switch providers.AnthropicThinkingFor(r.Model) {
	case providers.AnthropicThinkingAdaptive:
		payload.Thinking = &anthropicThinking{Type: "adaptive", Display: "summarized"}
		payload.Output = &anthropicOutput{Effort: r.effort}
	case providers.AnthropicThinkingBudget:
		if budget := min(thinkingBudgets[r.effort], payload.MaxTokens*3/4); budget >= minThinkingBudget {
			payload.Thinking = &anthropicThinking{Type: "enabled", BudgetTokens: budget}
		}
	}
}

// rejectsThinking reports a bad request about thinking: a replayed block or
// its signature, or the thinking and effort fields themselves.
func rejectsThinking(err error) bool {
	var apiErr *providers.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest && apiErr.Status != http.StatusUnprocessableEntity {
		return false
	}
	message := strings.ToLower(apiErr.Message)
	for _, marker := range []string{"thinking", "signature", "effort", "output_config"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}
