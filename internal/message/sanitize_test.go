package message

import "testing"

func assistantWithToolCall(id, name string) *AgentMessage {
	return &AgentMessage{
		Type: "assistant",
		ContentBlocks: []ContentBlock{{
			Type:     string(ContentBlockTypeToolCall),
			ToolCall: &ToolCallBlockData{ID: id, Name: name},
		}},
	}
}

func toolResultMsg(id, content string) *AgentMessage {
	return &AgentMessage{
		Type:      "tool_result",
		ToolUseID: id,
		ContentBlocks: []ContentBlock{{
			Type:       string(ContentBlockTypeToolResult),
			ToolResult: &ToolResultBlockData{ToolUseID: id, Content: content},
		}},
	}
}

// TestRepairSynthesizesMissingToolResult covers the abort case: an assistant
// message carries a tool_call but execution was interrupted before a tool_result
// was persisted. The repair must inject a placeholder result right after it.
func TestRepairSynthesizesMissingToolResult(t *testing.T) {
	msgs := []*AgentMessage{
		{Type: "user", Content: "hi"},
		assistantWithToolCall("call_1", "Bash"),
		// no tool_result for call_1 (aborted)
		{Type: "user", Content: "next turn"},
	}

	out := RepairToolUseResultPairingInPlace(msgs)

	if len(out) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(out))
	}
	synth := out[2]
	if synth.Type != "tool_result" {
		t.Fatalf("expected synthetic tool_result at index 2, got %q", synth.Type)
	}
	if synth.ToolUseID != "call_1" {
		t.Errorf("synthetic ToolUseID = %q, want call_1", synth.ToolUseID)
	}
	if !synth.IsToolError {
		t.Errorf("synthetic result should be marked IsToolError")
	}
	if len(synth.ContentBlocks) != 1 || synth.ContentBlocks[0].ToolResult == nil ||
		synth.ContentBlocks[0].ToolResult.ToolUseID != "call_1" {
		t.Errorf("synthetic content block ToolResult not set correctly: %+v", synth.ContentBlocks)
	}
}

// TestRepairKeepsExistingResult ensures we do not synthesize a duplicate when a
// real tool_result already exists.
func TestRepairKeepsExistingResult(t *testing.T) {
	msgs := []*AgentMessage{
		assistantWithToolCall("call_1", "Bash"),
		toolResultMsg("call_1", "done"),
	}

	out := RepairToolUseResultPairingInPlace(msgs)

	if len(out) != 2 {
		t.Fatalf("expected 2 messages (no synthesis), got %d", len(out))
	}
	if out[1].ContentBlocks[0].ToolResult.Content != "done" {
		t.Errorf("real tool_result was altered: %+v", out[1])
	}
}

// TestRepairDropsOrphanedResult preserves the original behavior of dropping a
// tool_result that has no matching tool_call.
func TestRepairDropsOrphanedResult(t *testing.T) {
	msgs := []*AgentMessage{
		{Type: "user", Content: "hi"},
		toolResultMsg("call_missing", "orphan"),
	}

	out := RepairToolUseResultPairingInPlace(msgs)

	if len(out) != 1 {
		t.Fatalf("expected orphaned tool_result to be dropped, got %d messages", len(out))
	}
}

// TestSynthesizeAbortedToolResults returns one synthetic result per orphaned
// tool_call and nothing for already-resolved ones.
func TestSynthesizeAbortedToolResults(t *testing.T) {
	assistant := &AgentMessage{
		Type: "assistant",
		ContentBlocks: []ContentBlock{
			{Type: string(ContentBlockTypeToolCall), ToolCall: &ToolCallBlockData{ID: "a", Name: "T"}},
			{Type: string(ContentBlockTypeToolCall), ToolCall: &ToolCallBlockData{ID: "b", Name: "T"}},
		},
	}
	msgs := []*AgentMessage{
		{Type: "user", Content: "hi"},
		assistant,
		toolResultMsg("a", "done"), // a resolved, b orphaned
	}

	out := SynthesizeAbortedToolResults(msgs)

	if len(out) != 1 {
		t.Fatalf("expected 1 synthetic result, got %d", len(out))
	}
	if out[0].Type != "tool_result" || out[0].ToolUseID != "b" {
		t.Errorf("expected synthetic tool_result for b, got type=%q id=%q", out[0].Type, out[0].ToolUseID)
	}
	if !out[0].IsToolError {
		t.Errorf("synthetic result should be marked IsToolError")
	}
}

// TestSynthesizeAbortedToolResultsNoneWhenAllResolved returns nil when every
// tool_call already has a matching result.
func TestSynthesizeAbortedToolResultsNoneWhenAllResolved(t *testing.T) {
	msgs := []*AgentMessage{
		assistantWithToolCall("call_1", "Bash"),
		toolResultMsg("call_1", "done"),
	}
	if out := SynthesizeAbortedToolResults(msgs); len(out) != 0 {
		t.Fatalf("expected no synthetic results, got %d", len(out))
	}
}

// TestRepairMultipleMissingResults handles an assistant message with several
// tool_calls where only some were resolved before the abort.
func TestRepairMultipleMissingResults(t *testing.T) {
	assistant := &AgentMessage{
		Type: "assistant",
		ContentBlocks: []ContentBlock{
			{Type: string(ContentBlockTypeToolCall), ToolCall: &ToolCallBlockData{ID: "a", Name: "T"}},
			{Type: string(ContentBlockTypeToolCall), ToolCall: &ToolCallBlockData{ID: "b", Name: "T"}},
		},
	}
	msgs := []*AgentMessage{
		assistant,
		toolResultMsg("a", "done"),
		// b never resolved
	}

	out := RepairToolUseResultPairingInPlace(msgs)

	if len(out) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(out))
	}
	// Both tool_calls must have a result, and all results stay grouped directly
	// after the assistant turn. Synthetic results are injected before the real
	// ones, which is valid for the provider.
	results := map[string]bool{}
	for _, m := range out[1:] {
		if m.Type != "tool_result" {
			t.Fatalf("expected tool_result after assistant, got %q", m.Type)
		}
		results[m.ToolUseID] = true
	}
	if !results["a"] || !results["b"] {
		t.Errorf("expected results for both a and b, got %v", results)
	}
}
