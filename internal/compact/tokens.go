package compact

import (
	"encoding/json"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/token"
)

// ============================================================================
// Token Estimation
// ============================================================================

// EstimateMessageTokens estimates token count for a single message.
// Uses CJK-aware string estimation and denser ratio for tool results.
// Returns the raw estimate without safety margin — callers should apply
// token.SafetyMargin at decision points.
func EstimateMessageTokens(msg *message.AgentMessage) int {
	if msg == nil {
		return 0
	}

	total := 0

	if msg.Content != "" && len(msg.ContentBlocks) == 0 {
		// tool_result messages may carry their payload in the flat Content field
		// (rather than a toolResult ContentBlock). Estimate it with the denser
		// tool-result ratio so it isn't under-counted relative to the block form.
		if msg.Type == "tool_result" {
			total += token.EstimateToolResultTokens(msg.Content)
		} else {
			total += token.EstimateTokens(msg.Content)
		}
	}

	for _, block := range msg.ContentBlocks {
		switch block.Type {
		case string(message.ContentBlockTypeText):
			total += token.EstimateTokens(block.Text)
		case string(message.ContentBlockTypeToolCall):
			if block.ToolCall != nil {
				total += token.EstimateTokens(block.ToolCall.Name)
				if inputBytes, err := json.Marshal(block.ToolCall.Input); err == nil {
					total += token.EstimateToolResultTokens(string(inputBytes))
				}
			}
		case string(message.ContentBlockTypeToolResult):
			if block.ToolResult != nil {
				total += token.EstimateToolResultTokens(block.ToolResult.Content)
			}
		case string(message.ContentBlockTypeImage):
			if block.Image != nil {
				total += token.EstimateTokens(block.Image.Name + " " + block.Image.MimeType)
				total += EstimateImageTokens(int(block.Image.SizeBytes))
			}
		case string(message.ContentBlockTypeFile):
			if block.File != nil {
				// Non-image files are inlined only as a short reference (name,
				// mime type, and the on-disk path) — the model reads the file
				// with its tools on demand, so estimate just that reference.
				total += token.EstimateTokens(block.File.Name + " " + block.File.MimeType + " " + block.File.AssetRelPath)
			}
		}
	}

	if len(msg.ContentBlocks) > 0 {
		return total
	}

	if msg.ToolName != "" {
		total += token.EstimateTokens(msg.ToolName)
	}
	if msg.ToolInput != nil {
		if inputBytes, err := json.Marshal(msg.ToolInput); err == nil {
			total += token.EstimateToolResultTokens(string(inputBytes))
		}
	}

	return total
}

// EstimateMessagesTokens estimates total tokens for a slice of messages.
func EstimateMessagesTokens(messages []*message.AgentMessage) int {
	total := 0
	for _, msg := range messages {
		total += EstimateMessageTokens(msg)
	}
	return total
}
