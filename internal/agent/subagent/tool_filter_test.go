package subagent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
)

type filterTestTool struct {
	tools.ToolDefaults
	name string
}

func (t filterTestTool) Name() string { return t.name }

func (t filterTestTool) Description(context.Context) (string, error) { return "", nil }

func (t filterTestTool) Category() tools.ToolCategory { return tools.CategoryCustom }

func (t filterTestTool) Call(context.Context, map[string]interface{}, *tools.CallOptions) (*tools.ToolResult, error) {
	return tools.NewToolResult(nil), nil
}

func (t filterTestTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

func (t filterTestTool) IsConcurrencySafe(map[string]interface{}) bool { return true }

func (t filterTestTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.StateMutationPermissionSpec()
}

func TestResolveAgentToolsDisallowsTodoWrite(t *testing.T) {
	available := []tools.Tool{
		filterTestTool{name: "Read"},
		filterTestTool{name: "TodoWrite"},
	}
	def := &AgentDefinition{Tools: []string{"*"}}

	got := ResolveAgentTools(def, available, false)
	names := ToolNames(got)
	if containsToolName(names, "TodoWrite") {
		t.Fatalf("resolved tools = %#v, want TodoWrite filtered", names)
	}
	if !containsToolName(names, "Read") {
		t.Fatalf("resolved tools = %#v, want Read retained", names)
	}
}

func TestAsyncAgentDisallowsTodoWrite(t *testing.T) {
	if asyncAgentAllowed("TodoWrite") {
		t.Fatal("async subagents should not be allowed to call TodoWrite")
	}
}

func containsToolName(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}
