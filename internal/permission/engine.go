package permission

import (
	"context"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

// Engine evaluates whether a tool call is allowed, denied, or needs approval.
//
// This package owns permission decision ordering.
type Engine struct {
	policy    modePolicy
	workspace workspaceBoundary
}

// EvaluateRequest contains all inputs needed to decide a tool call.
type EvaluateRequest struct {
	Tool       tools.Tool
	Input      map[string]interface{}
	Context    *types.ToolPermissionContext
	WorkingDir string
}

// NewEngine creates a permission engine.
func NewEngine() *Engine {
	return &Engine{
		policy:    newModePolicy(),
		workspace: newWorkspaceBoundary(),
	}
}

// Evaluate determines if a tool call requires approval.
//
// Decision order:
//  1. Explicit deny rules
//  2. FullAccess profile override
//  3. Workspace boundary checks
//  4. Explicit allow/ask rules
//  5. Tool capability classification
//  6. Profile-specific approval route
func (e *Engine) Evaluate(ctx context.Context, req EvaluateRequest) (*types.PermissionCheckResult, error) {
	decision, err := e.EvaluateDecision(ctx, req)
	if err != nil {
		return nil, err
	}
	return decision.ToCheckResult(), nil
}

func (e *Engine) EvaluateDecision(ctx context.Context, req EvaluateRequest) (*Decision, error) {
	profile := types.PermissionProfileDefault
	if req.Context != nil {
		profile = types.NormalizePermissionProfile(req.Context.Profile)
	}
	spec := permissionSpec(req.Tool, req.Input, req.WorkingDir)

	denyResult, err := e.checkDenyRules(ctx, req, spec)
	if err != nil {
		return nil, err
	}
	if denyResult != nil {
		return denyResult, nil
	}

	if result := e.policy.Override(profile); result != nil {
		return result, nil
	}

	if result := e.workspace.Evaluate(profile, req, spec); result != nil {
		return result, nil
	}

	result, err := e.checkExplicitRules(ctx, req, spec)
	if err != nil {
		return nil, err
	}
	if result.Source != string(sourceNoRule) {
		return result, nil
	}

	return decideByClass(profile, spec, func(source decisionSource) types.ApprovalRoute {
		return e.policy.ApprovalRoute(profile, source)
	}), nil
}

func (e *Engine) checkDenyRules(ctx context.Context, req EvaluateRequest, spec tools.ToolPermissionSpec) (*Decision, error) {
	if req.Context == nil {
		return nil, nil
	}
	checker := newRuleChecker(req.Context)
	matcher := func(pattern string, input map[string]interface{}) bool {
		return spec.Rule.Matches(pattern)
	}
	result, err := checker.Check(ctx, req.Tool.Name(), matcher, req.Input)
	if err != nil {
		return nil, err
	}
	if result.Outcome == types.OutcomeDeny && result.Source != string(sourceNoRule) {
		return result, nil
	}
	return nil, nil
}

// checkExplicitRules checks allow/deny/ask rules from settings and session.
func (e *Engine) checkExplicitRules(ctx context.Context, req EvaluateRequest, spec tools.ToolPermissionSpec) (*Decision, error) {
	checker := newRuleChecker(req.Context)
	matcher := func(pattern string, input map[string]interface{}) bool {
		return spec.Rule.Matches(pattern)
	}
	return checker.Check(ctx, req.Tool.Name(), matcher, req.Input)
}
