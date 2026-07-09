package builtins

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/agent/subagent"
	"github.com/jaylen/karsa/internal/tools"
)

func callAgentResult(t *testing.T, chatID, agentID string, block bool) *tools.ToolResult {
	t.Helper()
	tool := &AgentResultTool{}
	opts := &tools.CallOptions{Context: map[string]interface{}{"chatID": chatID}}
	input := map[string]interface{}{"agentId": agentID, "block": block}
	res, err := tool.Call(context.Background(), input, opts)
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	return res
}

func TestAgentResultUnknownID(t *testing.T) {
	res := callAgentResult(t, "root-ar-unk", "does-not-exist", false)
	if !res.IsError {
		t.Fatal("expected error result for unknown agent id")
	}
}

func TestAgentResultRunning(t *testing.T) {
	reg := subagent.GlobalSubAgentRegistry
	entry := &subagent.SubAgentEntry{ID: "ar-run-1", AgentType: "general-purpose", ParentID: "root-ar-run", Status: subagent.StatusRunning}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(func() { reg.Unregister(entry.ID) })

	res := callAgentResult(t, "root-ar-run", "ar-run-1", false)
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.ErrorMessage)
	}
	out, ok := res.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("output is %T, want map", res.Output)
	}
	if out["status"] != string(subagent.StatusRunning) {
		t.Fatalf("status = %v, want running", out["status"])
	}
	if out["output"] != "" {
		t.Fatalf("output = %v, want empty while running", out["output"])
	}
}

func TestAgentResultRunningMessageActionable(t *testing.T) {
	reg := subagent.GlobalSubAgentRegistry
	entry := &subagent.SubAgentEntry{ID: "ar-run-msg", AgentType: "general-purpose", ParentID: "root-ar-run-msg", Status: subagent.StatusRunning, StartedAt: time.Now()}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(func() { reg.Unregister(entry.ID) })

	res := callAgentResult(t, "root-ar-run-msg", entry.ID, false)
	out := res.Output.(map[string]interface{})
	msg, _ := out["message"].(string)
	if !strings.Contains(msg, "STILL RUNNING") {
		t.Fatalf("running message = %q, want it to flag STILL RUNNING", msg)
	}
	if !strings.Contains(msg, "AgentStop") {
		t.Fatalf("running message should point to AgentStop, got %q", msg)
	}
}

func TestAgentResultBackstopAfterMaxWait(t *testing.T) {
	reg := subagent.GlobalSubAgentRegistry
	entry := &subagent.SubAgentEntry{ID: "ar-backstop", AgentType: "general-purpose", ParentID: "root-ar-backstop", Status: subagent.StatusRunning, StartedAt: time.Now().Add(-MaxAgentWait - time.Minute)}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(func() { reg.Unregister(entry.ID) })

	res := callAgentResult(t, "root-ar-backstop", entry.ID, false)
	out := res.Output.(map[string]interface{})
	msg, _ := out["message"].(string)
	if !strings.Contains(msg, "wait limit") {
		t.Fatalf("backstop message = %q, want it to mention the wait limit", msg)
	}
}

func TestAgentStopAbortsSubAgent(t *testing.T) {
	reg := subagent.GlobalSubAgentRegistry
	const id = "ar-stop-1"
	entry := &subagent.SubAgentEntry{ID: id, AgentType: "general-purpose", ParentID: "root-ar-stop", Status: subagent.StatusRunning, StartedAt: time.Now(), AbortCtrl: agent.NewAbortController(id)}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(func() { reg.Unregister(id) })

	// A concurrent blocked AgentResult must unblock when the agent is aborted.
	done := make(chan struct{})
	go func() {
		callAgentResult(t, "root-ar-stop", id, true)
		close(done)
	}()

	stop := &AgentStopTool{}
	res, err := stop.Call(context.Background(), map[string]interface{}{"agentId": id}, tools.DefaultCallOptions())
	if err != nil {
		t.Fatalf("AgentStop error: %v", err)
	}
	out := res.Output.(map[string]interface{})
	if out["status"] != string(subagent.StatusAborted) {
		t.Fatalf("AgentStop status = %v, want aborted", out["status"])
	}
	if !entry.AbortCtrl.IsAborted() {
		t.Fatal("expected sub-agent AbortController to be aborted")
	}
	if st, _, _ := reg.Lookup(id); st != subagent.StatusAborted {
		t.Fatalf("registry status = %v, want aborted", st)
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("blocked AgentResult did not unblock after AgentStop")
	}
}

func TestAgentStopUnknownID(t *testing.T) {
	stop := &AgentStopTool{}
	res, err := stop.Call(context.Background(), map[string]interface{}{"agentId": "nope"}, tools.DefaultCallOptions())
	if err != nil {
		t.Fatalf("AgentStop error: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected error for stopping unknown agent id")
	}
}

func TestAgentResultTerminalDeliversRealResult(t *testing.T) {
	reg := subagent.GlobalSubAgentRegistry
	const parent = "root-ar-term"
	const id = "ar-term-1"
	entry := &subagent.SubAgentEntry{ID: id, AgentType: "general-purpose", ParentID: parent, Status: subagent.StatusRunning}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(func() { reg.Unregister(id) })

	// Simulate a background completion reaching a terminal state with real output.
	reg.UpdateStatus(id, subagent.StatusCompleted, &subagent.SubAgentResult{Output: "real result"})

	res := callAgentResult(t, parent, id, false)
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.ErrorMessage)
	}
	out, ok := res.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("output is %T, want map", res.Output)
	}
	if out["status"] != string(subagent.StatusCompleted) {
		t.Fatalf("status = %v, want completed", out["status"])
	}
	if out["output"] != "real result" {
		t.Fatalf("output = %v, want \"real result\"", out["output"])
	}
}

func TestAgentResultBlockHitsRealResult(t *testing.T) {
	reg := subagent.GlobalSubAgentRegistry
	const id = "ar-block-1"
	entry := &subagent.SubAgentEntry{ID: id, AgentType: "general-purpose", ParentID: "root-ar-block", Status: subagent.StatusRunning}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(func() { reg.Unregister(id) })

	go func() {
		reg.UpdateStatus(id, subagent.StatusCompleted, &subagent.SubAgentResult{Output: "blocked output"})
	}()

	res := callAgentResult(t, "root-ar-block", id, true)
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.ErrorMessage)
	}
	out, ok := res.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("output is %T, want map", res.Output)
	}
	if out["output"] != "blocked output" {
		t.Fatalf("output = %v, want \"blocked output\"", out["output"])
	}
}
