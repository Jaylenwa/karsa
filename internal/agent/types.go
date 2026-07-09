package agent

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/prompt"
	"github.com/jaylen/karsa/internal/retry"
	"github.com/jaylen/karsa/internal/skills"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

// MessageType represents the type of agent message
type MessageType string

const (
	MessageTypeUser       MessageType = "user"
	MessageTypeAssistant  MessageType = "assistant"
	MessageTypeToolResult MessageType = "tool_result"
	MessageTypeSystem     MessageType = "system"
	MessageTypeProgress   MessageType = "progress"
)

const DefaultRequestOutputTokenLimit = 8_192

const (
	ToolUseOutputTokenLimit          = 16_384
	LargeGenerationOutputTokenLimit  = 32_768
	RetryOutputTokenLimit            = 65_536
	MaxTruncatedToolCallRetries      = 2
	MaxTransientEmptyResponseRetries = 2
)

type OutputTokenPolicyMode string

const (
	OutputTokenPolicyAuto     OutputTokenPolicyMode = "auto"
	OutputTokenPolicyFixed    OutputTokenPolicyMode = "fixed"
	OutputTokenPolicyModelMax OutputTokenPolicyMode = "model_max"
)

type OutputTokenPolicy struct {
	Mode        OutputTokenPolicyMode
	FixedBudget int
	UserCap     int
}

// StreamOutputType represents the type of a stream output event
type StreamOutputType string

const (
	StreamOutputTextDelta           StreamOutputType = "text_delta"
	StreamOutputThought             StreamOutputType = "thought"
	StreamOutputToolCall            StreamOutputType = "tool_call"
	StreamOutputToolUpdate          StreamOutputType = "tool_update"
	StreamOutputToolResult          StreamOutputType = "tool_result"
	StreamOutputContextCompaction   StreamOutputType = "context_compaction"
	StreamOutputApprovalRequest     StreamOutputType = "approval_request"
	StreamOutputAutoReviewUpdate    StreamOutputType = "auto_review_update"
	StreamOutputPlanEnter           StreamOutputType = "plan_enter"
	StreamOutputPlanExit            StreamOutputType = "plan_exit"
	StreamOutputPlanContentUpdate   StreamOutputType = "plan_content_update"
	StreamOutputPlanApprovalRequest StreamOutputType = "plan_approval_request"
	StreamOutputAskUser             StreamOutputType = "ask_user"
	StreamOutputTodoUpdated         StreamOutputType = "todo_updated"
	StreamOutputGuidanceApplied     StreamOutputType = "guidance_applied"
	StreamOutputLLMRetry            StreamOutputType = "llm_retry"
)

// StreamOutput represents a streaming output event
type StreamOutput struct {
	Type             StreamOutputType       // "thought", "tool_call", "tool_update", "tool_result", "text_delta"
	Content          string                 // text content, thinking content, or tool result
	ID               string                 // unique ID for correlation (tool_call id -> tool_result tool_use_id)
	ToolName         string                 // for tool_call events
	ToolArgs         map[string]interface{} // for tool_call events
	ToolUseID        string                 // for tool_result events (same as ID from tool_call)
	IsError          bool                   // for tool_result events
	Metadata         map[string]interface{} // for tool_result events
	RulePattern      string                 // for approval_request events: the pattern that would be generated for "allow this session"
	PermissionSource string                 // for approval_request events: why approval was required
	AutoReviewStatus string                 // for auto_review_update events: reviewing | allowed | denied | failed
	PlanFilePath     string                 // for plan_enter events: the path to the plan file
	Questions        []QuestionData         // for ask_user events: the questions to present to the user
	Todos            []TodoData             // for todo_updated events: the complete current session todo list
	RetryAttempt     int                    // for llm_retry events: current attempt number (1-based)
	RetryMax         int                    // for llm_retry events: max retry attempts
	RetryError       string                 // for llm_retry events: the error message from the provider
	RetryStatus      string                 // for llm_retry events: "retrying" | "exhausted" | "recovered"
	RetryDelayMs     int                    // for llm_retry events: delay before next retry in milliseconds
}

// CompactionStartInfo describes a prompt-budget route that is about to run
// LLM summary compaction.
type CompactionStartInfo struct {
	ChatID           string
	Route            compact.BudgetRoute
	EstimatedTokens  int
	CalibratedTokens int
	TriggerTokens    int
	TargetTokens     int
	OverflowTokens   int
	Reason           string
	ForceCompact     bool
}

// QuestionData represents a question to ask the user (for stream events).
type QuestionData struct {
	Question    string               `json:"question"`
	Header      string               `json:"header"`
	Options     []QuestionOptionData `json:"options"`
	MultiSelect bool                 `json:"multiSelect,omitempty"`
}

// QuestionOptionData represents a single option in a question.
type QuestionOptionData struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Preview     string `json:"preview,omitempty"`
}

type TodoData struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
}

// SubmitOptions contains options for submitting a message
type SubmitOptions struct {
	// Tags can be used to categorize messages
	Tags []string

	// Metadata contains additional information
	Metadata map[string]interface{}

	// SkipToolExecution skips executing tools in the response
	SkipToolExecution bool

	// OutputCallback is called with each streaming output event (for streaming output)
	// Types: "text", "thinking", "tool_call_start", "tool_call_end"
	OutputCallback func(output *StreamOutput)

	// ChatID is the chat session to add this message to.
	// If empty, falls back to legacy global Messages.
	ChatID string

	// AbortController is an optional abort controller for this run.
	// If provided, the run can be cancelled by calling Abort().
	// If nil, a new AbortController will be created.
	AbortController *AbortController

	// RunID is the ID of this run. If empty, one will be generated.
	RunID string

	// WorkingDir is the current working directory for tool execution.
	// This is set by the CLI/App when calling the API and used by tools
	// to resolve relative paths (e.g., "." for current directory).
	WorkingDir string

	// DataDir is used for session-scoped asset lookups when building multimodal
	// history context.
	DataDir string

	// UserMessageID is an optional pre-generated ID for the user message.
	// When provided (e.g., by the frontend), it is used instead of generating
	// a new UUID, ensuring the file history snapshot messageID matches the
	// frontend's message ID for rewind operations.
	UserMessageID string

	// PreTurnHook is called at the top of each agent loop turn for this specific
	// run. Returned messages are injected into the active conversation context.
	// Unlike EngineConfig.PreTurnHook, this is suitable for root-run guidance
	// because it is scoped to a single SubmitInput call.
	PreTurnHook func(ctx context.Context) []*message.AgentMessage

	// OriginIM marks a phone/IM-driven run. These runs must remain unattended:
	// they cannot pause for desktop approvals, AskUser answers, or plan review.
	OriginIM bool
}

type InputAttachment struct {
	Block message.ContentBlock
}

type UserInput struct {
	Text          string
	OriginalInput string
	Attachments   []InputAttachment
}

// MetadataKeyAgentFinal is a ToolResult.Metadata key. When a tool sets it to
// true, the engine terminates the agent loop after the current turn. The
// sub-agent submit_result tool uses this to end its run deterministically once
// it has captured a valid structured result.
const MetadataKeyAgentFinal = "agent_final"

// AgentResponse represents the response from submitting a message
type AgentResponse struct {
	// Messages are the messages returned in this turn
	Messages []*message.AgentMessage

	// Usage is the token usage for this turn
	Usage *llm.Usage

	// ToolCalls are the tools that were executed
	ToolCalls []*ToolCall

	// StopReason indicates why the agent stopped
	StopReason string
}

// ToolCall represents a tool call that was executed
type ToolCall struct {
	// ID is the unique identifier of the tool call
	ID string

	// ToolName is the name of the tool
	ToolName string

	// Input is the input to the tool
	Input map[string]interface{}

	// Result is the result of executing the tool
	Result *tools.ToolResult

	// Duration is how long the tool took to execute
	Duration time.Duration

	// Error is any error that occurred during execution
	Error error
}

// EngineConfig contains configuration for the agent engine
type EngineConfig struct {
	// Model is the LLM model to use
	Model string

	// DefaultRequestOutputTokenLimit is the per-request output token budget.
	DefaultRequestOutputTokenLimit int

	// OutputTokenPolicy controls how request output budgets are chosen.
	OutputTokenPolicy OutputTokenPolicy

	// MaxContextTokens is the fallback context window when the model spec does not provide one.
	MaxContextTokens int

	// Temperature controls randomness
	Temperature float32

	// SystemPrompt is the system prompt
	SystemPrompt string

	// MaxTurns is the maximum number of agent loop turns
	MaxTurns int

	// ToolExecutionTimeout is the timeout for tool execution
	ToolExecutionTimeout time.Duration

	// AllowedTools restricts which tools the agent can use
	// If nil, all tools are allowed
	AllowedTools []string

	// RetryConfig contains retry settings for LLM calls
	// If nil, default retry settings are used (3 retries, exponential backoff)
	RetryConfig *RetryConfig

	// CompactConfig contains configuration for context compaction
	// If nil, compaction is disabled
	CompactConfig *CompactConfig

	// IsSubAgent indicates this engine belongs to a sub-agent.
	// Sub-agents skip the approval waiting mechanism to avoid deadlock,
	// and skip SetState/persister to achieve zero pollution.
	IsSubAgent bool

	// SidechainRecorder is the transcript recorder for sub-agent message
	// tracking. When set (IsSubAgent=true), the Engine appends messages
	// to this recorder instead of the main state store's Chats map.
	// This achieves zero pollution: sub-agent messages live in an
	// independent sidechain file, never touching the main session.
	SidechainRecorder SidechainRecorder

	// RootChatID is the original root chat session ID for recursion tracking.
	// When a sub-agent spawns another sub-agent, this propagates the root ID
	// through EngineConfig → ToolExecutorConfig → CallOptions.Context → AgentTool
	// so the recursion guard tracks depth correctly across nesting levels.
	RootChatID string

	// PermissionProfile chooses the permission policy for tool execution.
	PermissionProfile types.PermissionProfile

	// DynamicTools provides runtime tools, such as MCP tools, without adding
	// them to the global registry.
	DynamicTools tools.DynamicProvider

	// PreTurnHook is called at the top of each agent loop turn (after the abort
	// check, before the LLM call). Any messages it returns are injected into the
	// current turn's context, exactly like execResult.InjectedMessages. A nil
	// hook or an empty return is a no-op, so engines without it behave
	// identically to before. The engine never imports subagent; this hook is the
	// seam through which sub-agent mailbox traffic enters a running turn.
	PreTurnHook func(ctx context.Context) []*message.AgentMessage
}

// SidechainRecorder is the interface for recording sub-agent messages
// to an independent sidechain (memory + file), bypassing the main state store.
type SidechainRecorder interface {
	Record(msg *message.AgentMessage)
	RecordBatch(msgs []*message.AgentMessage)
	ReplaceMessages(msgs []*message.AgentMessage)
	Messages() []*message.AgentMessage
}

// CompactConfig contains configuration for context compaction
type CompactConfig struct {
	// Enabled enables context compaction.
	Enabled bool
	// Auto enables automatic compaction when the prompt budget is near full.
	Auto bool
	// ContextWindow overrides the model's context window size.
	ContextWindow int
	// OutputTokenReservation is the response space reserved during prompt-budget planning.
	OutputTokenReservation int
	// TriggerRatio is the percentage of usable prompt budget that triggers compaction.
	TriggerRatio float64
	// TargetRatio is the percentage of usable prompt budget to target after compaction.
	TargetRatio float64
	// PreserveRecentTurns is the maximum number of recent user turns to keep verbatim.
	PreserveRecentTurns int
}

// RetryConfig contains retry settings for LLM calls
type RetryConfig struct {
	// MaxRetries is the maximum number of retry attempts (default: 3)
	MaxRetries int

	// FallbackModel is an optional model to switch to after repeated 529 errors
	FallbackModel string

	// OnRetry is called before each retry with the attempt number and error
	// If it returns false, retry is aborted
	OnRetry func(attempt int, err error) bool
}

// AgentContextModifier implements tools.ContextModifier for agent context
type AgentContextModifier struct {
	AllowedTools []string
	ExposedTools []string
	Model        string
	SystemPrompt string
}

// GetAllowedTools returns allowed tools
func (m *AgentContextModifier) GetAllowedTools() []string {
	return m.AllowedTools
}

func (m *AgentContextModifier) GetExposedTools() []string {
	return m.ExposedTools
}

// GetModel returns the model override
func (m *AgentContextModifier) GetModel() string {
	return m.Model
}

// GetSystemPrompt returns additional system prompt
func (m *AgentContextModifier) GetSystemPrompt() string {
	return m.SystemPrompt
}

// AgentEngine is the main interface for the agent engine.
// External consumers (server.go, AgentTool) use this interface.
type AgentEngine interface {
	SubmitMessage(ctx context.Context, userMessage string, opts *SubmitOptions) (*AgentResponse, error)
	Compact(ctx context.Context) (*compact.CompactionResult, error)
	CompactForChat(ctx context.Context, chatID string) (*compact.CompactionResult, error)
	GetModel() string
	SetModelSpec(spec *llm.ModelSpec)
	SwitchModel(modelID string, spec *llm.ModelSpec)
	SwitchClient(client llm.Client, spec *llm.ModelSpec)
	SetSessionModel(chatID string, client llm.Client, spec *llm.ModelSpec)
	ClearSessionModel(chatID string)
	GetOrCreateSessionCtx(chatID string) *SessionContext
	RemoveSessionCtx(chatID string)
	ApplyContextModifier(chatID string, mod tools.ContextModifier)
	SaveContextConfig(chatID string)
	RestoreContextConfig(chatID string)
	ApproveSessionPlan(chatID string, planFilePath string)
}

// ContextManager handles LLM message preparation and context compaction
type ContextManager interface {
	BuildLLMMessages(ctx context.Context, chatID string, messages []*message.AgentMessage, spec *llm.ModelSpec, dataDir string) []llm.Message
	BuildToolDefinitions(ctx context.Context, registry tools.Registry, scope interface{}) []llm.ToolDefinition
	PreprocessMessages(ctx context.Context, input PreprocessInput) (*PreprocessedMessages, error)
	PostprocessToolResult(result *message.AgentMessage, spec *llm.ModelSpec)
	RecordUsage(model string, estimatedTokens int, usage *llm.Usage)
	RecordCallAnchor(chatID, dataDir string, sentMessages []*message.AgentMessage, usage *llm.Usage)
	UpdateConfig(cfg *ContextManagerConfig)
	GetConfig() *ContextManagerConfig
}

// PreprocessInput contains all prompt-budget inputs needed before an LLM call.
type PreprocessInput struct {
	ChatID             string
	Messages           []*message.AgentMessage
	SystemPrompt       string
	WorkingMessages    []llm.Message
	ExtraMessages      []*message.AgentMessage
	Tools              []llm.ToolDefinition
	ModelSpec          *llm.ModelSpec
	DataDir            string
	RequestOutputLimit int
	ForceCompact       bool
	OnCompactionStart  func(*CompactionStartInfo)
}

// PreprocessedMessages contains messages after preprocessing
type PreprocessedMessages struct {
	Messages []*message.AgentMessage
	// CompactionResult is non-nil if LLM compaction was applied
	CompactionResult *compact.CompactionResult
	Decision         *compact.BudgetDecision
}

// ContextManagerConfig contains configuration for ContextManager
type ContextManagerConfig struct {
	Model                          string
	MaxContextTokens               int
	DefaultRequestOutputTokenLimit int
	Temperature                    float32
	SystemPrompt                   string
	AllowedTools                   []string
	CompactConfig                  *CompactConfig
}

// ToolExecutor handles tool execution orchestration
type ToolExecutor interface {
	ExecuteTools(ctx context.Context, blocks []*llm.ToolUseBlock, chatID string, cfg *ToolExecutorConfig, callback func(*StreamOutput)) (*ToolExecutionResult, error)
}

// ToolExecutorConfig contains configuration for ToolExecutor
type ToolExecutorConfig struct {
	WorkingDir   string
	DataDir      string
	ExposedTools []string
	MessageID    string
	// AssistantMessageID identifies the assistant message currently receiving
	// live stream content. Interactive blocks are persisted there as soon as
	// they are emitted so approvals/questions survive reloads while tools wait.
	AssistantMessageID string
	Timeout            time.Duration
	PermCtx            *types.ToolPermissionContext
	// PendingBackgroundCommands are bash_id values that must be supervised
	// before unrelated tool calls run.
	PendingBackgroundCommands []string
	// IsSubAgent indicates this executor belongs to a sub-agent.
	// Sub-agents skip the approval waiting mechanism because their
	// permissions are already determined at creation time (inherited
	// from parent profile + tool filtering). Without this,
	// approval.Register + approval.Wait deadlocks because the frontend
	// only monitors approval requests for the main session chatID.
	IsSubAgent bool
	// OriginIM marks a phone/IM-driven root run. Interactive human-blocking
	// tools are disabled for these runs because the user is not at the desktop.
	OriginIM bool
	// SidechainRecorder is the transcript recorder for sub-agent tool results.
	// When set (IsSubAgent=true), tool result messages are recorded here instead
	// of the main state store, achieving zero pollution.
	SidechainRecorder SidechainRecorder
	// RootChatID is the original root chat session ID for recursion tracking.
	// When a sub-agent spawns another sub-agent, this propagates the root ID
	// so the Agent tool can pass it into the next sub-agent's RunConfig.
	RootChatID string
	// SessionModelRef is the model resolved for this turn (provider/model[#variant]).
	// It is injected into the Agent tool's call context so spawned sub-agents
	// inherit the parent session's selected model instead of the global default.
	SessionModelRef string
	// Reviewer is the auto-review approval reviewer resolved for this turn. It is
	// built from the session's client+model so automatic permission review runs on
	// the same model the agent is using this turn. Nil falls back to the executor's
	// default reviewer.
	Reviewer toolApprovalReviewer
}

// ToolExecutionResult contains the result of tool execution
type ToolExecutionResult struct {
	ToolCalls           []*ToolCall
	ToolMessages        []*message.AgentMessage
	InjectedMessages    []*message.AgentMessage
	ContextModifier     tools.ContextModifier
	PlanModeChange      *PlanModeChangeInfo
	StreamContentBlocks []message.ContentBlock // interactive blocks to persist (plan_enter, plan_approval_request, ask_user)
}

// PlanModeChangeInfo indicates that a tool triggered a plan mode change.
type PlanModeChangeInfo struct {
	Action   string // "enter" or "exit"
	ChatID   string
	FilePath string
}

// ModelSwitcher handles model and client switching
type ModelSwitcher interface {
	SwitchModel(modelID string, spec *llm.ModelSpec)
	SwitchClient(client llm.Client, spec *llm.ModelSpec)
	GetModel() string
	GetModelSpec() *llm.ModelSpec
	GetClient() llm.Client
	GetStreamRetryer() *retry.StreamRetryer
}

// DefaultEngineConfig returns sensible defaults
func DefaultEngineConfig() *EngineConfig {
	return &EngineConfig{
		MaxContextTokens:               compact.DefaultContextWindowSize,
		DefaultRequestOutputTokenLimit: DefaultRequestOutputTokenLimit,
		OutputTokenPolicy:              OutputTokenPolicy{Mode: OutputTokenPolicyAuto},
		Temperature:                    0.7,
		MaxTurns:                       0, // 0 means no limit
		ToolExecutionTimeout:           tools.EffectiveDefaultToolTimeout(),
		SystemPrompt:                   buildSystemPrompt(context.Background()),
		PermissionProfile:              types.PermissionProfileDefault,
	}
}

// buildSystemPrompt builds the default system prompt. It deliberately excludes
// the "Available Skills" listing: that section is appended per-turn by the
// engine (see buildSkillsSection) so toggling a skill on/off takes effect
// without restarting, instead of being frozen at engine-construction time.
func buildSystemPrompt(ctx context.Context) string {
	cfg := &prompt.BuildConfig{
		ShowToolInstructions:         true,
		ShowPermissionInstructions:   true,
		ShowVerificationInstructions: true,
		ShowGitInstructions:          true,
	}

	builder := prompt.NewBuilder()
	result, err := builder.Build(ctx, cfg)
	if err != nil {
		return `You are Karsa, an AI assistant that helps users with software development tasks.`
	}
	return result
}

// buildSkillsSection renders the "## Available Skills" block from the live
// registry, excluding skills the user has disabled. Returns "" when no skills
// are enabled. It is called per-turn so enabling/disabling a skill is reflected
// without a restart. The output is byte-stable while the enabled set is
// unchanged (a precondition for prompt caching): GetAll ranges a map, so the
// lines are sorted.
func buildSkillsSection() string {
	registry := skills.GetGlobalRegistry()
	commands := registry.GetAll()

	var skillDescs []string
	for _, cmd := range commands {
		if cmd.Prompt == nil || cmd.Prompt.Name == "" {
			continue
		}
		if registry.IsDisabled(cmd.Prompt.Name) {
			continue
		}
		skillDescs = append(skillDescs, fmt.Sprintf("- %s: %s", cmd.Prompt.Name, cmd.Prompt.Description))
	}
	if len(skillDescs) == 0 {
		return ""
	}
	sort.Strings(skillDescs)
	return "## Available Skills\n" + strings.Join(skillDescs, "\n")
}
