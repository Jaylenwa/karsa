package subagent

import (
	"encoding/json"
	"time"
)

// AgentRunState is a derived view of an agent run, reconstructed purely by
// folding its event stream. It holds no authoritative data of its own — it is
// always a function of the events (see Replay). This is the core event-sourcing
// invariant: current state = replay(events).
type AgentRunState struct {
	AgentID   string         `json:"agent_id"`
	AgentType string         `json:"agent_type"`
	Status    SubAgentStatus `json:"status"`

	// SpawnedAt / TerminatedAt are taken from the genesis and terminal events.
	SpawnedAt    time.Time `json:"spawned_at"`
	TerminatedAt time.Time `json:"terminated_at,omitempty"`

	// ToolCalls is the number of tool invocations observed.
	ToolCalls int `json:"tool_calls"`
	// ToolErrors is the number of tool returns flagged as errors.
	ToolErrors int `json:"tool_errors"`
	// PendingTools is the number of tool calls without a matching return.
	PendingTools int `json:"pending_tools"`

	// SchemaValidationFailures counts rejected submit_result attempts.
	SchemaValidationFailures int `json:"schema_validation_failures"`

	// MessagesSent / MessagesReceived count actor-mailbox traffic observed in
	// this run's stream (2c). Sent appears on the sender's log, Received on the
	// recipient's.
	MessagesSent     int `json:"messages_sent"`
	MessagesReceived int `json:"messages_received"`

	// StructuredResult is the last schema-valid result submitted, if any.
	StructuredResult json.RawMessage `json:"structured_result,omitempty"`

	// Terminated is true once the terminal event has been replayed.
	Terminated bool   `json:"terminated"`
	Error      string `json:"error,omitempty"`

	// EventCount is the number of events folded into this state.
	EventCount int `json:"event_count"`
}

// Replay folds an event stream into the derived AgentRunState. Events are
// expected in append order (ascending Seq). Unknown event types are counted but
// otherwise ignored, so the projection tolerates forward-compatible additions.
func Replay(events []*Event) *AgentRunState {
	st := &AgentRunState{Status: StatusRunning}
	// Track outstanding tool calls by tool_use ID to compute PendingTools.
	outstanding := make(map[string]bool)

	for _, ev := range events {
		if ev == nil {
			continue
		}
		st.EventCount++
		if st.AgentID == "" {
			st.AgentID = ev.AgentID
		}

		switch ev.Type {
		case EventAgentSpawned:
			var p AgentSpawnedPayload
			if json.Unmarshal(ev.Payload, &p) == nil {
				st.AgentType = p.AgentType
			}
			st.SpawnedAt = ev.Timestamp

		case EventToolCalled:
			st.ToolCalls++
			var p ToolCalledPayload
			if json.Unmarshal(ev.Payload, &p) == nil && p.ToolUseID != "" {
				outstanding[p.ToolUseID] = true
			}

		case EventToolReturned:
			var p ToolReturnedPayload
			if json.Unmarshal(ev.Payload, &p) == nil {
				if p.IsError {
					st.ToolErrors++
				}
				if p.ToolUseID != "" {
					delete(outstanding, p.ToolUseID)
				}
			}

		case EventSchemaValidationFailed:
			st.SchemaValidationFailures++

		case EventMessageSent:
			st.MessagesSent++

		case EventMessageReceived:
			st.MessagesReceived++

		case EventResultSubmitted:
			var p ResultSubmittedPayload
			if json.Unmarshal(ev.Payload, &p) == nil {
				st.StructuredResult = p.Result
			}

		case EventAgentTerminated:
			var p AgentTerminatedPayload
			if json.Unmarshal(ev.Payload, &p) == nil {
				st.Status = p.Status
				st.Error = p.Error
			}
			st.Terminated = true
			st.TerminatedAt = ev.Timestamp
		}
	}

	st.PendingTools = len(outstanding)
	return st
}
