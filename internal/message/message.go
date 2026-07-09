package message

import "time"

// ContentBlockType represents the type of a content block
type ContentBlockType string

const (
	ContentBlockTypeText         ContentBlockType = "text"
	ContentBlockTypeThinking     ContentBlockType = "thinking"
	ContentBlockTypeToolCall     ContentBlockType = "toolCall"
	ContentBlockTypeToolResult   ContentBlockType = "toolResult"
	ContentBlockTypeImage        ContentBlockType = "image"
	ContentBlockTypeFile         ContentBlockType = "file"
	ContentBlockTypePlanEnter    ContentBlockType = "plan_enter"
	ContentBlockTypePlanApproval ContentBlockType = "plan_approval_request"
	ContentBlockTypeAskUser      ContentBlockType = "ask_user"
)

// ContentBlock represents a block within message content (mirrors OpenClaw's design)
// Types: "text" | "thinking" | "toolCall" | "toolResult" | "plan_enter" | "plan_approval_request" | "ask_user"
type ContentBlock struct {
	Type string // "text" | "thinking" | "toolCall" | "toolResult" | "plan_enter" | "plan_approval_request" | "ask_user"

	// For text blocks
	Text string `json:"text,omitempty"`

	// For thinking blocks
	Thinking string `json:"thinking,omitempty"`

	// For toolCall blocks
	ToolCall *ToolCallBlockData `json:"toolCall,omitempty"`

	// For toolResult blocks
	ToolResult *ToolResultBlockData `json:"toolResult,omitempty"`

	// For image blocks
	Image *ImageBlockData `json:"image,omitempty"`

	// For file blocks
	File *FileBlockData `json:"file,omitempty"`

	// For plan_enter blocks
	PlanFilePath string `json:"planFilePath,omitempty"`

	// For plan_approval_request blocks
	PlanApprovalID string `json:"planApprovalId,omitempty"`
	PlanContent    string `json:"planContent,omitempty"`
	PlanApproved   *bool  `json:"planApproved,omitempty"`

	// For ask_user blocks
	QuestionID string                 `json:"questionId,omitempty"`
	Questions  []ContentBlockQuestion `json:"questions,omitempty"`
	Answers    map[string]string      `json:"answers,omitempty"`
}

// ToolCallBlockData holds the data for a tool_call content block
type ToolCallBlockData struct {
	ID    string                 `json:"id"`
	Name  string                 `json:"name"`
	Input map[string]interface{} `json:"input,omitempty"`
}

// ToolResultBlockData holds the data for a tool_result content block
type ToolResultBlockData struct {
	ToolUseID string                 `json:"toolUseId"`
	Content   string                 `json:"content,omitempty"`
	IsError   bool                   `json:"isError,omitempty"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}

type ImageBlockData struct {
	AttachmentID string `json:"attachmentId"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	SizeBytes    int64  `json:"sizeBytes"`
	AssetRelPath string `json:"assetRelPath"`
	Summary      string `json:"summary,omitempty"`
}

type FileBlockData struct {
	AttachmentID string `json:"attachmentId"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	SizeBytes    int64  `json:"sizeBytes"`
	AssetRelPath string `json:"assetRelPath"`
}

// ContentBlockQuestion represents a question in an ask_user content block.
type ContentBlockQuestion struct {
	Question    string                       `json:"question"`
	Header      string                       `json:"header"`
	Options     []ContentBlockQuestionOption `json:"options"`
	MultiSelect bool                         `json:"multiSelect,omitempty"`
}

// ContentBlockQuestionOption represents an option in a question.
type ContentBlockQuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Preview     string `json:"preview,omitempty"`
}

// TokenUsage stores provider-reported token usage for a single assistant message.
type TokenUsage struct {
	InputTokens       int `json:"input_tokens"`
	OutputTokens      int `json:"output_tokens"`
	CacheReadTokens   int `json:"cache_read_tokens"`
	CacheCreateTokens int `json:"cache_create_tokens"`
}

// Clone returns a detached copy of the usage record.
func (u *TokenUsage) Clone() *TokenUsage {
	if u == nil {
		return nil
	}
	cp := *u
	return &cp
}

// CompactMarker records the durable UI/context boundary created by automatic
// or manual context compaction.
type CompactMarker struct {
	CompactedAt                time.Time `json:"compactedAt,omitempty"`
	SummarizedThroughMessageID string    `json:"summarizedThroughMessageId,omitempty"`
	RetainedFromMessageID      string    `json:"retainedFromMessageId,omitempty"`
	OriginalTokens             int       `json:"originalTokens,omitempty"`
	CompactedTokens            int       `json:"compactedTokens,omitempty"`
}

// AgentMessage represents a conversation message shared across packages.
type AgentMessage struct {
	ID        string
	Type      string
	Role      string `json:"role,omitempty"`
	Subtype   string `json:"subtype,omitempty"`
	Content   string
	Timestamp time.Time

	// ProcessingDurationMs is the elapsed time for an assistant turn, stored on
	// the final assistant message so the UI can restore processed summaries.
	ProcessingDurationMs int64 `json:"processingDurationMs,omitempty"`

	// Usage is the provider-reported token usage for this assistant message.
	Usage *TokenUsage `json:"usage,omitempty"`

	// CompactMarker stores durable metadata for compact_summary meta messages.
	CompactMarker *CompactMarker `json:"compactMarker,omitempty"`

	// OriginalInput stores the original user input when a skill is expanded.
	// For example, if user enters "/skill-a hello", this stores that exact input.
	// Content stores the expanded skill content. This field is used for:
	// 1) Up-Arrow history display
	// 2) Compaction recovery
	OriginalInput string `json:"originalInput,omitempty"`

	// OriginalMessageID points from a compact_tail meta copy back to the
	// visible message it preserves.
	OriginalMessageID string `json:"originalMessageId,omitempty"`

	// ContentBlocks holds rich content blocks (thinking, toolCall, toolResult, text)
	// This is the primary storage for multi-block content, similar to OpenClaw's design.
	// When populated, the UI can extract different block types for rendering.
	// When sending to LLM, these are converted to appropriate message formats.
	ContentBlocks []ContentBlock `json:"contentBlocks,omitempty"`

	// Legacy tool fields (kept for backwards compatibility during migration)
	// ToolUseID/Name/Input are derived from ContentBlocks.ToolCall[-1]
	ToolUseID   string
	ToolName    string
	ToolInput   map[string]interface{}
	IsToolError bool

	// ToolUseBlocks stores tool calls made by the assistant in this message.
	// Used to reconstruct proper tool_use content blocks when replaying history.
	// Deprecated: Use ContentBlocks instead. This field is kept for migration.
	ToolUseBlocks []ToolUseBlockData

	// Progress-related fields
	Progress int // 0-100

	// IsMeta indicates if this is a meta message (hidden from user)
	IsMeta bool `json:"is_meta,omitempty"`
}

// ToolUseBlockData holds the data for a single tool_use call within an assistant message.
// Deprecated: Use ContentBlock with ToolCall instead.
type ToolUseBlockData struct {
	ID    string
	Name  string
	Input map[string]interface{}
}
