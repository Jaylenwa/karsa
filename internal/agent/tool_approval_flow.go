package agent

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

type toolApprovalFlow struct {
	executor *toolExecutor
}

type approvalActor interface {
	Approve(ctx context.Context, req toolApprovalRequest) (approvalActorResult, error)
}

type approvalActorResult struct {
	Decision ApprovalDecision
	Reason   string
}

type toolApprovalRequest struct {
	Call     *tools.ToolCall
	ChatID   string
	Config   *ToolExecutorConfig
	Result   *types.PermissionCheckResult
	Callback func(*StreamOutput)
}

type toolApprovalFlowResult struct {
	Denied bool
}

func newToolApprovalFlow(executor *toolExecutor) toolApprovalFlow {
	return toolApprovalFlow{executor: executor}
}

func (f toolApprovalFlow) Handle(ctx context.Context, req toolApprovalRequest) (toolApprovalFlowResult, error) {
	if req.Result == nil {
		return toolApprovalFlowResult{}, nil
	}

	if req.Result.Outcome == string(types.OutcomeDeny) || (!req.Result.Allowed && !req.Result.RequiresApproval) {
		slog.Info("tool_executor: tool denied", "tool", req.Call.Tool.Name(), "reason", req.Result.Reason)
		recordToolAudit("tool_permission_denied", req.ChatID, req.Call, req.Config, req.Result, "", "", "")
		f.executor.emitDeniedResult(ctx, req.Call, req.ChatID, req.Result.Reason, req.Config, req.Callback)
		return toolApprovalFlowResult{Denied: true}, nil
	}

	if req.Result.RequiresApproval {
		return f.handleApprovalRequired(ctx, req, f.actorFor(req))
	}

	if req.Result.Allowed {
		recordToolAudit("tool_permission_auto_allowed", req.ChatID, req.Call, req.Config, req.Result, "allow", "", "")
	}
	return toolApprovalFlowResult{}, nil
}

func (f toolApprovalFlow) actorFor(req toolApprovalRequest) approvalActor {
	if req.Config != nil && req.Config.IsSubAgent {
		return subAgentApprovalActor{}
	}
	if req.Result != nil && req.Result.ApprovalRoute == string(types.RouteAutoReview) {
		reviewer := f.executor.approvalReviewer()
		if req.Config != nil && req.Config.Reviewer != nil {
			reviewer = req.Config.Reviewer
		}
		return autoReviewApprovalActor{reviewer: reviewer}
	}
	return manualApprovalActor{manager: f.executor.approval}
}

func (f toolApprovalFlow) handleApprovalRequired(ctx context.Context, req toolApprovalRequest, actor approvalActor) (toolApprovalFlowResult, error) {
	result, err := actor.Approve(ctx, req)
	if err != nil {
		return toolApprovalFlowResult{}, err
	}
	if result.Decision == ApprovalDeny {
		slog.Info("tool_executor: approval denied", "tool", req.Call.Tool.Name(), "chatID", req.ChatID)
		reason := result.Reason
		if reason == "" {
			reason = "user denied approval"
		}
		f.executor.emitDeniedResult(ctx, req.Call, req.ChatID, reason, req.Config, req.Callback)
		return toolApprovalFlowResult{Denied: true}, nil
	}
	return toolApprovalFlowResult{}, nil
}

type subAgentApprovalActor struct{}

func (a subAgentApprovalActor) Approve(ctx context.Context, req toolApprovalRequest) (approvalActorResult, error) {
	slog.Debug("tool_executor: sub-agent auto-approving tool", "tool", req.Call.Tool.Name(), "chatID", req.ChatID)
	recordToolAudit("tool_permission_auto_allowed", req.ChatID, req.Call, req.Config, req.Result, "allow_subagent", "", "")
	return approvalActorResult{Decision: ApprovalAllow}, nil
}

type manualApprovalActor struct {
	manager *ApprovalManager
}

type autoReviewApprovalActor struct {
	reviewer toolApprovalReviewer
}

// autoReviewApprovalActor delegates eligible approval prompts to the configured
// reviewer. Missing reviewers, invalid responses, and reviewer errors fail the
// automatic review and deny the tool call without opening a manual prompt.
func (a autoReviewApprovalActor) Approve(ctx context.Context, req toolApprovalRequest) (approvalActorResult, error) {
	if !autoReviewMayAct(req.Result) {
		return approvalActorResult{Decision: ApprovalDeny, Reason: "auto-review route unavailable"}, nil
	}
	if a.reviewer != nil {
		emitAutoReviewUpdate(req, "reviewing", req.Result.Reason)
		result, err := a.reviewer.Review(ctx, reviewRequestFromApproval(req))
		if err == nil {
			switch result.Decision {
			case autoReviewDecisionAllow:
				emitAutoReviewUpdate(req, "allowed", result.Reason)
				recordToolAudit("tool_permission_auto_review_allowed", req.ChatID, req.Call, req.Config, req.Result, "allow_auto_review", "", autoReviewAuditDetails(result))
				return approvalActorResult{Decision: ApprovalAllow}, nil
			case autoReviewDecisionDeny:
				emitAutoReviewUpdate(req, "denied", result.Reason)
				recordToolAudit("tool_permission_auto_review_denied", req.ChatID, req.Call, req.Config, req.Result, "deny_auto_review", "", autoReviewAuditDetails(result))
				return approvalActorResult{Decision: ApprovalDeny, Reason: autoReviewDeniedReason(result.Reason)}, nil
			default:
				emitAutoReviewUpdate(req, "failed", result.Reason)
				recordToolAudit("tool_permission_auto_review_failed", req.ChatID, req.Call, req.Config, req.Result, "deny_auto_review_failed", "", autoReviewAuditDetails(result))
				return approvalActorResult{Decision: ApprovalDeny, Reason: autoReviewFailedReason(result.Reason)}, nil
			}
		} else {
			emitAutoReviewUpdate(req, "failed", err.Error())
			recordToolAudit("tool_permission_auto_review_failed", req.ChatID, req.Call, req.Config, req.Result, "deny_auto_review_failed", "", err.Error())
			return approvalActorResult{Decision: ApprovalDeny, Reason: autoReviewFailedReason(err.Error())}, nil
		}
	}
	reason := "reviewer unavailable"
	emitAutoReviewUpdate(req, "failed", reason)
	recordToolAudit("tool_permission_auto_review_failed", req.ChatID, req.Call, req.Config, req.Result, "deny_auto_review_failed", "", reason)
	return approvalActorResult{Decision: ApprovalDeny, Reason: autoReviewFailedReason(reason)}, nil
}

func autoReviewDeniedReason(reason string) string {
	if reason == "" {
		return "auto-review denied approval"
	}
	return "auto-review denied approval: " + reason
}

func autoReviewFailedReason(reason string) string {
	if reason == "" {
		return "auto-review failed; tool was not executed"
	}
	return "auto-review failed; tool was not executed: " + reason
}

func autoReviewAuditDetails(result autoReviewResult) map[string]interface{} {
	return map[string]interface{}{
		"reason":   result.Reason,
		"metadata": result.Metadata,
	}
}

func emitAutoReviewUpdate(req toolApprovalRequest, status, reason string) {
	if req.Callback == nil || req.Call == nil {
		return
	}
	req.Callback(&StreamOutput{
		Type:             StreamOutputAutoReviewUpdate,
		ID:               req.Call.ToolUseID,
		ToolName:         req.Call.Tool.Name(),
		ToolArgs:         req.Call.Input,
		Content:          reason,
		PermissionSource: permissionSource(req.Result),
		AutoReviewStatus: status,
	})
}

func permissionSource(result *types.PermissionCheckResult) string {
	if result == nil {
		return ""
	}
	return result.Source
}

func autoReviewMayAct(result *types.PermissionCheckResult) bool {
	if result == nil {
		return false
	}
	if result.ApprovalRoute != string(types.RouteAutoReview) {
		return false
	}
	return true
}

func (a manualApprovalActor) Approve(ctx context.Context, req toolApprovalRequest) (approvalActorResult, error) {
	slog.Info("tool_executor: requesting approval", "tool", req.Call.Tool.Name(), "reason", req.Result.Reason, "chatID", req.ChatID)
	rulePattern := rulePatternForApproval(req.Call, approvalWorkingDir(req.Config))
	displayPattern := approvalDisplayPattern(req.Call.Tool.Name(), rulePattern)
	if req.Callback != nil {
		req.Callback(&StreamOutput{
			Type:             StreamOutputApprovalRequest,
			ID:               req.Call.ToolUseID,
			ToolName:         req.Call.Tool.Name(),
			ToolArgs:         req.Call.Input,
			Content:          req.Result.Reason,
			RulePattern:      displayPattern,
			PermissionSource: req.Result.Source,
		})
	}
	recordToolAudit("tool_permission_approval_requested", req.ChatID, req.Call, req.Config, req.Result, "", rulePattern, "")

	approvalReq := a.manager.RegisterWithSource(req.ChatID, req.Call.ToolUseID, req.Call.Tool.Name(), req.Call.Input, req.Result.Reason, rulePattern, req.Result.Source)
	resp, err := a.manager.Wait(ctx, approvalReq)
	if err != nil {
		slog.Warn("tool_executor: approval wait error", "tool", req.Call.Tool.Name(), "error", err)
		recordToolAudit("tool_permission_approval_wait_error", req.ChatID, req.Call, req.Config, req.Result, "deny", rulePattern, err.Error())
	}
	if err := ctx.Err(); err != nil {
		return approvalActorResult{}, err
	}

	if resp == nil || resp.Decision == ApprovalDeny {
		return approvalActorResult{Decision: ApprovalDeny}, nil
	}

	slog.Info("tool_executor: approval granted", "tool", req.Call.Tool.Name(), "decision", string(resp.Decision), "chatID", req.ChatID)
	return approvalActorResult{Decision: resp.Decision}, nil
}

func approvalDisplayPattern(toolName, rulePattern string) string {
	if rulePattern == "" {
		return ""
	}
	return fmt.Sprintf("%s(%s)", toolName, rulePattern)
}

func approvalWorkingDir(cfg *ToolExecutorConfig) string {
	if cfg == nil {
		return ""
	}
	return cfg.WorkingDir
}
