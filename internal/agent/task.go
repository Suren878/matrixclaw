package agent

import (
	"errors"
	"time"

	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
	"github.com/Suren878/matrixclaw/internal/workspace"
)

// Task is one native run to execute. Resume holds the state the run had
// reached before it was parked or interrupted; a new run starts from what the
// session's previous run carried over.
type Task struct {
	RunID       string
	SessionID   string
	Client      string
	ExternalKey string
	WorkingDir  string
	Model       Model
	// WindowTokens is the model's context window; 0 means unknown.
	WindowTokens int
	// CompactModel writes the run's summaries instead of Model when set;
	// CompactWindowTokens is its context window, 0 when unknown.
	CompactModel        Model
	CompactWindowTokens int
	// Fallbacks are the models the run moves on to, in order, when its model
	// keeps failing for a reason another model may not share.
	Fallbacks []Fallback
	Budget    Budget
	Resume    RunState
	// Continues lists the runs this one continues, nearest first; what they keep
	// verbatim past a summary stays kept.
	Continues []string
	// Checks is the project's check profile: the commands the verification
	// check asks for after changes they cover, instead of guessing at them.
	Checks workspace.Checks
	// Recovering is set when a restart or an interruption stopped the run's
	// previous execution; the calls it left without a result are settled as
	// Tools.Recovery says.
	Recovering bool
}

// Settle is how a resumed run settles a call its interrupted execution left
// without a result.
type Settle string

const (
	// SettleRerun runs the call again through Authorize once nothing is pending.
	SettleRerun Settle = "rerun"
	// SettleAsk asks the user with Request before the call runs again.
	SettleAsk Settle = "ask"
	// SettleAnswer journals Result as the call's result.
	SettleAnswer Settle = "answer"
)

// Recovery settles one interrupted call: Request is what SettleAsk asks,
// Result what SettleAnswer journals.
type Recovery struct {
	Settle  Settle
	Request tools.ApprovalRequest
	Result  tools.Result
}

// Budget limits one run; a zero field is unlimited.
type Budget struct {
	Steps      int
	ActiveTime time.Duration
	Tokens     int64
}

// Status is what a Run call reached.
type Status string

const (
	StatusCompleted       Status = "completed"
	StatusWaitingApproval Status = "waiting_approval"
	StatusWaitingEvents   Status = "waiting_events"
	StatusCanceled        Status = "canceled"
	StatusFailed          Status = "failed"
)

// Outcome is applied by core. Interrupted is set when ctx stopped for a cause
// other than the user's cancel; Status is then what the last step reached, or
// empty when it reached nothing to commit. Assistant is the final reply
// (completed), the reply to seal (canceled, interrupted) or the errored reply
// (failed with MarkErrored). StopReason is set whenever the run completed, and
// for a context-exhausted failure. RunState is the run's state when it stopped.
type Outcome struct {
	Status         Status
	Interrupted    bool
	StopReason     StopReason
	Assistant      *transcript.Message
	AssistantSaved bool
	Err            error
	MarkErrored    bool
	RunState       RunState
}

// StopReason says why a completed run stopped.
type StopReason string

const (
	StopDone             StopReason = "done"
	StopBudgetExhausted  StopReason = "budget_exhausted"
	StopLoopDetected     StopReason = "loop_detected"
	StopContextExhausted StopReason = "context_exhausted"
)

// ErrContextExhausted fails a run whose conversation no longer fits the model's
// window even after summarising it.
var ErrContextExhausted = errors.New("context_exhausted: the conversation no longer fits the model's context window")

// Continuable reports whether a run stopped before its work was done.
func (r StopReason) Continuable() bool {
	return r == StopBudgetExhausted || r == StopLoopDetected
}
