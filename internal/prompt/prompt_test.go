package prompt

import (
	"context"
	"strings"
	"testing"
)

func TestTruncatePrompt(t *testing.T) {
	builder := NewBuilder()
	cfg := &BuildConfig{
		ShowToolInstructions: true,
	}
	prompt, err := builder.Build(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	t.Logf("Prompt: %s", prompt)
}

func TestBuildIncludesDeliveryVerification(t *testing.T) {
	builder := NewBuilder()
	prompt, err := builder.Build(context.Background(), &BuildConfig{
		ShowVerificationInstructions: true,
	})
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	required := []string{
		"## Delivery Verification",
		"project's own validation entry points",
		"targeted checks",
		"test",
		"build",
		"typecheck",
		"lint",
		"compile",
		"Do not invent language-specific commands",
	}
	for _, want := range required {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestPermissionInstructionsMatchRuntimeModes(t *testing.T) {
	builder := NewBuilder()
	prompt, err := builder.Build(context.Background(), &BuildConfig{
		ShowPermissionInstructions: true,
	})
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	for _, want := range []string{"**default**", "**autoReview**", "**fullAccess**"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing runtime permission mode %q:\n%s", want, prompt)
		}
	}

	for _, stale := range []string{"acceptEdits", "bypassPermissions", "dontAsk"} {
		if strings.Contains(prompt, stale) {
			t.Fatalf("prompt contains stale permission mode %q:\n%s", stale, prompt)
		}
	}
}

func TestToolInstructionsMentionCurrentBuiltins(t *testing.T) {
	builder := NewBuilder()
	prompt, err := builder.Build(context.Background(), &BuildConfig{
		ShowToolInstructions: true,
	})
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	required := []string{
		"TodoWrite",
		"canonical task state shown to the user",
		"AskUser",
		"PlanStart",
		"ToolSearch",
		"call **ToolSearch** with relevant keywords first",
		"mcp__server__tool",
		"offset parameter is a 1-based line number",
		"Edit and Write may reject stale or unread files",
	}
	for _, want := range required {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing tool %q:\n%s", want, prompt)
		}
	}
	for _, stale := range []string{"TaskCreate", "TaskUpdate", "TaskStop"} {
		if strings.Contains(prompt, stale) {
			t.Fatalf("prompt contains stale task tool %q:\n%s", stale, prompt)
		}
	}
}
