package core

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent/todo"
	"github.com/Suren878/matrixclaw/internal/permission"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/tools"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

type SessionStore interface {
	CreateSession(ctx context.Context, session Session) error
	GetSession(ctx context.Context, sessionID string) (Session, error)
	ListSessions(ctx context.Context, filter SessionListFilter) ([]Session, error)
	UpdateSession(ctx context.Context, session Session) error
	DeleteSession(ctx context.Context, sessionID string) error
}

type BindingStore interface {
	SaveBinding(ctx context.Context, binding ClientBinding) error
	GetBinding(ctx context.Context, client string, externalKey string) (ClientBinding, error)
}

type DeliveryStore interface {
	CreateClientDelivery(ctx context.Context, delivery ClientDelivery) error
	ListClientDeliveries(ctx context.Context, filter ClientDeliveryFilter) ([]ClientDelivery, error)
	// FinishClientDelivery ends a delivery with status at the given time.
	FinishClientDelivery(ctx context.Context, id string, status ClientDeliveryStatus, errText string, at time.Time) error
	// ReleaseHeldClientDeliveries makes every held delivery pending.
	ReleaseHeldClientDeliveries(ctx context.Context, at time.Time) error
}

type MessageStore interface {
	AppendMessage(ctx context.Context, message transcript.Message) (int64, error)
	UpdateMessage(ctx context.Context, message transcript.Message) error
	// SaveMessageProgress and UpdateMessageProgress write streaming snapshots
	// without indexing them for search; the final UpdateMessage does that once.
	SaveMessageProgress(ctx context.Context, message transcript.Message) (int64, error)
	UpdateMessageProgress(ctx context.Context, message transcript.Message) error
	GetMessage(ctx context.Context, messageID string) (transcript.Message, error)
	// HasToolResult reports whether the run has a result for the call; a call's
	// result is always written by the call's own run.
	HasToolResult(ctx context.Context, sessionID string, runID string, toolCallID string) (bool, error)
	ListMessages(ctx context.Context, sessionID string, limit int) ([]transcript.Message, error)
	ListRunMessages(ctx context.Context, sessionID string, runID string) ([]transcript.Message, error)
	ListMessagesAfter(ctx context.Context, sessionID string, afterSeq int64, limit int) ([]transcript.Message, error)
	LatestCompaction(ctx context.Context, sessionID string) (transcript.Message, error)
}

type RunStore interface {
	GetRun(ctx context.Context, runID string) (Run, error)
	GetActiveRunBySession(ctx context.Context, sessionID string) (Run, error)
	GetLatestRunBySession(ctx context.Context, sessionID string) (Run, error)
	// ListSessionRuns lists the session's newest runs first, ordered by their user message.
	ListSessionRuns(ctx context.Context, sessionID string, limit int) ([]Run, error)
	ListActiveRuns(ctx context.Context) ([]Run, error)
	// SealRun writes the run with the reply it ends or parks with, if any, in
	// one transaction; an ended run keeps how it ended (ErrRunEnded).
	SealRun(ctx context.Context, run Run, reply *transcript.Message, replySaved bool) error
	TouchRun(ctx context.Context, runID string, at time.Time) error

	AcceptMessage(ctx context.Context, message transcript.Message, run Run, deliveries ...ClientDelivery) error
}

// RunWakeupStore keeps the timers of runs parked in waiting_events.
type RunWakeupStore interface {
	SaveRunWakeup(ctx context.Context, wakeup RunWakeup) error
	GetRunWakeup(ctx context.Context, runID string) (RunWakeup, error)
	DeleteRunWakeup(ctx context.Context, runID string) error
	ListDueRunWakeups(ctx context.Context, at time.Time) ([]RunWakeup, error)
}

type SessionInputStore interface {
	CreateSessionInput(ctx context.Context, input SessionInput) error
	UpdateSessionInput(ctx context.Context, input SessionInput) error
	ListPendingSessionInputs(ctx context.Context, sessionID string) ([]SessionInput, error)
	NextPendingSessionInput(ctx context.Context, sessionID string) (SessionInput, error)
	ListPendingSteerInputs(ctx context.Context, sessionID string, runID string) ([]SessionInput, error)
	HasConsumedSessionInput(ctx context.Context, sessionID string, runID string) (bool, error)
}

type UsageStore interface {
	SaveRunStep(ctx context.Context, step RunStep) error
	ListRunSteps(ctx context.Context, runID string) ([]RunStep, error)
	ListUsageSteps(ctx context.Context, filter UsageFilter) ([]UsageStep, error)
	// SpentUSD sums the priced cost of the steps filter picks.
	SpentUSD(ctx context.Context, filter UsageFilter) (float64, error)
}

type SessionBudgetStore interface {
	GetSessionBudget(ctx context.Context, sessionID string) (SessionBudget, error)
	SaveSessionBudget(ctx context.Context, sessionID string, budget SessionBudget, updatedAt time.Time) error
}

// EngineStateStore keeps the engine state a session's next run starts from.
type EngineStateStore interface {
	GetSessionEngineState(ctx context.Context, sessionID string) (json.RawMessage, error)
	SaveSessionEngineState(ctx context.Context, sessionID string, state json.RawMessage, updatedAt time.Time) error
}

// TodoStore keeps each session's todo list.
type TodoStore interface {
	GetSessionTodo(ctx context.Context, sessionID string) (todo.List, error)
	SaveSessionTodo(ctx context.Context, list todo.List) error
}

type SearchStore interface {
	SearchMessages(ctx context.Context, filter SearchFilter) ([]SearchResult, error)
	ListConversationAround(ctx context.Context, sessionID string, seq int64, before int, after int) ([]transcript.Message, error)
}

type ApprovalStore interface {
	CreateApproval(ctx context.Context, approval Approval) error
	GetApproval(ctx context.Context, approvalID string) (Approval, error)
	DecideApproval(ctx context.Context, approval Approval) error
	ListApprovals(ctx context.Context, sessionID string, state ApprovalState) ([]Approval, error)
	ListRunApprovals(ctx context.Context, sessionID string, runID string) ([]Approval, error)
}

// PermissionRuleStore keeps permission rules; global rules belong to no session.
type PermissionRuleStore interface {
	CreatePermissionRule(ctx context.Context, rule permission.Rule) error
	GetPermissionRule(ctx context.Context, ruleID string) (permission.Rule, error)
	DeletePermissionRule(ctx context.Context, ruleID string) error
	ListPermissionRules(ctx context.Context, sessionIDs []string) ([]permission.Rule, error)
}

type Store interface {
	SessionStore
	TaskStore
	BindingStore
	DeliveryStore
	MessageStore
	RunStore
	RunWakeupStore
	RunCheckpointStore
	SessionInputStore
	UsageStore
	SessionBudgetStore
	EngineStateStore
	TodoStore
	SearchStore
	ApprovalStore
	PermissionRuleStore
	FileCheckpointStore
	GoalStore
}

// RunStarter starts the execution of an accepted run; by default the core
// executes it in a goroutine of its own.
type RunStarter interface {
	StartRun(ctx context.Context, runID string) error
}

type ToolExecutor interface {
	List() []tools.Spec
	Spec(toolID string) (tools.Spec, bool)
	Execute(ctx context.Context, toolID string, call tools.Call) (tools.Result, error)
	// Preview is the approval a call shows, or the result that answers it instead.
	Preview(ctx context.Context, toolID string, call tools.Call) (tools.ApprovalRequest, *tools.Result)
	// Subjects is every subject permission rules match of a call.
	Subjects(toolID string, call tools.Call) []permission.Subject
	// ReadsOnly reports whether a call changes nothing.
	ReadsOnly(toolID string, call tools.Call) bool
	// ConcurrencyKey names what the call must not share with a concurrent call.
	ConcurrencyKey(toolID string, call tools.Call) string
}

type SessionLLMRegistry interface {
	ActiveSelection() (providerID string, modelID string)
	Providers() []SessionProviderOption
	Normalize(providerID string, modelID string) (SessionProviderOption, string, error)
	Models(ctx context.Context, providerID string) ([]string, error)
	Resolve(ctx context.Context, providerID string, modelID string) (providers.Runtime, SessionProviderOption, string, error)
	// ContextWindow is the model's window: the manual setting for the provider's
	// configured model, else the model catalog.
	ContextWindow(providerID string, modelID string) int
	// Price is what the model costs at at; false when its price is unknown.
	Price(providerID string, modelID string, at time.Time) (providers.ModelPrice, bool)
}

// TaskStore keeps the shell and subagent tasks of sessions. FinishTask ends a
// task once and reports whether this call ended it; SetTaskStatus changes only
// a task that has not ended.
type TaskStore interface {
	CreateTask(ctx context.Context, task Task) error
	GetTask(ctx context.Context, taskID string) (Task, error)
	ListTasks(ctx context.Context, filter TaskFilter) ([]Task, error)
	FinishTask(ctx context.Context, taskID string, end TaskEnd) (bool, error)
	SetTaskStatus(ctx context.Context, taskID string, status TaskStatus, at time.Time) error
	SetTaskCursor(ctx context.Context, taskID string, cursor int64) error
	MarkTasksDelivered(ctx context.Context, taskIDs []string, runID string, at time.Time) error
	ClearTaskWorktree(ctx context.Context, taskID string, at time.Time) error
}
