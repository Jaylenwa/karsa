package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/agent/subagent"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

// AgentResult represents the result of an agent execution.
type AgentResult struct {
	ID               string          `json:"id"`
	AgentType        string          `json:"agent_type"`
	Success          bool            `json:"success"`
	Output           string          `json:"output"`
	StructuredOutput json.RawMessage `json:"structured_output,omitempty"`
	Duration         int64           `json:"duration_ms"`
	Error            string          `json:"error,omitempty"`
}

// AgentTool runs a sub-agent to accomplish a task.
// It delegates to the subagent package for lifecycle management,
// tool filtering, recursion guard, and resume support.
type AgentTool struct {
	tools.ToolDefaults
	catalog  *llm.ModelCatalog
	registry tools.Registry
	store    state.StateStore
	dataDir  string
	approval *agent.ApprovalManager
}

type agentParentContext struct {
	CurrentChatID   string
	RootChatID      string
	ParentAgentID   string
	ParentToolUseID string
}

// NewAgentTool creates a new AgentTool with all required infrastructure.
func NewAgentTool(catalog *llm.ModelCatalog, registry tools.Registry, store state.StateStore, dataDir string, approval *agent.ApprovalManager) *AgentTool {
	return &AgentTool{
		catalog:  catalog,
		registry: registry,
		store:    store,
		dataDir:  dataDir,
		approval: approval,
	}
}

// Name returns the unique name of the tool.
func (t *AgentTool) Name() string {
	return "Agent"
}

// Description returns a description of the tool, including available agent types.
func (t *AgentTool) Description(ctx context.Context) (string, error) {
	agents := subagent.AllAgentDefinitions()
	agentLines := make([]string, len(agents))
	for i, a := range agents {
		agentLines[i] = subagent.FormatAgentLine(a)
	}

	return "Launch a new agent to handle complex, multi-step tasks autonomously.\n" +
		"\n" +
		"The Agent tool launches specialized agents (subprocesses) that autonomously handle complex tasks. Each agent type has specific capabilities and tools available to it.\n" +
		"\n" +
		"Available agent types and the tools they have access to:\n" +
		strings.Join(agentLines, "\n") + "\n" +
		"\n" +
		"When using the Agent tool, specify a subagent_type parameter to select which agent type to use. If omitted, the general-purpose agent is used.\n" +
		"\n" +
		"Usage notes:\n" +
		"- Always include a short description (3-5 words) summarizing what the agent will do\n" +
		"- When the agent is done, it will return a single message back to you. The result is not visible to the user. To show the user the result, you should send a text message back to the user with a concise summary of the result.\n" +
		"- To run multiple agents in parallel, launch each one with run_in_background: true. Each launch returns immediately with an agentId instead of waiting. Then, in the SAME turn, collect every result by calling AgentResult with block: true on each agentId — this blocks until that agent finishes and returns its real output. If it times out the agent is still running: keep waiting or stop it with AgentStop, but never invent its output.\n" +
		"- IMPORTANT: after launching background agents whose results you need, you MUST collect them with AgentResult(block: true) before you reply. Do NOT end your turn right after launching — you will not be reminded, and the launch result contains no output. Only once you have collected all results should you summarize them for the user.\n" +
		"- Clearly tell the agent whether you expect it to write code or just to do research (search, file reads, web fetches, etc.), since it is not aware of the user's intent\n" +
		"- If you need a short response, say so (\"report in under 200 words\")\n" +
		"\n" +
		"When NOT to use the Agent tool:\n" +
		"- If you want to read a specific file path, use Read tool instead\n" +
		"- If you are searching for a specific class definition, use Grep tool instead\n" +
		"- If you are searching for code within a specific file, use Read tool instead\n" +
		"- Other tasks that are not related to the agent descriptions above", nil
}

// Category returns the tool category.
func (t *AgentTool) Category() tools.ToolCategory {
	return tools.CategoryCustom
}

// Call runs the sub-agent by delegating to the subagent lifecycle package.
func (t *AgentTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}

	// Parse required prompt
	prompt, ok := input["prompt"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: prompt")
	}
	promptStr, ok := prompt.(string)
	if !ok {
		return nil, fmt.Errorf("parameter 'prompt' must be a string")
	}

	// Parse optional parameters
	description := ""
	if d, ok := input["description"].(string); ok {
		description = d
	}

	agentType := ""
	if at, ok := input["subagent_type"].(string); ok {
		agentType = at
	}

	// Default to the parent session's model so sub-agents run on the model the
	// user selected for this session, not the global catalog default. An explicit
	// model passed in the tool call still overrides.
	model := ""
	if opts.Context != nil {
		if m, ok := opts.Context["model"].(string); ok {
			model = m
		}
	}
	if m, ok := input["model"].(string); ok && m != "" {
		model = m
	}

	runInBackground := false
	if rb, ok := input["run_in_background"].(bool); ok {
		runInBackground = rb
	}

	parentCtx := deriveAgentParentContext(opts.Context)

	parentPermCtx := &types.ToolPermissionContext{
		Profile: types.PermissionProfileDefault,
	}
	if opts.Context != nil {
		if permCtx, ok := opts.Context["permission_context"].(*types.ToolPermissionContext); ok {
			parentPermCtx = permCtx
		}
	}

	// Build RunConfig
	cfg := &subagent.RunConfig{
		Prompt:           promptStr,
		Description:      description,
		AgentType:        agentType,
		Model:            model,
		RunInBackground:  runInBackground,
		ParentChatID:     parentCtx.RootChatID,
		RootChatID:       parentCtx.RootChatID,
		ParentAgentID:    parentCtx.ParentAgentID,
		ParentToolUseID:  parentCtx.ParentToolUseID,
		ParentPermCtx:    parentPermCtx,
		ParentWorkingDir: opts.WorkingDir,
		Catalog:          t.catalog,
		Registry:         t.registry,
		Store:            t.store,
		DataDir:          t.dataDir,
		ApprovalMgr:      t.approval,
	}

	if opts.StreamCallback != nil {
		cfg.OnSpawn = func(agentID, resolvedAgentType, resolvedDescription string) {
			emitAgentSpawnUpdate(opts, t.Name(), agentID, resolvedAgentType, resolvedDescription)
		}
	}

	// Progress callback adapter
	if opts.OnProgress != nil {
		cfg.OnProgress = func(event *subagent.ProgressEvent) {
			evtType := tools.ProgressEventStatus
			if event.Type == "complete" {
				evtType = tools.ProgressEventProgress
			}
			opts.OnProgress(&tools.ProgressEvent{
				Type:    evtType,
				Message: event.Message,
				Percent: event.Percent,
				Data:    event.Data,
			})
		}
	}

	// Execute based on mode
	if runInBackground {
		runResult, err := subagent.RunAsync(ctx, cfg)
		if err != nil {
			return tools.NewToolError(err.Error()), nil
		}

		// For async, return the "launched" result immediately.
		// The caller can use registry.WaitForCompletion(agentID) to get the final result.
		result := AgentResult{
			ID:        runResult.AgentID,
			AgentType: runResult.AgentType,
			Success:   true,
			Duration:  0,
		}
		result.Output = fmt.Sprintf("Agent %s launched in background", runResult.AgentID)

		tr := tools.NewToolResult(result)
		tr.Metadata["agent_id"] = runResult.AgentID
		tr.Metadata["agent_type"] = runResult.AgentType
		if description != "" {
			tr.Metadata["description"] = description
		}
		return tr, nil
	}

	// Synchronous execution
	runResult, err := subagent.Run(ctx, cfg)
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}

	result := AgentResult{
		ID:               runResult.AgentID,
		AgentType:        runResult.AgentType,
		Success:          runResult.Success,
		Output:           runResult.Output,
		StructuredOutput: runResult.StructuredOutput,
		Duration:         runResult.DurationMs,
		Error:            runResult.Error,
	}

	if !runResult.Success && runResult.Error != "" {
		tr := tools.NewToolError(runResult.Error)
		tr.Metadata["agent_id"] = runResult.AgentID
		tr.Metadata["agent_type"] = runResult.AgentType
		if description != "" {
			tr.Metadata["description"] = description
		}
		return tr, nil
	}

	tr := tools.NewToolResult(result)
	tr.Metadata["agent_id"] = runResult.AgentID
	tr.Metadata["agent_type"] = runResult.AgentType
	if description != "" {
		tr.Metadata["description"] = description
	}
	return tr, nil
}

func deriveAgentParentContext(ctx map[string]interface{}) agentParentContext {
	var out agentParentContext
	if ctx == nil {
		return out
	}
	if chatID, ok := ctx["chatID"].(string); ok {
		out.CurrentChatID = chatID
	}
	if rootChatID, ok := ctx["rootChatID"].(string); ok && rootChatID != "" {
		out.RootChatID = rootChatID
	} else {
		out.RootChatID = out.CurrentChatID
	}
	if out.CurrentChatID != "" && out.RootChatID != "" && out.CurrentChatID != out.RootChatID {
		out.ParentAgentID = out.CurrentChatID
	}
	if toolUseID, ok := ctx["toolUseID"].(string); ok {
		out.ParentToolUseID = toolUseID
	}
	return out
}

func emitAgentSpawnUpdate(opts *tools.CallOptions, toolName, agentID, agentType, description string) {
	if opts == nil || opts.StreamCallback == nil || agentID == "" {
		return
	}
	toolUseID, _ := opts.Context["toolUseID"].(string)
	if toolUseID == "" {
		return
	}
	metadata := map[string]interface{}{
		"agent_id":   agentID,
		"agent_type": agentType,
	}
	if description != "" {
		metadata["description"] = description
	}
	opts.StreamCallback(map[string]interface{}{
		"type":        "tool_update",
		"id":          toolUseID,
		"tool_use_id": toolUseID,
		"tool_name":   toolName,
		"metadata":    metadata,
	})
}

// Schema returns the JSON schema for the tool's input.
func (t *AgentTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"prompt": map[string]interface{}{
				"type":        "string",
				"description": "The task for the agent to perform",
			},
			"description": map[string]interface{}{
				"type":        "string",
				"description": "Short (3-5 word) task description",
			},
			"subagent_type": map[string]interface{}{
				"type":        "string",
				"description": "Agent type to launch. Omit for general-purpose.",
				"enum":        agentTypeEnum(),
			},
			"model": map[string]interface{}{
				"type":        "string",
				"description": "Optional model override for this agent",
			},
			"run_in_background": map[string]interface{}{
				"type":        "boolean",
				"description": "Run asynchronously, get notified on completion",
			},
		},
		"required": []string{"prompt"},
	}
	return json.Marshal(schema)
}

// agentTypeEnum returns the list of selectable sub-agent type names, sourced
// from the agent-definition registry (built-in + file-based).
func agentTypeEnum() []string {
	defs := subagent.AllAgentDefinitions()
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		names = append(names, d.AgentType)
	}
	return names
}

// IsConcurrencySafe returns false — agents must run serially.
func (t *AgentTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return false
}

func (t *AgentTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}
