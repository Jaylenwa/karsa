package agent

import (
	"path/filepath"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

func TestEffectivePermissionScopeIncludesActivePlanDir(t *testing.T) {
	workspace := t.TempDir()
	planPath := filepath.Join(t.TempDir(), "plan.md")

	got := effectivePermissionScope(nil, "chat-1", &ToolExecutorConfig{
		PermCtx: &types.ToolPermissionContext{
			Scope:          testPermissionScope(workspace),
			PlanModeActive: true,
			PlanFilePath:   planPath,
		},
	})

	if !scopeContainsPath(got.WorkspaceRoots, workspace) || !scopeContainsPath(got.WorkspaceRoots, filepath.Dir(planPath)) {
		t.Fatalf("scope = %#v, want workspace and plan dir", got)
	}
}

func TestEffectivePermissionScopeIncludesPendingPlanStartDir(t *testing.T) {
	workspace := t.TempDir()
	dataDir := t.TempDir()
	chatID := "chat-plan-start"
	oldManager := GlobalPlanManager
	GlobalPlanManager = NewPlanManager(dataDir)
	t.Cleanup(func() {
		GlobalPlanManager = oldManager
	})
	planState := GlobalPlanManager.PlanStart(chatID)

	got := effectivePermissionScope([]tools.ToolCall{
		{Tool: permissionTestTool{name: "PlanStart"}},
	}, chatID, &ToolExecutorConfig{
		PermCtx: &types.ToolPermissionContext{
			Scope: testPermissionScope(workspace),
		},
	})

	if !scopeContainsPath(got.WorkspaceRoots, workspace) || !scopeContainsPath(got.WorkspaceRoots, filepath.Dir(planState.PlanFilePath)) {
		t.Fatalf("scope = %#v, want workspace and pending plan dir", got)
	}
}

func testPermissionScope(workspace string) types.PermissionScope {
	return types.PermissionScope{
		WorkspaceRoots: []types.PermissionScopeRoot{{Path: workspace, Kind: types.PermissionScopeWorkspace, Source: types.RuleSourceSession}},
	}
}

func scopeContainsPath(roots []types.PermissionScopeRoot, path string) bool {
	for _, root := range roots {
		if root.Path == path {
			return true
		}
	}
	return false
}

func TestToolPermissionGateAllowsNilConfig(t *testing.T) {
	calls := []tools.ToolCall{{Tool: permissionTestTool{name: "Read"}, ToolUseID: "tool-1"}}
	got, err := newToolPermissionGate(newToolExecutor(tools.NewRegistry(), nil, NewApprovalManager())).Apply(t.Context(), toolPermissionGateRequest{
		Calls: calls,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ToolUseID != "tool-1" {
		t.Fatalf("calls = %#v, want original call", got)
	}
}
