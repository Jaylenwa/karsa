package agent

import "testing"

func TestRunRegistrySendGuidanceUsesLatestRunForChat(t *testing.T) {
	registry := NewRunRegistry()
	registry.Register(&ActiveRun{RunID: "run-1", ChatID: "chat-1"})
	registry.Register(&ActiveRun{RunID: "run-2", ChatID: "chat-1"})

	msg, err := registry.SendGuidance("chat-1", "", "use zap logging")
	if err != nil {
		t.Fatalf("SendGuidance() error = %v", err)
	}
	if msg.RunID != "run-2" {
		t.Fatalf("message RunID = %q, want latest run-2", msg.RunID)
	}

	inbox, ok := registry.GuidanceInbox("run-2")
	if !ok {
		t.Fatal("GuidanceInbox(run-2) not found")
	}
	drained := inbox.Drain()
	if len(drained) != 1 {
		t.Fatalf("drained %d guidance messages, want 1", len(drained))
	}
	if drained[0].Text != "use zap logging" || drained[0].ChatID != "chat-1" || drained[0].RunID != "run-2" {
		t.Fatalf("unexpected guidance message: %+v", drained[0])
	}
}

func TestRunRegistryPreservesGuidanceInboxOnReregister(t *testing.T) {
	registry := NewRunRegistry()
	inbox := NewGuidanceInbox()
	registry.Register(&ActiveRun{RunID: "run-1", ChatID: "chat-1", Guidance: inbox})
	registry.Register(&ActiveRun{RunID: "run-1", ChatID: "chat-1"})

	msg, err := registry.SendGuidance("chat-1", "run-1", "add retry")
	if err != nil {
		t.Fatalf("SendGuidance() error = %v", err)
	}

	drained := inbox.Drain()
	if len(drained) != 1 {
		t.Fatalf("original inbox drained %d guidance messages, want 1", len(drained))
	}
	if drained[0].ID != msg.ID {
		t.Fatalf("drained message ID = %q, want %q", drained[0].ID, msg.ID)
	}
}

func TestRunRegistrySendGuidanceRejectsWrongChat(t *testing.T) {
	registry := NewRunRegistry()
	registry.Register(&ActiveRun{RunID: "run-1", ChatID: "chat-1"})

	if _, err := registry.SendGuidance("other-chat", "run-1", "ignored"); err != ErrNoActiveRun {
		t.Fatalf("SendGuidance() error = %v, want ErrNoActiveRun", err)
	}
}
