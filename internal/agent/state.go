package agent

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

// wrapUpShare is the used share of a limit at which the run is told to wrap up.
const wrapUpShare = 0.8

// RunState is what a run has used and what the engine remembers between its
// steps: budget use, the loop guard's window, output-limit cuts, summaries,
// elision, learned prompt room, the notes already sent and what the run awaits.
// It is checkpointed so a parked or restarted run continues from it.
type RunState struct {
	Steps      int           `json:"steps,omitempty"`
	Tokens     int64         `json:"tokens,omitempty"`
	Active     time.Duration `json:"active,omitempty"`
	WrapUpSent bool          `json:"wrap_up_sent,omitempty"`
	// LoopRecent and LoopReplies hold the loop guard's windows of calls and
	// long replies; LoopKind, LoopTool and LoopRepeats are what it saw.
	LoopRecent  string   `json:"loop_recent,omitempty"`
	LoopReplies string   `json:"loop_replies,omitempty"`
	LoopKind    LoopKind `json:"loop_kind,omitempty"`
	LoopTool    string   `json:"loop_tool,omitempty"`
	LoopRepeats int      `json:"loop_repeats,omitempty"`
	LoopWarned  bool     `json:"loop_warned,omitempty"`
	// Continuations counts replies in a row cut by the output limit; CallCut is
	// set until the model is told a cut dropped its tool call.
	Continuations int  `json:"continuations,omitempty"`
	CallCut       bool `json:"call_cut,omitempty"`
	OutputLimit   int  `json:"output_limit,omitempty"`
	// Malformed counts replies in a row whose tool call could not be decoded.
	Malformed     int   `json:"malformed,omitempty"`
	LowYield      int   `json:"low_yield,omitempty"`
	ElidedResults int64 `json:"elided_results,omitempty"`
	ElidedImages  int64 `json:"elided_images,omitempty"`
	HistoryEdit   int64 `json:"history_edit,omitempty"`
	LearnedLimit  int   `json:"learned_limit,omitempty"`
	TodoNudged    bool  `json:"todo_nudged,omitempty"`
	// Unverified is set while files changed since the run's last successful
	// build, test or lint command; Pending names, with a project check profile,
	// the declared checks not run since files they cover changed. VerifyNudged
	// is set once the model was asked to check.
	Unverified   bool     `json:"unverified,omitempty"`
	Pending      []string `json:"pending_checks,omitempty"`
	VerifyNudged bool     `json:"verify_nudged,omitempty"`
	// StopHooks counts the replies Stop hooks held back.
	StopHooks int `json:"stop_hooks,omitempty"`
	// GoalHolds counts the replies a failed goal check held back.
	GoalHolds int `json:"goal_holds,omitempty"`
	// Await is set while the run waits for what an await call asked for.
	Await *tools.Await `json:"await,omitempty"`
	// Fallbacks is how many of the task's fallbacks the run moved on to.
	Fallbacks int `json:"fallbacks,omitempty"`
}

// IsZero reports whether the state holds nothing: a run that has not started.
func (s RunState) IsZero() bool {
	return reflect.ValueOf(s).IsZero()
}

// Carried is what the session's next run starts from: what the requests elide
// and the last history edit, so its first request looks like the last one.
func (s RunState) Carried() RunState {
	return RunState{ElidedResults: s.ElidedResults, ElidedImages: s.ElidedImages, HistoryEdit: s.HistoryEdit}
}

// active is the run's working time: what it had used before plus this Run
// call, without the time it only waited for delegated calls.
func (r *run) active() time.Duration {
	return r.task.Resume.Active + r.Now().Sub(r.started) - r.delegated
}

// prepareStep journals the engine notes due before this step's model call and
// returns the stop reason when this step is the tool-less final turn.
func (r *run) prepareStep(ctx context.Context) (StopReason, error) {
	if r.state.LoopRepeats >= loopStopRepeats {
		return StopLoopDetected, r.appendEngineMessage(ctx, transcript.OriginEngineModel, r.state.loopStopText())
	}
	spend := r.checkSpend(ctx)
	if reached := r.exhausted(spend); reached != "" {
		if spend.Reached == reached && spend.Notice != "" {
			if err := r.appendEngineMessage(ctx, transcript.OriginEngine, spend.Notice); err != nil {
				return "", err
			}
		}
		return StopBudgetExhausted, r.appendEngineMessage(ctx, transcript.OriginEngineModel, budgetStopText(reached))
	}
	if r.outputExhausted() {
		return StopBudgetExhausted, r.appendEngineMessage(ctx, transcript.OriginEngineModel, outputStopText())
	}
	if r.state.CallCut {
		if err := r.appendEngineMessage(ctx, transcript.OriginEngineModel, droppedCallText); err != nil {
			return "", err
		}
		r.state.CallCut = false
	}
	if r.state.LoopRepeats >= loopWarnRepeats && !r.state.LoopWarned {
		if err := r.appendEngineMessage(ctx, transcript.OriginEngine, r.state.loopWarningText()); err != nil {
			return "", err
		}
		r.state.LoopWarned = true
	}
	if !r.state.WrapUpSent {
		if left := r.remaining(spend); left != "" {
			if err := r.appendEngineMessage(ctx, transcript.OriginEngine, wrapUpText(left)); err != nil {
				return "", err
			}
			r.state.WrapUpSent = true
		}
	}
	return "", nil
}

// checkSpend asks the Spend port, when there is one.
func (r *run) checkSpend(ctx context.Context) SpendCheck {
	if r.Spend == nil {
		return SpendCheck{}
	}
	return r.Spend.Check(ctx)
}

// exhausted describes the first budget limit the run has reached, spend
// included, or "".
func (r *run) exhausted(spend SpendCheck) string {
	b := r.task.Budget
	switch {
	case b.Steps > 0 && r.state.Steps >= b.Steps:
		return quantity(int64(b.Steps), "step")
	case b.ActiveTime > 0 && r.active() >= b.ActiveTime:
		return "active time of " + approxDuration(b.ActiveTime)
	case b.Tokens > 0 && r.state.Tokens >= b.Tokens:
		return quantity(b.Tokens, "token")
	default:
		return spend.Reached
	}
}

// remaining describes what is left of the most used limit once 80% of it is
// used, or "".
func (r *run) remaining(spend SpendCheck) string {
	b := r.task.Budget
	share, left := 0.0, ""
	consider := func(used float64, text string) {
		if used >= wrapUpShare && used > share {
			share, left = used, text
		}
	}
	if b.Steps > 0 {
		consider(float64(r.state.Steps)/float64(b.Steps), quantity(int64(b.Steps-r.state.Steps), "step"))
	}
	if b.ActiveTime > 0 {
		active := r.active()
		consider(float64(active)/float64(b.ActiveTime), approxDuration(b.ActiveTime-active))
	}
	if b.Tokens > 0 {
		consider(float64(r.state.Tokens)/float64(b.Tokens), quantity(b.Tokens-r.state.Tokens, "token"))
	}
	if spend.Left != "" {
		consider(spend.Share, spend.Left)
	}
	return left
}

// finalTurn completes the run with the final turn's text; tool calls a provider
// sent despite tool_choice none are dropped. A context-exhausted final turn
// fails the run with its reply kept.
func finalTurn(gen generation, reason StopReason) stepResult {
	response := gen.response
	response.ToolCalls = nil
	response.Text = sanitizeAssistantOutput(response.Text)
	if response.Text == "" {
		response.Text = finalFallback(reason)
	}
	result := stepResult{kind: stepDone, assistant: &gen.assistant, saved: gen.saved, response: response, stop: reason}
	if reason == StopContextExhausted {
		reply := finalReply(gen.assistant, response)
		result.assistant, result.err, result.markErrored = &reply, ErrContextExhausted, true
	}
	return result
}

// finalFallback is the reply of a final turn that produced no text.
func finalFallback(reason StopReason) string {
	switch reason {
	case StopLoopDetected:
		return "This run stopped: it repeated the same action without progress."
	case StopContextExhausted:
		return "This run stopped: its conversation no longer fits the model's context window."
	default:
		return "This run stopped: it reached its budget."
	}
}

func budgetStopText(reached string) string {
	return "This run has reached its budget (" + reached + "). Do not call tools. Reply briefly: what is done, what remains, and how to continue."
}

func wrapUpText(left string) string {
	return "Budget note: about " + left + " left in this run. Wrap up: finish the current piece of work, verify it and summarise what remains instead of starting something new."
}

func quantity(n int64, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// approxDuration renders d to the minute.
func approxDuration(d time.Duration) string {
	minutes := int64(d.Round(time.Minute) / time.Minute)
	switch {
	case minutes < 1:
		return "under a minute"
	case minutes < 60:
		return quantity(minutes, "minute")
	default:
		return fmt.Sprintf("%dh %02dm", minutes/60, minutes%60)
	}
}
