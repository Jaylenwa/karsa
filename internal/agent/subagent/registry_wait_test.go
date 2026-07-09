package subagent

import (
	"context"
	"testing"
	"time"
)

func TestWaitForCompletionUnknownID(t *testing.T) {
	reg := NewSubAgentRegistry()
	res, status, found := reg.WaitForCompletion(context.Background(), "nope")
	if found {
		t.Fatalf("expected found=false for unknown id, got res=%v status=%q", res, status)
	}
}

func TestWaitForCompletionAlreadyTerminal(t *testing.T) {
	reg := NewSubAgentRegistry()
	entry := &SubAgentEntry{ID: "a1", AgentType: "general-purpose", ParentID: "root", Status: StatusRunning}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}
	reg.UpdateStatus("a1", StatusCompleted, &SubAgentResult{Output: "done"})

	res, status, found := reg.WaitForCompletion(context.Background(), "a1")
	if !found {
		t.Fatal("expected found=true")
	}
	if status != StatusCompleted {
		t.Fatalf("status = %q, want completed", status)
	}
	if res == nil || res.Output != "done" {
		t.Fatalf("result = %+v, want Output=done", res)
	}
}

func TestWaitForCompletionWakesOnUpdate(t *testing.T) {
	reg := NewSubAgentRegistry()
	entry := &SubAgentEntry{ID: "a2", AgentType: "general-purpose", ParentID: "root", Status: StatusRunning}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}

	go func() {
		time.Sleep(20 * time.Millisecond)
		reg.UpdateStatus("a2", StatusCompleted, &SubAgentResult{Output: "late"})
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	res, status, found := reg.WaitForCompletion(ctx, "a2")
	if !found || status != StatusCompleted || res == nil || res.Output != "late" {
		t.Fatalf("got found=%v status=%q res=%+v, want completed/late", found, status, res)
	}
}

func TestWaitForCompletionTimeoutStillRunning(t *testing.T) {
	reg := NewSubAgentRegistry()
	entry := &SubAgentEntry{ID: "a3", AgentType: "general-purpose", ParentID: "root", Status: StatusRunning}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	res, status, found := reg.WaitForCompletion(ctx, "a3")
	if !found {
		t.Fatal("expected found=true for a registered-but-running agent")
	}
	if status != StatusRunning {
		t.Fatalf("status = %q, want running on timeout", status)
	}
	if res != nil {
		t.Fatalf("expected nil result on timeout, got %+v", res)
	}

	// A late completion must not block (waiter channel is buffered).
	reg.UpdateStatus("a3", StatusCompleted, &SubAgentResult{Output: "x"})
}

func TestRegistrySnapshotsExposeParentAgentFields(t *testing.T) {
	reg := NewSubAgentRegistry()
	entry := &SubAgentEntry{
		ID:              "child",
		AgentType:       "Explore",
		Description:     "nested inspect",
		ParentID:        "root",
		ParentAgentID:   "parent-agent",
		ParentToolUseID: "toolu-agent",
		Status:          StatusRunning,
		StartedAt:       time.Now(),
	}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}

	snap, ok := reg.Snapshot("child")
	if !ok {
		t.Fatal("snapshot not found")
	}
	if snap.ParentID != "root" || snap.ParentAgentID != "parent-agent" || snap.ParentToolUseID != "toolu-agent" {
		t.Fatalf("snapshot parent fields = %#v, want root/parent-agent/toolu-agent", snap)
	}

	running := reg.ListRunning()
	if len(running) != 1 {
		t.Fatalf("running len = %d, want 1", len(running))
	}
	if running[0].ParentID != "root" || running[0].ParentAgentID != "parent-agent" || running[0].ParentToolUseID != "toolu-agent" {
		t.Fatalf("running parent fields = %#v, want root/parent-agent/toolu-agent", running[0])
	}
}
