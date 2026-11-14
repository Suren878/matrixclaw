package agent

import (
	"context"
	"errors"
	"fmt"

	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// Fallback is a model a run moves on to when its model keeps failing; Label
// names it to the user ("OpenAI, model gpt-5.4-mini").
type Fallback struct {
	Model        Model
	WindowTokens int
	Label        string
}

// FallbackStopReason marks, in run_steps, the model a run left for a fallback.
const FallbackStopReason = "fallback"

// fallbackHelps reports an error another model may not share: the provider
// refused the key or quota, stayed overloaded or kept failing in transit.
func fallbackHelps(err error) bool {
	if errors.Is(err, providers.ErrMalformedToolCall) || errors.Is(err, ErrContextExhausted) {
		return false
	}
	switch kind, _ := providers.ClassifyError(err); kind {
	case providers.ErrorAuth, providers.ErrorQuota, providers.ErrorRateLimit, providers.ErrorOverloaded, providers.ErrorTransient:
		return true
	default:
		return false
	}
}

// fallBack moves the run to its next fallback after its model failed with err:
// the failed reply is sealed, the model left is recorded as a fallback step,
// and a note tells the user and the model. False when no fallback applies.
func (r *run) fallBack(ctx context.Context, gen generation, err error) (bool, error) {
	if ctx.Err() != nil || r.state.Fallbacks >= len(r.task.Fallbacks) || !fallbackHelps(err) {
		return false, nil
	}
	provider, model := modelIdentity(r.task.Model).Provider, modelIdentity(r.task.Model).Model
	next := r.task.Fallbacks[r.state.Fallbacks]
	r.state.Fallbacks++
	r.state.Steps--
	r.useFallback(next)
	switch {
	case !ToolUseAllowed(next.Model):
		r.tools = nil
	case r.tools == nil:
		r.offerTools(r.Tools.Specs(ctx), nil)
	}
	r.Journal.RecordStep(ctx, Step{RunID: r.task.RunID, Model: model, Provider: provider, StopReason: FallbackStopReason, Fallback: r.state.Fallbacks - 1})
	if err := r.dropPartial(ctx, gen, "Generation failed; the run moved on to "+next.Label+"."); err != nil {
		return false, err
	}
	note := fmt.Sprintf("The model failed (%v). The run continues on %s.", err, next.Label)
	if model != "" {
		note = fmt.Sprintf("%s failed (%v). The run continues on %s.", model, err, next.Label)
	}
	return true, r.appendEngineMessage(ctx, transcript.OriginEngine, note)
}

// useFallback makes fallback the run's model; what the run learned about the
// previous model's window and output limit no longer holds.
func (r *run) useFallback(fallback Fallback) {
	r.task.Model, r.task.WindowTokens = fallback.Model, fallback.WindowTokens
	r.state.LearnedLimit, r.state.OutputLimit, r.anchor = 0, 0, nil
}
