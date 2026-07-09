package compact

import (
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/token"
)

func TestEstimateMessageTokensUsesDenseRatioForFlatToolResult(t *testing.T) {
	content := strings.Repeat("abcd ", 1_000) // ASCII, no CJK

	toolResult := &message.AgentMessage{ID: "tr", Type: "tool_result", Content: content}
	assistant := &message.AgentMessage{ID: "a", Type: "assistant", Content: content}

	gotTool := EstimateMessageTokens(toolResult)
	gotText := EstimateMessageTokens(assistant)

	if want := token.EstimateToolResultTokens(content); gotTool != want {
		t.Fatalf("flat tool_result estimate = %d, want %d (dense ratio)", gotTool, want)
	}
	if want := token.EstimateTokens(content); gotText != want {
		t.Fatalf("assistant estimate = %d, want %d (text ratio)", gotText, want)
	}
	if gotTool <= gotText {
		t.Fatalf("tool_result estimate %d should exceed text estimate %d for identical content", gotTool, gotText)
	}
}
