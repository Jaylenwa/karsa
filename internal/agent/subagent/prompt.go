package subagent

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jaylen/karsa/internal/skills"
)

// BuildSystemPrompt constructs the system prompt for a sub-agent.
func BuildSystemPrompt(ctx context.Context, def *AgentDefinition, workingDir string, additionalContext []string) (string, error) {
	basePrompt, err := def.SystemPromptFunc(ctx, &SystemPromptOpts{
		WorkingDir: workingDir,
	})
	if err != nil {
		return "", fmt.Errorf("agent system prompt func: %w", err)
	}

	var sections []string
	sections = append(sections, basePrompt)

	// Inject available skills list so the sub-agent knows which skills exist
	// and their correct names (e.g. "weather-1.0.0" not "weather").
	skillRegistry := skills.GetGlobalRegistry()
	commands := skillRegistry.GetAll()
	var skillDescs []string
	for _, cmd := range commands {
		if cmd.Prompt == nil || cmd.Prompt.Name == "" {
			continue
		}
		if skillRegistry.IsDisabled(cmd.Prompt.Name) {
			continue
		}
		skillDescs = append(skillDescs, fmt.Sprintf("- %s: %s", cmd.Prompt.Name, cmd.Prompt.Description))
	}
	if len(skillDescs) > 0 {
		// GetAll iterates a map, so the order is non-deterministic. Sort by the
		// rendered "- name: desc" line (name-prefixed) to keep the system prompt
		// byte-stable across spawns, which is a precondition for prompt caching.
		sort.Strings(skillDescs)
		sections = append(sections, "## Available Skills\n"+strings.Join(skillDescs, "\n"))
	}

	// Structured-output mode: instruct the agent to return its final answer by
	// calling submit_result with schema-conforming arguments, not as free text.
	if len(def.OutputSchema) > 0 {
		sections = append(sections, "## Structured Output (REQUIRED)\n"+
			"When your task is complete, you MUST call the `submit_result` tool exactly once "+
			"with your final answer. Its arguments must conform to this JSON schema:\n\n"+
			"```json\n"+string(def.OutputSchema)+"\n```\n\n"+
			"Do NOT write your final answer as free-form text — only `submit_result` is read by the caller. "+
			"If `submit_result` reports a validation error, fix the arguments and call it again.")
	}

	if workingDir != "" {
		sections = append(sections, fmt.Sprintf("Working directory: %s", workingDir))
	}

	for _, ctx := range additionalContext {
		if ctx != "" {
			sections = append(sections, ctx)
		}
	}

	return strings.Join(sections, "\n\n"), nil
}

// FormatAgentLine formats one agent line for the tool description:
// "- type: whenToUse (Tools: ...)"
func FormatAgentLine(def *AgentDefinition) string {
	toolsDesc := formatToolsDescription(def)
	return fmt.Sprintf("- %s: %s (Tools: %s)", def.AgentType, def.WhenToUse, toolsDesc)
}

func formatToolsDescription(def *AgentDefinition) string {
	hasAllowlist := len(def.Tools) > 0
	hasDenylist := len(def.DisallowedTools) > 0

	if hasAllowlist && hasDenylist {
		denySet := make(map[string]bool, len(def.DisallowedTools))
		for _, d := range def.DisallowedTools {
			denySet[d] = true
		}
		var effective []string
		for _, t := range def.Tools {
			if !denySet[t] {
				effective = append(effective, t)
			}
		}
		if len(effective) == 0 {
			return "None"
		}
		return strings.Join(effective, ", ")
	} else if hasAllowlist {
		if isWildcard(def.Tools) {
			return "All tools"
		}
		return strings.Join(def.Tools, ", ")
	} else if hasDenylist {
		return fmt.Sprintf("All tools except %s", strings.Join(def.DisallowedTools, ", "))
	}
	return "All tools"
}
