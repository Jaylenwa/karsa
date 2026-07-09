package subagent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/tools"
)

// submitResultToolName is the fixed name of the structured-output tool.
const submitResultToolName = "submit_result"

// submitResultTool is a per-sub-agent synthetic tool. A structured-output
// agent ends its task by calling it with arguments conforming to the agent's
// OutputSchema. The tool validates the arguments against that schema (giving
// the model a chance to self-correct on failure) and, on success, flags the
// result so the engine terminates the agent loop deterministically.
type submitResultTool struct {
	tools.ToolDefaults
	schema   json.RawMessage
	resolved *jsonschema.Resolved
}

// NewSubmitResultTool compiles the given JSON schema and returns a tool bound
// to it. It returns an error if the schema is invalid, so callers can fall back
// to free-text mode rather than launching a broken agent.
func NewSubmitResultTool(schema json.RawMessage) (*submitResultTool, error) {
	if len(schema) == 0 {
		return nil, fmt.Errorf("submit_result: empty output schema")
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(schema, &s); err != nil {
		return nil, fmt.Errorf("submit_result: parse output schema: %w", err)
	}
	resolved, err := s.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("submit_result: resolve output schema: %w", err)
	}
	return &submitResultTool{schema: schema, resolved: resolved}, nil
}

func (t *submitResultTool) Name() string { return submitResultToolName }

func (t *submitResultTool) Description(ctx context.Context) (string, error) {
	return "Submit your final result. Call this exactly once, when your task is " +
		"complete, with arguments matching the provided schema. This ends your run; " +
		"do not produce your final answer as free-form text.", nil
}

func (t *submitResultTool) Category() tools.ToolCategory { return tools.CategoryCustom }

func (t *submitResultTool) Schema(ctx context.Context) (json.RawMessage, error) {
	return t.schema, nil
}

func (t *submitResultTool) IsConcurrencySafe(input map[string]interface{}) bool { return false }
func (t *submitResultTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

// Call validates the submitted arguments against the schema. On failure it
// returns a tool error describing the violation so the model can retry; on
// success it returns a confirmation carrying the loop-termination signal.
func (t *submitResultTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if input == nil {
		input = map[string]interface{}{}
	}
	if err := t.resolved.Validate(input); err != nil {
		return tools.NewToolError(fmt.Sprintf(
			"submit_result rejected: %v. Fix the arguments to match the schema and call submit_result again.",
			err,
		)), nil
	}

	tr := tools.NewToolResult("Result recorded.")
	tr.Metadata[agent.MetadataKeyAgentFinal] = true
	return tr, nil
}

// submitResultProvider exposes a single submit_result tool to one sub-agent
// engine via EngineConfig.DynamicTools, without touching the global registry.
type submitResultProvider struct {
	tool *submitResultTool
}

// NewSubmitResultProvider builds a DynamicProvider serving a submit_result tool
// bound to the given schema. It returns an error if the schema is invalid.
func NewSubmitResultProvider(schema json.RawMessage) (tools.DynamicProvider, error) {
	tool, err := NewSubmitResultTool(schema)
	if err != nil {
		return nil, err
	}
	return &submitResultProvider{tool: tool}, nil
}

func (p *submitResultProvider) ListTools(ctx context.Context, scope tools.DynamicScope) ([]tools.Tool, error) {
	return []tools.Tool{p.tool}, nil
}

func (p *submitResultProvider) GetTool(ctx context.Context, scope tools.DynamicScope, name string) (tools.Tool, error) {
	if name == submitResultToolName {
		return p.tool, nil
	}
	return nil, tools.ErrToolNotFound
}
