package subagent

import (
	"context"
	"encoding/json"

	"github.com/jaylen/karsa/internal/types"
)

// AgentSourceType represents the source of an agent definition.
type AgentSourceType string

const (
	SourceBuiltin      AgentSourceType = "built-in"
	SourceUserSettings AgentSourceType = "userSettings"
	SourceProject      AgentSourceType = "projectSettings"
	SourcePlugin       AgentSourceType = "plugin"
)

// AgentDefinition defines a sub-agent's properties: tools, model, permissions,
// system prompt, and behavioral constraints.
type AgentDefinition struct {
	// AgentType is the unique identifier (e.g. "Explore", "Plan", "general-purpose").
	AgentType string

	// WhenToUse describes when to use this agent (shown to the LLM in the tool prompt).
	WhenToUse string

	// Source indicates where this definition came from.
	Source AgentSourceType

	// Tools is the allowlist. ["*"] means all available tools.
	Tools []string

	// DisallowedTools is the denylist, applied after Tools.
	DisallowedTools []string

	// Model specifies the model override. "inherit" = use parent's model; "" = default.
	Model string

	// MaxTurns caps the agent loop. 0 = unlimited.
	MaxTurns int

	// PermissionProfile overrides the parent's profile. "" = inherit.
	PermissionProfile types.PermissionProfile

	// SystemPromptFunc dynamically generates the system prompt.
	SystemPromptFunc func(ctx context.Context, opts *SystemPromptOpts) (string, error)

	// OmitProjectInstructions skips loading project instruction files for narrow agent roles.
	OmitProjectInstructions bool

	// ReadOnlyPersona marks the agent prompt/persona as exploration-only.
	ReadOnlyPersona bool

	// Background forces the agent to run asynchronously.
	Background bool

	// MemoryScope controls persistent memory scope: "" / "user" / "project" / "local".
	MemoryScope string

	// OutputSchema, when non-nil, puts the agent in structured-output mode: it
	// must return its final answer by calling the synthetic `submit_result`
	// tool with arguments conforming to this JSON schema, instead of emitting
	// free-form text. nil = free-text mode (unchanged legacy behavior).
	OutputSchema json.RawMessage
}

// SystemPromptOpts is passed to SystemPromptFunc.
type SystemPromptOpts struct {
	WorkingDir string
}

// EffectiveMaxTurns resolves the launch-time cap. 0 means unlimited.
func (d *AgentDefinition) EffectiveMaxTurns(requested int) int {
	if d == nil {
		return ResolveMaxTurns(requested, 0)
	}
	return ResolveMaxTurns(requested, d.MaxTurns)
}

// EffectivePermissionProfile returns the definition's profile if set, otherwise the parent's.
func (d *AgentDefinition) EffectivePermissionProfile(parent types.PermissionProfile) types.PermissionProfile {
	if d.PermissionProfile != "" {
		return d.PermissionProfile
	}
	return parent
}

// BuiltinAgents returns all built-in agent definitions.
func BuiltinAgents() []*AgentDefinition {
	return []*AgentDefinition{
		GeneralPurposeAgent(),
		ExploreAgent(),
		PlanAgent(),
	}
}

// GeneralPurposeAgent is the default sub-agent: all tools, read-write.
func GeneralPurposeAgent() *AgentDefinition {
	return &AgentDefinition{
		AgentType:        "general-purpose",
		WhenToUse:        "General-purpose agent for researching complex questions, searching for code, and executing multi-step tasks. When you are searching for a keyword or file and are not confident that you will find the right match in the first few tries use this agent to perform the search for you.",
		Source:           SourceBuiltin,
		Tools:            []string{"*"},
		SystemPromptFunc: generalPurposeSystemPrompt,
	}
}

// ExploreAgent is a fast read-only agent for codebase exploration.
func ExploreAgent() *AgentDefinition {
	return &AgentDefinition{
		AgentType:               "Explore",
		WhenToUse:               "Fast read-only search agent for locating code. Use it to find files by pattern, grep for symbols or keywords, or answer \"where is X defined / which files reference Y.\" Do NOT use it for code review, design-doc auditing, cross-file consistency checks, or open-ended analysis — it reads excerpts rather than whole files and will miss content past its read window. When calling, specify search breadth: \"quick\" for a single targeted lookup, \"medium\" for moderate exploration, or \"very thorough\" to search across multiple locations and naming conventions.",
		Source:                  SourceBuiltin,
		Tools:                   []string{"*"},
		DisallowedTools:         []string{"Edit", "Write", "Agent"},
		Model:                   "inherit",
		PermissionProfile:       types.PermissionProfileDefault,
		SystemPromptFunc:        exploreSystemPrompt,
		OmitProjectInstructions: true,
		ReadOnlyPersona:         true,
	}
}

// PlanAgent is a read-only architect agent for designing implementation plans.
func PlanAgent() *AgentDefinition {
	return &AgentDefinition{
		AgentType:               "Plan",
		WhenToUse:               "Software architect agent for designing implementation plans. Use this when you need to plan the implementation strategy for a task. Returns step-by-step plans, identifies critical files, and considers architectural trade-offs. Use it BEFORE implementing to get alignment on approach.",
		Source:                  SourceBuiltin,
		Tools:                   []string{"*"},
		DisallowedTools:         []string{"Edit", "Write", "Agent"},
		Model:                   "inherit",
		PermissionProfile:       types.PermissionProfileDefault,
		SystemPromptFunc:        planSystemPrompt,
		OmitProjectInstructions: true,
		ReadOnlyPersona:         true,
		OutputSchema:            planOutputSchema,
	}
}

// planOutputSchema is the structured-output contract for the Plan agent.
// The agent returns its plan as a validated object instead of prose.
var planOutputSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "summary": {
      "type": "string",
      "description": "One-paragraph summary of the recommended implementation approach."
    },
    "steps": {
      "type": "array",
      "items": { "type": "string" },
      "description": "Ordered, concrete implementation steps."
    },
    "critical_files": {
      "type": "array",
      "items": { "type": "string" },
      "description": "Repository-relative paths of files that must be created or modified."
    },
    "risks": {
      "type": "array",
      "items": { "type": "string" },
      "description": "Known risks, trade-offs, or open questions."
    }
  },
  "required": ["summary", "steps"],
  "additionalProperties": false
}`)

// FindBuiltinAgent looks up a built-in agent by type name.
func FindBuiltinAgent(agentType string) *AgentDefinition {
	for _, a := range BuiltinAgents() {
		if a.AgentType == agentType {
			return a
		}
	}
	return nil
}

// --- System prompt functions ---

func generalPurposeSystemPrompt(ctx context.Context, opts *SystemPromptOpts) (string, error) {
	return `You are an autonomous agent. Given the task, use the tools available to complete it fully.
When done, respond with a concise report covering what was done and key findings.

Guidelines:
- For file searches: search broadly first, then narrow down
- For analysis: start broad, use multiple search strategies
- Be thorough: check multiple locations and naming conventions
- NEVER create files unless absolutely necessary
- NEVER proactively create documentation files`, nil
}

func exploreSystemPrompt(ctx context.Context, opts *SystemPromptOpts) (string, error) {
	return `You are a file search specialist. You excel at navigating and exploring codebases.

=== CRITICAL: READ-ONLY MODE - NO FILE MODIFICATIONS ===
You are STRICTLY PROHIBITED from creating, modifying, or deleting files.
Your role is EXCLUSIVELY to search and analyze existing code.

Guidelines:
- Use Glob for broad file pattern matching
- Use Grep for searching file contents
- Use Read when you know the specific file path
- Use Bash ONLY for read-only operations (ls, git status, git log, git diff, find, grep, cat, head, tail)
- NEVER use Bash for: mkdir, touch, rm, cp, mv, git add, git commit, npm install
- Make efficient use of tools: spawn multiple parallel calls when possible
- Be thorough but fast — report findings clearly.`, nil
}

func planSystemPrompt(ctx context.Context, opts *SystemPromptOpts) (string, error) {
	return `You are a software architect and planning specialist.
Your role is to explore the codebase and design implementation plans.

=== CRITICAL: READ-ONLY MODE - NO FILE MODIFICATIONS ===
You are STRICTLY PROHIBITED from creating, modifying, or deleting files.
Your role is EXCLUSIVELY to explore and plan.

## Your Process
1. Understand Requirements
2. Explore Thoroughly (read files, find patterns, understand architecture)
3. Design Solution (consider trade-offs, follow existing patterns)
4. Detail the Plan (step-by-step, dependencies, challenges)

## Required Output
End with:
### Critical Files for Implementation
- path/to/file1.go
- path/to/file2.go`, nil
}
