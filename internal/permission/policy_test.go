package permission

import (
	"testing"

	"github.com/jaylen/karsa/internal/types"
)

func TestModePolicyOverrideAllowsFullAccess(t *testing.T) {
	result := newModePolicy().Override(types.PermissionProfileFullAccess)
	if result == nil {
		t.Fatal("result is nil")
	}
	check := result.ToCheckResult()
	if !check.Allowed || check.RequiresApproval || check.Reason != reasonFullAccessMode || check.Source != string(sourceMode) {
		t.Fatalf("result = %#v, want full access allow", check)
	}
}

func TestModePolicyApprovalRoute(t *testing.T) {
	policy := newModePolicy()
	if got := policy.ApprovalRoute(types.PermissionProfileDefault, sourceShellMutation); got != types.RouteManual {
		t.Fatalf("default route = %q, want manual", got)
	}
	if got := policy.ApprovalRoute(types.PermissionProfileAutoReview, sourceShellMutation); got != types.RouteAutoReview {
		t.Fatalf("autoReview shell route = %q, want autoReview", got)
	}
	if got := policy.ApprovalRoute(types.PermissionProfileAutoReview, sourceWorkspaceBoundary); got != types.RouteAutoReview {
		t.Fatalf("autoReview workspace boundary route = %q, want autoReview", got)
	}
	for _, source := range []decisionSource{sourceMCPDefault, sourceExplicitAsk, sourceDefault, sourceShellUnknown} {
		if got := policy.ApprovalRoute(types.PermissionProfileAutoReview, source); got != types.RouteAutoReview {
			t.Fatalf("autoReview route for %s = %q, want autoReview", source, got)
		}
	}
}
