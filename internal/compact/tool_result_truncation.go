package compact

import (
	"fmt"
	"strings"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/token"
)

// MaxToolResultContextShare is the maximum share of context a single
// tool result should occupy (30%).
const MaxToolResultContextShare = 0.3

// DefaultMaxLiveToolResultChars is the hard cap for a single live
// tool result text block.
const DefaultMaxLiveToolResultChars = 40_000

// MinKeepChars is the minimum characters to keep when truncating.
const MinKeepChars = 2_000

// MiddleOmissionMarker is inserted between head and tail in truncated output.
const MiddleOmissionMarker = "\n\n[middle content omitted -- showing head and tail]\n\n"

// CalculateMaxToolResultChars returns the maximum allowed characters for a
// single tool result based on context window tokens.
// Formula: min(floor(contextWindow * 0.3) * charsPerToken, 40000)
func CalculateMaxToolResultChars(contextWindowTokens int) int {
	maxTokens := int(float64(contextWindowTokens) * MaxToolResultContextShare)
	maxChars := maxTokens * token.CharsPerToken
	if maxChars > DefaultMaxLiveToolResultChars {
		return DefaultMaxLiveToolResultChars
	}
	return maxChars
}

// hasImportantTail detects whether text likely contains error/diagnostic
// content near the end that should be preserved during truncation.
func hasImportantTail(text string) bool {
	tailLen := 2000
	if len(text) < tailLen {
		tailLen = len(text)
	}
	tail := strings.ToLower(text[len(text)-tailLen:])
	return strings.Contains(tail, "error") ||
		strings.Contains(tail, "exception") ||
		strings.Contains(tail, "failed") ||
		strings.Contains(tail, "fatal") ||
		strings.Contains(tail, "traceback") ||
		strings.Contains(tail, "panic") ||
		strings.Contains(tail, "exit code")
}

// TruncateToolResultText truncates a text string to fit within maxChars.
// Uses head+tail strategy when the tail contains important content (errors,
// diagnostics). Otherwise preserves the beginning with a truncation notice.
func TruncateToolResultText(text string, maxChars int) string {
	if len(text) <= maxChars {
		return text
	}

	truncationNotice := fmt.Sprintf("[... %d more characters truncated]", len(text)-maxChars)
	budget := maxChars - len(truncationNotice)
	if budget < MinKeepChars {
		budget = MinKeepChars
	}

	// If tail looks important, split budget between head and tail
	if hasImportantTail(text) && budget > MinKeepChars*2 {
		tailBudget := 4000
		if tailBudget > budget/3 {
			tailBudget = budget / 3
		}
		headBudget := budget - tailBudget - len(MiddleOmissionMarker)

		if headBudget > MinKeepChars {
			// Find clean cut point at newline boundary
			headCut := headBudget
			if idx := strings.LastIndex(text[:headBudget], "\n"); idx > headBudget*80/100 {
				headCut = idx
			}

			tailStart := len(text) - tailBudget
			if tailStart > headCut {
				if idx := strings.Index(text[tailStart:], "\n"); idx != -1 && idx < tailBudget*20/100 {
					tailStart += idx + 1
				}

				return text[:headCut] + MiddleOmissionMarker + text[tailStart:]
			}
		}
	}

	// Default: keep the beginning
	cutPoint := budget
	if idx := strings.LastIndex(text[:budget], "\n"); idx > budget*80/100 {
		cutPoint = idx
	}

	return text[:cutPoint] + truncationNotice
}

// TruncateToolResultInMessage truncates a tool result content block
// within a message if it exceeds maxChars. Returns a new message
// (does not mutate the original).
func TruncateToolResultInMessage(msg *message.AgentMessage, maxChars int) *message.AgentMessage {
	if msg == nil {
		return nil
	}

	modified := false
	newBlocks := make([]message.ContentBlock, len(msg.ContentBlocks))
	copy(newBlocks, msg.ContentBlocks)

	for j, block := range newBlocks {
		if block.Type == string(message.ContentBlockTypeToolResult) && block.ToolResult != nil {
			if len(block.ToolResult.Content) > maxChars {
				newBlocks[j] = message.ContentBlock{
					Type: block.Type,
					ToolResult: &message.ToolResultBlockData{
						ToolUseID: block.ToolResult.ToolUseID,
						Content:   TruncateToolResultText(block.ToolResult.Content, maxChars),
						IsError:   block.ToolResult.IsError,
					},
				}
				modified = true
			}
		}
	}

	if !modified {
		return msg
	}

	newMsg := *msg
	newMsg.ContentBlocks = newBlocks
	return &newMsg
}

// TruncateOversizedToolResults truncates oversized tool results in a
// slice of messages. Returns the (potentially modified) messages and
// the count of truncated results.
func TruncateOversizedToolResults(messages []*message.AgentMessage, contextWindowTokens int) ([]*message.AgentMessage, int) {
	maxChars := CalculateMaxToolResultChars(contextWindowTokens)
	truncatedCount := 0

	result := make([]*message.AgentMessage, len(messages))
	for i, msg := range messages {
		result[i] = TruncateToolResultInMessage(msg, maxChars)
		if result[i] != msg {
			truncatedCount++
		}
	}

	return result, truncatedCount
}
