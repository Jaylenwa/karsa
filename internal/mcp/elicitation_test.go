package mcp

import (
	"testing"
	"time"
)

func TestResolveElicitationDeliversPendingResponse(t *testing.T) {
	manager := NewManager(t.TempDir())
	pending := &pendingElicitation{
		id:       "req-1",
		server:   "remote",
		mode:     "form",
		response: make(chan ElicitationResolveRequest, 1),
	}
	manager.registerPendingElicitation(pending)
	defer manager.removePendingElicitation(pending.id)

	if err := manager.ResolveElicitation(ElicitationResolveRequest{
		ID:      pending.id,
		Action:  "accept",
		Content: map[string]interface{}{"name": "Karsa"},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-pending.response:
		if got.Action != "accept" || got.Content["name"] != "Karsa" {
			t.Fatalf("response = %#v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for elicitation response")
	}
}

func TestResolveElicitationNormalizesInvalidAction(t *testing.T) {
	if got := normalizeElicitationAction("wat"); got != "cancel" {
		t.Fatalf("action = %q, want cancel", got)
	}
}
