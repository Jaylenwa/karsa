package subagent

import (
	"github.com/jaylen/karsa/internal/tools"
)

// AllAgentDisallowedTools are globally prohibited for every sub-agent.
// These tools affect the parent's orchestration state and should never
// be delegated to a child process.
var AllAgentDisallowedTools = map[string]bool{
	"PlanStart":  true,
	"PlanSubmit": true,
	"TodoWrite":  true,
}

// ResolveAgentTools builds the filtered tool pool for a sub-agent.
//
// Order of operations:
//  1. Start from availableTools (the parent's full tool registry)
//  2. Remove AllAgentDisallowedTools
//  3. If isAsync, keep only AsyncAgentAllowedTools (more restrictive)
//  4. Remove definition.DisallowedTools
//  5. If definition.Tools != ["*"], keep only those explicitly listed
//  6. Return the filtered tool list
func ResolveAgentTools(
	def *AgentDefinition,
	availableTools []tools.Tool,
	isAsync bool,
) []tools.Tool {
	filtered := make([]tools.Tool, 0, len(availableTools))

	for _, t := range availableTools {
		name := t.Name()

		// Step 2: global deny list
		if AllAgentDisallowedTools[name] {
			continue
		}

		// Step 3: async restriction
		if isAsync && !asyncAgentAllowed(name) {
			continue
		}

		// Step 4: definition deny list
		if isInDenylist(name, def.DisallowedTools) {
			continue
		}

		// Step 5: definition allow list (["*"] = all)
		if !isWildcard(def.Tools) && !isInAllowlist(name, def.Tools) {
			continue
		}

		filtered = append(filtered, t)
	}

	return filtered
}

// asyncAgentAllowed checks whether a tool is allowed for async sub-agents.
// Async agents run in background goroutines and have a more restricted
// tool set because they can't interact with the user terminal.
func asyncAgentAllowed(name string) bool {
	allowed := map[string]bool{
		"Read": true, "Glob": true, "Grep": true, "Bash": true,
		"Write": true, "Edit": true, "WebSearch": true, "WebFetch": true,
		"Agent": true, "Skill": true,
		"AgentResult": true, "AgentStop": true,
		"CronCreate": true, "CronDelete": true,
		"CronList":         true,
		"SendAgentMessage": true,
		"AskUser":          true,
	}
	return allowed[name]
}

func isWildcard(toolList []string) bool {
	if len(toolList) == 1 && toolList[0] == "*" {
		return true
	}
	return false
}

func isInDenylist(name string, denylist []string) bool {
	for _, d := range denylist {
		if d == name {
			return true
		}
	}
	return false
}

func isInAllowlist(name string, allowlist []string) bool {
	for _, a := range allowlist {
		if a == name {
			return true
		}
	}
	return false
}

// ToolNames extracts just the names from a tool slice.
func ToolNames(toolList []tools.Tool) []string {
	names := make([]string, len(toolList))
	for i, t := range toolList {
		names[i] = t.Name()
	}
	return names
}
