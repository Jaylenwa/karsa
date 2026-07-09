package permission

import "github.com/jaylen/karsa/internal/types"

type modePolicy struct{}

func newModePolicy() modePolicy {
	return modePolicy{}
}

func (p modePolicy) Override(profile types.PermissionProfile) *Decision {
	if profile == types.PermissionProfileFullAccess {
		return allow(reasonFullAccessMode, sourceMode)
	}
	return nil
}

func (p modePolicy) ApprovalRoute(profile types.PermissionProfile, source decisionSource) types.ApprovalRoute {
	if profile != types.PermissionProfileAutoReview {
		return types.RouteManual
	}
	return types.RouteAutoReview
}
