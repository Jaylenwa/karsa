package compact

import (
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/message"
)

func TestCalculateMaxToolResultChars(t *testing.T) {
	tests := []struct {
		contextWindow int
		wantMax       int
	}{
		{200_000, 40_000}, // 200k * 0.3 * 4 = 240k, capped at 40k
		{100_000, 40_000}, // 100k * 0.3 * 4 = 120k, capped at 40k
		{10_000, 12_000},  // 10k * 0.3 * 4 = 12k, under cap
		{1_000, 1_200},    // 1k * 0.3 * 4 = 1.2k
	}
	for _, tt := range tests {
		got := CalculateMaxToolResultChars(tt.contextWindow)
		if got != tt.wantMax {
			t.Errorf("CalculateMaxToolResultChars(%d) = %d, want %d", tt.contextWindow, got, tt.wantMax)
		}
	}
}

func TestHasImportantTail(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{"command completed successfully", false},
		{"Error: file not found", true},
		{"output...\nException in thread main", true},
		{"build failed with exit code 1", true},
		{"Traceback (most recent call last):", true},
		{"panic: runtime error", true},
		{"FATAL: disk full", true},
		{"normal output with no issues", false},
	}
	for _, tt := range tests {
		got := hasImportantTail(tt.text)
		if got != tt.want {
			t.Errorf("hasImportantTail(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}

func TestTruncateToolResultText_ShortText(t *testing.T) {
	text := "short output"
	got := TruncateToolResultText(text, 100)
	if got != text {
		t.Errorf("TruncateToolResultText with short text should not truncate, got %q", got)
	}
}

func TestTruncateToolResultText_LongTextNoError(t *testing.T) {
	text := strings.Repeat("line of output\n", 5000) // ~75k chars
	maxChars := 5000
	got := TruncateToolResultText(text, maxChars)
	if len(got) > maxChars+100 { // allow some slack for notice
		t.Errorf("TruncateToolResultText result too long: %d chars (max %d)", len(got), maxChars)
	}
	if !strings.Contains(got, "truncated") {
		t.Errorf("TruncateToolResultText should contain truncation notice, got %q", got[:100])
	}
}

func TestTruncateToolResultText_LongTextWithError(t *testing.T) {
	text := strings.Repeat("normal output line\n", 3000) + "Error: something went wrong\n"
	maxChars := 5000
	got := TruncateToolResultText(text, maxChars)
	if len(got) > maxChars+200 { // allow slack for marker
		t.Errorf("TruncateToolResultText with error result too long: %d", len(got))
	}
	if !strings.Contains(got, "Error: something went wrong") {
		t.Errorf("TruncateToolResultText should preserve error in tail")
	}
}

func TestTruncateToolResultInMessage(t *testing.T) {
	longContent := strings.Repeat("x", 5000)
	msg := &message.AgentMessage{
		Type: "toolResult",
		ContentBlocks: []message.ContentBlock{
			{Type: "text", Text: "some text"},
			{
				Type: "toolResult",
				ToolResult: &message.ToolResultBlockData{
					ToolUseID: "call_1",
					Content:   longContent,
				},
			},
		},
	}

	result := TruncateToolResultInMessage(msg, 1000)
	if result == msg {
		t.Error("TruncateToolResultInMessage should return new message when truncation occurs")
	}
	// Text block should be preserved
	if len(result.ContentBlocks) != 2 {
		t.Errorf("Expected 2 content blocks, got %d", len(result.ContentBlocks))
	}
	if result.ContentBlocks[0].Text != "some text" {
		t.Error("Text block should be preserved")
	}
}

func TestTruncateToolResultInMessage_NoTruncationNeeded(t *testing.T) {
	msg := &message.AgentMessage{
		Type: "toolResult",
		ContentBlocks: []message.ContentBlock{
			{
				Type: "toolResult",
				ToolResult: &message.ToolResultBlockData{
					ToolUseID: "call_1",
					Content:   "short content",
				},
			},
		},
	}

	result := TruncateToolResultInMessage(msg, 40_000)
	if result != msg {
		t.Error("TruncateToolResultInMessage should return same message when no truncation needed")
	}
}

func TestTruncateOversizedToolResults(t *testing.T) {
	// CalculateMaxToolResultChars(10_000) = 10_000 * 0.3 * 4 = 12_000
	// Use content longer than 12K to trigger truncation
	longContent := strings.Repeat("x", 20_000)
	messages := []*message.AgentMessage{
		{Type: "user", Content: "hello"},
		{
			Type: "toolResult",
			ContentBlocks: []message.ContentBlock{
				{
					Type: "toolResult",
					ToolResult: &message.ToolResultBlockData{
						ToolUseID: "call_1",
						Content:   longContent,
					},
				},
			},
		},
		{Type: "assistant", Content: "done"},
	}

	result, count := TruncateOversizedToolResults(messages, 10_000)
	if count != 1 {
		t.Errorf("Expected 1 truncated, got %d", count)
	}
	// First and last messages should be unchanged
	if result[0] != messages[0] {
		t.Error("User message should not be modified")
	}
	if result[2] != messages[2] {
		t.Error("Assistant message should not be modified")
	}
}
