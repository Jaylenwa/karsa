package builtins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jaylen/karsa/internal/agent/subagent"
	"github.com/jaylen/karsa/internal/tools"
)

// ============================================================================
// SendAgentMessage Tool
// ============================================================================

// SendAgentMessageInput is the input schema for SendAgentMessage.
type SendAgentMessageInput struct {
	To         string          `json:"to"`
	Message    string          `json:"message"`
	Kind       string          `json:"kind,omitempty"`
	Structured json.RawMessage `json:"structured,omitempty"`
}

// SendAgentMessageTool lets a running sub-agent send a fire-and-forget message
// to a sibling agent, the parent agent, or all siblings (broadcast). The message
// is delivered to the recipient's mailbox and injected into its next agent-loop
// turn. This is Karsa's in-memory, single-process actor messaging; it records
// the send/receive into the event stream for explainability.
type SendAgentMessageTool struct {
	tools.ToolDefaults
}

var _ tools.Tool = (*SendAgentMessageTool)(nil)

func (t *SendAgentMessageTool) Name() string {
	return "SendAgentMessage"
}

func (t *SendAgentMessageTool) Description(ctx context.Context) (string, error) {
	return "Send a message to another running agent so you can collaborate, share findings, or redirect its work. " +
		"This is fire-and-forget: the message lands in the recipient's inbox and is injected at the start of its next turn. " +
		"It does not block or wait for a reply.\n\n" +
		"Addressing (the `to` field):\n" +
		"- An agent type (e.g. \"Explore\") — delivers to the unique sibling of that type. If several siblings share that type, you'll get an error listing specific addresses like \"Explore#1a2b3c4d\" to choose from.\n" +
		"- \"*\" — broadcast to all sibling agents.\n" +
		"- \"parent\" — send to the agent that spawned you (errors if your parent is the top-level session).\n" +
		"- A specific address \"<type>#<idprefix>\" or a raw agent id.\n\n" +
		"Structured control messages: set kind=\"structured\" and put a JSON object in `structured`. " +
		"A payload of {\"type\":\"shutdown\",\"reason\":\"...\"} asks a running agent to gracefully wind down — " +
		"it gets one final turn to return its result, then its run stops.\n\n" +
		"To ask the human user a question instead, use AskUser (which blocks for an answer).", nil
}

func (t *SendAgentMessageTool) Prompt(ctx context.Context) (string, error) {
	return "Use SendAgentMessage to coordinate with other running agents (siblings, parent, or broadcast). " +
		"It is one-way and non-blocking; the recipient reads it on its next turn. Use AskUser for blocking human input.", nil
}

func (t *SendAgentMessageTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"to": map[string]interface{}{
				"type":        "string",
				"description": "Recipient address: an agent type, \"*\" for broadcast, \"parent\", or a specific \"<type>#<idprefix>\"/agent id.",
			},
			"message": map[string]interface{}{
				"type":        "string",
				"description": "The message body to deliver to the recipient agent.",
			},
			"kind": map[string]interface{}{
				"type":        "string",
				"enum":        []string{"text", "structured"},
				"description": "Message kind. Defaults to \"text\". Use \"structured\" to attach a JSON object in `structured`.",
			},
			"structured": map[string]interface{}{
				"type":        "object",
				"description": "Optional structured JSON payload, used when kind is \"structured\".",
			},
		},
		"required": []string{"to", "message"},
	}
	return json.Marshal(schema)
}

func (t *SendAgentMessageTool) Category() tools.ToolCategory {
	return tools.CategoryCustom
}

func (t *SendAgentMessageTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *SendAgentMessageTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

func (t *SendAgentMessageTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	inputBytes, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	var in SendAgentMessageInput
	if err := json.Unmarshal(inputBytes, &in); err != nil {
		return nil, err
	}
	if in.To == "" {
		return tools.NewToolError("'to' is required"), nil
	}
	if in.Message == "" && len(in.Structured) == 0 {
		return tools.NewToolError("'message' is required"), nil
	}

	// senderID is the sub-agent's chatID (chatID == agentID for sub-agents).
	// The main/root agent has no registry entry, so messaging is a sub-agent-only
	// capability — it naturally errors out there.
	senderID := ""
	if opts != nil && opts.Context != nil {
		if id, ok := opts.Context["chatID"].(string); ok {
			senderID = id
		}
	}
	if senderID == "" {
		return tools.NewToolError("SendAgentMessage is only available to sub-agents"), nil
	}

	recipients, err := subagent.GlobalSubAgentRegistry.ResolveRecipients(senderID, in.To)
	if err != nil {
		if errors.Is(err, subagent.ErrParentIsRoot) {
			return tools.NewToolError("your parent is the top-level session and has no inbox; use AskUser to reach the human user"), nil
		}
		return tools.NewToolError(err.Error()), nil
	}

	kind := subagent.MessageKindText
	if in.Kind == string(subagent.MessageKindStructured) {
		kind = subagent.MessageKindStructured
	}

	// Sender display name = its own agent type, when known.
	fromName := senderID
	if at := subagent.GlobalSubAgentRegistry.AgentType(senderID); at != "" {
		fromName = at
	}

	broadcast := in.To == "*"
	delivered := 0
	var failures []string
	for _, rcpt := range recipients {
		msg := &subagent.Message{
			ID:         uuid.NewString(),
			FromID:     senderID,
			FromName:   fromName,
			ToID:       rcpt.ID,
			Kind:       kind,
			Text:       in.Message,
			Structured: in.Structured,
			Timestamp:  time.Now(),
		}
		mb := subagent.GlobalSubAgentRegistry.Mailbox(rcpt.ID)
		if mb == nil {
			failures = append(failures, fmt.Sprintf("%s (no inbox)", rcpt.AgentType))
			continue
		}
		if err := mb.Send(msg); err != nil {
			failures = append(failures, fmt.Sprintf("%s (%v)", rcpt.AgentType, err))
			continue
		}
		delivered++

		// Record the send on the sender's own event log, for explainability.
		if senderLog := subagent.GlobalSubAgentRegistry.EventLog(senderID); senderLog != nil {
			senderLog.RecordMessageSent(subagent.MessageSentPayload{
				MessageID: msg.ID,
				ToID:      rcpt.ID,
				ToName:    rcpt.AgentType,
				Kind:      kind,
				Preview:   in.Message,
				Broadcast: broadcast,
			})
		}
	}

	if delivered == 0 {
		return tools.NewToolError(fmt.Sprintf("failed to deliver to any recipient: %v", failures)), nil
	}

	result := fmt.Sprintf("delivered to %d agent(s)", delivered)
	if len(failures) > 0 {
		result += fmt.Sprintf("; %d failed: %v", len(failures), failures)
	}
	return tools.NewToolResult(result), nil
}
