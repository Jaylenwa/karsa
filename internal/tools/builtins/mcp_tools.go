package builtins

import (
	"context"
	"encoding/json"
	"fmt"

	karsamcp "github.com/jaylen/karsa/internal/mcp"
	"github.com/jaylen/karsa/internal/tools"
)

type McpManager interface {
	StartAuth(scope karsamcp.Scope, server string) (karsamcp.AuthResult, error)
	SearchTools(ctx context.Context, scope karsamcp.Scope, query string, maxResults int) (karsamcp.SearchResult, error)
	ListResources(ctx context.Context, scope karsamcp.Scope) ([]karsamcp.ResourceInfo, error)
	ReadResource(ctx context.Context, scope karsamcp.Scope, server, uri string) (karsamcp.ReadResourceResult, error)
	ListPrompts(ctx context.Context, scope karsamcp.Scope) ([]karsamcp.PromptInfo, error)
	RenderPrompt(ctx context.Context, scope karsamcp.Scope, server, name string, args map[string]string) (karsamcp.RenderPromptResult, error)
}

func mcpScopeFromOptions(opts *tools.CallOptions) karsamcp.Scope {
	var scope karsamcp.Scope
	if opts != nil {
		scope.WorkingDir = opts.WorkingDir
		if opts.Context != nil {
			scope.ChatID, _ = opts.Context["chatID"].(string)
			scope.DataDir, _ = opts.Context["dataDir"].(string)
		}
	}
	return scope
}

type McpAuthTool struct {
	tools.ToolDefaults
	manager McpManager
}

var _ tools.Tool = (*McpAuthTool)(nil)

func NewMcpAuthTool(manager McpManager) *McpAuthTool {
	return &McpAuthTool{manager: manager}
}

func (t *McpAuthTool) Name() string { return "McpAuth" }

func (t *McpAuthTool) Description(context.Context) (string, error) {
	return "Start or retry authentication for a configured MCP server.", nil
}

func (t *McpAuthTool) Category() tools.ToolCategory { return tools.CategoryMCP }

func (t *McpAuthTool) Schema(context.Context) (json.RawMessage, error) {
	return json.Marshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"server": map[string]interface{}{"type": "string", "description": "MCP server name"},
		},
		"required": []string{"server"},
	})
}

func (t *McpAuthTool) IsConcurrencySafe(map[string]interface{}) bool { return false }
func (t *McpAuthTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.ToolPermissionSpec{Class: tools.PermissionClassMCP}
}

func (t *McpAuthTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.manager == nil {
		return tools.NewToolError("MCP manager is not configured"), nil
	}
	server, _ := input["server"].(string)
	if server == "" {
		return tools.NewToolError("server is required"), nil
	}
	result, err := t.manager.StartAuth(mcpScopeFromOptions(opts), server)
	if err != nil {
		return nil, err
	}
	return tools.NewToolResult(result), nil
}

type ToolSearchTool struct {
	tools.ToolDefaults
	manager McpManager
}

var _ tools.Tool = (*ToolSearchTool)(nil)

func NewToolSearchTool(manager McpManager) *ToolSearchTool {
	return &ToolSearchTool{manager: manager}
}

func (t *ToolSearchTool) Name() string { return "ToolSearch" }

func (t *ToolSearchTool) Description(context.Context) (string, error) {
	return "Search configured MCP servers for deferred external tools, such as maps, local apps, databases, SaaS APIs, or other integrations. Use this first when a user asks for a capability that may be provided by an MCP server; matched tools are exposed by name so they can be called next.", nil
}

func (t *ToolSearchTool) Category() tools.ToolCategory { return tools.CategoryCustom }

func (t *ToolSearchTool) Schema(context.Context) (json.RawMessage, error) {
	return json.Marshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"query":       map[string]interface{}{"type": "string", "description": "Keywords describing the needed MCP capability, server, or tool. Use select:tool1,tool2 to expose known tool names directly."},
			"max_results": map[string]interface{}{"type": "number", "description": "Maximum number of tools to return"},
		},
		"required": []string{"query"},
	})
}

func (t *ToolSearchTool) IsConcurrencySafe(map[string]interface{}) bool { return true }
func (t *ToolSearchTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

func (t *ToolSearchTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.manager == nil {
		return tools.NewToolError("MCP manager is not configured"), nil
	}
	query, _ := input["query"].(string)
	maxResults := 8
	if raw, ok := input["max_results"].(float64); ok && raw > 0 {
		maxResults = int(raw)
	}
	result, err := t.manager.SearchTools(ctx, mcpScopeFromOptions(opts), query, maxResults)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(result.Tools))
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
	}
	toolResult := tools.NewToolResult(result)
	toolResult.ContextModifier = exposedToolsModifier{tools: names}
	return toolResult, nil
}

type exposedToolsModifier struct {
	tools []string
}

func (m exposedToolsModifier) GetAllowedTools() []string { return nil }
func (m exposedToolsModifier) GetExposedTools() []string { return m.tools }
func (m exposedToolsModifier) GetModel() string          { return "" }
func (m exposedToolsModifier) GetSystemPrompt() string   { return "" }

type ListMcpResourcesTool struct {
	tools.ToolDefaults
	manager McpManager
}

func NewListMcpResourcesTool(manager McpManager) *ListMcpResourcesTool {
	return &ListMcpResourcesTool{manager: manager}
}

func (t *ListMcpResourcesTool) Name() string { return "ListMcpResources" }
func (t *ListMcpResourcesTool) Description(context.Context) (string, error) {
	return "List resources exposed by configured MCP servers.", nil
}
func (t *ListMcpResourcesTool) Category() tools.ToolCategory { return tools.CategoryMCP }
func (t *ListMcpResourcesTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"object","properties":{}}`), nil
}
func (t *ListMcpResourcesTool) IsConcurrencySafe(map[string]interface{}) bool { return true }
func (t *ListMcpResourcesTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}
func (t *ListMcpResourcesTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.manager == nil {
		return tools.NewToolError("MCP manager is not configured"), nil
	}
	resources, err := t.manager.ListResources(ctx, mcpScopeFromOptions(opts))
	if err != nil {
		return nil, err
	}
	return tools.NewToolResult(map[string]interface{}{"resources": resources, "count": len(resources)}), nil
}

type ReadMcpResourceTool struct {
	tools.ToolDefaults
	manager McpManager
}

func NewReadMcpResourceTool(manager McpManager) *ReadMcpResourceTool {
	return &ReadMcpResourceTool{manager: manager}
}

func (t *ReadMcpResourceTool) Name() string { return "ReadMcpResource" }
func (t *ReadMcpResourceTool) Description(context.Context) (string, error) {
	return "Read a resource from a configured MCP server.", nil
}
func (t *ReadMcpResourceTool) Category() tools.ToolCategory { return tools.CategoryMCP }
func (t *ReadMcpResourceTool) Schema(context.Context) (json.RawMessage, error) {
	return json.Marshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"server": map[string]interface{}{"type": "string"},
			"uri":    map[string]interface{}{"type": "string"},
		},
		"required": []string{"server", "uri"},
	})
}
func (t *ReadMcpResourceTool) IsConcurrencySafe(map[string]interface{}) bool { return true }
func (t *ReadMcpResourceTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}
func (t *ReadMcpResourceTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.manager == nil {
		return tools.NewToolError("MCP manager is not configured"), nil
	}
	server, _ := input["server"].(string)
	uri, _ := input["uri"].(string)
	if server == "" || uri == "" {
		return tools.NewToolError("server and uri are required"), nil
	}
	result, err := t.manager.ReadResource(ctx, mcpScopeFromOptions(opts), server, uri)
	if err != nil {
		return nil, err
	}
	return tools.NewToolResult(result), nil
}

type ListMcpPromptsTool struct {
	tools.ToolDefaults
	manager McpManager
}

func NewListMcpPromptsTool(manager McpManager) *ListMcpPromptsTool {
	return &ListMcpPromptsTool{manager: manager}
}

func (t *ListMcpPromptsTool) Name() string { return "ListMcpPrompts" }
func (t *ListMcpPromptsTool) Description(context.Context) (string, error) {
	return "List prompts exposed by configured MCP servers.", nil
}
func (t *ListMcpPromptsTool) Category() tools.ToolCategory { return tools.CategoryMCP }
func (t *ListMcpPromptsTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"object","properties":{}}`), nil
}
func (t *ListMcpPromptsTool) IsConcurrencySafe(map[string]interface{}) bool { return true }
func (t *ListMcpPromptsTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}
func (t *ListMcpPromptsTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.manager == nil {
		return tools.NewToolError("MCP manager is not configured"), nil
	}
	prompts, err := t.manager.ListPrompts(ctx, mcpScopeFromOptions(opts))
	if err != nil {
		return nil, err
	}
	return tools.NewToolResult(map[string]interface{}{"prompts": prompts, "count": len(prompts)}), nil
}

type RenderMcpPromptTool struct {
	tools.ToolDefaults
	manager McpManager
}

func NewRenderMcpPromptTool(manager McpManager) *RenderMcpPromptTool {
	return &RenderMcpPromptTool{manager: manager}
}

func (t *RenderMcpPromptTool) Name() string { return "RenderMcpPrompt" }
func (t *RenderMcpPromptTool) Description(context.Context) (string, error) {
	return "Render a prompt from a configured MCP server.", nil
}
func (t *RenderMcpPromptTool) Category() tools.ToolCategory { return tools.CategoryMCP }
func (t *RenderMcpPromptTool) Schema(context.Context) (json.RawMessage, error) {
	return json.Marshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"server":    map[string]interface{}{"type": "string"},
			"name":      map[string]interface{}{"type": "string"},
			"arguments": map[string]interface{}{"type": "object", "additionalProperties": map[string]interface{}{"type": "string"}},
		},
		"required": []string{"server", "name"},
	})
}
func (t *RenderMcpPromptTool) IsConcurrencySafe(map[string]interface{}) bool { return true }
func (t *RenderMcpPromptTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}
func (t *RenderMcpPromptTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.manager == nil {
		return tools.NewToolError("MCP manager is not configured"), nil
	}
	server, _ := input["server"].(string)
	name, _ := input["name"].(string)
	if server == "" || name == "" {
		return tools.NewToolError("server and name are required"), nil
	}
	args := map[string]string{}
	if raw, ok := input["arguments"].(map[string]interface{}); ok {
		for k, v := range raw {
			args[k] = fmt.Sprintf("%v", v)
		}
	}
	result, err := t.manager.RenderPrompt(ctx, mcpScopeFromOptions(opts), server, name, args)
	if err != nil {
		return nil, err
	}
	return tools.NewToolResult(result), nil
}
