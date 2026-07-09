package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jaylen/karsa/internal/tools"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type Tool struct {
	tools.ToolDefaults
	manager *Manager
	runtime *SessionRuntime
	scope   Scope
	entry   *toolEntry
}

var _ tools.Tool = (*Tool)(nil)

func (t *Tool) Name() string {
	return t.entry.Info.Name
}

func (t *Tool) Description(context.Context) (string, error) {
	desc := t.entry.Info.Description
	if desc == "" {
		desc = fmt.Sprintf("MCP tool %s from server %s", t.entry.OriginalName, t.entry.ServerName)
	}
	return desc, nil
}

func (t *Tool) Category() tools.ToolCategory {
	return tools.CategoryMCP
}

func (t *Tool) Schema(context.Context) (json.RawMessage, error) {
	if len(t.entry.Schema) == 0 {
		return json.RawMessage(`{"type":"object","properties":{}}`), nil
	}
	return t.entry.Schema, nil
}

func (t *Tool) IsConcurrencySafe(map[string]interface{}) bool {
	return false
}

func (t *Tool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	class := tools.PermissionClassMCP
	if t.entry.ReadOnly {
		class = tools.PermissionClassReadOnly
	}
	return tools.ToolPermissionSpec{
		Class: class,
		Rule: tools.ToolRuleSpec{
			Content:          t.Name(),
			SuggestedPattern: t.Name(),
			Matcher: func(pattern string) bool {
				return pattern == t.Name() || pattern == t.entry.OriginalName
			},
		},
	}
}

func (t *Tool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	scope := t.scope
	if opts != nil {
		if opts.Context != nil {
			if chatID, _ := opts.Context["chatID"].(string); chatID != "" {
				scope.ChatID = chatID
			}
			if dataDir, _ := opts.Context["dataDir"].(string); dataDir != "" {
				scope.DataDir = dataDir
			}
		}
		if opts.WorkingDir != "" {
			scope.WorkingDir = opts.WorkingDir
		}
	}
	result, err := t.runtime.callTool(ctx, scope, t.Name(), input)
	if err != nil {
		return nil, err
	}
	return convertToolResult(scope, t.entry, result)
}

func convertToolResult(scope Scope, entry *toolEntry, result *sdk.CallToolResult) (*tools.ToolResult, error) {
	if result == nil {
		return tools.NewToolResult(""), nil
	}
	texts := make([]string, 0, len(result.Content))
	artifacts := make([]map[string]interface{}, 0)
	for i, content := range result.Content {
		switch c := content.(type) {
		case *sdk.TextContent:
			texts = append(texts, c.Text)
		case *sdk.ImageContent:
			path, err := writeArtifact(scope.DataDir, scope.ChatID, entry.ServerName, fmt.Sprintf("%s_image_%d", entry.OriginalName, i), extensionFromMIME(c.MIMEType), c.Data)
			if err != nil {
				return nil, err
			}
			artifacts = append(artifacts, map[string]interface{}{"type": "image", "mimeType": c.MIMEType, "path": path, "bytes": len(c.Data)})
			texts = append(texts, fmt.Sprintf("[image %s saved to %s]", c.MIMEType, path))
		case *sdk.AudioContent:
			path, err := writeArtifact(scope.DataDir, scope.ChatID, entry.ServerName, fmt.Sprintf("%s_audio_%d", entry.OriginalName, i), extensionFromMIME(c.MIMEType), c.Data)
			if err != nil {
				return nil, err
			}
			artifacts = append(artifacts, map[string]interface{}{"type": "audio", "mimeType": c.MIMEType, "path": path, "bytes": len(c.Data)})
			texts = append(texts, fmt.Sprintf("[audio %s saved to %s]", c.MIMEType, path))
		case *sdk.ResourceLink:
			texts = append(texts, fmt.Sprintf("[resource %s %s]", c.Name, c.URI))
			artifacts = append(artifacts, map[string]interface{}{"type": "resource_link", "uri": c.URI, "name": c.Name, "mimeType": c.MIMEType})
		case *sdk.EmbeddedResource:
			if c.Resource == nil {
				texts = append(texts, "[embedded resource]")
				continue
			}
			if c.Resource.Text != "" {
				texts = append(texts, c.Resource.Text)
				continue
			}
			path, err := writeArtifact(scope.DataDir, scope.ChatID, entry.ServerName, fmt.Sprintf("%s_resource_%d", entry.OriginalName, i), extensionFromMIME(c.Resource.MIMEType), c.Resource.Blob)
			if err != nil {
				return nil, err
			}
			artifacts = append(artifacts, map[string]interface{}{"type": "resource", "uri": c.Resource.URI, "mimeType": c.Resource.MIMEType, "path": path, "bytes": len(c.Resource.Blob)})
			texts = append(texts, fmt.Sprintf("[resource %s saved to %s]", c.Resource.URI, path))
		default:
			data, err := json.Marshal(content)
			if err != nil {
				texts = append(texts, fmt.Sprintf("%v", content))
			} else {
				texts = append(texts, string(data))
			}
		}
	}
	output := strings.Join(texts, "\n")
	toolResult := tools.NewToolResult(output)
	toolResult.IsError = result.IsError
	if result.IsError {
		toolResult.ErrorMessage = output
	}
	toolResult.Metadata["mcp"] = map[string]interface{}{
		"server":       entry.ServerName,
		"tool":         entry.OriginalName,
		"safeToolName": entry.Info.Name,
	}
	if result.StructuredContent != nil {
		toolResult.Metadata["structuredContent"] = result.StructuredContent
	}
	if len(artifacts) > 0 {
		toolResult.Metadata["artifacts"] = artifacts
	}
	return toolResult, nil
}
