package providers

import (
	"regexp"
	"strconv"
	"strings"
)

// AnthropicThinking is how a Messages API model is asked to think.
type AnthropicThinking int

const (
	AnthropicThinkingNone     AnthropicThinking = iota // not a Claude model, or Claude 3.5 and older
	AnthropicThinkingBudget                            // thinking.type "enabled" with budget_tokens: Claude 3.7 to 4.5
	AnthropicThinkingAdaptive                          // thinking.type "adaptive" with output_config.effort: Claude 4.6 and later
)

var (
	claudeModelPattern  = regexp.MustCompile(`^claude-(opus|sonnet|haiku|fable|mythos)-(\d+)(?:[-.](\d{1,2}))?(?:-|$)`)
	claudeLegacyPattern = regexp.MustCompile(`^claude-(\d)(?:[-.](\d))?(?:-|$)`)
)

// AnthropicThinkingFor is the thinking mode of modelID. Every Claude model
// newer than the ones named here thinks adaptively.
func AnthropicThinkingFor(modelID string) AnthropicThinking {
	thinking, _ := anthropicThinkingVersion(modelID)
	return thinking
}

// anthropicThinkingVersion also reports whether the model takes the xhigh
// effort (Claude 4.7 and later, Fable and Mythos 5 and later).
func anthropicThinkingVersion(modelID string) (AnthropicThinking, bool) {
	modelID = strings.ToLower(strings.TrimSpace(modelID))
	if !strings.HasPrefix(modelID, "claude-") || strings.HasPrefix(modelID, "claude-instant") {
		return AnthropicThinkingNone, false
	}
	if match := claudeLegacyPattern.FindStringSubmatch(modelID); match != nil {
		if match[1] == "3" && match[2] == "7" {
			return AnthropicThinkingBudget, false
		}
		return AnthropicThinkingNone, false
	}
	match := claudeModelPattern.FindStringSubmatch(modelID)
	if match == nil {
		return AnthropicThinkingAdaptive, false
	}
	major, _ := strconv.Atoi(match[2])
	minor, _ := strconv.Atoi(match[3])
	switch {
	case major < 4, major == 4 && minor < 6:
		return AnthropicThinkingBudget, false
	case major == 4 && minor == 6:
		return AnthropicThinkingAdaptive, false
	default:
		return AnthropicThinkingAdaptive, true
	}
}

func anthropicReasoningEfforts(modelID string) []string {
	thinking, xhigh := anthropicThinkingVersion(modelID)
	if thinking == AnthropicThinkingNone {
		return nil
	}
	efforts := ReasoningEfforts()
	if xhigh {
		efforts = append(efforts, ReasoningEffortXHigh)
	}
	return efforts
}
