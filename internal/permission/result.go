package permission

import "github.com/jaylen/karsa/internal/types"

type decisionSource string

const (
	sourceDefault           decisionSource = "default"
	sourceExplicitAsk       decisionSource = "explicit_ask_from_policy_or_user"
	sourceMCPDefault        decisionSource = "mcp_default"
	sourceMode              decisionSource = "mode"
	sourceNoRule            decisionSource = "no_rule"
	sourceShellMutation     decisionSource = "shell_mutates_filesystem"
	sourceShellUnknown      decisionSource = "shell_unknown"
	sourceWorkspaceBoundary decisionSource = "workspace_boundary"
)

const (
	reasonAlwaysSafe          = "always_safe"
	reasonBuiltinFileTool     = "builtin_file_tool"
	reasonFullAccessMode      = "full_access_mode"
	reasonMCPRequiresApproval = "mcp_requires_approval"
	reasonNoRuleMatched       = "no_rule_matched"
	reasonReadOnly            = "read_only"
	reasonRequiresApproval    = "requires_approval"
	reasonShellMutation       = "shell_mutates_filesystem"
	reasonShellReadOnly       = "shell_read_only"
	reasonShellUnknown        = "shell_unknown"
)

// Decision is the permission package's internal decision model.
// Convert to types.PermissionCheckResult at package boundaries that still use
// the API transport shape.
type Decision struct {
	Outcome types.PermissionOutcome
	Route   types.ApprovalRoute
	Reason  string
	Source  string
	Details string
}

func (d *Decision) ToCheckResult() *types.PermissionCheckResult {
	if d == nil {
		return nil
	}
	allowed := d.Outcome == types.OutcomeAllow
	requiresApproval := d.Outcome == types.OutcomeAsk
	return &types.PermissionCheckResult{
		Allowed:          allowed,
		Reason:           d.Reason,
		RequiresApproval: requiresApproval,
		Source:           d.Source,
		Details:          d.Details,
		Outcome:          string(d.Outcome),
		ApprovalRoute:    string(d.Route),
	}
}

func allow(reason string, source decisionSource) *Decision {
	return &Decision{
		Outcome: types.OutcomeAllow,
		Route:   types.RouteNone,
		Reason:  reason,
		Source:  string(source),
	}
}

func deny(reason string, source string, details string) *Decision {
	return &Decision{
		Outcome: types.OutcomeDeny,
		Route:   types.RouteNone,
		Reason:  reason,
		Source:  source,
		Details: details,
	}
}

func ask(reason string, source string, route types.ApprovalRoute) *Decision {
	if route == "" {
		route = types.RouteManual
	}
	return &Decision{
		Outcome: types.OutcomeAsk,
		Route:   route,
		Reason:  reason,
		Source:  source,
	}
}

func noRule() *Decision {
	return &Decision{
		Outcome: types.OutcomeDeny,
		Route:   types.RouteNone,
		Reason:  reasonNoRuleMatched,
		Source:  string(sourceNoRule),
	}
}
