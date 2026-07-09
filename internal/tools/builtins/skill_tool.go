package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/skills"
	"github.com/jaylen/karsa/internal/tools"
)

// SkillTool executes registered skills via the global skills registry.
type SkillTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *SkillTool) Name() string {
	return "Skill"
}

// Description returns a description of the tool.
func (t *SkillTool) Description(ctx context.Context) (string, error) {
	return "Execute a skill within the main conversation.\n" +
		"\n" +
		"When users ask you to perform tasks, check if any of the available skills match. Skills provide specialized capabilities and domain knowledge.\n" +
		"\n" +
		"When users reference a \"slash command\" or \"/<something>\" (e.g., \"/commit\", \"/review-pr\"), they are referring to a skill. Use this tool to invoke it.\n" +
		"\n" +
		"How to invoke:\n" +
		"- Use this tool with the skill name and optional arguments\n" +
		"- Examples:\n" +
		"  - skill: \"pdf\" - invoke the pdf skill\n" +
		"  - skill: \"commit\", args: \"-m 'Fix bug'\" - invoke with arguments\n" +
		"  - skill: \"review-pr\", args: \"123\" - invoke with arguments\n" +
		"\n" +
		"Important:\n" +
		"- Available skills are listed in system-reminder messages in the conversation\n" +
		"- When a skill matches the user's request, this is a BLOCKING REQUIREMENT: invoke the relevant Skill tool BEFORE generating any other response about the task\n" +
		"- NEVER mention a skill without actually calling this tool\n" +
		"- Do not invoke a skill that is already running\n" +
		"- Do not use this tool for built-in CLI commands (like /help, /clear, etc.)", nil
}

// Category returns the tool category.
func (t *SkillTool) Category() tools.ToolCategory {
	return tools.CategoryCustom
}

// Call executes a skill.
func (t *SkillTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	skillName, ok := input["skill"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: skill")
	}
	skillNameStr, ok := skillName.(string)
	if !ok {
		return nil, fmt.Errorf("parameter 'skill' must be a string")
	}

	// Get skill from global registry
	registry := skills.GetGlobalRegistry()
	cmd, ok := registry.Get(skillNameStr)
	if !ok {
		return tools.NewToolError(fmt.Sprintf("Skill not found: %s", skillNameStr)), nil
	}
	if registry.IsDisabled(skillNameStr) {
		return tools.NewToolError(fmt.Sprintf("Skill is disabled: %s", skillNameStr)), nil
	}

	// Get args if provided
	var argsStr string
	if args, ok := input["args"].(map[string]interface{}); ok {
		// Convert args map to string format for the skill
		if inputStr, ok := args["input"].(string); ok {
			argsStr = inputStr
		}
	}

	if opts != nil && opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: fmt.Sprintf("Executing skill: %s", skillNameStr), Percent: 10})
	}

	// Execute skill based on its type
	if cmd.Prompt != nil && cmd.Prompt.GetPromptForCommand != nil {
		// Bundled skill with GetPromptForCommand
		contentBlocks, err := cmd.Prompt.GetPromptForCommand(argsStr, nil)
		if err != nil {
			return tools.NewToolError(fmt.Sprintf("Skill error: %v", err)), nil
		}

		// Convert content blocks to text
		var sb strings.Builder
		for _, block := range contentBlocks {
			if block.Type == "text" {
				sb.WriteString(block.Text)
				sb.WriteString("\n")
			}
		}

		// Build injected message with the skill's expanded prompt
		injectedMsg := &tools.InjectedMessage{
			Type:    "user",
			Content: sb.String(),
			IsMeta:  true, // Mark as meta so it can be hidden in UI if needed
		}

		// Build result for Output field
		result := map[string]interface{}{
			"success": true,
			"skill":   skillNameStr,
			"status":  "inline",
		}

		// Build context modifier if skill has restrictions
		var contextMod tools.ContextModifier
		if len(cmd.Prompt.AllowedTools) > 0 || cmd.Prompt.Model != "" {
			contextMod = &agent.AgentContextModifier{
				AllowedTools: cmd.Prompt.AllowedTools,
				Model:        cmd.Prompt.Model,
			}
		}

		return &tools.ToolResult{
			Output:           result,
			InjectedMessages: []*tools.InjectedMessage{injectedMsg},
			ContextModifier:  contextMod,
		}, nil
	}

	// No handler available
	return tools.NewToolError(fmt.Sprintf("Skill %s has no executable handler", skillNameStr)), nil
}

// Schema returns the JSON schema for the tool's input.
func (t *SkillTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"skill": map[string]interface{}{
				"type":        "string",
				"description": "The name of the skill to execute (e.g., 'simplify', 'review', 'explain')",
			},
			"args": map[string]interface{}{
				"type":        "object",
				"description": "Arguments to pass to the skill",
				"properties": map[string]interface{}{
					"input": map[string]interface{}{
						"type":        "string",
						"description": "The input argument for the skill",
					},
				},
			},
		},
		"required": []string{"skill"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *SkillTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *SkillTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}
