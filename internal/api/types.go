package api

import (
	"encoding/json"
	"time"
)

// ChatRequest is the request sent to /api/chat
type ChatRequest struct {
	ChatID       string           `json:"chat_id,omitempty"`
	Message      string           `json:"message"`
	Stream       *bool            `json:"stream,omitempty"`
	Model        string           `json:"model,omitempty"`
	SystemPrompt string           `json:"system_prompt,omitempty"`
	Tools        []ToolDefinition `json:"tools,omitempty"`
	WorkingDir   string           `json:"working_dir,omitempty"`
}

// ChatResponse is the response from /api/chat
type ChatResponse struct {
	Message    string     `json:"message"`
	ChatID     string     `json:"chat_id,omitempty"`
	Done       bool       `json:"done"`
	StopReason string     `json:"stop_reason,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	Usage      *Usage     `json:"usage,omitempty"`
}

// Usage represents token usage statistics
type Usage struct {
	InputTokens       int `json:"input_tokens"`
	OutputTokens      int `json:"output_tokens"`
	CacheReadTokens   int `json:"cache_read_tokens"`
	CacheCreateTokens int `json:"cache_create_tokens"`
}

type TodoItemJSON struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
}

// ToolCall represents a tool call from the LLM
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// ToolDefinition represents a tool's schema
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// ToolResult is the result of a tool execution
type ToolResult struct {
	ToolUseID string          `json:"tool_use_id"`
	ToolName  string          `json:"tool_name"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// ExecuteToolRequest is the request sent to /api/tools/execute
type ExecuteToolRequest struct {
	ToolName string          `json:"tool_name"`
	Input    json.RawMessage `json:"input"`
}

// ExecuteToolResponse is the response from /api/tools/execute
type ExecuteToolResponse struct {
	ToolName string          `json:"tool_name"`
	Result   json.RawMessage `json:"result,omitempty"`
	Error    string          `json:"error,omitempty"`
}

type BackgroundCommandUpdate struct {
	BashID   string                 `json:"bash_id"`
	Output   string                 `json:"output,omitempty"`
	Status   string                 `json:"status,omitempty"`
	Exited   bool                   `json:"exited"`
	Error    string                 `json:"error,omitempty"`
	Found    bool                   `json:"found"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

// StateResponse is the response from /api/state
type StateResponse struct {
	Messages     []*Message `json:"messages"`
	LastModified time.Time  `json:"last_modified"`
}

// Message represents a message in the conversation
type Message struct {
	ID                   string              `json:"id"`
	Type                 string              `json:"type"` // "user", "assistant", "tool_result", "system"
	Content              string              `json:"content"`
	Timestamp            time.Time           `json:"timestamp"`
	ToolUseID            string              `json:"tool_use_id,omitempty"`
	ToolName             string              `json:"tool_name,omitempty"`
	ProcessingDurationMs int64               `json:"processingDurationMs,omitempty"`
	Usage                *Usage              `json:"usage,omitempty"`
	Attachments          []MessageAttachment `json:"attachments,omitempty"`
	OriginalInput        string              `json:"originalInput,omitempty"`

	// Thinking is the thinking content for assistant messages (if any)
	Thinking string `json:"thinking,omitempty"`

	// ContentBlocksJSON is the raw JSON of content blocks for rich content
	// This allows UI to render tool calls, thinking, etc.
	ContentBlocksJSON string `json:"content_blocks_json,omitempty"`

	// StreamBlocks is the raw stream blocks for direct UI rendering
	StreamBlocks []StreamBlock `json:"streamBlocks,omitempty"`
}

// CompactMarker is a durable UI boundary derived from the latest compact
// summary meta message.
type CompactMarker struct {
	CompactedAt                time.Time `json:"compactedAt,omitempty"`
	SummarizedThroughMessageID string    `json:"summarizedThroughMessageId,omitempty"`
	RetainedFromMessageID      string    `json:"retainedFromMessageId,omitempty"`
	OriginalTokens             int       `json:"originalTokens,omitempty"`
	CompactedTokens            int       `json:"compactedTokens,omitempty"`
}

// StreamBlock represents a stream block in the frontend
type StreamBlock struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"` // "thinking" | "tool_call" | "text" | "plan_enter" | "plan_approval_request" | "ask_user"
	Content   string                 `json:"content,omitempty"`
	Name      string                 `json:"name,omitempty"`
	Args      map[string]interface{} `json:"args,omitempty"`
	ToolUseID string                 `json:"toolUseId,omitempty"`
	Status    string                 `json:"status,omitempty"` // "pending" | "completed" | "cancelled" | "approved" | "answered"
	Result    string                 `json:"result,omitempty"`
	IsError   bool                   `json:"isError,omitempty"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`

	// For plan_enter / plan_approval_request events
	PlanFilePath string `json:"planFilePath,omitempty"`

	// For ask_user events
	Questions []QuestionJSON    `json:"questions,omitempty"`
	Answers   map[string]string `json:"answers,omitempty"`
}

type ChatStreamAttachment struct {
	Name       string `json:"name"`
	MimeType   string `json:"mimeType"`
	Size       int64  `json:"size"`
	DataBase64 string `json:"dataBase64"`
	Kind       string `json:"kind,omitempty"` // "image" | "file" | "directory"
	Path       string `json:"path,omitempty"` // absolute local path for directory references
}

type ChatStreamRequest struct {
	Text                          string                 `json:"text"`
	ChatID                        string                 `json:"chatId,omitempty"`
	RunID                         string                 `json:"runId,omitempty"`
	Model                         string                 `json:"model,omitempty"`
	PermissionProfile             string                 `json:"permissionProfile,omitempty"`
	ProjectID                     string                 `json:"projectId,omitempty"`
	ProjectPath                   string                 `json:"projectPath,omitempty"`
	StartInPlanMode               bool                   `json:"startInPlanMode,omitempty"`
	Attachments                   []ChatStreamAttachment `json:"attachments,omitempty"`
	UserMessageID                 string                 `json:"userMessageId,omitempty"`                 // frontend-generated ID for file history snapshot alignment
	ReuseAttachmentsFromMessageID string                 `json:"reuseAttachmentsFromMessageId,omitempty"` // copy image/file blocks from an existing user message
	RewindBeforeMessageID         string                 `json:"rewindBeforeMessageId,omitempty"`         // truncate the conversation before submitting this input
	OriginIM                      bool                   `json:"originIm,omitempty"`                      // run was driven by an IM channel; adds mobile/media reply guidance
}

type CreateAutomationRequest struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Prompt      string `json:"prompt"`
	Cron        string `json:"cron"`
	Timezone    string `json:"timezone,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	ProjectPath string `json:"projectPath,omitempty"`
	Model       string `json:"model,omitempty"`
	Template    string `json:"template,omitempty"`
}

type UpdateAutomationRequest struct {
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Prompt      *string `json:"prompt,omitempty"`
	Cron        *string `json:"cron,omitempty"`
	Timezone    *string `json:"timezone,omitempty"`
	Enabled     *bool   `json:"enabled,omitempty"`
	ProjectID   *string `json:"projectId,omitempty"`
	ProjectPath *string `json:"projectPath,omitempty"`
	Model       *string `json:"model,omitempty"`
	Template    *string `json:"template,omitempty"`
}

type AutomationRunJSON struct {
	ID           string `json:"id"`
	AutomationID string `json:"automationId"`
	ChatID       string `json:"chatId,omitempty"`
	Status       string `json:"status"`
	StartedAt    string `json:"startedAt"`
	FinishedAt   string `json:"finishedAt,omitempty"`
	Error        string `json:"error,omitempty"`
	SkipReason   string `json:"skipReason,omitempty"`
}

type AutomationJSON struct {
	ID                  string              `json:"id"`
	Title               string              `json:"title"`
	Description         string              `json:"description,omitempty"`
	Prompt              string              `json:"prompt"`
	Cron                string              `json:"cron"`
	Timezone            string              `json:"timezone"`
	Enabled             bool                `json:"enabled"`
	ChatID              string              `json:"chatId,omitempty"`
	ProjectID           string              `json:"projectId,omitempty"`
	ProjectPath         string              `json:"projectPath,omitempty"`
	Model               string              `json:"model,omitempty"`
	PermissionProfile   string              `json:"permissionProfile,omitempty"`
	Template            string              `json:"template,omitempty"`
	CreatedAt           string              `json:"createdAt"`
	UpdatedAt           string              `json:"updatedAt"`
	NextRunAt           string              `json:"nextRunAt,omitempty"`
	LastRunAt           string              `json:"lastRunAt,omitempty"`
	LastStatus          string              `json:"lastStatus,omitempty"`
	LastError           string              `json:"lastError,omitempty"`
	LastChatID          string              `json:"lastChatId,omitempty"`
	RunningRunID        string              `json:"runningRunId,omitempty"`
	RunCount            int                 `json:"runCount"`
	FailureCount        int                 `json:"failureCount"`
	MissedCount         int                 `json:"missedCount"`
	SkippedOverlapCount int                 `json:"skippedOverlapCount"`
	History             []AutomationRunJSON `json:"history,omitempty"`
}

type AutomationsResponse struct {
	Automations []AutomationJSON `json:"automations"`
	Error       string           `json:"error,omitempty"`
}

type MessageAttachment struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // "image" | "file" | "directory"
	Name        string `json:"name"`
	MimeType    string `json:"mimeType"`
	SizeBytes   int64  `json:"sizeBytes"`
	DataURL     string `json:"dataUrl,omitempty"`
	Summary     string `json:"summary,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Path        string `json:"path,omitempty"`
}

// ErrorResponse is the standard error response
type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message,omitempty"`
}

// HealthResponse is the response from /health
type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// StreamEventType represents the type of a stream event
type StreamEventType string

const (
	StreamEventChatCreated         StreamEventType = "chat_created"
	StreamEventTextDelta           StreamEventType = "text_delta"
	StreamEventThought             StreamEventType = "thought"
	StreamEventToolCall            StreamEventType = "tool_call"
	StreamEventToolUpdate          StreamEventType = "tool_update"
	StreamEventToolResult          StreamEventType = "tool_result"
	StreamEventContextCompaction   StreamEventType = "context_compaction"
	StreamEventError               StreamEventType = "error"
	StreamEventDone                StreamEventType = "done"
	StreamEventAborted             StreamEventType = "aborted"
	StreamEventApprovalRequest     StreamEventType = "approval_request"
	StreamEventAutoReviewUpdate    StreamEventType = "auto_review_update"
	StreamEventPlanEnter           StreamEventType = "plan_enter"
	StreamEventPlanExit            StreamEventType = "plan_exit"
	StreamEventPlanContentUpdate   StreamEventType = "plan_content_update"
	StreamEventPlanApprovalRequest StreamEventType = "plan_approval_request"
	StreamEventAskUser             StreamEventType = "ask_user"
	StreamEventTodoUpdated         StreamEventType = "todo_updated"
	StreamEventGuidanceApplied     StreamEventType = "guidance_applied"
	StreamEventLLMRetry            StreamEventType = "llm_retry"
	StreamEventSubAgentTranscript  StreamEventType = "subagent_transcript_update"
)

// StreamEvent is an event in a streaming response
type StreamEvent struct {
	Type    StreamEventType `json:"type"` // "thought", "tool_call", "tool_result", "text_delta", "done", "error", "chat_created"
	Content string          `json:"content,omitempty"`
	Tool    *ToolCall       `json:"tool,omitempty"`
	Error   string          `json:"error,omitempty"`
	ChatID  string          `json:"chat_id,omitempty"`
	RunID   string          `json:"run_id,omitempty"`
	Reason  string          `json:"reason,omitempty"`

	// AgentID identifies the sub-agent that originated this event, when the
	// event was re-emitted from a running sub-agent's interactive stream.
	AgentID string `json:"agent_id,omitempty"`

	// ID for correlation (tool_call id -> tool_result tool_use_id)
	ID string `json:"id,omitempty"`

	// For tool_call events
	ToolName string                 `json:"tool_name,omitempty"`
	ToolArgs map[string]interface{} `json:"tool_args,omitempty"`

	// For tool_result events
	ToolUseID string                 `json:"tool_use_id,omitempty"`
	IsError   bool                   `json:"is_error,omitempty"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`

	// For approval_request events: the pattern that would be generated for "allow this session"
	RulePattern      string `json:"rule_pattern,omitempty"`
	PermissionSource string `json:"permissionSource,omitempty"`
	AutoReviewStatus string `json:"autoReviewStatus,omitempty"`

	// For plan_enter events: the path to the plan file
	PlanFilePath string `json:"plan_file_path,omitempty"`

	// For ask_user events: the questions to present to the user
	Questions []QuestionJSON `json:"questions,omitempty"`

	// For todo_updated events: the complete current session todo list
	Todos []TodoItemJSON `json:"todos,omitempty"`

	// For llm_retry events: retry status for LLM calls
	RetryAttempt int    `json:"retry_attempt,omitempty"`
	RetryMax     int    `json:"retry_max,omitempty"`
	RetryError   string `json:"retry_error,omitempty"`
	RetryStatus  string `json:"retry_status,omitempty"` // retrying | exhausted | recovered
	RetryDelayMs int    `json:"retry_delay_ms,omitempty"`
}

// QuestionJSON represents a question for ask_user stream events.
type QuestionJSON struct {
	Question    string               `json:"question"`
	Header      string               `json:"header"`
	Options     []QuestionOptionJSON `json:"options"`
	MultiSelect bool                 `json:"multiSelect,omitempty"`
}

// QuestionOptionJSON represents an option in a question.
type QuestionOptionJSON struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Preview     string `json:"preview,omitempty"`
}

// ChatsResponse is the response from /api/chats
type ChatsResponse struct {
	Chats []ChatInfo `json:"chats"`
}

// ChatInfo represents a chat session
type ChatInfo struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
	SessionType string `json:"sessionType,omitempty"` // "project" or "chat"
	ProjectID   string `json:"projectId,omitempty"`   // FK to project
	ProjectPath string `json:"projectPath,omitempty"` // user-selected folder for project sessions
	PinnedAt    string `json:"pinnedAt,omitempty"`    // RFC3339 time when pinned
	ArchivedAt  string `json:"archivedAt,omitempty"`  // RFC3339 time when archived
}

// CreateChatRequest is the request sent to POST /api/chats
type CreateChatRequest struct {
	Title string `json:"title,omitempty"`
}

// CreateChatResponse is the response from POST /api/chats
type CreateChatResponse struct {
	Chat ChatInfo `json:"chat"`
}

// GetChatResponse is the response from GET /api/chats/{id}
type GetChatResponse struct {
	Chat *ChatDetail `json:"chat"`
}

type SubAgentTranscriptResponse struct {
	AgentID         string    `json:"agentId"`
	ParentChatID    string    `json:"parentChatId"`
	ParentAgentID   string    `json:"parentAgentId,omitempty"`
	ParentToolUseID string    `json:"parentToolUseId,omitempty"`
	AgentType       string    `json:"agentType,omitempty"`
	Description     string    `json:"description,omitempty"`
	Status          string    `json:"status,omitempty"`
	StartedAt       string    `json:"startedAt,omitempty"`
	CompletedAt     string    `json:"completedAt,omitempty"`
	Messages        []Message `json:"messages"`
}

// ChatDetail represents a chat session with messages
type ChatDetail struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	Messages      []Message      `json:"messages"`
	CompactMarker *CompactMarker `json:"compactMarker,omitempty"`
	CreatedAt     string         `json:"createdAt"`
	UpdatedAt     string         `json:"updatedAt"`
}

// DeleteChatResponse is the response from DELETE /api/chats/{id}
type DeleteChatResponse struct {
	Success bool `json:"success"`
}

// RenameChatRequest is the request sent to PATCH /api/chats/{id}
type RenameChatRequest struct {
	Title string `json:"title"`
}

// ProjectInfo represents a project
type ProjectInfo struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Path              string `json:"path"`
	DefaultModel      string `json:"defaultModel,omitempty"`
	PermissionProfile string `json:"permissionProfile,omitempty"`
	GitURL            string `json:"gitUrl,omitempty"`
	DefaultBranch     string `json:"defaultBranch,omitempty"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
}

// CreateProjectResponse is the response for creating a project
type CreateProjectResponse struct {
	Project ProjectInfo `json:"project"`
}

// ListProjectsResponse contains the list of projects
type ListProjectsResponse struct {
	Projects []ProjectInfo `json:"projects"`
}

// GlobalInstructionsResponse contains Karsa's global AGENTS.md content.
type GlobalInstructionsResponse struct {
	Success bool   `json:"success"`
	Content string `json:"content,omitempty"`
	Path    string `json:"path,omitempty"`
	Exists  bool   `json:"exists"`
	Error   string `json:"error,omitempty"`
}

// ProjectInstructionsResponse contains a project's .karsa/AGENTS.md content.
type ProjectInstructionsResponse struct {
	Success bool   `json:"success"`
	Content string `json:"content,omitempty"`
	Path    string `json:"path,omitempty"`
	Exists  bool   `json:"exists"`
	Error   string `json:"error,omitempty"`
}

// FileTreeEntry represents one immediate file tree child.
type FileTreeEntry struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	RelativePath string `json:"relativePath"`
	IsDir        bool   `json:"isDir"`
	Size         int64  `json:"size"`
	ModTime      string `json:"modTime"`
}

// ListFilesResponse contains a directory listing for a project or session.
type ListFilesResponse struct {
	Success bool            `json:"success"`
	Root    string          `json:"root,omitempty"`
	Path    string          `json:"path,omitempty"`
	Files   []FileTreeEntry `json:"files,omitempty"`
	Error   string          `json:"error,omitempty"`
}

// SkillDefinition represents a skill definition for the frontend
type SkillDefinition struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	WhenToUse    string `json:"when_to_use,omitempty"`
	ArgumentHint string `json:"argument_hint,omitempty"`
	LoadedFrom   string `json:"loaded_from,omitempty"`
	Content      string `json:"content,omitempty"`
	Enabled      bool   `json:"enabled"`
}

// SkillUploadResponse is the response from POST /api/skills/upload
type SkillUploadResponse struct {
	Success   bool   `json:"success"`
	SkillName string `json:"skill_name,omitempty"`
	Error     string `json:"error,omitempty"`
}

// WSMessageType represents WebSocket message types
type WSMessageType string

const (
	WSMessageTypeHealth WSMessageType = "health"
)

// WSHealthMessage is the health update sent over WebSocket
type WSHealthMessage struct {
	Type      WSMessageType `json:"type"`
	Status    string        `json:"status"`
	Version   string        `json:"version"`
	Timestamp int64         `json:"timestamp"`
}

// ============================================================================
// Model Configuration Management Types
// ============================================================================

type ModelRefJSON struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
	Variant    string `json:"variant,omitempty"`
}

type ProvidersResponse struct {
	Model     *ModelRefJSON      `json:"model,omitempty"`
	Providers []ProviderSpecJSON `json:"providers"`
}

type ProviderSpecJSON struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Source     string                 `json:"source,omitempty"`
	Env        []string               `json:"env"`
	Key        string                 `json:"key,omitempty"`
	AuthStatus string                 `json:"auth_status,omitempty"`
	AuthSource string                 `json:"auth_source,omitempty"`
	Options    map[string]interface{} `json:"options,omitempty"`
	Models     []ProviderModelJSON    `json:"models"`
	OAuth      bool                   `json:"oauth,omitempty"`
}

type ProviderSecretResponse struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id,omitempty"`
	Key        string `json:"key,omitempty"`
	Env        string `json:"env,omitempty"`
	HasKey     bool   `json:"has_key"`
}

type ProviderAuthJSON struct {
	Type     string                 `json:"type,omitempty"`
	Key      string                 `json:"key,omitempty"`
	Env      string                 `json:"env,omitempty"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

type ProviderModelJSON struct {
	ID           string                            `json:"id"`
	ProviderID   string                            `json:"provider_id"`
	Name         string                            `json:"name"`
	Family       string                            `json:"family,omitempty"`
	Custom       bool                              `json:"custom,omitempty"`
	Auth         ProviderAuthJSON                  `json:"auth,omitempty"`
	AuthStatus   string                            `json:"auth_status,omitempty"`
	AuthSource   string                            `json:"auth_source,omitempty"`
	API          ProviderAPIJSON                   `json:"api"`
	Capabilities ModelCapabilitiesJSON             `json:"capabilities"`
	Limit        ModelLimitJSON                    `json:"limit"`
	Cost         ModelCostJSON                     `json:"cost"`
	Status       string                            `json:"status"`
	Options      map[string]interface{}            `json:"options,omitempty"`
	Headers      map[string]string                 `json:"headers,omitempty"`
	ReleaseDate  string                            `json:"release_date,omitempty"`
	Variants     map[string]map[string]interface{} `json:"variants,omitempty"`
}

type ProviderAPIJSON struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	NPM       string `json:"npm"`
	AdapterID string `json:"adapter_id,omitempty"`
}

type ModelModalitiesJSON struct {
	Text  bool `json:"text"`
	Audio bool `json:"audio"`
	Image bool `json:"image"`
	Video bool `json:"video"`
	PDF   bool `json:"pdf"`
}

type ModelCapabilitiesJSON struct {
	Temperature bool                `json:"temperature"`
	Reasoning   bool                `json:"reasoning"`
	Attachment  bool                `json:"attachment"`
	ToolCall    bool                `json:"toolcall"`
	Input       ModelModalitiesJSON `json:"input"`
	Output      ModelModalitiesJSON `json:"output"`
	Interleaved interface{}         `json:"interleaved,omitempty"`
}

type ModelCostJSON struct {
	Input  float64            `json:"input"`
	Output float64            `json:"output"`
	Cache  ModelCostCacheJSON `json:"cache"`
}

type ModelCostCacheJSON struct {
	Read  float64 `json:"read"`
	Write float64 `json:"write"`
}

type ModelLimitJSON struct {
	Context int `json:"context"`
	Input   int `json:"input,omitempty"`
	Output  int `json:"output"`
}

type SetProviderAuthRequest struct {
	ProviderID string                 `json:"provider_id"`
	Clear      bool                   `json:"clear,omitempty"`
	Type       string                 `json:"type,omitempty"`
	Key        string                 `json:"key,omitempty"`
	Env        string                 `json:"env,omitempty"`
	Options    map[string]interface{} `json:"options,omitempty"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
}

type UpsertCustomModelRequest struct {
	ProviderID         string                 `json:"provider_id"`
	ProviderName       string                 `json:"provider_name,omitempty"`
	PreviousProviderID string                 `json:"previous_provider_id,omitempty"`
	PreviousModelID    string                 `json:"previous_model_id,omitempty"`
	BaseURL            string                 `json:"base_url,omitempty"`
	AdapterID          string                 `json:"adapter_id,omitempty"`
	APIKey             string                 `json:"api_key,omitempty"`
	Env                string                 `json:"env,omitempty"`
	Model              ProviderModelJSON      `json:"model"`
	AdapterOptions     map[string]interface{} `json:"adapter_options,omitempty"`
}

type UpsertCustomProviderRequest struct {
	ProviderID   string `json:"provider_id"`
	ProviderName string `json:"provider_name"`
}

type DeleteCustomProviderRequest struct {
	ProviderID string `json:"provider_id"`
}

type DeleteCustomModelRequest struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
}

type SetActiveModelRefRequest struct {
	Model ModelRefJSON `json:"model"`
}

type TestModelRefRequest struct {
	Model ModelRefJSON `json:"model"`
	Tool  bool         `json:"tool,omitempty"`
}

// DeleteResponse is the response from DELETE /api/models/...
type DeleteResponse struct {
	Success bool `json:"success"`
}
