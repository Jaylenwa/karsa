package types

import (
	"encoding/json"
	"time"
)

// ============================================================================
// Message Types
// ============================================================================

// MessageType represents the type of a message
type MessageType string

const (
	MessageTypeUser       MessageType = "user"
	MessageTypeAssistant  MessageType = "assistant"
	MessageTypeToolResult MessageType = "tool_result"
	MessageTypeSystem     MessageType = "system"
	MessageTypeProgress   MessageType = "progress"
)

// MessageOrigin represents where a message originated
type MessageOrigin string

const (
	MessageOriginHuman    MessageOrigin = "human"
	MessageOriginAgent    MessageOrigin = "agent"
	MessageOriginTeammate MessageOrigin = "teammate"
	MessageOriginCommand  MessageOrigin = "command"
	MessageOriginSystem   MessageOrigin = "system"
	MessageOriginHook     MessageOrigin = "hook"
)

// SystemMessageLevel represents severity levels for system messages
type SystemMessageLevel string

const (
	SystemMessageLevelInfo    SystemMessageLevel = "info"
	SystemMessageLevelWarning SystemMessageLevel = "warning"
	SystemMessageLevelError   SystemMessageLevel = "error"
)

// ============================================================================
// Base Message
// ============================================================================

// Message represents a conversation message
type Message struct {
	UUID      string          `json:"uuid"`
	Type      MessageType     `json:"type"`
	Timestamp time.Time       `json:"timestamp"`
	Content   json.RawMessage `json:"content,omitempty"`
	Origin    MessageOrigin   `json:"origin,omitempty"`
}

// UserMessage represents a user message
type UserMessage struct {
	UUID      string        `json:"uuid"`
	Type      MessageType   `json:"type"` // "user"
	Timestamp time.Time     `json:"timestamp"`
	Content   string        `json:"content"`
	Origin    MessageOrigin `json:"origin,omitempty"`
	IsMeta    bool          `json:"is_meta,omitempty"`
	ImageIDs  []int         `json:"image_paste_ids,omitempty"`
}

// AssistantMessage represents an assistant message
type AssistantMessage struct {
	UUID       string          `json:"uuid"`
	Type       MessageType     `json:"type"` // "assistant"
	Timestamp  time.Time       `json:"timestamp"`
	Content    json.RawMessage `json:"content"`
	ToolUses   []ToolUse       `json:"tool_uses,omitempty"`
	StopReason string          `json:"stop_reason,omitempty"`
	AgentID    string          `json:"agent_id,omitempty"`
}

// ToolUse represents a tool call in a message
type ToolUse struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Input     map[string]interface{} `json:"input"`
	Result    *ToolResult            `json:"result,omitempty"`
	Progress  int                    `json:"progress,omitempty"`
	StartTime time.Time              `json:"start_time,omitempty"`
	EndTime   time.Time              `json:"end_time,omitempty"`
}

// ToolResult represents the result of a tool execution
type ToolResult struct {
	ID        string              `json:"id"`
	ToolUseID string              `json:"tool_use_id"`
	Output    interface{}         `json:"output,omitempty"`
	IsError   bool                `json:"is_error,omitempty"`
	Error     string              `json:"error,omitempty"`
	Content   []ToolResultContent `json:"content,omitempty"`
}

// ToolResultContent represents content within a tool result
type ToolResultContent struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// SystemMessage represents a system message
type SystemMessage struct {
	UUID      string               `json:"uuid"`
	Type      MessageType          `json:"type"` // "system"
	Subtype   SystemMessageSubtype `json:"subtype"`
	Timestamp time.Time            `json:"timestamp"`
	Content   string               `json:"content,omitempty"`
	Level     SystemMessageLevel   `json:"level,omitempty"`
	ToolUseID string               `json:"tool_use_id,omitempty"`
}

// SystemMessageSubtype represents the type of system message
type SystemMessageSubtype string

const (
	SystemSubtypeInformational   SystemMessageSubtype = "informational"
	SystemSubtypeAPIError        SystemMessageSubtype = "api_error"
	SystemSubtypeLocalCommand    SystemMessageSubtype = "local_command"
	SystemSubtypeStopHookSummary SystemMessageSubtype = "stop_hook_summary"
	SystemSubtypeBridgeStatus    SystemMessageSubtype = "bridge_status"
	SystemSubtypeTurnDuration    SystemMessageSubtype = "turn_duration"
	SystemSubtypeThinking        SystemMessageSubtype = "thinking"
	SystemSubtypeMemorySaved     SystemMessageSubtype = "memory_saved"
	SystemSubtypeAwaySummary     SystemMessageSubtype = "away_summary"
)

// ProgressMessage represents a progress update for a tool
type ProgressMessage struct {
	UUID         string        `json:"uuid"`
	Type         MessageType   `json:"type"` // "progress"
	ToolUseID    string        `json:"tool_use_id"`
	ParentID     string        `json:"parent_tool_use_id"`
	Timestamp    time.Time     `json:"timestamp"`
	ProgressData *ProgressData `json:"data"`
}

// ProgressData represents progress event data
type ProgressData struct {
	Type    string                 `json:"type"`
	Message string                 `json:"message,omitempty"`
	Percent int                    `json:"percent,omitempty"`
	Data    map[string]interface{} `json:"data,omitempty"`
}
