package subagent

import (
	"encoding/json"
	"time"
)

// EventType identifies a kind of sub-agent lifecycle event. Events form an
// append-only causal stream: the current state of an agent run is the result of
// folding (replaying) its events in order. See projection.go.
type EventType string

const (
	// EventAgentSpawned is the genesis event of every run. Payload: AgentSpawnedPayload.
	EventAgentSpawned EventType = "agent_spawned"

	// EventToolCalled is emitted when the agent invokes a tool. Payload: ToolCalledPayload.
	EventToolCalled EventType = "tool_called"

	// EventToolReturned is emitted when a tool call resolves. Causally linked to
	// its EventToolCalled via ParentSeq. Payload: ToolReturnedPayload.
	EventToolReturned EventType = "tool_returned"

	// EventSchemaValidationFailed is emitted when a structured-output agent's
	// submit_result call fails schema validation. Payload: SchemaValidationFailedPayload.
	EventSchemaValidationFailed EventType = "schema_validation_failed"

	// EventResultSubmitted is emitted when a structured-output agent submits a
	// schema-valid final result. Payload: ResultSubmittedPayload.
	EventResultSubmitted EventType = "result_submitted"

	// EventAgentTerminated is the final event of every run. Payload: AgentTerminatedPayload.
	EventAgentTerminated EventType = "agent_terminated"

	// EventMessageSent is emitted on the sender's log when it dispatches an
	// actor message to one or more agents. Payload: MessageSentPayload.
	EventMessageSent EventType = "message_sent"

	// EventMessageReceived is emitted on the recipient's log when it drains an
	// inbound actor message at its turn checkpoint. Payload: MessageReceivedPayload.
	EventMessageReceived EventType = "message_received"
)

// Event is a single append-only record in an agent's causal event stream.
type Event struct {
	// Seq is the monotonic per-log sequence number (1-based). It is the event's
	// identity within a single agent run.
	Seq int `json:"seq"`

	// AgentID is the sub-agent this event belongs to.
	AgentID string `json:"agent_id"`

	// ParentSeq is the Seq of the causally-preceding event (e.g. a tool_returned
	// points at its tool_called). 0 means "no explicit cause" (the spawn event,
	// or events that follow simply from run progression).
	ParentSeq int `json:"parent_seq"`

	// Type discriminates the payload.
	Type EventType `json:"type"`

	// Timestamp is when the event was appended.
	Timestamp time.Time `json:"timestamp"`

	// Payload is the type-specific data, marshaled JSON.
	Payload json.RawMessage `json:"payload,omitempty"`
}

// --- Typed payloads ---

// AgentSpawnedPayload captures the launch parameters of a run.
type AgentSpawnedPayload struct {
	AgentType       string   `json:"agent_type"`
	Prompt          string   `json:"prompt"`
	Model           string   `json:"model,omitempty"`
	Tools           []string `json:"tools,omitempty"`
	RootChatID      string   `json:"root_chat_id,omitempty"`
	ParentAgentID   string   `json:"parent_agent_id,omitempty"`
	ParentToolUseID string   `json:"parent_tool_use_id,omitempty"`
	Depth           int      `json:"depth,omitempty"`
}

// ToolCalledPayload captures a tool invocation.
type ToolCalledPayload struct {
	ToolName  string                 `json:"tool_name"`
	ToolUseID string                 `json:"tool_use_id,omitempty"`
	Args      map[string]interface{} `json:"args,omitempty"`
}

// ToolReturnedPayload captures a tool result. ContentPreview is a truncated copy
// of the result text — the event stream is for explainability, not a verbatim
// transcript (that is the TranscriptRecorder's job).
type ToolReturnedPayload struct {
	ToolName       string `json:"tool_name,omitempty"`
	ToolUseID      string `json:"tool_use_id,omitempty"`
	IsError        bool   `json:"is_error"`
	ContentPreview string `json:"content_preview,omitempty"`
}

// SchemaValidationFailedPayload captures a rejected submit_result attempt.
type SchemaValidationFailedPayload struct {
	Error string `json:"error,omitempty"`
}

// ResultSubmittedPayload captures a schema-valid final result submission.
type ResultSubmittedPayload struct {
	Result json.RawMessage `json:"result,omitempty"`
}

// AgentTerminatedPayload captures the terminal outcome of a run.
type AgentTerminatedPayload struct {
	Status       SubAgentStatus `json:"status"`
	Error        string         `json:"error,omitempty"`
	DurationMs   int64          `json:"duration_ms"`
	TotalTokens  int            `json:"total_tokens"`
	ToolUseCount int            `json:"tool_use_count"`
}

// MessageSentPayload captures an outbound actor message from the sender's view.
// For a broadcast ("*"), Broadcast is true and ToName holds the resolved count
// or address used.
type MessageSentPayload struct {
	MessageID string      `json:"message_id"`
	ToID      string      `json:"to_id,omitempty"`
	ToName    string      `json:"to_name,omitempty"`
	Kind      MessageKind `json:"kind"`
	Preview   string      `json:"preview,omitempty"`
	Broadcast bool        `json:"broadcast,omitempty"`
}

// MessageReceivedPayload captures an inbound actor message from the recipient's
// view, drained at its turn checkpoint.
type MessageReceivedPayload struct {
	MessageID string      `json:"message_id"`
	FromID    string      `json:"from_id,omitempty"`
	FromName  string      `json:"from_name,omitempty"`
	Kind      MessageKind `json:"kind"`
	Preview   string      `json:"preview,omitempty"`
}

// contentPreviewLimit caps the length of tool-result previews stored in events.
const contentPreviewLimit = 280

// truncatePreview shortens s to contentPreviewLimit runes, appending an ellipsis
// marker when truncated.
func truncatePreview(s string) string {
	r := []rune(s)
	if len(r) <= contentPreviewLimit {
		return s
	}
	return string(r[:contentPreviewLimit]) + "…"
}
