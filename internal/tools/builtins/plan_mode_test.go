package builtins

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/tools"
)

func TestPlanStartDoesNotPersistSystemInstruction(t *testing.T) {
	originalPlanManager := agent.GlobalPlanManager
	t.Cleanup(func() {
		agent.GlobalPlanManager = originalPlanManager
	})
	agent.GlobalPlanManager = agent.NewPlanManager(t.TempDir())

	result, err := (&PlanStartTool{}).Call(context.Background(), nil, &tools.CallOptions{
		Context: map[string]interface{}{"chatID": "chat-enter"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("result is nil")
	}
	if len(result.InjectedMessages) != 0 {
		t.Fatalf("InjectedMessages len = %d, want 0", len(result.InjectedMessages))
	}
	if result.ContextModifier == nil || result.ContextModifier.GetSystemPrompt() == "" {
		t.Fatal("plan mode context modifier was not returned")
	}
}

func TestPlanToolsUnavailableForIMDrivenRuns(t *testing.T) {
	result, err := (&PlanStartTool{}).Call(context.Background(), nil, &tools.CallOptions{
		Context: map[string]interface{}{"chatID": "chat-im", "originIM": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsError {
		t.Fatalf("PlanStart IM result = %#v, want tool error", result)
	}

	result, err = (&PlanSubmitTool{}).Call(context.Background(), nil, &tools.CallOptions{
		Context: map[string]interface{}{"chatID": "chat-im", "originIM": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsError {
		t.Fatalf("PlanSubmit IM result = %#v, want tool error", result)
	}
}

func TestPlanSubmitRegistersApprovalBeforeEmittingRequest(t *testing.T) {
	originalPlanManager := agent.GlobalPlanManager
	originalApprovalManager := agent.GlobalPlanApprovalManager
	t.Cleanup(func() {
		agent.GlobalPlanManager = originalPlanManager
		agent.GlobalPlanApprovalManager = originalApprovalManager
	})
	agent.GlobalPlanManager = agent.NewPlanManager(t.TempDir())
	agent.GlobalPlanApprovalManager = agent.NewApprovalManager()

	const chatID = "chat-register-first"
	const toolUseID = "exit-plan-fast"
	planState := agent.GlobalPlanManager.PlanStart(chatID)
	if err := os.MkdirAll(filepath.Dir(planState.PlanFilePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planState.PlanFilePath, []byte("# Plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var sawRegistered atomic.Bool
	result, err := (&PlanSubmitTool{}).Call(context.Background(), nil, &tools.CallOptions{
		Context: map[string]interface{}{"chatID": chatID, "toolUseID": toolUseID},
		StreamCallback: func(event map[string]interface{}) {
			if event["type"] != "plan_approval_request" {
				return
			}
			pending := agent.GlobalPlanApprovalManager.GetPendingApprovals(chatID)
			for _, req := range pending {
				if req.ToolUseID == toolUseID {
					sawRegistered.Store(true)
					_, _, _, _, _ = agent.GlobalPlanApprovalManager.ResolveDetailed(toolUseID, agent.ApprovalAllow)
					return
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("result is nil")
	}
	if !sawRegistered.Load() {
		t.Fatal("plan approval request was emitted before the approval manager had a pending request")
	}
	output, ok := result.Output.(map[string]interface{})
	if !ok || output["status"] != "plan_approved" {
		t.Fatalf("PlanSubmit output = %#v, want plan_approved", result.Output)
	}
}

func TestPlanSubmitRejectionDoesNotPersistSystemInstruction(t *testing.T) {
	originalPlanManager := agent.GlobalPlanManager
	originalApprovalManager := agent.GlobalPlanApprovalManager
	t.Cleanup(func() {
		agent.GlobalPlanManager = originalPlanManager
		agent.GlobalPlanApprovalManager = originalApprovalManager
	})
	agent.GlobalPlanManager = agent.NewPlanManager(t.TempDir())
	agent.GlobalPlanApprovalManager = agent.NewApprovalManager()

	const chatID = "chat-reject"
	planState := agent.GlobalPlanManager.PlanStart(chatID)
	if err := os.MkdirAll(filepath.Dir(planState.PlanFilePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planState.PlanFilePath, []byte("# Plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	go func() {
		deadline := time.After(2 * time.Second)
		for {
			select {
			case <-deadline:
				return
			default:
				pending := agent.GlobalPlanApprovalManager.GetPendingApprovals(chatID)
				if len(pending) > 0 {
					_, _, _, _, _ = agent.GlobalPlanApprovalManager.ResolveDetailed(pending[0].ToolUseID, agent.ApprovalDeny)
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
	}()

	result, err := (&PlanSubmitTool{}).Call(context.Background(), nil, &tools.CallOptions{
		Context: map[string]interface{}{"chatID": chatID, "toolUseID": "exit-plan"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("result is nil")
	}
	if len(result.InjectedMessages) != 0 {
		t.Fatalf("InjectedMessages len = %d, want 0", len(result.InjectedMessages))
	}
	if result.ContextModifier == nil || result.ContextModifier.GetSystemPrompt() == "" {
		t.Fatal("plan rejection context modifier was not returned")
	}
}
