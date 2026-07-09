package builtins

import (
	"testing"

	"github.com/jaylen/karsa/internal/tools"
)

func TestEmitAgentSpawnUpdateStreamsToolMetadata(t *testing.T) {
	var events []map[string]interface{}
	emitAgentSpawnUpdate(&tools.CallOptions{
		Context: map[string]interface{}{
			"toolUseID": "toolu-agent",
		},
		StreamCallback: func(event map[string]interface{}) {
			events = append(events, event)
		},
	}, "Agent", "agent-123", "Explore", "inspect code")

	if len(events) != 1 {
		t.Fatalf("events len = %d, want 1", len(events))
	}
	event := events[0]
	if event["type"] != "tool_update" || event["id"] != "toolu-agent" || event["tool_use_id"] != "toolu-agent" {
		t.Fatalf("event ids = %#v, want tool_update for toolu-agent", event)
	}
	if event["tool_name"] != "Agent" {
		t.Fatalf("tool_name = %#v, want Agent", event["tool_name"])
	}
	metadata, ok := event["metadata"].(map[string]interface{})
	if !ok {
		t.Fatalf("metadata = %#v, want map", event["metadata"])
	}
	if metadata["agent_id"] != "agent-123" || metadata["agent_type"] != "Explore" || metadata["description"] != "inspect code" {
		t.Fatalf("metadata = %#v, want agent metadata", metadata)
	}
}

func TestEmitAgentSpawnUpdateRequiresToolUseID(t *testing.T) {
	var called bool
	emitAgentSpawnUpdate(&tools.CallOptions{
		Context: map[string]interface{}{},
		StreamCallback: func(event map[string]interface{}) {
			called = true
		},
	}, "Agent", "agent-123", "Explore", "")

	if called {
		t.Fatal("unexpected stream event without toolUseID")
	}
}

func TestDeriveAgentParentContextTopLevel(t *testing.T) {
	got := deriveAgentParentContext(map[string]interface{}{
		"chatID":    "root-chat",
		"toolUseID": "toolu-agent",
	})

	if got.CurrentChatID != "root-chat" || got.RootChatID != "root-chat" {
		t.Fatalf("chat ids = %#v, want current/root root-chat", got)
	}
	if got.ParentAgentID != "" {
		t.Fatalf("ParentAgentID = %q, want empty for root-launched agent", got.ParentAgentID)
	}
	if got.ParentToolUseID != "toolu-agent" {
		t.Fatalf("ParentToolUseID = %q, want toolu-agent", got.ParentToolUseID)
	}
}

func TestDeriveAgentParentContextNested(t *testing.T) {
	got := deriveAgentParentContext(map[string]interface{}{
		"chatID":     "parent-agent",
		"rootChatID": "root-chat",
		"toolUseID":  "toolu-nested-agent",
	})

	if got.CurrentChatID != "parent-agent" || got.RootChatID != "root-chat" {
		t.Fatalf("chat ids = %#v, want current parent-agent/root root-chat", got)
	}
	if got.ParentAgentID != "parent-agent" {
		t.Fatalf("ParentAgentID = %q, want parent-agent", got.ParentAgentID)
	}
	if got.ParentToolUseID != "toolu-nested-agent" {
		t.Fatalf("ParentToolUseID = %q, want toolu-nested-agent", got.ParentToolUseID)
	}
}
