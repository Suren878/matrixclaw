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

// fallBack moves the run to its next fallback after a step's generation
// failed with err: the step is generated again there and the failed reply is
// sealed. False when no fallback applies.
func (r *run) fallBack(ctx context.Context, gen generation, err error) (bool, error) {
	next, ok := r.nextFallback(ctx, err)
	if !ok {
		return false, nil
	}
	r.state.Steps--
	if err := r.dropPartial(ctx, gen, "Generation failed; the run moved on to "+next.Label+"."); err != nil {
		return false, err
	}
	return true, r.moveTo(ctx, next, err)
}

// nextFallback is the fallback a run moves on to after its model failed with
// err; false when none is left or another model would fail the same way.
func (r *run) nextFallback(ctx context.Context, err error) (Fallback, bool) {
	if ctx.Err() != nil || r.state.Fallbacks >= len(r.task.Fallbacks) || !fallbackHelps(err) {
		return Fallback{}, false
	}
	return r.task.Fallbacks[r.state.Fallbacks], true
}

// moveTo makes next the run's model after its model failed with err: the
// model left is recorded as a fallback step, and a note tells the user and
// the model.
func (r *run) moveTo(ctx context.Context, next Fallback, err error) error {
	left := modelIdentity(r.task.Model)
	r.Journal.RecordStep(ctx, Step{RunID: r.task.RunID, Model: left.Model, Provider: left.Provider, StopReason: FallbackStopReason, Fallback: r.state.Fallbacks})
	r.state.Fallbacks++
	r.useFallback(next)
	switch {
	case !ToolUseAllowed(next.Model):
		r.tools = nil
	case r.tools == nil && r.Tools != nil:
		_, messages := r.history.window()
		r.offerTools(r.Tools.Specs(ctx), messages)
	}
	note := fmt.Sprintf("The model failed (%v). The run continues on %s.", err, next.Label)
	if left.Model != "" {
		note = fmt.Sprintf("%s failed (%v). The run continues on %s.", left.Model, err, next.Label)
	}
	return r.appendEngineMessage(ctx, transcript.OriginEngine, note)
}

// useFallback makes fallback the run's model; what the run learned about the
// previous model's window and output limit no longer holds.
func (r *run) useFallback(fallback Fallback) {
	r.task.Model, r.task.WindowTokens = fallback.Model, fallback.WindowTokens
	r.state.LearnedLimit, r.state.OutputLimit, r.anchor = 0, 0, nil
}
