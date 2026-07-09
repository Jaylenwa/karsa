package commands

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/processutil"
	"github.com/jaylen/karsa/internal/types"
)

// ============================================================================
// Command Handler
// ============================================================================

// ModelSwitchFunc switches the active model. Returns the model ID and spec on success.
type ModelSwitchFunc func(modelID string, spec *llm.ModelSpec)

// Handler handles CLI commands
type Handler struct {
	commands     map[string]*types.Command
	catalog      *llm.ModelCatalog
	switchModel  ModelSwitchFunc
	currentModel func() string
}

// NewHandler creates a new command handler
func NewHandler() *Handler {
	h := &Handler{
		commands: make(map[string]*types.Command),
	}
	h.registerDefaultCommands()
	return h
}

// SetCatalog sets the model catalog for the handler.
func (h *Handler) SetCatalog(catalog *llm.ModelCatalog) {
	h.catalog = catalog
}

// SetModelSwitcher sets the callback for switching models at runtime.
func (h *Handler) SetModelSwitcher(switchFn ModelSwitchFunc, currentFn func() string) {
	h.switchModel = switchFn
	h.currentModel = currentFn
}

// registerDefaultCommands registers the default built-in commands
func (h *Handler) registerDefaultCommands() {
	// File commands
	h.Register(&types.Command{
		Name:        "read",
		Description: "Read a file",
		Category:    types.CommandCategoryFile,
		Handler:     h.handleRead,
		Flags: []types.CommandFlag{
			{Name: "lines", Type: types.FlagTypeInt, Description: "Number of lines to read"},
			{Name: "offset", Type: types.FlagTypeInt, Description: "Byte offset to start from"},
		},
	})

	h.Register(&types.Command{
		Name:        "write",
		Description: "Write content to a file",
		Category:    types.CommandCategoryFile,
		Handler:     h.handleWrite,
	})

	h.Register(&types.Command{
		Name:        "edit",
		Description: "Edit a file",
		Category:    types.CommandCategoryFile,
		Handler:     h.handleEdit,
	})

	// Git commands
	h.Register(&types.Command{
		Name:        "commit",
		Description: "Create a git commit",
		Category:    types.CommandCategoryGit,
		Handler:     h.handleCommit,
	})

	h.Register(&types.Command{
		Name:        "diff",
		Description: "Show git diff",
		Category:    types.CommandCategoryGit,
		Handler:     h.handleDiff,
		Flags: []types.CommandFlag{
			{Name: "staged", Type: types.FlagTypeBool, Description: "Show staged changes"},
		},
	})

	h.Register(&types.Command{
		Name:        "status",
		Description: "Show git status",
		Category:    types.CommandCategoryGit,
		Handler:     h.handleStatus,
	})

	h.Register(&types.Command{
		Name:        "log",
		Description: "Show git log",
		Category:    types.CommandCategoryGit,
		Handler:     h.handleLog,
		Flags: []types.CommandFlag{
			{Name: "n", Type: types.FlagTypeInt, Description: "Number of commits to show"},
		},
	})

	h.Register(&types.Command{
		Name:        "branch",
		Description: "Manage git branches",
		Category:    types.CommandCategoryGit,
		Handler:     h.handleBranch,
	})

	// System commands
	h.Register(&types.Command{
		Name:        "exec",
		Description: "Execute a shell command",
		Category:    types.CommandCategorySystem,
		Handler:     h.handleExec,
	})

	h.Register(&types.Command{
		Name:        "exit",
		Description: "Exit the application",
		Category:    types.CommandCategorySystem,
		Handler:     h.handleExit,
	})

	h.Register(&types.Command{
		Name:        "clear",
		Description: "Clear the conversation",
		Category:    types.CommandCategorySystem,
		Handler:     h.handleClear,
	})

	// Agent commands
	h.Register(&types.Command{
		Name:        "agent",
		Description: "Run a sub-agent",
		Category:    types.CommandCategoryAgent,
		Handler:     h.handleAgent,
	})

	h.Register(&types.Command{
		Name:        "plan",
		Description: "Enter plan mode",
		Category:    types.CommandCategoryAgent,
		Handler:     h.handlePlan,
	})

	// Settings commands
	h.Register(&types.Command{
		Name:        "config",
		Description: "Manage configuration",
		Category:    types.CommandCategorySettings,
		Handler:     h.handleConfig,
	})

	h.Register(&types.Command{
		Name:        "model",
		Description: "Show or change the model",
		Category:    types.CommandCategorySettings,
		Handler:     h.handleModel,
	})

	// Network commands
	h.Register(&types.Command{
		Name:        "search",
		Description: "Search for information on the web",
		Category:    types.CommandCategoryNetwork,
		Handler:     h.handleSearch,
	})

	h.Register(&types.Command{
		Name:        "fetch",
		Description: "Fetch content from a URL",
		Category:    types.CommandCategoryNetwork,
		Handler:     h.handleFetch,
	})

	// Help commands
	h.Register(&types.Command{
		Name:        "help",
		Description: "Show help information",
		Category:    types.CommandCategoryOther,
		Handler:     h.handleHelp,
	})

	// Task commands
	h.Register(&types.Command{
		Name:        "tasks",
		Description: "Show current session task tracking guidance",
		Category:    types.CommandCategoryAgent,
		Handler:     h.handleTasks,
	})
}

// Register registers a command
func (h *Handler) Register(cmd *types.Command) error {
	if cmd == nil {
		return fmt.Errorf("command cannot be nil")
	}
	if cmd.Name == "" {
		return fmt.Errorf("command name cannot be empty")
	}
	h.commands[cmd.Name] = cmd
	return nil
}

// Get returns a command by name
func (h *Handler) Get(name string) (*types.Command, bool) {
	cmd, ok := h.commands[name]
	if !ok {
		// Check aliases
		for _, c := range h.commands {
			for _, alias := range c.Aliases {
				if alias == name {
					return c, true
				}
			}
		}
	}
	return cmd, ok
}

// Execute executes a command by name
func (h *Handler) Execute(ctx context.Context, name string, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	cmd, ok := h.Get(name)
	if !ok {
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("command not found: %s", name),
		}, nil
	}

	return cmd.Handler(ctx, args, flags)
}

// List returns all registered commands
func (h *Handler) List() []*types.Command {
	commands := make([]*types.Command, 0, len(h.commands))
	for _, cmd := range h.commands {
		commands = append(commands, cmd)
	}
	return commands
}

// ListByCategory returns commands in a specific category
func (h *Handler) ListByCategory(category types.CommandCategory) []*types.Command {
	commands := make([]*types.Command, 0)
	for _, cmd := range h.commands {
		if cmd.Category == category {
			commands = append(commands, cmd)
		}
	}
	return commands
}

// ============================================================================
// Default Command Handlers
// ============================================================================

func (h *Handler) handleRead(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	if len(args) < 1 {
		return &types.CommandResult{
			Success: false,
			Error:   "usage: /read <file> [--lines N] [--offset N]",
		}, nil
	}

	filePath := args[0]
	content, err := os.ReadFile(filePath)
	if err != nil {
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("error reading file: %v", err),
		}, nil
	}

	return &types.CommandResult{
		Success: true,
		Content: string(content),
	}, nil
}

func (h *Handler) handleWrite(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	if len(args) < 2 {
		return &types.CommandResult{
			Success: false,
			Error:   "usage: /write <file> <content>",
		}, nil
	}

	filePath := args[0]
	content := strings.Join(args[1:], " ")

	err := os.WriteFile(filePath, []byte(content), 0644)
	if err != nil {
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("error writing file: %v", err),
		}, nil
	}

	return &types.CommandResult{
		Success: true,
		Content: fmt.Sprintf("Written to %s", filePath),
	}, nil
}

func (h *Handler) handleEdit(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	return &types.CommandResult{
		Success: false,
		Error:   "Edit command requires the agent to use the Edit tool",
	}, nil
}

func (h *Handler) handleCommit(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	// Run git status
	statusOutput, err := commandOutput("git", "status")
	if err != nil {
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("git status failed: %v", err),
		}, nil
	}

	// Run git diff
	diffOutput, err := commandOutput("git", "diff", "--staged")
	if err != nil {
		diffOutput, _ = commandOutput("git", "diff")
	}

	// Run git log
	logOutput, err := commandOutput("git", "log", "--oneline", "-5")
	if err != nil {
		logOutput = []byte("")
	}

	messages := []types.CommandOutput{
		{Type: types.OutputTypeText, Content: "Git Status:\n" + string(statusOutput)},
		{Type: types.OutputTypeText, Content: "Git Diff:\n" + string(diffOutput)},
		{Type: types.OutputTypeText, Content: "Recent Commits:\n" + string(logOutput)},
	}

	return &types.CommandResult{
		Success:  true,
		Messages: messages,
	}, nil
}

func (h *Handler) handleDiff(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	var output []byte
	var err error
	if flags["staged"] != nil && flags["staged"] == true {
		output, err = commandOutput("git", "diff", "--staged")
	} else {
		output, err = commandOutput("git", "diff")
	}
	if err != nil {
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("git diff failed: %v", err),
		}, nil
	}

	return &types.CommandResult{
		Success: true,
		Content: string(output),
	}, nil
}

func (h *Handler) handleStatus(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	output, err := commandOutput("git", "status")
	if err != nil {
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("git status failed: %v", err),
		}, nil
	}

	return &types.CommandResult{
		Success: true,
		Content: string(output),
	}, nil
}

func (h *Handler) handleLog(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	n := 5
	if nVal, ok := flags["n"].(int); ok {
		n = nVal
	}

	output, err := commandOutput("git", "log", fmt.Sprintf("-%d", n), "--oneline")
	if err != nil {
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("git log failed: %v", err),
		}, nil
	}

	return &types.CommandResult{
		Success: true,
		Content: string(output),
	}, nil
}

func (h *Handler) handleBranch(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	output, err := commandOutput("git", "branch", "-v")
	if err != nil {
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("git branch failed: %v", err),
		}, nil
	}

	return &types.CommandResult{
		Success: true,
		Content: string(output),
	}, nil
}

func commandOutput(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	processutil.ConfigureBackgroundProcess(cmd)
	return cmd.Output()
}

func (h *Handler) handleExec(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	if len(args) < 1 {
		return &types.CommandResult{
			Success: false,
			Error:   "usage: /exec <command>",
		}, nil
	}

	command := strings.Join(args, " ")
	cmd := execShellCommand(command)
	output, err := cmd.Output()
	if err != nil {
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("command failed: %v\n%s", err, output),
		}, nil
	}

	return &types.CommandResult{
		Success: true,
		Content: string(output),
	}, nil
}

// execShellCommand builds a command that runs the given string through the
// platform's default shell: PowerShell on Windows (falling back to cmd.exe),
// bash elsewhere.
func execShellCommand(command string) *exec.Cmd {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		if shell, err := exec.LookPath("pwsh"); err == nil {
			cmd = exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command", command)
			processutil.ConfigureBackgroundProcess(cmd)
			return cmd
		}
		if shell, err := exec.LookPath("powershell"); err == nil {
			cmd = exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command", command)
			processutil.ConfigureBackgroundProcess(cmd)
			return cmd
		}
		cmd = exec.Command("cmd", "/C", command)
		processutil.ConfigureBackgroundProcess(cmd)
		return cmd
	}
	return exec.Command("bash", "-c", command)
}

func (h *Handler) handleExit(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	return &types.CommandResult{
		Success: true,
		Content: "Exiting...",
	}, nil
}

func (h *Handler) handleClear(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	return &types.CommandResult{
		Success: true,
		Content: "Conversation cleared",
	}, nil
}

func (h *Handler) handleAgent(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	return &types.CommandResult{
		Success: false,
		Error:   "Agent command requires the agent engine",
	}, nil
}

func (h *Handler) handlePlan(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	return &types.CommandResult{
		Success: false,
		Error:   "Plan mode entry requires the agent engine",
	}, nil
}

func (h *Handler) handleConfig(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	if len(args) < 1 {
		var content string
		if h.currentModel != nil {
			content = fmt.Sprintf("Current model: %s", h.currentModel())
		} else {
			content = "No model configured"
		}
		if h.catalog != nil {
			models := h.catalog.ListModels()
			if len(models) > 0 {
				modelIDs := make([]string, len(models))
				for i, m := range models {
					modelIDs[i] = m.Name
				}
				content += fmt.Sprintf("Available models: %s", strings.Join(modelIDs, ", "))
			} else {
				content += "No models configured - add models to ~/.karsa/models.json"
			}
		}
		content += "Configure models in ~/.karsa/models.json"
		return &types.CommandResult{
			Success: true,
			Content: content,
		}, nil
	}

	action := args[0]

	switch action {
	case "get":
		if len(args) < 2 {
			return &types.CommandResult{
				Success: false,
				Error:   "usage: /config get <key>",
			}, nil
		}
		key := args[1]
		values := map[string]string{
			"model": "",
		}
		if h.currentModel != nil {
			values["model"] = h.currentModel()
		}
		if val, ok := values[key]; ok {
			return &types.CommandResult{
				Success: true,
				Content: fmt.Sprintf("%s = %s", key, val),
			}, nil
		}
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("unknown config key: %s", key),
		}, nil

	case "set":
		return &types.CommandResult{
			Success: false,
			Error:   "use /model <name> to switch models, or edit ~/.karsa/models.json",
		}, nil

	case "list":
		var content string
		if h.catalog != nil {
			models := h.catalog.ListModels()
			if len(models) > 0 {
				modelIDs := make([]string, len(models))
				for i, m := range models {
					modelIDs[i] = m.Name
				}
				content = fmt.Sprintf("Models: %s", strings.Join(modelIDs, ", "))
			}
		}
		content += "Configure in ~/.karsa/models.json"
		return &types.CommandResult{
			Success: true,
			Content: content,
		}, nil

	default:
		return &types.CommandResult{
			Success: false,
			Error:   fmt.Sprintf("unknown config action: %s (use get or list)", action),
		}, nil
	}
}

func (h *Handler) handleModel(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	if len(args) < 1 {
		// Show current model
		if h.currentModel != nil {
			if m := h.currentModel(); m != "" {
				return &types.CommandResult{
					Success: true,
					Content: fmt.Sprintf("Current model: %s", m),
				}, nil
			}
		}
		return &types.CommandResult{
			Success: true,
			Content: "No model configured — use /model <name> to set one, or configure via models.json",
		}, nil
	}

	modelRef := args[0]

	// Resolve via catalog if available
	if h.catalog != nil {
		spec, err := h.catalog.ResolveModel(modelRef)
		if err != nil {
			available := h.catalog.ListModels()
			modelIDs := make([]string, len(available))
			for i, m := range available {
				modelIDs[i] = m.Name
			}
			return &types.CommandResult{
				Success: false,
				Error:   fmt.Sprintf("Unknown model: %s\nAvailable: %s", modelRef, strings.Join(modelIDs, ", ")),
			}, nil
		}

		// Switch model via callback
		if h.switchModel != nil {
			h.switchModel(spec.Name, spec)
		}

		return &types.CommandResult{
			Success: true,
			Content: fmt.Sprintf("Model set to: %s", spec.Name),
		}, nil
	}

	// Fallback without catalog: just echo
	return &types.CommandResult{
		Success: true,
		Content: fmt.Sprintf("Model set to: %s", modelRef),
	}, nil
}

func (h *Handler) handleSearch(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	if len(args) < 1 {
		return &types.CommandResult{
			Success: false,
			Error:   "usage: /search <query>",
		}, nil
	}

	query := strings.Join(args, " ")
	return &types.CommandResult{
		Success: true,
		Content: fmt.Sprintf("Web search for: %s\n\n(Use /web-search tool for actual search)", query),
	}, nil
}

func (h *Handler) handleFetch(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	if len(args) < 1 {
		return &types.CommandResult{
			Success: false,
			Error:   "usage: /fetch <url>",
		}, nil
	}

	url := args[0]
	return &types.CommandResult{
		Success: true,
		Content: fmt.Sprintf("Fetch URL: %s\n\n(Use /web-fetch tool for actual fetch)", url),
	}, nil
}

func (h *Handler) handleHelp(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	return &types.CommandResult{
		Success: true,
		Content: `Available Commands:

Built-in:
  /help           Show this help
  /quit, /exit    Exit the REPL
  /clear          Clear screen
  /history        Show history

File:
  /read <file>    Read file
  /write <file>   Write file

Git:
  /status         Git status
  /diff           Git diff
  /commit         Create commit
  /log            Git log
  /branch         List branches

Agent:
  /plan           Enter plan mode
  /model [name]   Show/change model

Settings:
  /config         Manage config

Network:
  /search <query> Search web
  /fetch <url>   Fetch URL

Use /skills for skill commands.`,
	}, nil
}

func (h *Handler) handleTasks(ctx context.Context, args []string, flags map[string]interface{}) (*types.CommandResult, error) {
	return &types.CommandResult{
		Success: true,
		Content: "Task tracking is maintained by TodoWrite for the current chat and shown in the task panel.",
	}, nil
}
