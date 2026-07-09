package subagent

import (
	"errors"
	"testing"
)

func TestMailboxSendDrainOrder(t *testing.T) {
	mb := NewMailbox("a")
	if got := mb.Drain(); got != nil {
		t.Fatalf("empty Drain = %v, want nil", got)
	}
	for _, id := range []string{"m1", "m2", "m3"} {
		if err := mb.Send(&Message{ID: id}); err != nil {
			t.Fatalf("Send(%s): %v", id, err)
		}
	}
	got := mb.Drain()
	if len(got) != 3 {
		t.Fatalf("Drain len = %d, want 3", len(got))
	}
	for i, want := range []string{"m1", "m2", "m3"} {
		if got[i].ID != want {
			t.Errorf("Drain[%d].ID = %q, want %q", i, got[i].ID, want)
		}
	}
	// Drained inbox is empty again.
	if got := mb.Drain(); got != nil {
		t.Errorf("second Drain = %v, want nil", got)
	}
}

func TestMailboxFull(t *testing.T) {
	mb := NewMailbox("a")
	for i := 0; i < mailboxBufferSize; i++ {
		if err := mb.Send(&Message{}); err != nil {
			t.Fatalf("Send #%d unexpectedly failed: %v", i, err)
		}
	}
	if err := mb.Send(&Message{}); !errors.Is(err, ErrMailboxFull) {
		t.Errorf("Send past capacity = %v, want ErrMailboxFull", err)
	}
}

// newTestRegistry builds a registry with the given running entries registered.
func newTestRegistry(t *testing.T, entries ...*SubAgentEntry) *SubAgentRegistry {
	t.Helper()
	r := NewSubAgentRegistry()
	for _, e := range entries {
		if e.Status == "" {
			e.Status = StatusRunning
		}
		if err := r.Register(e); err != nil {
			t.Fatalf("Register(%s): %v", e.ID, err)
		}
	}
	return r
}

func TestResolveRecipientsDirectAndBroadcast(t *testing.T) {
	r := newTestRegistry(t,
		&SubAgentEntry{ID: "sender", AgentType: "general-purpose", ParentID: "root"},
		&SubAgentEntry{ID: "explore-1", AgentType: "Explore", ParentID: "root"},
		&SubAgentEntry{ID: "plan-1", AgentType: "Plan", ParentID: "root"},
		// Different parent: must never be reachable.
		&SubAgentEntry{ID: "stranger", AgentType: "Explore", ParentID: "other"},
	)

	// Direct by unique AgentType.
	got, err := r.ResolveRecipients("sender", "Explore")
	if err != nil {
		t.Fatalf("direct resolve: %v", err)
	}
	if len(got) != 1 || got[0].ID != "explore-1" {
		t.Fatalf("direct resolve = %+v, want explore-1", got)
	}

	// Broadcast excludes self and other-parent agents.
	got, err = r.ResolveRecipients("sender", "*")
	if err != nil {
		t.Fatalf("broadcast resolve: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("broadcast = %d recipients, want 2 (explore-1, plan-1)", len(got))
	}
	for _, e := range got {
		if e.ID == "sender" || e.ParentID != "root" {
			t.Errorf("broadcast leaked %s (parent %s)", e.ID, e.ParentID)
		}
	}
}

func TestResolveRecipientsAmbiguous(t *testing.T) {
	r := newTestRegistry(t,
		&SubAgentEntry{ID: "sender", AgentType: "general-purpose", ParentID: "root"},
		&SubAgentEntry{ID: "explore-aaaa1111", AgentType: "Explore", ParentID: "root"},
		&SubAgentEntry{ID: "explore-bbbb2222", AgentType: "Explore", ParentID: "root"},
	)

	_, err := r.ResolveRecipients("sender", "Explore")
	if err == nil {
		t.Fatal("ambiguous resolve should error")
	}

	// The specific label form must disambiguate.
	got, err := r.ResolveRecipients("sender", "Explore#explore-")
	if err != nil {
		t.Fatalf("label resolve: %v", err)
	}
	if len(got) != 1 || got[0].ID != "explore-aaaa1111" {
		t.Fatalf("label resolve = %+v, want explore-aaaa1111", got)
	}

	// Raw id also works.
	got, err = r.ResolveRecipients("sender", "explore-bbbb2222")
	if err != nil {
		t.Fatalf("id resolve: %v", err)
	}
	if len(got) != 1 || got[0].ID != "explore-bbbb2222" {
		t.Fatalf("id resolve = %+v, want explore-bbbb2222", got)
	}
}

func TestResolveRecipientsParent(t *testing.T) {
	// Parent is itself a registered sub-agent → deliverable.
	r := newTestRegistry(t,
		&SubAgentEntry{ID: "parent-agent", AgentType: "general-purpose", ParentID: "root"},
		&SubAgentEntry{ID: "child", AgentType: "Explore", ParentID: "root", ParentAgentID: "parent-agent"},
	)
	got, err := r.ResolveRecipients("child", "parent")
	if err != nil {
		t.Fatalf("parent resolve: %v", err)
	}
	if len(got) != 1 || got[0].ID != "parent-agent" {
		t.Fatalf("parent resolve = %+v, want parent-agent", got)
	}

	// Parent is the root/main session (not a registered agent) → ErrParentIsRoot.
	r2 := newTestRegistry(t,
		&SubAgentEntry{ID: "top", AgentType: "general-purpose", ParentID: "root-chat"},
	)
	if _, err := r2.ResolveRecipients("top", "parent"); !errors.Is(err, ErrParentIsRoot) {
		t.Errorf("root parent resolve = %v, want ErrParentIsRoot", err)
	}
}
