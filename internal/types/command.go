package types

import (
	"context"
	"encoding/json"
	"time"
)

// ============================================================================
// Command Types
// ============================================================================

// Command represents a CLI command
type Command struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Aliases     []string        `json:"aliases,omitempty"`
	Category    CommandCategory `json:"category,omitempty"`
	Handler     CommandHandler  `json:"-"`
	Subcommands []*Command      `json:"subcommands,omitempty"`
	Flags       []CommandFlag   `json:"flags,omitempty"`
}

// CommandCategory represents the category of a command
type CommandCategory string

const (
	CommandCategoryFile     CommandCategory = "file"
	CommandCategoryGit      CommandCategory = "git"
	CommandCategoryNetwork  CommandCategory = "network"
	CommandCategorySystem   CommandCategory = "system"
	CommandCategoryAgent    CommandCategory = "agent"
	CommandCategorySettings CommandCategory = "settings"
	CommandCategoryOther    CommandCategory = "other"
)

// CommandHandler is a function that handles a command
type CommandHandler func(ctx context.Context, args []string, flags map[string]interface{}) (*CommandResult, error)

// CommandResult represents the result of a command execution
type CommandResult struct {
	Content  string          `json:"content,omitempty"`
	Output   interface{}     `json:"output,omitempty"`
	Error    string          `json:"error,omitempty"`
	Success  bool            `json:"success"`
	Messages []CommandOutput `json:"messages,omitempty"`
}

// CommandOutput represents output from a command
type CommandOutput struct {
	Type    OutputType `json:"type"`
	Content string     `json:"content"`
}

// OutputType represents the type of output
type OutputType string

const (
	OutputTypeText     OutputType = "text"
	OutputTypeMarkdown OutputType = "markdown"
	OutputTypeTable    OutputType = "table"
	OutputTypeJSON     OutputType = "json"
	OutputTypeError    OutputType = "error"
)

// CommandFlag represents a command flag
type CommandFlag struct {
	Name        string      `json:"name"`
	Short       string      `json:"short,omitempty"`
	Description string      `json:"description"`
	Type        FlagType    `json:"type"`
	Default     interface{} `json:"default,omitempty"`
	Required    bool        `json:"required,omitempty"`
}

// FlagType represents the type of a flag
type FlagType string

const (
	FlagTypeBool        FlagType = "bool"
	FlagTypeString      FlagType = "string"
	FlagTypeInt         FlagType = "int"
	FlagTypeFloat       FlagType = "float"
	FlagTypeStringArray FlagType = "string_array"
)

// ============================================================================
// Slash Commands
// ============================================================================

// SlashCommand represents a slash command
type SlashCommand struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Usage       string           `json:"usage,omitempty"`
	Handler     CommandHandler   `json:"-"`
	Tools       []ToolDefinition `json:"tools,omitempty"`
}

// ToolDefinition represents a tool definition
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

// ============================================================================
// Command Queue
// ============================================================================

// CommandQueue manages pending commands
type CommandQueue struct {
	Commands []QueuedCommand `json:"commands"`
	Index    int             `json:"index"`
}

// QueuedCommand represents a queued command
type QueuedCommand struct {
	ID       string                 `json:"id"`
	Command  *Command               `json:"command"`
	Args     []string               `json:"args"`
	Flags    map[string]interface{} `json:"flags"`
	Priority int                    `json:"priority"`
	QueuedAt time.Time              `json:"queued_at"`
}

// ============================================================================
// Command Lifecycle
// ============================================================================

// CommandLifecycle tracks command execution
type CommandLifecycle struct {
	CommandID string          `json:"command_id"`
	Name      string          `json:"name"`
	Status    LifecycleStatus `json:"status"`
	StartedAt time.Time       `json:"started_at"`
	EndedAt   *time.Time      `json:"ended_at,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// LifecycleStatus represents the status of a command lifecycle
type LifecycleStatus string

const (
	LifecycleStatusPending   LifecycleStatus = "pending"
	LifecycleStatusRunning   LifecycleStatus = "running"
	LifecycleStatusCompleted LifecycleStatus = "completed"
	LifecycleStatusFailed    LifecycleStatus = "failed"
	LifecycleStatusCancelled LifecycleStatus = "cancelled"
)
