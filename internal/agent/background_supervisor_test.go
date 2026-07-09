package agent

import (
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
)

func TestBackgroundSupervisorBuildsFollowUpPrompt(t *testing.T) {
	supervisor := newBackgroundCommandSupervisor()
	result := tools.NewToolResult("running")
	result.Metadata["bash_id"] = "bash-123"
	result.Metadata["command"] = "git clone https://example.com/repo.git repo"
	result.Metadata["status"] = "running"
	result.Metadata["exited"] = false
	result.Metadata["requires_follow_up"] = true

	supervisor.ObserveToolResult("chat-1", "Bash", &ToolCall{
		ToolName: "Bash",
		Result:   result,
	})

	msg := supervisor.BuildPromptMessage("chat-1")
	if msg == nil {
		t.Fatal("expected follow-up prompt message")
	}
	if !msg.IsMeta || msg.Type != string(MessageTypeSystem) {
		t.Fatalf("prompt message meta/type = %v/%q, want meta system", msg.IsMeta, msg.Type)
	}
	for _, want := range []string{"Background command supervision is active", "bash-123", "BashOutput", "Do not assume"} {
		if !strings.Contains(msg.Content, want) {
			t.Fatalf("prompt content missing %q:\n%s", want, msg.Content)
		}
	}
}

func TestBackgroundSupervisorClearsCompletedCommand(t *testing.T) {
	supervisor := newBackgroundCommandSupervisor()
	started := tools.NewToolResult("running")
	started.Metadata["bash_id"] = "bash-123"
	started.Metadata["command"] = "git clone https://example.com/repo.git repo"
	started.Metadata["status"] = "running"
	started.Metadata["exited"] = false
	supervisor.ObserveToolResult("chat-1", "Bash", &ToolCall{ToolName: "Bash", Result: started})

	completed := tools.NewToolResult("done")
	completed.Metadata["bash_id"] = "bash-123"
	completed.Metadata["status"] = "completed"
	completed.Metadata["exited"] = true
	supervisor.ObserveToolResult("chat-1", "BashOutput", &ToolCall{ToolName: "BashOutput", Result: completed})

	if pending := supervisor.Pending("chat-1"); len(pending) != 0 {
		t.Fatalf("pending = %+v, want empty after completion", pending)
	}
}

func TestBackgroundSupervisorIgnoresForegroundUIOnlyMetadata(t *testing.T) {
	supervisor := newBackgroundCommandSupervisor()
	result := tools.NewToolResult("running")
	result.Metadata["bash_id"] = "bash-foreground"
	result.Metadata["command"] = "echo hello"
	result.Metadata["status"] = "running"
	result.Metadata["exited"] = false
	result.Metadata["ui_only"] = true

	supervisor.ObserveToolResult("chat-1", "Bash", &ToolCall{
		ToolName: "Bash",
		Result:   result,
	})

	if pending := supervisor.Pending("chat-1"); len(pending) != 0 {
		t.Fatalf("pending = %+v, want empty for UI-only foreground command", pending)
	}
}

func TestBackgroundSupervisorShouldForceContinueIsBounded(t *testing.T) {
	supervisor := newBackgroundCommandSupervisor()
	if supervisor.ShouldForceContinue("chat-1") {
		t.Fatal("ShouldForceContinue without pending command = true, want false")
	}

	started := tools.NewToolResult("running")
	started.Metadata["bash_id"] = "bash-123"
	started.Metadata["command"] = "sleep 30"
	started.Metadata["status"] = "running"
	started.Metadata["exited"] = false
	supervisor.ObserveToolResult("chat-1", "Bash", &ToolCall{ToolName: "Bash", Result: started})

	for i := 0; i < maxForcedContinuations; i++ {
		if !supervisor.ShouldForceContinue("chat-1") {
			t.Fatalf("ShouldForceContinue attempt %d = false, want true", i+1)
		}
	}
	if supervisor.ShouldForceContinue("chat-1") {
		t.Fatalf("ShouldForceContinue after %d forced continuations = true, want false", maxForcedContinuations)
	}

	supervisor.ResetForcedContinuations("chat-1")
	if !supervisor.ShouldForceContinue("chat-1") {
		t.Fatal("ShouldForceContinue after reset = false, want true")
	}
}

func TestBackgroundSupervisorBuildContinuationMessage(t *testing.T) {
	supervisor := newBackgroundCommandSupervisor()
	if msg := supervisor.BuildContinuationMessage("chat-1"); msg != nil {
		t.Fatalf("BuildContinuationMessage without pending = %+v, want nil", msg)
	}

	started := tools.NewToolResult("running")
	started.Metadata["bash_id"] = "bash-123"
	started.Metadata["command"] = "sleep 30"
	started.Metadata["status"] = "running"
	started.Metadata["exited"] = false
	supervisor.ObserveToolResult("chat-1", "Bash", &ToolCall{ToolName: "Bash", Result: started})

	msg := supervisor.BuildContinuationMessage("chat-1")
	if msg == nil {
		t.Fatal("expected continuation message")
	}
	if !msg.IsMeta || msg.Type != string(MessageTypeSystem) {
		t.Fatalf("continuation message meta/type = %v/%q, want meta system", msg.IsMeta, msg.Type)
	}
	for _, want := range []string{"about to end this turn", "bash-123", "BashOutput", "running_for_seconds"} {
		if !strings.Contains(msg.Content, want) {
			t.Fatalf("continuation content missing %q:\n%s", want, msg.Content)
		}
	}
}
