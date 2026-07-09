package sessions

import "github.com/jaylen/karsa/internal/filehistory"

// SessionEntry represents metadata for a session (stored in sessions.json)
type SessionEntry struct {
	UpdatedAt      int64  `json:"updatedAt"` // Unix ms
	CreatedAt      int64  `json:"createdAt"` // Unix ms
	Title          string `json:"title,omitempty"`
	TranscriptPath string `json:"transcriptPath,omitempty"`
	Model          string `json:"model,omitempty"`
	TotalTokens    int    `json:"totalTokens"`
	TurnCount      int    `json:"turnCount"`
	SessionType    string `json:"sessionType,omitempty"` // "project" or "chat"
	ProjectID      string `json:"projectId,omitempty"`   // FK to projects index
	ProjectPath    string `json:"projectPath,omitempty"` // user-selected folder for project sessions
	SandboxPath    string `json:"sandboxPath,omitempty"` // auto-generated sandbox dir for chat sessions
	PinnedAt       int64  `json:"pinnedAt,omitempty"`    // Unix ms when the session was pinned
	ArchivedAt     int64  `json:"archivedAt,omitempty"`  // Unix ms when the session was archived
}

// ContentBlock represents a block within message content (similar to OpenClaw's design)
// Types: "text" | "thinking" | "toolCall" | "toolResult"
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	// For thinking blocks
	Thinking string `json:"thinking,omitempty"`
	// For toolCall blocks
	ToolCall *ToolCallBlock `json:"toolCall,omitempty"`
	// For toolResult blocks
	ToolResult *ToolResultBlock `json:"toolResult,omitempty"`
	// For image blocks
	Image *ImageBlock `json:"image,omitempty"`
	// For file blocks
	File *FileBlock `json:"file,omitempty"`
	// For plan_enter / plan_approval_request blocks
	PlanFilePath   string `json:"planFilePath,omitempty"`
	PlanApprovalID string `json:"planApprovalId,omitempty"`
	PlanContent    string `json:"planContent,omitempty"`
	PlanApproved   *bool  `json:"planApproved,omitempty"`
	// For ask_user blocks
	QuestionID string                 `json:"questionId,omitempty"`
	Questions  []ContentBlockQuestion `json:"questions,omitempty"`
	Answers    map[string]string      `json:"answers,omitempty"`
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

// ToolCallBlock represents a tool call in content
type ToolCallBlock struct {
	ID    string                 `json:"id"`
	Name  string                 `json:"name"`
	Input map[string]interface{} `json:"input,omitempty"`
}

// ToolResultBlock represents a tool result in content
type ToolResultBlock struct {
	ToolUseID string                 `json:"toolUseId"`
	Content   string                 `json:"content,omitempty"`
	IsError   bool                   `json:"isError,omitempty"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}

type ImageBlock struct {
	AttachmentID string `json:"attachmentId"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	SizeBytes    int64  `json:"sizeBytes"`
	AssetRelPath string `json:"assetRelPath"`
	Summary      string `json:"summary,omitempty"`
}

type FileBlock struct {
	AttachmentID string `json:"attachmentId"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	SizeBytes    int64  `json:"sizeBytes"`
	AssetRelPath string `json:"assetRelPath"`
}

type TokenUsage struct {
	InputTokens       int `json:"input_tokens"`
	OutputTokens      int `json:"output_tokens"`
	CacheReadTokens   int `json:"cache_read_tokens"`
	CacheCreateTokens int `json:"cache_create_tokens"`
}

// CompactMarker records the durable boundary created by context compaction.
type CompactMarker struct {
	CompactedAt                int64  `json:"compactedAt,omitempty"`
	SummarizedThroughMessageID string `json:"summarizedThroughMessageId,omitempty"`
	RetainedFromMessageID      string `json:"retainedFromMessageId,omitempty"`
	OriginalTokens             int    `json:"originalTokens,omitempty"`
	CompactedTokens            int    `json:"compactedTokens,omitempty"`
}

// TranscriptMessage represents a single message in .jsonl (one per line)
type TranscriptMessage struct {
	ID                   string         `json:"id"`
	Type                 string         `json:"type"` // "user" | "assistant" | "tool_result" | "system"
	Role                 string         `json:"role"` // "user" | "assistant" | "system"
	Subtype              string         `json:"subtype,omitempty"`
	Content              string         `json:"content"`
	OriginalInput        string         `json:"originalInput,omitempty"`
	OriginalMessageID    string         `json:"originalMessageId,omitempty"`
	Timestamp            int64          `json:"timestamp"` // Unix ms
	ToolUseID            string         `json:"toolUseId,omitempty"`
	ToolName             string         `json:"toolName,omitempty"`
	StopReason           string         `json:"stopReason,omitempty"`
	ProcessingDurationMs int64          `json:"processingDurationMs,omitempty"`
	Usage                *TokenUsage    `json:"usage,omitempty"`
	CompactMarker        *CompactMarker `json:"compactMarker,omitempty"`

	// ContentBlocks holds rich content blocks (thinking, toolCall, toolResult, text)
	// This preserves the complete message structure for proper replay
	ContentBlocks []ContentBlock `json:"contentBlocks,omitempty"`

	// IsMeta indicates if this is a meta message (hidden from user)
	IsMeta bool `json:"is_meta,omitempty"`

	// FileHistorySnapshot stores workspace journal checkpoints as transcript metadata.
	FileHistorySnapshot *filehistory.Snapshot `json:"fileHistorySnapshot,omitempty"`
	IsSnapshotUpdate    bool                  `json:"isSnapshotUpdate,omitempty"`
}

// TranscriptHeader is the first line of a .jsonl file
type TranscriptHeader struct {
	Type      string `json:"type"` // "session"
	Version   string `json:"version"`
	Timestamp int64  `json:"timestamp"` // Unix ms
	CWD       string `json:"cwd,omitempty"`
}
