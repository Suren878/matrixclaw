package core

import (
	"encoding/json"
	"time"

	"github.com/Suren878/matrixclaw/internal/agent"
	"github.com/Suren878/matrixclaw/internal/transcript"
)

type RunStatus string

const (
	RunStatusAccepted        RunStatus = "accepted"
	RunStatusRunning         RunStatus = "running"
	RunStatusWaitingApproval RunStatus = "waiting_approval"
	// RunStatusWaitingEvents is a run parked by await until a task it waits for
	// finishes, the user writes or its timer runs out.
	RunStatusWaitingEvents RunStatus = "waiting_events"
	RunStatusCompleted     RunStatus = "completed"
	RunStatusCanceled      RunStatus = "canceled"
	RunStatusFailed        RunStatus = "failed"
)

// Terminal reports whether the run has ended.
func (s RunStatus) Terminal() bool {
	return s == RunStatusCompleted || s == RunStatusFailed || s == RunStatusCanceled
}

type RunTiming struct {
	TotalMillis    int64     `json:"total_ms,omitempty"`
	ModelMillis    int64     `json:"model_ms,omitempty"`
	ToolMillis     int64     `json:"tool_ms,omitempty"`
	ApprovalMillis int64     `json:"approval_ms,omitempty"`
	LastEventAt    time.Time `json:"last_event_at,omitempty"`
}

// RunTrigger is what started a run and selects its default budget; empty means a
// user message.
type RunTrigger string

const (
	// RunTriggerAutomation covers scheduled jobs.
	RunTriggerAutomation RunTrigger = "automation"
	// RunTriggerWake is a run an idle session started for background work that finished.
	RunTriggerWake RunTrigger = "wake"
)

// RunWakeup is when a run parked in waiting_events wakes at the latest, and the
// tasks it waits for; none means any background task of its session.
type RunWakeup struct {
	RunID     string
	SessionID string
	WakeAt    time.Time
	TaskIDs   []string
}

type Run struct {
	ID                 string             `json:"id"`
	SessionID          string             `json:"session_id"`
	UserMessageID      string             `json:"user_message_id"`
	Client             string             `json:"client,omitempty"`
	ExternalKey        string             `json:"external_key,omitempty"`
	ClientCapabilities ClientCapabilities `json:"client_capabilities,omitempty"`
	// Role is who the run acts for: the role of the message it answers, or
	// for a run nobody sent, that of the run it follows.
	Role           Role             `json:"role,omitempty"`
	Trigger        RunTrigger       `json:"trigger,omitempty"`
	ContinuesRunID string           `json:"continues_run_id,omitempty"`
	Status         RunStatus        `json:"status"`
	StopReason     agent.StopReason `json:"stop_reason,omitempty"`
	Error          string           `json:"error,omitempty"`
	StartedAt      time.Time        `json:"started_at"`
	FinishedAt     *time.Time       `json:"finished_at,omitempty"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

// RunStep is one model generation of a run; SaveRunStep assigns Step.
// Provider is the adapter type, ProviderID the configured provider. CostUSD
// and CacheSavingsUSD were priced when it was recorded; nil is unknown.
// MessageID is the reply it streamed; Retries the attempts failed before it.
type RunStep struct {
	RunID            string    `json:"run_id"`
	Step             int       `json:"step"`
	Model            string    `json:"model,omitempty"`
	Provider         string    `json:"provider,omitempty"`
	ProviderID       string    `json:"provider_id,omitempty"`
	PromptTokens     int64     `json:"prompt_tokens,omitempty"`
	CacheReadTokens  int64     `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int64     `json:"cache_write_tokens,omitempty"`
	OutputTokens     int64     `json:"output_tokens,omitempty"`
	ReasoningTokens  int64     `json:"reasoning_tokens,omitempty"`
	CostUSD          *float64  `json:"cost_usd,omitempty"`
	CacheSavingsUSD  *float64  `json:"cache_savings_usd,omitempty"`
	StopReason       string    `json:"stop_reason,omitempty"`
	LatencyMillis    int64     `json:"latency_ms,omitempty"`
	ToolCalls        int       `json:"tool_calls,omitempty"`
	MessageID        string    `json:"message_id,omitempty"`
	Retries          int       `json:"retries,omitempty"`
	RetryReason      string    `json:"retry_reason,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// RunProgress is how far a run is: the budget steps it used, its step limit (0 is
// unlimited) and the background tasks of its session still running.
type RunProgress struct {
	Steps     int `json:"steps"`
	StepLimit int `json:"step_limit"`
	Tasks     int `json:"tasks"`
}

type BusyInputMode string

const (
	BusyInputModeQueue     BusyInputMode = "queue"
	BusyInputModeSteer     BusyInputMode = "steer"
	BusyInputModeInterrupt BusyInputMode = "interrupt"
)

type SessionInputStatus string

const (
	SessionInputStatusPending  SessionInputStatus = "pending"
	SessionInputStatusConsumed SessionInputStatus = "consumed"
	SessionInputStatusError    SessionInputStatus = "error"
)

type SessionInput struct {
	ID                 string                   `json:"id"`
	SessionID          string                   `json:"session_id"`
	TargetRunID        string                   `json:"target_run_id,omitempty"`
	Mode               BusyInputMode            `json:"mode"`
	Status             SessionInputStatus       `json:"status"`
	Text               string                   `json:"text"`
	Parts              []transcript.MessagePart `json:"parts,omitempty"`
	Client             string                   `json:"client,omitempty"`
	ExternalKey        string                   `json:"external_key,omitempty"`
	ClientCapabilities ClientCapabilities       `json:"client_capabilities,omitempty"`
	Role               Role                     `json:"role,omitempty"`
	DeliveryAddress    json.RawMessage          `json:"delivery_address,omitempty"`
	ReplyOnce          bool                     `json:"reply_once,omitempty"`
	WorkingDir         string                   `json:"working_dir,omitempty"`
	ConsumedRunID      string                   `json:"consumed_run_id,omitempty"`
	Error              string                   `json:"error,omitempty"`
	CreatedAt          time.Time                `json:"created_at"`
	UpdatedAt          time.Time                `json:"updated_at"`
	ConsumedAt         *time.Time               `json:"consumed_at,omitempty"`
}

type HandleMessageInput struct {
	Client             string                   `json:"client"`
	ExternalKey        string                   `json:"external_key"`
	ClientCapabilities ClientCapabilities       `json:"client_capabilities,omitempty"`
	SessionID          string                   `json:"session_id"`
	Text               string                   `json:"text"`
	Parts              []transcript.MessagePart `json:"parts,omitempty"`
	BusyMode           BusyInputMode            `json:"busy_mode,omitempty"`
	WorkingDir         string                   `json:"working_dir"`
	DeliveryAddress    json.RawMessage          `json:"delivery_address,omitempty"`
	// ReplyOnce marks a delivery address that takes one reply only (a Telegram
	// guest query or inline message); the session never answers there on its own.
	ReplyOnce        bool `json:"reply_once,omitempty"`
	AllowAutoBindOne bool `json:"allow_auto_bind_one"`
	// Continue starts a run that continues the session's latest run; Text is ignored.
	Continue bool `json:"continue,omitempty"`
	// Role is who sent the message; the API sets it from the request, never
	// from the body.
	Role Role `json:"-"`
}

type HandleTriggeredRunInput struct {
	TriggerID          string
	Client             string
	ExternalKey        string
	ClientCapabilities ClientCapabilities
	SessionID          string
	Text               string
	WorkingDir         string
}

type ClientCapabilities struct {
	SupportsVoiceDelivery    bool `json:"supports_voice_delivery,omitempty"`
	SupportsDocumentDelivery bool `json:"supports_document_delivery,omitempty"`
	// ReceivesDeliveries is a client that fetches its run replies from the
	// delivery queue; others follow runs through events.
	ReceivesDeliveries bool `json:"receives_deliveries,omitempty"`
}

type AcceptRunResult struct {
	SessionID   string             `json:"session_id"`
	Status      AcceptRunStatus    `json:"status,omitempty"`
	UserMessage transcript.Message `json:"user_message"`
	Run         Run                `json:"run"`
	Input       *SessionInput      `json:"input,omitempty"`
}

type AcceptRunStatus string

const (
	AcceptRunStatusStarted      AcceptRunStatus = "started"
	AcceptRunStatusQueued       AcceptRunStatus = "queued"
	AcceptRunStatusSteered      AcceptRunStatus = "steered"
	AcceptRunStatusInterrupting AcceptRunStatus = "interrupting"
)
