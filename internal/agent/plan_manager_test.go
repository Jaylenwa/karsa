package agent

import (
	"os"
	"testing"
)

func TestCancelPlanModeDoesNotRequirePlanFile(t *testing.T) {
	pm := NewPlanManager(t.TempDir())
	const chatID = "chat-cancel-before-write"

	state := pm.PlanStart(chatID)
	if state == nil || !state.IsActive {
		t.Fatalf("PlanStart state = %+v, want active state", state)
	}
	if _, err := os.Stat(state.PlanFilePath); !os.IsNotExist(err) {
		t.Fatalf("plan file stat error = %v, want file to be absent before write", err)
	}

	pm.CancelPlanMode(chatID)

	if pm.IsPlanMode(chatID) {
		t.Fatal("plan mode is still active after cancellation")
	}
}

func TestPlanSubmitStillRequiresPlanFile(t *testing.T) {
	pm := NewPlanManager(t.TempDir())
	const chatID = "chat-exit-before-write"

	pm.PlanStart(chatID)
	if _, err := pm.PlanSubmit(chatID); err == nil {
		t.Fatal("PlanSubmit succeeded without a plan file, want error")
	}
	if !pm.IsPlanMode(chatID) {
		t.Fatal("PlanSubmit deactivated plan mode after failing to read the plan file")
	}
}
