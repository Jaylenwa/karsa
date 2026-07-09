package agent

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"

	permengine "github.com/jaylen/karsa/internal/permission"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

type toolPermissionGate struct {
	executor *toolExecutor
}

type toolPermissionGateRequest struct {
	Calls    []tools.ToolCall
	ChatID   string
	Config   *ToolExecutorConfig
	Callback func(*StreamOutput)
}

func newToolPermissionGate(executor *toolExecutor) toolPermissionGate {
	return toolPermissionGate{executor: executor}
}

func (g toolPermissionGate) Apply(ctx context.Context, req toolPermissionGateRequest) ([]tools.ToolCall, error) {
	deniedIDs := make(map[string]bool)
	g.applyBackgroundGate(ctx, req, deniedIDs)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.Config != nil && g.executor.approval != nil && req.Config.PermCtx != nil {
		if err := g.applyApprovalGate(ctx, req, deniedIDs); err != nil {
			return nil, err
		}
	}
	if len(deniedIDs) == 0 {
		return req.Calls, nil
	}
	filtered := make([]tools.ToolCall, 0, len(req.Calls)-len(deniedIDs))
	for _, call := range req.Calls {
		if !deniedIDs[call.ToolUseID] {
			filtered = append(filtered, call)
		}
	}
	return filtered, nil
}

func (g toolPermissionGate) applyBackgroundGate(ctx context.Context, req toolPermissionGateRequest, deniedIDs map[string]bool) {
	if req.Config == nil || len(req.Config.PendingBackgroundCommands) == 0 {
		return
	}
	acknowledged := batchAcknowledgesBackground(req.Calls, req.Config.PendingBackgroundCommands)
	reason := backgroundMonitorRequiredReason(req.Config.PendingBackgroundCommands)
	for i := range req.Calls {
		if ctx.Err() != nil {
			return
		}
		if backgroundGateAllows(req.Calls[i].Tool, req.Calls[i].Input, req.Config.PendingBackgroundCommands, acknowledged) {
			continue
		}
		deniedIDs[req.Calls[i].ToolUseID] = true
		recordToolAudit("tool_background_monitor_required", req.ChatID, &req.Calls[i], req.Config, &types.PermissionCheckResult{
			Allowed:          false,
			Reason:           reason,
			RequiresApproval: false,
			Source:           "background_supervisor",
		}, "", "", "")
		g.executor.emitDeniedResult(ctx, &req.Calls[i], req.ChatID, reason, req.Config, req.Callback)
	}
}

func (g toolPermissionGate) applyApprovalGate(ctx context.Context, req toolPermissionGateRequest, deniedIDs map[string]bool) error {
	approvalFlow := newToolApprovalFlow(g.executor)
	effectiveScope := effectivePermissionScope(req.Calls, req.ChatID, req.Config)
	for i := range req.Calls {
		if err := ctx.Err(); err != nil {
			return err
		}
		call := &req.Calls[i]
		if deniedIDs[call.ToolUseID] {
			continue
		}
		permCtx := req.Config.PermCtx
		if !permissionScopeEmpty(effectiveScope) {
			permCtx = permCtx.Clone()
			permCtx.Scope = effectiveScope
		}
		permResult, err := checkToolApproval(ctx, call.Tool, call.Input, permCtx, req.Config.WorkingDir)
		if err != nil {
			slog.Warn("tool_executor: permission check error", "tool", call.Tool.Name(), "error", err)
			deniedIDs[call.ToolUseID] = true
			recordToolAudit("tool_permission_error", req.ChatID, call, req.Config, &types.PermissionCheckResult{
				Allowed:          false,
				Reason:           err.Error(),
				RequiresApproval: false,
				Source:           "permission_error",
			}, "", "", "")
			g.executor.emitDeniedResult(ctx, call, req.ChatID, fmt.Sprintf("permission check failed: %v", err), req.Config, req.Callback)
			continue
		}

		approvalResult, err := approvalFlow.Handle(ctx, toolApprovalRequest{
			Call:     call,
			ChatID:   req.ChatID,
			Config:   req.Config,
			Result:   permResult,
			Callback: req.Callback,
		})
		if err != nil {
			return err
		}
		if approvalResult.Denied {
			deniedIDs[call.ToolUseID] = true
		}
	}
	return nil
}

func permissionScopeEmpty(scope types.PermissionScope) bool {
	return len(scope.WorkspaceRoots) == 0 &&
		len(scope.ScratchRoots) == 0 &&
		len(scope.AssetRoots) == 0 &&
		len(scope.ExplicitReadRoots) == 0
}

func effectivePermissionScope(calls []tools.ToolCall, chatID string, cfg *ToolExecutorConfig) types.PermissionScope {
	if cfg == nil || cfg.PermCtx == nil {
		return types.PermissionScope{}
	}
	scope := cfg.PermCtx.Scope.Clone()
	if cfg.PermCtx.PlanModeActive && cfg.PermCtx.PlanFilePath != "" {
		scope.WorkspaceRoots = appendScopeRoot(scope.WorkspaceRoots, filepath.Dir(cfg.PermCtx.PlanFilePath), types.PermissionScopeWorkspace, types.RuleSourceSession)
		return scope
	}
	for i := range calls {
		if calls[i].Tool.Name() == "PlanStart" {
			planState := GlobalPlanManager.GetPlanState(chatID)
			if planState != nil && planState.PlanFilePath != "" {
				scope.WorkspaceRoots = appendScopeRoot(scope.WorkspaceRoots, filepath.Dir(planState.PlanFilePath), types.PermissionScopeWorkspace, types.RuleSourceSession)
				return scope
			}
			break
		}
	}
	return scope
}

func appendScopeRoot(roots []types.PermissionScopeRoot, path string, kind types.PermissionScopeKind, source types.PermissionRuleSource) []types.PermissionScopeRoot {
	if path == "" {
		return roots
	}
	for _, root := range roots {
		if root.Path == path && root.Kind == kind {
			return roots
		}
	}
	return append(roots, types.PermissionScopeRoot{Path: path, Kind: kind, Source: source})
}

// checkToolApproval determines if a tool call requires user approval.
func checkToolApproval(ctx context.Context, tool tools.Tool, input map[string]interface{}, permCtx *types.ToolPermissionContext, workingDir string) (*types.PermissionCheckResult, error) {
	engine := permengine.NewEngine()
	return engine.Evaluate(ctx, permengine.EvaluateRequest{
		Tool:       tool,
		Input:      input,
		Context:    permCtx,
		WorkingDir: workingDir,
	})
}
