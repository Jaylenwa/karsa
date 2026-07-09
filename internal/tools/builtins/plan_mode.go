package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

// PlanStartTool enters plan mode.
type PlanStartTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *PlanStartTool) Name() string {
	return "PlanStart"
}

// Description returns a description of the tool.
func (t *PlanStartTool) Description(ctx context.Context) (string, error) {
	return "Use this tool proactively when you're about to start a non-trivial implementation task.\n" +
		"\n" +
		"Getting user sign-off on your approach before writing code prevents wasted effort and ensures alignment.\n" +
		"\n" +
		"## When to Use This Tool\n" +
		"- New Feature Implementation: Adding meaningful new functionality\n" +
		"- Multiple Valid Approaches: The task can be solved in several different ways\n" +
		"- Code Modifications: Changes that affect existing behavior or structure\n" +
		"- Architectural Decisions: The task requires choosing between patterns or technologies\n" +
		"- Multi-File Changes: The task will likely touch more than 2-3 files\n" +
		"- Unclear Requirements: You need to explore before understanding the full scope\n" +
		"- User Preferences Matter: The implementation could reasonably go multiple ways\n" +
		"\n" +
		"## When NOT to Use This Tool\n" +
		"- Single-line or few-line fixes (typos, obvious bugs, small tweaks)\n" +
		"- Adding a single function with clear requirements\n" +
		"- Tasks where the user has given very specific, detailed instructions\n" +
		"- Pure research/exploration tasks\n" +
		"\n" +
		"PlanStart does not require user approval. User approval is requested later when PlanSubmit submits the implementation plan.", nil
}

// Category returns the tool category.
func (t *PlanStartTool) Category() tools.ToolCategory {
	return tools.CategoryCustom
}

// Call enters plan mode.
func (t *PlanStartTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if isIMDrivenRun(opts) {
		return tools.NewToolError(imUnattendedToolError), nil
	}

	reason, _ := input["reason"].(string)
	if reason == "" {
		reason = "User requested plan mode"
	}

	// Get chatID from CallOptions context
	chatID := ""
	if opts != nil && opts.Context != nil {
		if id, ok := opts.Context["chatID"].(string); ok {
			chatID = id
		}
	}
	if chatID == "" {
		return tools.NewToolError("PlanStart requires a chatID in context"), nil
	}

	// Activate plan mode via PlanManager
	planState := agent.GlobalPlanManager.PlanStart(chatID)
	if opts != nil && opts.Context != nil {
		if permCtx, ok := opts.Context["permission_context"].(*types.ToolPermissionContext); ok && permCtx != nil {
			permCtx.PlanModeActive = true
			permCtx.PlanFilePath = planState.PlanFilePath
		}
	}

	// Emit plan_enter stream event
	if opts != nil && opts.StreamCallback != nil {
		opts.StreamCallback(map[string]interface{}{
			"type":           "plan_enter",
			"plan_file_path": planState.PlanFilePath,
			"content":        reason,
		})
	}

	// Build plan mode system prompt
	planPrompt := agent.BuildPlanModeFullPrompt(planState.PlanFilePath, false)

	// Build context modifier: restrict to plan-mode tools + inject plan mode instructions
	contextMod := &agent.AgentContextModifier{
		AllowedTools: []string{
			"Read", "Grep", "Glob",
			"WebSearch", "WebFetch",
			"Write", "Edit", // exposed so the model can write the plan file; normal permissions still apply
			"PlanStart", "PlanSubmit",
			"AskUser", "TodoWrite", "Skill",
		},
		SystemPrompt: planPrompt,
	}

	return &tools.ToolResult{
		Output: map[string]interface{}{
			"status":         "plan_mode_entered",
			"plan_file_path": planState.PlanFilePath,
			"reason":         reason,
		},
		ContextModifier: contextMod,
	}, nil
}

// Schema returns the JSON schema for the tool's input.
func (t *PlanStartTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"reason": map[string]interface{}{
				"type":        "string",
				"description": "Reason for entering plan mode",
			},
		},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *PlanStartTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *PlanStartTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

// PlanSubmitTool submits the finished plan for user approval.
type PlanSubmitTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *PlanSubmitTool) Name() string {
	return "PlanSubmit"
}

// Description returns a description of the tool.
func (t *PlanSubmitTool) Description(ctx context.Context) (string, error) {
	return "Use this tool when you are in plan mode and have finished writing your plan to the plan file and are ready for user approval.\n" +
		"\n" +
		"## How This Tool Works\n" +
		"- You should have already written your plan to the plan file\n" +
		"- This tool does NOT take the plan content as a parameter - it will read the plan from the file\n" +
		"- This tool signals that you're done planning and ready for the user to review and approve\n" +
		"\n" +
		"## When to Use This Tool\n" +
		"Only use when the task requires planning the implementation steps of a task that requires writing code.\n" +
		"\n" +
		"## Before Using This Tool\n" +
		"- If you have unresolved questions about requirements or approach, use AskUser first\n" +
		"- Once your plan is finalized, use THIS tool to request approval\n" +
		"\n" +
		"IMPORTANT: Do NOT use AskUser to ask \"Is this plan okay?\" - that's exactly what THIS tool does.", nil
}

// Category returns the tool category.
func (t *PlanSubmitTool) Category() tools.ToolCategory {
	return tools.CategoryCustom
}

// Call exits plan mode and requests user approval.
func (t *PlanSubmitTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if isIMDrivenRun(opts) {
		return tools.NewToolError(imUnattendedToolError), nil
	}

	// Get chatID from CallOptions context
	chatID := ""
	if opts != nil && opts.Context != nil {
		if id, ok := opts.Context["chatID"].(string); ok {
			chatID = id
		}
	}
	if chatID == "" {
		return tools.NewToolError("PlanSubmit requires a chatID in context"), nil
	}
	if !agent.GlobalPlanManager.IsPlanMode(chatID) {
		return &tools.ToolResult{
			Output: map[string]interface{}{
				"status": "plan_cancelled",
				"reason": "Plan mode is no longer active.",
			},
		}, nil
	}

	// Read plan content from disk via PlanManager
	planContent, err := agent.GlobalPlanManager.ReadPlanContent(chatID)
	if err != nil {
		return tools.NewToolError(fmt.Sprintf("Failed to read plan file: %v", err)), nil
	}

	// Emit plan_approval_request stream event
	planFilePath := agent.GlobalPlanManager.GetPlanFilePath(chatID)
	toolUseID := ""
	if opts != nil && opts.Context != nil {
		if id, ok := opts.Context["toolUseID"].(string); ok {
			toolUseID = id
		}
	}
	if toolUseID == "" {
		toolUseID = fmt.Sprintf("plan-exit-%d", time.Now().UnixNano())
	}

	// Register approval request and wait for user decision
	req := agent.GlobalPlanApprovalManager.Register(chatID, toolUseID, "PlanSubmit", map[string]interface{}{
		"plan_file_path": planFilePath,
		"plan_content":   planContent,
	}, "Plan review: approve or reject the implementation plan", "")

	if opts != nil && opts.StreamCallback != nil {
		opts.StreamCallback(map[string]interface{}{
			"type":           "plan_approval_request",
			"id":             toolUseID,
			"content":        planContent,
			"plan_file_path": planFilePath,
		})
	}

	resp, err := agent.GlobalPlanApprovalManager.Wait(ctx, req)
	if err != nil {
		slog.Warn("PlanSubmit: approval wait error", "error", err)
	}

	if resp != nil && resp.Decision == agent.ApprovalCancel {
		return &tools.ToolResult{
			Output: map[string]interface{}{
				"status":         "plan_cancelled",
				"plan_file_path": planFilePath,
				"reason":         "User cancelled plan mode.",
			},
		}, nil
	}

	if resp == nil || resp.Decision == agent.ApprovalDeny {
		// Restart planning — user rejected the plan
		agent.GlobalPlanManager.PlanStart(chatID)

		reentryPrompt := agent.BuildPlanModeReentryPrompt(planFilePath)
		contextMod := &agent.AgentContextModifier{
			AllowedTools: []string{
				"Read", "Grep", "Glob",
				"WebSearch", "WebFetch",
				"Write", "Edit",
				"PlanStart", "PlanSubmit",
				"AskUser", "TodoWrite", "Skill",
			},
			SystemPrompt: reentryPrompt,
		}

		return &tools.ToolResult{
			Output: map[string]interface{}{
				"status":         "plan_rejected",
				"plan_file_path": planFilePath,
				"reason":         "User rejected the plan. Please revise it and try again.",
			},
			ContextModifier: contextMod,
		}, nil
	}

	// Plan approved — submit the plan mode session
	_, err = agent.GlobalPlanManager.PlanSubmit(chatID)
	if err != nil {
		slog.Warn("PlanSubmit: failed to deactivate plan state", "error", err)
	}

	// Emit plan_exit stream event
	if opts != nil && opts.StreamCallback != nil {
		opts.StreamCallback(map[string]interface{}{
			"type":           "plan_exit",
			"content":        "Plan approved. Switching to execution mode.",
			"plan_file_path": planFilePath,
		})
	}

	return &tools.ToolResult{
		Output: map[string]interface{}{
			"status":         "plan_approved",
			"plan_file_path": planFilePath,
			"plan_content":   planContent,
		},
	}, nil
}

// Schema returns the JSON schema for the tool's input.
func (t *PlanSubmitTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"approved": map[string]interface{}{
				"type":        "boolean",
				"description": "Whether the plan is approved",
			},
		},
		"required": []string{"approved"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *PlanSubmitTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *PlanSubmitTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.AlwaysSafePermissionSpec()
}
