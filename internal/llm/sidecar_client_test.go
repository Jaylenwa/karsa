package llm

import (
	"encoding/json"
	"testing"
)

func TestClampRequestOutputTokensDoesNotDefaultToModelOutputLimit(t *testing.T) {
	spec := &ModelSpec{Name: "high-output", OutputTokenLimit: 131_100}

	if got := clampRequestOutputTokens(0, spec); got != 0 {
		t.Fatalf("unset request output tokens = %d, want 0", got)
	}
	if got := clampRequestOutputTokens(8_192, spec); got != 8_192 {
		t.Fatalf("request output tokens = %d, want 8192", got)
	}
	if got := clampRequestOutputTokens(200_000, spec); got != 131_100 {
		t.Fatalf("clamped request output tokens = %d, want 131100", got)
	}
}

func TestSidecarMessageFromLLMFiltersDisabledCapabilityBlocks(t *testing.T) {
	spec := &ModelSpec{
		Name: "text-only",
		Compat: ModelCompatConfig{
			SupportsTools:    false,
			SupportsThinking: false,
			SupportsVision:   false,
		},
	}
	msg := NewRichMessage("assistant-1", RoleAssistant, []ContentBlock{
		&TextBlock{Text: "visible"},
		&ToolUseBlock{ID: "call_1", ToolName: "Bash", Input: map[string]interface{}{"command": "ls"}},
		&ThinkingBlock{Thinking: "private"},
		&ImageBlock{MimeType: "image/png", Data: []byte("png"), Name: "image.png"},
	})

	got := sidecarMessageFromLLM(msg, spec, map[string]string{})

	if len(got.Blocks) != 1 || got.Blocks[0].Type != string(ContentTypeText) || got.Blocks[0].Text != "visible" {
		t.Fatalf("unexpected filtered blocks: %+v", got.Blocks)
	}
}

func TestSidecarMessageFromLLMIncludesEnabledCapabilityBlocks(t *testing.T) {
	spec := &ModelSpec{
		Name: "full",
		Compat: ModelCompatConfig{
			SupportsTools:    true,
			SupportsThinking: true,
			ThinkingFormat:   "native",
			SupportsVision:   true,
		},
	}
	msg := NewRichMessage("assistant-1", RoleAssistant, []ContentBlock{
		&ToolUseBlock{ID: "call_1", ToolName: "Bash", Input: map[string]interface{}{"command": "ls"}},
		&ThinkingBlock{Thinking: "private", Signature: "sig"},
		&ImageBlock{MimeType: "image/png", Data: []byte("png"), Name: "image.png"},
	})

	toolNames := map[string]string{}
	got := sidecarMessageFromLLM(msg, spec, toolNames)

	if len(got.Blocks) != 3 {
		t.Fatalf("expected enabled blocks, got %+v", got.Blocks)
	}
	if got.Blocks[0].Type != string(ContentTypeToolUse) || got.Blocks[0].ToolName != "Bash" {
		t.Fatalf("tool block not preserved: %+v", got.Blocks[0])
	}
	var input map[string]interface{}
	if err := json.Unmarshal(got.Blocks[0].ToolInput, &input); err != nil {
		t.Fatal(err)
	}
	if input["command"] != "ls" || toolNames["call_1"] != "Bash" {
		t.Fatalf("tool input/name not preserved: input=%+v toolNames=%+v", input, toolNames)
	}
	if got.Blocks[1].Type != string(ContentTypeThinking) || got.Blocks[1].Thinking != "private" || got.Blocks[1].Signature != "sig" {
		t.Fatalf("thinking block not preserved: %+v", got.Blocks[1])
	}
	if got.Blocks[2].Type != string(ContentTypeImage) || got.Blocks[2].MimeType != "image/png" || got.Blocks[2].Data != "cG5n" {
		t.Fatalf("image block not preserved: %+v", got.Blocks[2])
	}
}
