package message

// DropAllThinkingBlocks strips ALL thinking blocks from ALL assistant messages.
// Use this when you want to completely remove thinking (e.g., for certain providers).
func DropAllThinkingBlocks(messages []*AgentMessage) []*AgentMessage {
	out := make([]*AgentMessage, 0, len(messages))
	for _, msg := range messages {
		if msg.Type != "assistant" || len(msg.ContentBlocks) == 0 {
			out = append(out, msg)
			continue
		}

		newBlocks := make([]ContentBlock, 0, len(msg.ContentBlocks))
		for _, block := range msg.ContentBlocks {
			if block.Type == string(ContentBlockTypeThinking) {
				continue
			}
			newBlocks = append(newBlocks, block)
		}

		if len(newBlocks) == len(msg.ContentBlocks) {
			out = append(out, msg)
			continue
		}

		if len(newBlocks) == 0 {
			newBlocks = []ContentBlock{{Type: string(ContentBlockTypeText), Text: ""}}
		}

		newMsg := *msg
		newMsg.ContentBlocks = newBlocks
		out = append(out, &newMsg)
	}
	return out
}

// =============================================================================
// repairToolUseResultPairing - Fix orphaned tool_results
// =============================================================================

// ErroredAssistantResultPolicy defines what to do with orphaned tool results
type ErroredAssistantResultPolicy string

const (
	// ErroredAssistantResultPolicyDrop drops orphaned tool results
	ErroredAssistantResultPolicyDrop ErroredAssistantResultPolicy = "drop"
	// ErroredAssistantResultPolicyKeep keeps orphaned tool results
	ErroredAssistantResultPolicyKeep ErroredAssistantResultPolicy = "keep"
)

// getToolCallIDs returns all tool call IDs in a message
func getToolCallIDs(msg *AgentMessage) map[string]bool {
	ids := make(map[string]bool)
	if msg == nil {
		return ids
	}

	if len(msg.ContentBlocks) > 0 {
		for _, block := range msg.ContentBlocks {
			if block.Type == string(ContentBlockTypeToolCall) && block.ToolCall != nil {
				ids[block.ToolCall.ID] = true
			}
		}
	}

	// Also check legacy ToolUseBlocks
	if len(msg.ToolUseBlocks) > 0 {
		for _, tb := range msg.ToolUseBlocks {
			ids[tb.ID] = true
		}
	}

	return ids
}

// orderedToolCallIDs returns the tool call IDs in a message preserving their
// original order (ContentBlocks first, then legacy ToolUseBlocks), de-duplicated.
func orderedToolCallIDs(msg *AgentMessage) []string {
	if msg == nil {
		return nil
	}

	seen := make(map[string]bool)
	var ids []string
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}

	for _, block := range msg.ContentBlocks {
		if block.Type == string(ContentBlockTypeToolCall) && block.ToolCall != nil {
			add(block.ToolCall.ID)
		}
	}
	for _, tb := range msg.ToolUseBlocks {
		add(tb.ID)
	}

	return ids
}

// syntheticAbortedToolResult builds a placeholder tool_result for a tool_call that
// never produced a result (e.g. the user aborted while the tool was still running).
// Without this, the assistant message carries an orphaned tool_call and the LLM
// provider rejects the request with "Tool result is missing for tool call".
func syntheticAbortedToolResult(toolCallID string) *AgentMessage {
	return &AgentMessage{
		ID:          "synthetic-tool-result-" + toolCallID,
		Type:        "tool_result",
		Role:        "user",
		ToolUseID:   toolCallID,
		IsToolError: true,
		ContentBlocks: []ContentBlock{{
			Type: string(ContentBlockTypeToolResult),
			ToolResult: &ToolResultBlockData{
				ToolUseID: toolCallID,
				Content:   "Tool execution was interrupted by the user before it completed.",
				IsError:   true,
			},
		}},
	}
}

// getToolResultToolUseID extracts the tool_use_id from a tool_result message
func getToolResultToolUseID(msg *AgentMessage) string {
	if msg == nil {
		return ""
	}

	// Check legacy fields first
	if msg.ToolUseID != "" {
		return msg.ToolUseID
	}

	// Check ContentBlocks
	if len(msg.ContentBlocks) > 0 {
		for _, block := range msg.ContentBlocks {
			if block.Type == string(ContentBlockTypeToolResult) && block.ToolResult != nil {
				return block.ToolResult.ToolUseID
			}
		}
	}

	return ""
}

// RepairToolUseResultPairing ensures tool_result messages are properly paired
// with their corresponding tool_call messages. Orphaned tool_results (those without
// a corresponding tool_call) are handled according to the errorPolicy.
func RepairToolUseResultPairing(messages []*AgentMessage, errorPolicy ErroredAssistantResultPolicy) []*AgentMessage {
	if len(messages) == 0 {
		return messages
	}

	// Collect all valid tool call IDs from the entire history, and the set of
	// tool_call IDs that already have a corresponding tool_result.
	validToolCallIDs := make(map[string]bool)
	resolvedToolCallIDs := make(map[string]bool)
	for _, msg := range messages {
		if msg.Type == "assistant" {
			for id := range getToolCallIDs(msg) {
				validToolCallIDs[id] = true
			}
		}
		if msg.Type == "tool_result" {
			if id := getToolResultToolUseID(msg); id != "" {
				resolvedToolCallIDs[id] = true
			}
		}
	}

	// Filter messages, keeping tool_results that have valid tool_calls. After each
	// assistant message, synthesize placeholder results for any of its tool_calls
	// that were never resolved (e.g. the user aborted mid tool execution), so the
	// LLM provider does not reject the request for a missing tool result.
	out := make([]*AgentMessage, 0, len(messages))
	for _, msg := range messages {
		if msg.Type == "tool_result" {
			toolUseID := getToolResultToolUseID(msg)

			if !validToolCallIDs[toolUseID] {
				// Orphaned tool_result
				if errorPolicy == ErroredAssistantResultPolicyDrop {
					continue // Skip this orphaned tool_result
				}
			}
		}
		out = append(out, msg)

		if msg.Type == "assistant" {
			for _, id := range orderedToolCallIDs(msg) {
				if !resolvedToolCallIDs[id] {
					out = append(out, syntheticAbortedToolResult(id))
					resolvedToolCallIDs[id] = true
				}
			}
		}
	}

	return out
}

// RepairToolUseResultPairingInPlace is a simpler version that always drops orphaned tool_results
func RepairToolUseResultPairingInPlace(messages []*AgentMessage) []*AgentMessage {
	return RepairToolUseResultPairing(messages, ErroredAssistantResultPolicyDrop)
}

// SynthesizeAbortedToolResults scans messages for tool_calls that never produced
// a matching tool_result (e.g. the user aborted while the tool was still running)
// and returns one syntheticAbortedToolResult per orphaned tool_call, in call order.
// Unlike RepairToolUseResultPairing, it does not return the full repaired stream —
// only the synthetic results, so callers can persist them back to the store to make
// the conversation self-consistent. Returns nil when there are no orphans.
func SynthesizeAbortedToolResults(messages []*AgentMessage) []*AgentMessage {
	if len(messages) == 0 {
		return nil
	}

	resolvedToolCallIDs := make(map[string]bool)
	for _, msg := range messages {
		if msg.Type == "tool_result" {
			if id := getToolResultToolUseID(msg); id != "" {
				resolvedToolCallIDs[id] = true
			}
		}
	}

	var out []*AgentMessage
	for _, msg := range messages {
		if msg.Type != "assistant" {
			continue
		}
		for _, id := range orderedToolCallIDs(msg) {
			if !resolvedToolCallIDs[id] {
				out = append(out, syntheticAbortedToolResult(id))
				resolvedToolCallIDs[id] = true
			}
		}
	}
	return out
}
