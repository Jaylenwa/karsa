package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jaylen/karsa/internal/agent/subagent"
	"github.com/jaylen/karsa/internal/tools"
)

// MaxAgentWait is the wall-clock cap on how long a sub-agent may be waited on
// across all AgentResult calls. Past this, AgentResult stops encouraging the
// model to keep blocking and forces a decision (stop it, or move on).
const MaxAgentWait = 10 * time.Minute

// ============================================================================
// AgentResult Tool
// ============================================================================

// AgentResultTool retrieves the output of a background sub-agent.
type AgentResultTool struct {
	tools.ToolDefaults
}

var _ tools.Tool = (*AgentResultTool)(nil)

func (t *AgentResultTool) Name() string {
	return "AgentResult"
}

func (t *AgentResultTool) Description(ctx context.Context) (string, error) {
	return "Retrieve the real output of a background sub-agent.\n" +
		"\n" +
		"Use this to collect the result of an agent you launched with the Agent tool using run_in_background: true. The agentId is the id returned when you launched it.\n" +
		"\n" +
		"Parameters:\n" +
		"- agentId (required): The id of the sub-agent to get output from\n" +
		"- block (optional): If true, wait until the agent finishes and return its real output (default: false, which returns the current status without waiting)\n" +
		"- timeout (optional): Max wait time in milliseconds when block is true (default: 30000)\n" +
		"\n" +
		"To collect a background agent's result, call this with block: true — it blocks until the agent reaches a terminal state and returns the actual output. Do this in the same turn you launched the agent, before replying to the user.\n" +
		"\n" +
		"If block times out while the agent is still running, it returns status \"running\" with empty output and a message telling you so. When that happens you MUST act like a human supervisor — never invent or guess the agent's result. Choose one and tell the user which:\n" +
		"- Keep waiting: tell the user it's still running, then call AgentResult again. Prefer a short timeout (e.g. 30000ms) so you can report progress between waits instead of blocking silently for a long time.\n" +
		"- Stop it: tell the user, then call AgentStop with the agentId.\n" +
		"\n" +
		"NEVER claim a still-running agent has finished, and NEVER fabricate its output.", nil
}

func (t *AgentResultTool) Prompt(ctx context.Context) (string, error) {
	return `Collect the real output of a background sub-agent you launched (Agent tool with run_in_background: true).

Parameters:
- agentId: The id of the sub-agent to get output from
- block: If true, wait until it finishes and return its real output (default: false)
- timeout: Max wait time in milliseconds when block is true (default: 30000)

Use block: true to collect a background agent's result in the same turn, before replying to the user.

If it returns status "running" (timed out), the agent is NOT done — never fabricate its output. Either keep waiting (tell the user, then call again with a short timeout) or stop it (tell the user, then call AgentStop with the agentId).`, nil
}

func (t *AgentResultTool) Category() tools.ToolCategory {
	return tools.CategoryTasks
}

func (t *AgentResultTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"agentId": map[string]interface{}{
				"type":        "string",
				"description": "The id of the sub-agent to get output from",
			},
			"block": map[string]interface{}{
				"type":        "boolean",
				"description": "If true, wait for the agent to complete (default: false)",
			},
			"timeout": map[string]interface{}{
				"type":        "integer",
				"description": "Max wait time in milliseconds (default: 30000)",
			},
		},
		"required": []string{"agentId"},
	}
	return json.Marshal(schema)
}

func (t *AgentResultTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *AgentResultTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

func (t *AgentResultTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	agentID, ok := input["agentId"].(string)
	if !ok || agentID == "" {
		return &tools.ToolResult{
			IsError:      true,
			ErrorMessage: "agentId is required",
		}, nil
	}

	block, _ := input["block"].(bool)
	timeout, _ := input["timeout"].(float64)
	if timeout == 0 {
		timeout = 30000 // default
	}

	reg := subagent.GlobalSubAgentRegistry

	var (
		status subagent.SubAgentStatus
		res    *subagent.SubAgentResult
		found  bool
	)
	if block {
		ctx2, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
		defer cancel()
		res, status, found = reg.WaitForCompletion(ctx2, agentID)
	} else {
		status, res, found = reg.Lookup(agentID)
	}

	if !found {
		return &tools.ToolResult{
			IsError:      true,
			ErrorMessage: fmt.Sprintf("no sub-agent with id %q", agentID),
		}, nil
	}

	out := map[string]interface{}{
		"agentId": agentID,
		"status":  string(status),
		"block":   block,
	}

	if status == subagent.StatusRunning || res == nil {
		// Still running (block timed out, or a non-blocking poll of a live agent).
		out["output"] = ""

		// Wall-clock backstop: if the agent has been running past the cap across
		// however many AgentResult calls, stop encouraging the model to keep
		// blocking — force a decision (stop it, or tell the user and move on).
		if startedAt, ok := reg.RunningSince(agentID); ok && time.Since(startedAt) >= MaxAgentWait {
			elapsed := time.Since(startedAt).Round(time.Second)
			out["message"] = fmt.Sprintf(
				"Sub-agent %s has been running for %s — past the %s wait limit. "+
					"STOP blocking: either call AgentStop with this id, or tell the user it's taking too long and move on. "+
					"Do NOT keep calling AgentResult to wait, and do NOT invent its result.",
				agentID, elapsed, MaxAgentWait)
		} else {
			out["message"] = fmt.Sprintf(
				"Sub-agent %s is STILL RUNNING — it has NOT finished and produced NO output yet. "+
					"Do NOT invent or guess its result. Decide: (a) keep waiting — tell the user it's still "+
					"running, then call AgentResult again with a short timeout (e.g. 30000ms) so you can report "+
					"progress; or (b) stop it — tell the user, then call AgentStop with this id.",
				agentID)
		}
		return &tools.ToolResult{Output: out}, nil
	}

	// Terminal: deliver the real result.
	out["output"] = res.Output
	out["isError"] = res.IsError
	if len(res.StructuredOutput) > 0 {
		out["structured_output"] = json.RawMessage(res.StructuredOutput)
	}
	if res.ErrorMessage != "" {
		out["error"] = res.ErrorMessage
	}
	return &tools.ToolResult{Output: out}, nil
}

// ============================================================================
// AgentStop Tool
// ============================================================================

// AgentStopTool aborts a running background sub-agent.
type AgentStopTool struct {
	tools.ToolDefaults
}

var _ tools.Tool = (*AgentStopTool)(nil)

func (t *AgentStopTool) Name() string {
	return "AgentStop"
}

func (t *AgentStopTool) Description(ctx context.Context) (string, error) {
	return "Stop a running background sub-agent by its agentId. The agent's run is cancelled and any concurrent AgentResult(block:true) waiting on it returns immediately. Tell the user before you stop an agent.", nil
}

func (t *AgentStopTool) Prompt(ctx context.Context) (string, error) {
	return `Stop a running background sub-agent (launched via Agent with run_in_background: true).

Parameters:
- agentId: The id of the sub-agent to stop

Use this when you decide not to wait for an agent any longer. Tell the user you're stopping it first.`, nil
}

func (t *AgentStopTool) Category() tools.ToolCategory {
	return tools.CategoryTasks
}

func (t *AgentStopTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"agentId": map[string]interface{}{
				"type":        "string",
				"description": "The id of the sub-agent to stop",
			},
		},
		"required": []string{"agentId"},
	}
	return json.Marshal(schema)
}

func (t *AgentStopTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *AgentStopTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.StateMutationPermissionSpec()
}

func (t *AgentStopTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	agentID, ok := input["agentId"].(string)
	if !ok || agentID == "" {
		return &tools.ToolResult{
			IsError:      true,
			ErrorMessage: "agentId is required",
		}, nil
	}

	if !subagent.GlobalSubAgentRegistry.Abort(agentID, "stopped_by_parent") {
		return tools.NewToolError(fmt.Sprintf("no sub-agent with id %q", agentID)), nil
	}

	return tools.NewToolResult(map[string]interface{}{
		"agentId": agentID,
		"status":  string(subagent.StatusAborted),
	}), nil
}
