package builtins

import (
	"context"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/agent/subagent"
	"github.com/jaylen/karsa/internal/tools"
)

func callSend(t *testing.T, senderID, to, msg string) *tools.ToolResult {
	t.Helper()
	tool := &SendAgentMessageTool{}
	opts := &tools.CallOptions{Context: map[string]interface{}{"chatID": senderID}}
	res, err := tool.Call(context.Background(), map[string]interface{}{"to": to, "message": msg}, opts)
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	return res
}

func TestSendAgentMessageMissingSender(t *testing.T) {
	tool := &SendAgentMessageTool{}
	res, err := tool.Call(context.Background(), map[string]interface{}{"to": "Explore", "message": "hi"}, &tools.CallOptions{})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected error result when senderID is absent")
	}
}

func TestSendAgentMessageDelivers(t *testing.T) {
	// Register a sender and a recipient sibling in the global registry.
	reg := subagent.GlobalSubAgentRegistry
	sender := &subagent.SubAgentEntry{ID: "snd-1", AgentType: "general-purpose", ParentID: "root-deliv", Status: subagent.StatusRunning}
	recipient := &subagent.SubAgentEntry{ID: "rcp-1", AgentType: "Explore", ParentID: "root-deliv", Status: subagent.StatusRunning}
	if err := reg.Register(sender); err != nil {
		t.Fatalf("register sender: %v", err)
	}
	if err := reg.Register(recipient); err != nil {
		t.Fatalf("register recipient: %v", err)
	}
	t.Cleanup(func() { reg.Unregister(sender.ID); reg.Unregister(recipient.ID) })

	res := callSend(t, "snd-1", "Explore", "please look at foo.go")
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.ErrorMessage)
	}

	mb := reg.Mailbox("rcp-1")
	got := mb.Drain()
	if len(got) != 1 {
		t.Fatalf("recipient inbox has %d messages, want 1", len(got))
	}
	if got[0].Text != "please look at foo.go" {
		t.Errorf("delivered text = %q", got[0].Text)
	}
	if got[0].FromName != "general-purpose" {
		t.Errorf("FromName = %q, want general-purpose", got[0].FromName)
	}
}

func TestSendAgentMessageUnknownRecipient(t *testing.T) {
	reg := subagent.GlobalSubAgentRegistry
	sender := &subagent.SubAgentEntry{ID: "snd-2", AgentType: "general-purpose", ParentID: "root-unk", Status: subagent.StatusRunning}
	if err := reg.Register(sender); err != nil {
		t.Fatalf("register sender: %v", err)
	}
	t.Cleanup(func() { reg.Unregister(sender.ID) })

	res := callSend(t, "snd-2", "Nonexistent", "hi")
	if !res.IsError {
		t.Fatal("expected error for unknown recipient")
	}
	if !strings.Contains(res.ErrorMessage, "Nonexistent") {
		t.Errorf("error %q should mention the bad address", res.ErrorMessage)
	}
}
