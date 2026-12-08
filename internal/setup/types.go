package setup

import (
	"github.com/Suren878/matrixclaw/internal/hooks"
	"github.com/Suren878/matrixclaw/internal/providers"
	"github.com/Suren878/matrixclaw/internal/sandbox"
)

const CurrentVersion = 4

type Config struct {
	Version          int              `json:"version"`
	ActiveProviderID string           `json:"active_provider_id,omitempty"`
	Assistant        AssistantConfig  `json:"assistant,omitempty"`
	Providers        []ProviderConfig `json:"providers,omitempty"`
	// FallbackModels are the models a run moves on to, in order, when its
	// model keeps failing (expired key, quota, overload).
	FallbackModels []ModelRef    `json:"fallback_models,omitempty"`
	Daemon         DaemonConfig  `json:"daemon"`
	Clients        ClientsConfig `json:"clients"`
	Modules        ModulesConfig `json:"modules,omitempty"`
	// Hooks are commands run at the agent's seams (docs/HOOKS.md).
	Hooks []hooks.Hook `json:"hooks,omitempty"`
	// Diagnostics overrides or turns off the checks after file edits.
	Diagnostics hooks.Diagnostics `json:"diagnostics,omitzero"`
}

type AssistantConfig struct {
	Name               string `json:"name,omitempty"`
	SystemPrompt       string `json:"system_prompt,omitempty"`
	CustomInstructions string `json:"custom_instructions,omitempty"`
}

// ProviderConfig is a configured provider as stored: for a built-in provider
// the fields the catalog defines are left empty (see Effective).
type ProviderConfig struct {
	ID              string                `json:"id"`
	Name            string                `json:"name,omitempty"`
	Type            string                `json:"type,omitempty"`
	APIKey          string                `json:"api_key,omitempty"`
	APIKeyEnv       string                `json:"api_key_env,omitempty"`
	BaseURL         string                `json:"base_url,omitempty"`
	Model           string                `json:"model,omitempty"`
	ContextWindow   int                   `json:"context_window,omitempty"`
	MaxOutputTokens int64                 `json:"max_output_tokens,omitempty"`
	ReasoningEffort string                `json:"reasoning_effort,omitempty"`
	ToolUseMode     providers.ToolUseMode `json:"tool_use_mode,omitempty"`
	// Concurrency bounds this provider's model requests at once, in place of
	// daemon.model_concurrency; 0 leaves them under the daemon's limit.
	Concurrency int `json:"concurrency,omitempty"`
	// Prices set what the provider's models cost, by model id or "*" for
	// every model; they win over listed and built-in prices.
	Prices map[string]PriceConfig `json:"prices,omitempty"`
}

// PriceConfig is a model's price in USD per million tokens; cached input and
// cache writes left out cost the input price.
type PriceConfig struct {
	Input       float64  `json:"input"`
	CachedInput *float64 `json:"cached_input,omitempty"`
	CacheWrite  *float64 `json:"cache_write,omitempty"`
	Output      float64  `json:"output"`
}

type DaemonConfig struct {
	HTTPAddr        string            `json:"http_addr"`
	DBPath          string            `json:"db_path"`
	Timezone        string            `json:"timezone,omitempty"`
	APIToken        string            `json:"api_token,omitempty"`
	AutostartOnBoot bool              `json:"autostart_on_boot"`
	Budgets         RunBudgetsConfig  `json:"budgets,omitzero"`
	Spend           SpendLimitsConfig `json:"spend,omitzero"`
	// CompactModel writes context summaries instead of each run's own model;
	// empty keeps the run's model.
	CompactModel ModelRef `json:"compact_model,omitzero"`
	// ContextWindowCap bounds every model's context window in tokens; 0 keeps
	// the default of 200000. Set it to the model's window to disable the cap.
	ContextWindowCap int `json:"context_window_cap,omitempty"`
	// ModelConcurrency bounds the model requests all runs make at once; 0
	// keeps the default of 4.
	ModelConcurrency int `json:"model_concurrency,omitempty"`
	// BackgroundTasks bounds the background commands one session runs at
	// once; 0 keeps the default of 8.
	BackgroundTasks int `json:"background_tasks,omitempty"`
	// BackgroundAgents bounds the background subagents one session runs at
	// once; 0 keeps the default of 4.
	BackgroundAgents int `json:"background_agents,omitempty"`
	// Checkpoints controls the file checkpoints taken before tool batches.
	Checkpoints CheckpointsConfig `json:"checkpoints,omitzero"`
	// Sandbox confines the agent's shell commands (docs/SANDBOX.md).
	Sandbox sandbox.Settings `json:"sandbox,omitzero"`
	// Web controls the browser client served at the daemon's address.
	Web WebClientConfig `json:"web,omitzero"`
}

// WebClientConfig controls the browser client (docs/WEB.md); it is served
// unless Enabled is false.
type WebClientConfig struct {
	Enabled *bool `json:"enabled,omitempty"`
}

// On reports whether the daemon serves the browser client.
func (c WebClientConfig) On() bool {
	return c.Enabled == nil || *c.Enabled
}

// CheckpointsConfig controls file checkpoints (docs/CHECKPOINTS.md); they are
// on unless Enabled is false.
type CheckpointsConfig struct {
	Enabled *bool `json:"enabled,omitempty"`
}

// On reports whether file checkpoints are taken.
func (c CheckpointsConfig) On() bool {
	return c.Enabled == nil || *c.Enabled
}

// RunBudgetsConfig overrides the built-in run budget per trigger.
type RunBudgetsConfig struct {
	User       RunBudgetConfig `json:"user,omitzero"`
	Subagent   RunBudgetConfig `json:"subagent,omitzero"`
	Automation RunBudgetConfig `json:"automation,omitzero"`
}

// RunBudgetConfig: zero fields keep the default; ActiveTime is a Go duration such
// as "4h". Tokens 0 means unlimited.
type RunBudgetConfig struct {
	Steps      int    `json:"steps,omitempty"`
	ActiveTime string `json:"active_time,omitempty"`
	Tokens     int64  `json:"tokens,omitempty"`
}

// SpendLimitsConfig caps what models may cost in USD: Session for each
// top-level session with its subagents, Day for the whole daemon per day in
// daemon.timezone. 0 is unlimited.
type SpendLimitsConfig struct {
	Session float64 `json:"session,omitempty"`
	Day     float64 `json:"day,omitempty"`
}

// ModelRef names a configured provider and one of its models.
type ModelRef struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

type ClientsConfig struct {
	Telegram TelegramConfig `json:"telegram"`
}

type TelegramConfig struct {
	Enabled            bool   `json:"enabled"`
	BotToken           string `json:"bot_token,omitempty"`
	AllowedUserID      string `json:"allowed_user_id,omitempty"`
	AllowProviderSetup bool   `json:"allow_provider_setup,omitempty"`
}

type ModulesConfig struct {
	ExternalAgents map[string]ExternalAgentConfig `json:"external_agents,omitempty"`
	TextToSpeech   VoiceModuleConfig              `json:"tts,omitempty"`
	SpeechToText   VoiceModuleConfig              `json:"stt,omitempty"`
	RealtimeVoice  VoiceModuleConfig              `json:"realtime_voice,omitempty"`
	Telephony      TelephonyConfig                `json:"telephony,omitempty"`
	Browser        BrowserConfig                  `json:"browser,omitempty"`
	WebSearch      WebSearchConfig                `json:"web_search,omitempty"`
	Image          ImageConfig                    `json:"image,omitzero"`
	MCP            MCPConfig                      `json:"mcp,omitempty"`
	Skills         SkillsConfig                   `json:"skills,omitempty"`
}

// SkillsConfig leaves Enabled and AutoInvoke unset unless the user turned
// them off; unset means on.
type SkillsConfig struct {
	Enabled     *bool              `json:"enabled,omitempty"`
	AutoInvoke  *bool              `json:"auto_invoke,omitempty"`
	TrustPolicy string             `json:"trust_policy,omitempty"`
	Review      SkillsReviewConfig `json:"review,omitzero"`
}

func (c SkillsConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

func (c SkillsConfig) IsAutoInvoke() bool {
	return c.AutoInvoke == nil || *c.AutoInvoke
}

// SkillsReviewConfig sets the review of finished sessions that proposes skill
// drafts and memory entries. Enabled unset follows the skills module; a zero
// number keeps its default.
type SkillsReviewConfig struct {
	Enabled *bool `json:"enabled,omitempty"`
	// MinToolSteps is how many model steps that called tools a session needs
	// since its last review; 0 keeps the default of 10.
	MinToolSteps int `json:"min_tool_steps,omitempty"`
	// IntervalHours is the least time between two reviews of a session; 0
	// keeps the default of 6.
	IntervalHours int `json:"interval_hours,omitempty"`
}

// IsReviewEnabled reports whether finished sessions are reviewed: only while
// the skills module is on, and unless the review is turned off.
func (c SkillsConfig) IsReviewEnabled() bool {
	return c.IsEnabled() && (c.Review.Enabled == nil || *c.Review.Enabled)
}

type MCPConfig struct {
	Enabled bool              `json:"enabled,omitempty"`
	Servers []MCPServerConfig `json:"servers,omitempty"`
	// ToolSearchPercent is the share of the context window, in percent, the
	// MCP tools' definitions may take before runs get them by name only and
	// load them with tool_search; 0 keeps the default of 10, 100 never defers.
	ToolSearchPercent int `json:"tool_search_percent,omitempty"`
}

type MCPConfigResponse struct {
	Config  MCPConfig `json:"config"`
	Enabled bool      `json:"enabled"`
	Status  string    `json:"status"`
	// SignIn is, by server id, whether the daemon holds OAuth tokens for an
	// http server ("signed_in") or the server refused it for want of them
	// ("required").
	SignIn map[string]string `json:"sign_in,omitempty"`
}

// MCPPrompt is a prompt template a connected server offers.
type MCPPrompt struct {
	Server      string              `json:"server"`
	Name        string              `json:"name"`
	Title       string              `json:"title,omitempty"`
	Description string              `json:"description,omitempty"`
	Arguments   []MCPPromptArgument `json:"arguments,omitempty"`
}

type MCPPromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type MCPPromptsResponse struct {
	Prompts []MCPPrompt `json:"prompts"`
}

// MCPPromptRequest fills a prompt's arguments; MCPPromptResponse is the text
// it renders to.
type MCPPromptRequest struct {
	Arguments map[string]string `json:"arguments,omitempty"`
}

type MCPPromptResponse struct {
	Text string `json:"text"`
}

// Sign-in states of MCPConfigResponse.SignIn.
const (
	MCPSignedIn       = "signed_in"
	MCPSignInRequired = "required"
)

// MCPSignInResponse starts an OAuth sign-in: the user opens URL; the browser
// ends on RedirectURL, which the user pastes back when it cannot reach the daemon.
type MCPSignInResponse struct {
	URL         string `json:"url"`
	RedirectURL string `json:"redirect_url"`
}

// MCPSignInCompleteRequest is the address the browser ended on after approving.
type MCPSignInCompleteRequest struct {
	CallbackURL string `json:"callback_url"`
}

// MCPSignInCompleteResponse names the server signed in.
type MCPSignInCompleteResponse struct {
	ServerID string `json:"server_id"`
}

type MCPConfigUpdate struct {
	Enabled           *bool `json:"enabled,omitempty"`
	ToolSearchPercent *int  `json:"tool_search_percent,omitempty"`
}

type MCPServerCreateRequest struct {
	Server MCPServerConfig `json:"server"`
}

// MCPServerUpdate changes the fields it sets. Headers are merged: a header
// with an empty value is removed.
type MCPServerUpdate struct {
	Name              *string           `json:"name,omitempty"`
	Enabled           *bool             `json:"enabled,omitempty"`
	Transport         *string           `json:"transport,omitempty"`
	Command           *string           `json:"command,omitempty"`
	Args              []string          `json:"args,omitempty"`
	Endpoint          *string           `json:"endpoint,omitempty"`
	Headers           map[string]string `json:"headers,omitempty"`
	BearerTokenEnv    *string           `json:"bearer_token_env,omitempty"`
	OAuthClientID     *string           `json:"oauth_client_id,omitempty"`
	OAuthClientSecret *string           `json:"oauth_client_secret,omitempty"`
	ToolPrefix        *string           `json:"tool_prefix,omitempty"`
	ReadOnly          *bool             `json:"read_only,omitempty"`
	TimeoutSeconds    *int              `json:"timeout_seconds,omitempty"`
}

type MCPServerConfig struct {
	ID        string            `json:"id"`
	Name      string            `json:"name,omitempty"`
	Enabled   bool              `json:"enabled,omitempty"`
	Transport string            `json:"transport,omitempty"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Endpoint  string            `json:"endpoint,omitempty"`
	// Headers go with every request to an http server; their values are
	// secrets, shown to clients only masked.
	Headers map[string]string `json:"headers,omitempty"`
	// BearerTokenEnv names the variable holding a token an http server gets
	// as "Authorization: Bearer <token>".
	BearerTokenEnv string `json:"bearer_token_env,omitempty"`
	// OAuthClientID and OAuthClientSecret are a client registered by hand with
	// the server's authorization server; the secret is shown only masked.
	OAuthClientID     string `json:"oauth_client_id,omitempty"`
	OAuthClientSecret string `json:"oauth_client_secret,omitempty"`
	ToolPrefix        string `json:"tool_prefix,omitempty"`
	ReadOnly          bool   `json:"read_only,omitempty"`
	TimeoutSeconds    int    `json:"timeout_seconds,omitempty"`
}

type BrowserConfig struct {
	Enabled        bool                  `json:"enabled,omitempty"`
	ProviderID     string                `json:"provider_id,omitempty"`
	ProviderConfig BrowserProviderConfig `json:"provider_config,omitempty"`
}

type BrowserProviderConfig struct {
	RuntimeMode string `json:"runtime_mode,omitempty"`
	BinaryPath  string `json:"binary_path,omitempty"`
	BrowserPath string `json:"browser_path,omitempty"`
}

type BrowserProviderActionIDs struct {
	InstallRuntime string `json:"install_runtime,omitempty"`
	DeleteRuntime  string `json:"delete_runtime,omitempty"`
	Start          string `json:"start,omitempty"`
	Stop           string `json:"stop,omitempty"`
	Test           string `json:"test,omitempty"`
}

type BrowserProviderOption struct {
	ID               string                   `json:"id"`
	Name             string                   `json:"name"`
	Local            bool                     `json:"local,omitempty"`
	Status           string                   `json:"status"`
	RuntimeState     string                   `json:"runtime_state,omitempty"`
	RuntimeDetail    string                   `json:"runtime_detail,omitempty"`
	RuntimePath      string                   `json:"runtime_path,omitempty"`
	RuntimeInstalled bool                     `json:"runtime_installed,omitempty"`
	BrowserInstalled bool                     `json:"browser_installed,omitempty"`
	BrowserPath      string                   `json:"browser_path,omitempty"`
	BrowserCachePath string                   `json:"browser_cache_path,omitempty"`
	RuntimeRSS       uint64                   `json:"runtime_rss_bytes,omitempty"`
	ActionIDs        BrowserProviderActionIDs `json:"action_ids,omitempty"`
	Config           BrowserProviderConfig    `json:"config,omitempty"`
}

type BrowserModuleDescriptor struct {
	ID           string                  `json:"id"`
	Title        string                  `json:"title"`
	Enabled      bool                    `json:"enabled"`
	ProviderID   string                  `json:"provider_id"`
	ProviderName string                  `json:"provider_name"`
	Local        bool                    `json:"local"`
	Status       string                  `json:"status"`
	Config       BrowserProviderConfig   `json:"config,omitempty"`
	Providers    []BrowserProviderOption `json:"providers,omitempty"`
}

type BrowserProviderActionRequest struct {
	Action string `json:"action"`
}

type TelephonyConfig struct {
	Enabled        bool   `json:"enabled,omitempty"`
	GatewayURL     string `json:"gateway_url,omitempty"`
	GatewayToken   string `json:"gateway_token,omitempty"`
	DefaultProfile string `json:"default_profile,omitempty"`
	PhonePrompt    string `json:"phone_prompt,omitempty"`
}

// WebSearchConfig stores the web search provider choice and credentials.
type WebSearchConfig struct {
	Provider  string `json:"provider,omitempty"`
	TavilyKey string `json:"tavily_key,omitempty"`
	SerperKey string `json:"serper_key,omitempty"`
	BaseURL   string `json:"base_url,omitempty"`
}

// ImageConfig picks the configured provider and model that generate images;
// the provider's key and base URL are used as they are. Provider
// "agent:<id>" is an external agent that draws with its own image model.
type ImageConfig struct {
	ChoiceConfirmed bool   `json:"choice_confirmed,omitempty"`
	Enabled         bool   `json:"enabled,omitempty"`
	Provider        string `json:"provider,omitempty"`
	Model           string `json:"model,omitempty"`
	Size            string `json:"size,omitempty"`
}

const (
	WebSearchProviderDDG     = "ddg"
	WebSearchProviderTavily  = "tavily"
	WebSearchProviderSerper  = "serper"
	WebSearchProviderSearXNG = "searxng"
)

type ExternalAgentConfig struct {
	Enabled bool   `json:"enabled,omitempty"`
	Path    string `json:"path,omitempty"`
}

type VoiceModuleConfig struct {
	Enabled    bool                           `json:"enabled,omitempty"`
	ProviderID string                         `json:"provider_id,omitempty"`
	Providers  map[string]VoiceProviderConfig `json:"providers,omitempty"`
}

type VoiceProviderConfig struct {
	APIKey      string `json:"api_key,omitempty"`
	APIKeyEnv   string `json:"api_key_env,omitempty"`
	ModelID     string `json:"model_id,omitempty"`
	VoiceID     string `json:"voice_id,omitempty"`
	Language    string `json:"language,omitempty"`
	Autostart   bool   `json:"autostart,omitempty"`
	RuntimeMode string `json:"runtime_mode,omitempty"`
	BinaryPath  string `json:"binary_path,omitempty"`
	Endpoint    string `json:"endpoint,omitempty"`
	Threads     int    `json:"threads,omitempty"`
}

type ProviderSetupItem struct {
	ID              string                    `json:"id"`
	CatalogID       string                    `json:"catalog_id,omitempty"`
	Name            string                    `json:"name"`
	Type            string                    `json:"type"`
	Status          string                    `json:"status"`
	Configured      bool                      `json:"configured"`
	Active          bool                      `json:"active"`
	Implemented     bool                      `json:"implemented"`
	RequiresBaseURL bool                      `json:"requires_base_url,omitempty"`
	Capabilities    providers.Capabilities    `json:"capabilities,omitempty"`
	BaseURL         string                    `json:"base_url,omitempty"`
	BaseURLOptions  []providers.BaseURLOption `json:"base_url_options,omitempty"`
	Model           string                    `json:"model,omitempty"`
	ContextWindow   int                       `json:"context_window,omitempty"`
	ReasoningEffort string                    `json:"reasoning_effort,omitempty"`
	ToolUseMode     providers.ToolUseMode     `json:"tool_use_mode,omitempty"`
	DefaultModel    string                    `json:"default_model,omitempty"`
	APIKeyPreview   string                    `json:"api_key_preview,omitempty"`
	Notes           string                    `json:"notes,omitempty"`
}

// ProviderSetupUpdate changes the fields that are present; an empty value
// resets a field to its built-in default (or clears the key).
type ProviderSetupUpdate struct {
	Name            *string                `json:"name,omitempty"`
	Type            *string                `json:"type,omitempty"`
	APIKey          *string                `json:"api_key,omitempty"`
	BaseURL         *string                `json:"base_url,omitempty"`
	Model           *string                `json:"model,omitempty"`
	ContextWindow   *int                   `json:"context_window,omitempty"`
	ReasoningEffort *string                `json:"reasoning_effort,omitempty"`
	ToolUseMode     *providers.ToolUseMode `json:"tool_use_mode,omitempty"`
	Active          bool                   `json:"active,omitempty"`
}

// FallbackModelsBody is the ordered fallback list a client reads and sets.
type FallbackModelsBody struct {
	Fallbacks []ModelRef `json:"fallbacks"`
}

type ProviderSetupListResponse struct {
	Providers []ProviderSetupItem `json:"providers"`
}

type ProviderSetupResponse struct {
	Provider ProviderSetupItem `json:"provider"`
}

const (
	ProviderModelStatusOK          = "ok"
	ProviderModelStatusRequiresKey = "requires_key"
	ProviderModelStatusAuthError   = "auth_error"
	ProviderModelStatusUnavailable = "unavailable"
	ProviderModelStatusUnsupported = "unsupported"

	ProviderModelSourceLiveCatalog   = "live_catalog"
	ProviderModelSourcePublicCatalog = "public_catalog"
	ProviderModelSourceConfiguredKey = "configured_key"
	ProviderModelSourceManual        = "manual"
)

type ProviderModelsResponse struct {
	Models         []string                  `json:"models"`
	Metadata       []providers.ModelMetadata `json:"metadata,omitempty"`
	Status         string                    `json:"status,omitempty"`
	Source         string                    `json:"source,omitempty"`
	Message        string                    `json:"message,omitempty"`
	RequiresAPIKey bool                      `json:"requires_api_key,omitempty"`
	ManualInput    bool                      `json:"manual_input,omitempty"`
}

type ProviderSetupOKResponse struct {
	OK bool `json:"ok"`
}

type ApplyResult struct {
	Config   Config
	Path     string
	Summary  Summary
	Warnings []string
}

type Summary struct {
	Assistant AssistantSummary
	Provider  ProviderSummary
	Daemon    DaemonSummary
	Telegram  TelegramSummary
}

type AssistantSummary struct {
	Name   string
	Status string
}

type ProviderSummary struct {
	ID            string
	Name          string
	Model         string
	Status        string
	APIKeyPreview string
}

type DaemonSummary struct {
	Status        string
	HTTPAddr      string
	DBPath        string
	Timezone      string
	Autostart     bool
	RuntimeStatus string
	Installed     bool
	Running       bool
	Enabled       bool
	Warning       string
}

type TelegramSummary struct {
	Status   string
	Username string
	Warning  string
}
