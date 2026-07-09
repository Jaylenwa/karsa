package builtins

import (
	"context"
	"testing"

	karsamcp "github.com/jaylen/karsa/internal/mcp"
	"github.com/jaylen/karsa/internal/tools"
)

type fakeMCPManager struct {
	search karsamcp.SearchResult
}

func (m fakeMCPManager) StartAuth(karsamcp.Scope, string) (karsamcp.AuthResult, error) {
	return karsamcp.AuthResult{}, nil
}
func (m fakeMCPManager) SearchTools(context.Context, karsamcp.Scope, string, int) (karsamcp.SearchResult, error) {
	return m.search, nil
}
func (m fakeMCPManager) ListResources(context.Context, karsamcp.Scope) ([]karsamcp.ResourceInfo, error) {
	return nil, nil
}
func (m fakeMCPManager) ReadResource(context.Context, karsamcp.Scope, string, string) (karsamcp.ReadResourceResult, error) {
	return karsamcp.ReadResourceResult{}, nil
}
func (m fakeMCPManager) ListPrompts(context.Context, karsamcp.Scope) ([]karsamcp.PromptInfo, error) {
	return nil, nil
}
func (m fakeMCPManager) RenderPrompt(context.Context, karsamcp.Scope, string, string, map[string]string) (karsamcp.RenderPromptResult, error) {
	return karsamcp.RenderPromptResult{}, nil
}

func TestToolSearchExposesMatchedMCPTools(t *testing.T) {
	tool := NewToolSearchTool(fakeMCPManager{search: karsamcp.SearchResult{
		Tools: []karsamcp.ToolInfo{{Name: "mcp__server__tool"}},
	}})
	result, err := tool.Call(context.Background(), map[string]interface{}{"query": "tool"}, &tools.CallOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.ContextModifier == nil {
		t.Fatal("ContextModifier is nil")
	}
	exposed := result.ContextModifier.GetExposedTools()
	if len(exposed) != 1 || exposed[0] != "mcp__server__tool" {
		t.Fatalf("exposed tools = %#v", exposed)
	}
}
