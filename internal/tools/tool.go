package tools

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/types"
)

// ToolCategory represents the category of a tool
type ToolCategory string

const (
	CategoryFile   ToolCategory = "file"
	CategoryShell  ToolCategory = "shell"
	CategoryWeb    ToolCategory = "web"
	CategoryText   ToolCategory = "text"
	CategoryCode   ToolCategory = "code"
	CategoryTasks  ToolCategory = "tasks"
	CategoryMCP    ToolCategory = "mcp"
	CategoryCustom ToolCategory = "custom"
)

type PermissionClass string

const (
	PermissionClassAlwaysSafe        PermissionClass = "always_safe"
	PermissionClassReadOnly          PermissionClass = "read_only"
	PermissionClassBuiltinFileWrite  PermissionClass = "builtin_file_write"
	PermissionClassBuiltinFileEdit   PermissionClass = "builtin_file_edit"
	PermissionClassBuiltinFileDelete PermissionClass = "builtin_file_delete"
	PermissionClassShell             PermissionClass = "shell"
	PermissionClassMCP               PermissionClass = "mcp"
	PermissionClassStateMutation     PermissionClass = "state_mutation"
)

type PermissionPathKind string

const (
	PermissionPathFile      PermissionPathKind = "file"
	PermissionPathDirectory PermissionPathKind = "directory"
	PermissionPathSearch    PermissionPathKind = "search"
)

// ToolPermissionSpec is the single permission description for a concrete tool call.
// Tools describe the call; the permission engine decides what the active profile allows.
type ToolPermissionSpec struct {
	Class        PermissionClass
	Rule         ToolRuleSpec
	Paths        []PermissionPathRef
	ShellCommand string
}

type PermissionPathRef struct {
	Path string
	Kind PermissionPathKind
}

type ToolRuleSpec struct {
	Content          string
	SuggestedPattern string
	MatchStrategy    types.MatchStrategy
	Matcher          func(pattern string) bool
}

func (s ToolRuleSpec) Matches(pattern string) bool {
	if pattern == "" {
		return true
	}
	if s.Matcher != nil {
		return s.Matcher(pattern)
	}
	if s.Content == "" {
		return false
	}
	return pattern == s.Content
}

func (s ToolPermissionSpec) Normalized() ToolPermissionSpec {
	if s.Class == "" {
		s.Class = PermissionClassStateMutation
	}
	if s.Rule.MatchStrategy == 0 && s.Rule.Content == "" && s.Rule.SuggestedPattern == "" && s.Rule.Matcher == nil {
		s.Rule.MatchStrategy = types.MatchExact
	}
	return s
}

func AlwaysSafePermissionSpec() ToolPermissionSpec {
	return ToolPermissionSpec{Class: PermissionClassAlwaysSafe}
}

func ReadOnlyPermissionSpec() ToolPermissionSpec {
	return ToolPermissionSpec{Class: PermissionClassReadOnly}
}

func StateMutationPermissionSpec() ToolPermissionSpec {
	return ToolPermissionSpec{Class: PermissionClassStateMutation}
}

const (
	// DefaultToolTimeout is the default execution timeout for tools.
	DefaultToolTimeout = 2 * time.Minute
	// MaxToolTimeout is the maximum execution timeout accepted by tools.
	MaxToolTimeout = 10 * time.Minute
)

const (
	// DefaultToolTimeoutEnv overrides the default Bash/tool execution timeout in milliseconds.
	DefaultToolTimeoutEnv = "KARSA_BASH_DEFAULT_TIMEOUT_MS"
	// MaxToolTimeoutEnv overrides the max Bash/tool execution timeout in milliseconds.
	MaxToolTimeoutEnv = "KARSA_BASH_MAX_TIMEOUT_MS"
)

// EffectiveDefaultToolTimeout returns the default tool timeout after env overrides.
func EffectiveDefaultToolTimeout() time.Duration {
	return durationFromMillisEnv(DefaultToolTimeoutEnv, DefaultToolTimeout)
}

// EffectiveMaxToolTimeout returns the max tool timeout after env overrides.
func EffectiveMaxToolTimeout() time.Duration {
	defaultTimeout := EffectiveDefaultToolTimeout()
	maxTimeout := durationFromMillisEnv(MaxToolTimeoutEnv, MaxToolTimeout)
	if maxTimeout < defaultTimeout {
		return defaultTimeout
	}
	return maxTimeout
}

// ResolveToolTimeout normalizes tool timeouts to the supported default and max.
func ResolveToolTimeout(timeout time.Duration) time.Duration {
	defaultTimeout := EffectiveDefaultToolTimeout()
	maxTimeout := EffectiveMaxToolTimeout()
	if timeout <= 0 {
		return defaultTimeout
	}
	if timeout > maxTimeout {
		return maxTimeout
	}
	return timeout
}

func durationFromMillisEnv(name string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	millis, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || millis <= 0 || millis > 9_223_372_036_854 {
		return fallback
	}
	return time.Duration(millis) * time.Millisecond
}

// ProgressEventType represents the type of a progress event
type ProgressEventType string

const (
	ProgressEventStatus   ProgressEventType = "status"
	ProgressEventProgress ProgressEventType = "progress"
)

// ProgressEvent represents an event during tool execution
type ProgressEvent struct {
	// Type can be "status", "progress", "warning", "error"
	Type    ProgressEventType
	Message string
	Percent int // 0-100
	Data    map[string]interface{}
}

// Tool is the interface that all tools must implement
type Tool interface {
	// Name returns the unique identifier of the tool
	Name() string

	// Description returns a human-readable description of the tool
	Description(ctx context.Context) (string, error)

	// Category returns the category of the tool
	Category() ToolCategory

	// Call executes the tool with the provided input
	// input is a map of parameter names to values
	// opts contains execution options like timeout and progress callback
	Call(ctx context.Context, input map[string]interface{}, opts *CallOptions) (*ToolResult, error)

	// Schema returns the JSON schema for the tool's input
	// This is used to validate inputs and inform the LLM about the tool's parameters
	Schema(ctx context.Context) (json.RawMessage, error)

	// IsConcurrencySafe returns true if this tool can be executed concurrently
	// with other concurrent-safe tools
	IsConcurrencySafe(input map[string]interface{}) bool

	// PermissionSpec returns the permission metadata for this concrete call.
	PermissionSpec(input map[string]interface{}, workingDir string) ToolPermissionSpec
}

// DynamicScope identifies the current execution/session scope for dynamic
// tools, such as MCP tools discovered at runtime.
type DynamicScope struct {
	ChatID        string
	WorkingDir    string
	DataDir       string
	AllowedTools  []string
	ExposedTools  []string
	PermissionCtx interface{}
	OriginIM      bool
}

// DynamicProvider resolves tools that are not statically registered.
type DynamicProvider interface {
	ListTools(ctx context.Context, scope DynamicScope) ([]Tool, error)
	GetTool(ctx context.Context, scope DynamicScope, name string) (Tool, error)
}

// ToolDefaults provides default implementations for optional Tool methods.
// Embed this in tool structs to avoid implementing all methods.
type ToolDefaults struct{}

func (ToolDefaults) PermissionSpec(input map[string]interface{}, workingDir string) ToolPermissionSpec {
	return StateMutationPermissionSpec()
}

// ToolResult represents the result of a tool execution
type ToolResult struct {
	// Output is the actual result of the tool execution
	Output interface{} `json:"output"`

	// IsError indicates whether this result represents an error
	IsError bool `json:"is_error"`

	// ErrorMessage contains the error message if IsError is true
	ErrorMessage string `json:"error_message,omitempty"`

	// DiskPath is the path to a file on disk containing the result
	// Used for large results that shouldn't be kept in memory
	DiskPath string `json:"disk_path,omitempty"`

	// Metadata contains additional information about the result
	Metadata map[string]interface{} `json:"metadata,omitempty"`

	// InjectedMessages are messages to inject into the conversation
	// before the next LLM call. Used by SkillTool to inject skill prompts.
	InjectedMessages []*InjectedMessage `json:"injected_messages,omitempty"`

	// ContextModifier modifies the agent's execution context
	ContextModifier ContextModifier `json:"context_modifier,omitempty"`
}

// InjectedMessage represents a message to inject into the conversation
type InjectedMessage struct {
	// Type is the message type: "user", "assistant", "system"
	Type string `json:"type"`

	// Content is the message content
	Content string `json:"content"`

	// ContentBlocks carries structured content (e.g. images) for the injected
	// message. When set, it takes precedence over Content when building the
	// message that is sent to the model. Used by ViewImage to inject an image.
	ContentBlocks []message.ContentBlock `json:"content_blocks,omitempty"`

	// IsMeta indicates if this is a meta message (hidden from user)
	IsMeta bool `json:"is_meta,omitempty"`
}

// ContextModifier is an interface for modifying agent context
// Implementations should provide methods to modify allowed tools, model, etc.
type ContextModifier interface {
	// GetAllowedTools returns the tools to allow, or nil for all tools
	GetAllowedTools() []string

	// GetExposedTools returns deferred dynamic tools to expose for the current
	// session, or nil to leave exposure unchanged.
	GetExposedTools() []string

	// GetModel returns the model to use, or empty string for default
	GetModel() string

	// GetSystemPrompt returns additional system prompt text
	GetSystemPrompt() string
}

// CallOptions contains options for executing a tool
type CallOptions struct {
	// Timeout is the maximum time the tool can execute
	Timeout time.Duration

	// OnProgress is called with progress events during execution
	OnProgress func(*ProgressEvent)

	// StreamCallback is called with stream output events during execution.
	// This allows tools to emit events like plan_approval_request directly.
	// The argument is a map with keys: "type", "id", "content", "tool_name", etc.
	StreamCallback func(event map[string]interface{})

	// Context can be used to pass additional data to the tool
	Context map[string]interface{}

	// WorkingDir is the current working directory for tool execution.
	// This is used by tools to resolve relative paths like ".".
	WorkingDir string
}

// NewToolResult creates a successful tool result
func NewToolResult(output interface{}) *ToolResult {
	return &ToolResult{
		Output:   output,
		IsError:  false,
		Metadata: make(map[string]interface{}),
	}
}

// NewToolError creates an error tool result
func NewToolError(message string) *ToolResult {
	return &ToolResult{
		Output:       nil,
		IsError:      true,
		ErrorMessage: message,
		Metadata:     make(map[string]interface{}),
	}
}

// DefaultCallOptions returns sensible default call options
func DefaultCallOptions() *CallOptions {
	return &CallOptions{
		Timeout:    ResolveToolTimeout(0),
		OnProgress: func(_ *ProgressEvent) {},
		Context:    make(map[string]interface{}),
	}
}
