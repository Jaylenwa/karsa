package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/tools"
)

// powerShellRemoveCommands are remove/delete cmdlets and aliases used by the
// dangerous-removal guard.
var powerShellRemoveCommands = map[string]bool{
	"remove-item": true, "ri": true, "rm": true, "rmdir": true,
	"rd": true, "del": true, "erase": true,
}

// ============================================================================
// Dangerous removal guard
// ============================================================================

// isDangerousPowerShellRemove reports whether the command recursively force-deletes
// a drive root (e.g. "Remove-Item C:\ -Recurse -Force").
func isDangerousPowerShellRemove(command string) bool {
	for _, part := range splitCompoundCommand(command) {
		for _, segment := range strings.Split(part, "|") {
			if isDangerousPowerShellRemoveSegment(segment) {
				return true
			}
		}
	}
	return false
}

func isDangerousPowerShellRemoveSegment(command string) bool {
	tokens := splitBashWords(strings.TrimSpace(command))
	if len(tokens) == 0 {
		return false
	}
	if !powerShellRemoveCommands[strings.ToLower(tokens[0])] {
		return false
	}

	recursive := false
	force := false
	var targets []string
	for _, token := range tokens[1:] {
		if token == "" {
			continue
		}
		if strings.HasPrefix(token, "-") {
			lower := strings.ToLower(token)
			switch {
			case lower == "-r" || strings.HasPrefix(lower, "-rec"): // -r / -Recurse
				recursive = true
			case strings.HasPrefix(lower, "-force"):
				force = true
			}
			// -Path / -LiteralPath introduce a value token, which is captured
			// as a target below; no special handling required.
			continue
		}
		targets = append(targets, token)
	}

	if !recursive || !force {
		return false
	}
	for _, target := range targets {
		if isWindowsRootRemovalTarget(target) {
			return true
		}
	}
	return false
}

// windowsDriveRootRe matches a Windows drive root such as C:, C:\, or C:\*.
var windowsDriveRootRe = regexp.MustCompile(`^[A-Za-z]:[\\/]?\*?$`)

// isWindowsRootRemovalTarget reports whether the target refers to a drive/filesystem
// root or a top-level wildcard.
func isWindowsRootRemovalTarget(target string) bool {
	target = strings.Trim(strings.TrimSpace(target), `"'`)
	if target == "" {
		return false
	}
	if windowsDriveRootRe.MatchString(target) {
		return true
	}
	if target == `\` || target == `\*` || target == `\\` {
		return true
	}
	// Reuse the Unix root-removal heuristic for "/" and "/<glob>" targets.
	return isRootRemovalTarget(target)
}

// ============================================================================
// PowerShell process helpers
// ============================================================================

// powershellPath locates a PowerShell executable on PATH, preferring the
// cross-platform PowerShell 7+ (pwsh) over Windows PowerShell (powershell).
func powershellPath() string {
	for _, name := range []string{"pwsh", "powershell"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// powerShellArgs returns the arguments that run the given command string
// non-interactively without loading the user's profile.
func powerShellArgs(command string) []string {
	return []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", command}
}

// ============================================================================
// PowerShellTool
// ============================================================================

// PowerShellTool runs PowerShell commands on systems where PowerShell is available
// (Windows PowerShell or cross-platform PowerShell 7+).
type PowerShellTool struct {
	tools.ToolDefaults
}

var _ tools.Tool = (*PowerShellTool)(nil)

func (t *PowerShellTool) Name() string {
	return "PowerShell"
}

func (t *PowerShellTool) Description(ctx context.Context) (string, error) {
	defaultTimeout := tools.EffectiveDefaultToolTimeout()
	maxTimeout := tools.EffectiveMaxToolTimeout()
	timeoutHelp := fmt.Sprintf(
		"- The timeout is an inactivity timeout: a command is terminated only after it produces no output for the timeout window (default %dms / %d minutes, max %dms / %d minutes). A command that stays non-idle keeps running, so long but actively-progressing tasks are not killed just for taking a while. You may set an optional timeout in milliseconds\n",
		defaultTimeout.Milliseconds(),
		defaultTimeout/time.Minute,
		maxTimeout.Milliseconds(),
		maxTimeout/time.Minute,
	)
	return "Executes a given PowerShell command and returns its output.\n" +
		"\n" +
		"IMPORTANT: This tool is for terminal operations via PowerShell: git, npm, docker, and PS cmdlets. DO NOT use it for file operations - use the specialized tools instead.\n" +
		"\n" +
		"The command runs under PowerShell with -NoProfile -NonInteractive. Shell state does not persist between commands; each call starts in the current session working directory unless workingDirectory is provided.\n" +
		"\n" +
		"PowerShell Syntax Notes:\n" +
		"- Variables use $ prefix: $myVar = \"value\"\n" +
		"- Escape character is backtick (`), not backslash\n" +
		"- Use Verb-Noun cmdlet naming: Get-ChildItem, Set-Location, New-Item, Remove-Item\n" +
		"- Common aliases: ls (Get-ChildItem), cd (Set-Location), cat (Get-Content), rm (Remove-Item)\n" +
		"- Pipeline operator | works similarly to bash but passes objects, not text\n" +
		"- String interpolation: \"Hello $name\" or \"Hello $($obj.Property)\"\n" +
		"- Environment variables: read with $env:NAME, set with $env:NAME = \"value\"\n" +
		"\n" +
		"Interactive commands (will hang - runs with -NonInteractive):\n" +
		"- NEVER use Read-Host, Get-Credential, Out-GridView, or pause\n" +
		"- Destructive cmdlets may prompt for confirmation. Add -Confirm:$false when intended.\n" +
		"\n" +
		"Avoid using PowerShell to run commands that have dedicated tools:\n" +
		"- File search: Use Glob tool (NOT Get-ChildItem -Recurse)\n" +
		"- Content search: Use Grep tool (NOT Select-String)\n" +
		"- Read files: Use Read tool (NOT Get-Content)\n" +
		"- Edit files: Use Edit tool\n" +
		"- Write files: Use Write tool (NOT Set-Content/Out-File)\n" +
		"\n" +
		"Instructions:\n" +
		timeoutHelp +
		"- A foreground command that has produced output and stays non-idle past ~3 minutes without exiting is automatically promoted to the background; the result then returns a bash_id to follow with BashOutput/KillBash\n" +
		"- For commands that may run a long time (large downloads, installs, dev servers), set run_in_background: true. It returns a bash_id immediately and is not subject to the inactivity timeout. Tell the user what you started, then follow it with BashOutput (pass a few-second wait_ms to wait for the next update without spinning), briefly narrate progress between polls, and stop it with KillBash if it stalls so you can try a different approach\n" +
		"- Always quote paths that contain spaces\n" +
		"\n" +
		"For git commands:\n" +
		"- Prefer to create a new commit rather than amending an existing commit.\n" +
		"- Before running destructive operations (git reset --hard, git push --force), consider safer alternatives.", nil
}

func (t *PowerShellTool) Prompt(ctx context.Context) (string, error) {
	return "Use this tool to execute PowerShell commands on Windows systems.", nil
}

func (t *PowerShellTool) Category() tools.ToolCategory {
	return tools.CategoryShell
}

func (t *PowerShellTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"command": map[string]interface{}{
				"type":        "string",
				"description": "PowerShell command to execute",
			},
			"timeout": map[string]interface{}{
				"type":        "number",
				"description": fmt.Sprintf("Inactivity timeout in milliseconds: terminate the command only after it produces no output for this long (default %d, max %d). Commands that stay non-idle are not killed.", tools.EffectiveDefaultToolTimeout().Milliseconds(), tools.EffectiveMaxToolTimeout().Milliseconds()),
			},
			"run_in_background": map[string]interface{}{
				"type":        "boolean",
				"description": "Run the command detached in the background; returns a bash_id immediately and is not subject to the inactivity timeout. Use this for commands that may run a long time (large downloads, installs, dev servers): poll output with BashOutput (with a few-second wait_ms) to follow and narrate progress, and stop it with KillBash if it stalls.",
			},
			"workingDirectory": map[string]interface{}{
				"type":        "string",
				"description": "Optional working directory in which to run the command",
			},
		},
		"required": []string{"command"},
	}
	return json.Marshal(schema)
}

func (t *PowerShellTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return false
}

func (t *PowerShellTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	command, _ := input["command"].(string)
	return shellPermissionSpec(command)
}

func (t *PowerShellTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}

	command, ok := input["command"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: command")
	}
	commandStr, ok := command.(string)
	if !ok {
		return nil, fmt.Errorf("parameter 'command' must be a string")
	}

	if err := t.validateCommand(commandStr); err != nil {
		return nil, err
	}

	shellPath := powershellPath()
	if shellPath == "" {
		return tools.NewToolError("PowerShell executable not found (looked for pwsh and powershell on PATH)"), nil
	}

	if runInBackground, _ := input["run_in_background"].(bool); runInBackground {
		return startBackgroundResult(shellPath, powerShellArgs(commandStr), powershellWorkingDir(input, opts), commandStr, "powershell"), nil
	}

	idleTimeout, err := resolveBashTimeout(input, opts)
	if err != nil {
		return nil, err
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: "Executing command", Percent: 10})
	}

	dir := powershellWorkingDir(input, opts)
	proc := startManagedProcess(shellPath, powerShellArgs(commandStr), dir, commandStr, "powershell", true)
	emitForegroundCommandUpdate(opts, proc, dir)
	outcome, output, exitErr := waitForegroundOrPromote(ctx, proc, idleTimeout, foregroundPromoteThreshold())

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "Command completed", Percent: 100})
	}

	return foregroundResult(outcome, output, exitErr, proc, idleTimeout, dir, commandStr), nil
}

// powershellWorkingDir resolves the directory the command should run in.
func powershellWorkingDir(input map[string]interface{}, opts *tools.CallOptions) string {
	if wd, ok := input["workingDirectory"].(string); ok && strings.TrimSpace(wd) != "" {
		return wd
	}
	if opts != nil {
		return opts.WorkingDir
	}
	return ""
}

// validateCommand blocks irrecoverable disk/root operations.
func (t *PowerShellTool) validateCommand(command string) error {
	lower := strings.ToLower(command)
	for _, blocked := range []string{"format-volume", "clear-disk", "initialize-disk", "remove-partition"} {
		if strings.Contains(lower, blocked) {
			return fmt.Errorf("command blocked for security reasons")
		}
	}
	if isDangerousPowerShellRemove(command) {
		return fmt.Errorf("command blocked for security reasons")
	}
	return nil
}
