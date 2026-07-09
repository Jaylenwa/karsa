package llm

import (
	"context"
	"encoding/json"
	"time"
)

// MessageRole represents the role of a message sender
type MessageRole string

const (
	RoleUser      MessageRole = "user"
	RoleAssistant MessageRole = "assistant"
	RoleSystem    MessageRole = "system"
)

// ContentType represents the type of content in a message
type ContentType string

const (
	ContentTypeText       ContentType = "text"
	ContentTypeToolUse    ContentType = "tool_use"
	ContentTypeToolResult ContentType = "tool_result"
	ContentTypeThinking   ContentType = "thinking"
	ContentTypeImage      ContentType = "image"
)

// Message represents a message in the conversation
type Message interface {
	// Role returns the role of the message sender
	Role() MessageRole

	// Content returns the text content of the message
	Content() string

	// ID returns the unique identifier of the message
	ID() string

	// Timestamp returns when the message was created
	Timestamp() time.Time
}

// ContentBlock represents a block of content in a message
type ContentBlock interface {
	// Type returns the type of this content block
	Type() ContentType
}

// RichMessage is an optional extension of Message that carries structured
// content blocks (tool_use, tool_result, thinking, etc.).
// LLM clients that support structured content (e.g. AnthropicClient) check
// for this interface and build proper multi-part message payloads.
type RichMessage interface {
	Message
	// Blocks returns the structured content blocks for this message.
	Blocks() []ContentBlock
}

// TextBlock represents text content
type TextBlock struct {
	Text string
}

func (b *TextBlock) Type() ContentType {
	return ContentTypeText
}

// ToolUseBlock represents a tool use request
type ToolUseBlock struct {
	ID       string                 `json:"id"`
	ToolName string                 `json:"name"`
	Input    map[string]interface{} `json:"input"`
}

func (b *ToolUseBlock) Type() ContentType {
	return ContentTypeToolUse
}

// ToolResultBlock represents the result of a tool execution
type ToolResultBlock struct {
	ToolUseID string `json:"tool_use_id"`
	Content   string `json:"content"`
	IsError   bool   `json:"is_error"`
}

func (b *ToolResultBlock) Type() ContentType {
	return ContentTypeToolResult
}

// ThinkingBlock represents a thinking block (extended thinking)
type ThinkingBlock struct {
	Thinking  string `json:"thinking"`
	Signature string `json:"signature"`
}

func (b *ThinkingBlock) Type() ContentType {
	return ContentTypeThinking
}

type ImageBlock struct {
	MimeType string `json:"mime_type"`
	Data     []byte `json:"data"`
	Name     string `json:"name,omitempty"`
}

func (b *ImageBlock) Type() ContentType {
	return ContentTypeImage
}

// Usage represents API usage statistics
type Usage struct {
	InputTokens       int `json:"input_tokens"`
	OutputTokens      int `json:"output_tokens"`
	CacheReadTokens   int `json:"cache_read_tokens"`
	CacheCreateTokens int `json:"cache_create_tokens"`
}

// Total returns the total number of tokens used
func (u *Usage) Total() int {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheCreateTokens
}

// MessageStream represents a stream of content blocks from the LLM
type MessageStream interface {
	// Next returns the next content block, or io.EOF if the stream has ended
	Next(ctx context.Context) (ContentBlock, error)

	// Usage returns the current usage statistics
	Usage() *Usage

	// Stop returns the reason the stream stopped
	Stop() StopReason

	// ContentBlocks returns all accumulated content blocks
	ContentBlocks() []ContentBlock
}

// StopReason represents why the LLM stopped generating
type StopReason string

const (
	StopReasonEndTurn      StopReason = "end_turn"
	StopReasonToolUse      StopReason = "tool_use"
	StopReasonMaxTokens    StopReason = "max_tokens"
	StopReasonStopSequence StopReason = "stop_sequence"
)

// ChatOptions contains options for a chat request
type ChatOptions struct {
	// Model is the model to use
	Model string

	// MaxOutputTokens is the per-request output token limit sent to the provider.
	MaxOutputTokens int

	// Temperature controls randomness (0-2)
	Temperature float32

	// SystemPrompt is the system prompt to use
	SystemPrompt string

	// Tools are the available tools for this chat
	Tools []ToolDefinition

	// TopP controls diversity (0-1)
	TopP float32

	// TopK limits token choices
	TopK int

	// StopSequences are sequences that will stop generation
	StopSequences []string

	// Metadata contains additional options
	Metadata map[string]interface{}
}

// ToolDefinition represents a tool available to the LLM
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// Client is the interface for LLM backends
type Client interface {
	// Chat sends a message and returns a streaming response
	Chat(ctx context.Context, messages []Message, opts *ChatOptions) (MessageStream, error)

	// Name returns the name of this LLM backend
	Name() string

	// Available returns whether this backend is configured and available
	Available(ctx context.Context) error
}

// SimpleMessage is a basic implementation of Message
type SimpleMessage struct {
	id        string
	role      MessageRole
	content   string
	blocks    []ContentBlock
	timestamp time.Time
}

// NewSimpleMessage creates a new simple message
func NewSimpleMessage(id string, role MessageRole, content string) *SimpleMessage {
	return &SimpleMessage{
		id:        id,
		role:      role,
		content:   content,
		blocks:    []ContentBlock{},
		timestamp: time.Now(),
	}
}

func (m *SimpleMessage) Role() MessageRole {
	return m.role
}

func (m *SimpleMessage) Content() string {
	return m.content
}

func (m *SimpleMessage) ID() string {
	return m.id
}

func (m *SimpleMessage) Timestamp() time.Time {
	return m.timestamp
}

// Blocks returns the structured content blocks for this message (implements RichMessage).
func (m *SimpleMessage) Blocks() []ContentBlock {
	return m.blocks
}

// NewRichMessage creates a SimpleMessage with structured content blocks.
// It also derives a plain-text Content() by concatenating any TextBlocks.
// The returned *SimpleMessage implements both Message and RichMessage.
func NewRichMessage(id string, role MessageRole, blocks []ContentBlock) *SimpleMessage {
	var text string
	for _, b := range blocks {
		if tb, ok := b.(*TextBlock); ok {
			text += tb.Text
		}
	}
	return &SimpleMessage{
		id:        id,
		role:      role,
		content:   text,
		blocks:    blocks,
		timestamp: time.Now(),
	}
}
