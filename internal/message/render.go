package message

import (
	"strings"
)

// ExtractThinking extracts thinking content from a message.
// Returns all thinking blocks joined by newlines.
func ExtractThinking(msg *AgentMessage) string {
	if msg == nil {
		return ""
	}

	if len(msg.ContentBlocks) == 0 {
		return ""
	}

	var parts []string
	for _, block := range msg.ContentBlocks {
		if block.Type == string(ContentBlockTypeThinking) && block.Thinking != "" {
			parts = append(parts, block.Thinking)
		}
	}
	return strings.Join(parts, "\n")
}
