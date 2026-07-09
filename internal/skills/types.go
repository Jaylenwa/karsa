package skills

import _ "unsafe"

// ============================================================================
// Skill Types
// ============================================================================

// CommandType represents the type of command
type CommandType string

const (
	CommandTypePrompt   CommandType = "prompt"
	CommandTypeLocal    CommandType = "local"
	CommandTypeLocalJSX CommandType = "local-jsx"
)

// LoadedFrom indicates where a command was loaded from
type LoadedFrom string

const (
	LoadedFromCommandsDeprecated LoadedFrom = "commands_DEPRECATED"
	LoadedFromSkills             LoadedFrom = "skills"
	LoadedFromPlugin             LoadedFrom = "plugin"
	LoadedFromManaged            LoadedFrom = "managed"
	LoadedFromAgents             LoadedFrom = "agents"
	LoadedFromBundled            LoadedFrom = "bundled"
	LoadedFromMCP                LoadedFrom = "mcp"
)

// CommandAvailability determines who can use a command
type CommandAvailability string

const (
	AvailabilityCloud   CommandAvailability = "cloud"
	AvailabilityConsole CommandAvailability = "console"
)

// CommandBase contains fields common to all command types
type CommandBase struct {
	Name                   string
	Description            string
	HasUserSpecifiedDesc   bool
	IsEnabled              func() bool
	IsHidden               bool
	Aliases                []string
	IsMCP                  bool
	ArgumentHint           string // Hint text for command arguments
	WhenToUse              string // Usage scenarios
	Version                string
	DisableModelInvocation bool
	UserInvocable          bool
	LoadedFrom             LoadedFrom
	Kind                   string // e.g., "workflow"
	Immediate              bool   // Execute immediately without waiting for stop point
	IsSensitive            bool   // Args redacted from conversation history
	Availability           []CommandAvailability
}

// PromptCommand is a skill that expands into prompt content
type PromptCommand struct {
	CommandBase
	ProgressMessage       string
	ContentLength         int // Length of command content in characters
	ArgNames              []string
	AllowedTools          []string
	Model                 string // Override model
	DisableNonInteractive bool
	Hooks                 map[string]interface{} // Hook settings
	SkillRoot             string                 // Base directory for skill resources
	Context               string                 // 'inline' or 'fork'
	Agent                 string                 // Agent type for fork context
	Effort                string                 // Effort level
	Paths                 []string               // Glob patterns for file paths this skill applies to
	RawContent            string                 // Raw markdown content from SKILL.md
	GetPromptForCommand   func(args string, ctx *ToolUseContext) ([]ContentBlock, error)
}

// ToolUseContext provides context for tool usage
type ToolUseContext struct {
	CWD          string
	ToolUseID    string
	EnabledTools []string
}

// ContentBlock represents a message content block
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// Command is a discriminated union of command types
type Command struct {
	Prompt *PromptCommand
	Local  *LocalCommand
}

// CommandResult represents the result of a command execution
type CommandResult struct {
	Type  string
	Value string
}

// ============================================================================
// Local Command Types
// ============================================================================

// LocalCommand is a locally executable command
type LocalCommand struct {
	CommandBase
	SupportsNonInteractive bool
	Load                   func() (*LocalCommandModule, error)
}

// LocalCommandModule is the module returned by Load()
type LocalCommandModule struct {
	Call func(args string, ctx *LocalCommandContext) (*CommandResult, error)
}

// LocalCommandContext extends ToolUseContext for local commands
type LocalCommandContext struct {
	*ToolUseContext
}

// ============================================================================
// Bundled Skill Definition
// ============================================================================

// BundledSkillDefinition defines a bundled skill that ships with the CLI
type BundledSkillDefinition struct {
	Name                   string
	Description            string
	Aliases                []string
	WhenToUse              string
	ArgumentHint           string
	AllowedTools           []string
	Model                  string
	DisableModelInvocation bool
	UserInvocable          bool
	IsEnabled              func() bool
	Hooks                  map[string]interface{}
	Context                string // 'inline' or 'fork'
	Agent                  string
	Files                  map[string]string // Reference files to extract
	GetPromptForCommand    func(args string, ctx *ToolUseContext) ([]ContentBlock, error)
}
