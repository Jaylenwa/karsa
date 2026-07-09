package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/tools"
)

// containsCompoundOperator checks if a command contains &&, ;, or ||.
func containsCompoundOperator(command string) bool {
	return strings.Contains(command, "&&") || strings.Contains(command, ";") || strings.Contains(command, "||")
}

// splitCompoundCommand splits a command on &&, ;, || operators.
func splitCompoundCommand(command string) []string {
	var parts []string

	delimited := command
	delimited = strings.ReplaceAll(delimited, "&&", "\x00")
	delimited = strings.ReplaceAll(delimited, ";", "\x00")
	delimited = strings.ReplaceAll(delimited, "||", "\x00")

	for _, part := range strings.Split(delimited, "\x00") {
		part = strings.TrimSpace(part)
		if part != "" {
			parts = append(parts, part)
		}
	}

	return parts
}

// ============================================================================
// Bash Rule Pattern Generation & Matching
// ============================================================================

// multiSubCmdTools are tools where the first non-flag argument is a sub-command.
var multiSubCmdTools = map[string]bool{
	"go": true, "npm": true, "npx": true, "yarn": true, "pnpm": true,
	"git": true, "docker": true, "kubectl": true, "cargo": true,
	"pip": true, "pip3": true, "gh": true,
}

// extractBaseAndSub extracts the base command and first meaningful argument.
func extractBaseAndSub(command string) (string, string) {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", ""
	}

	baseCmd := fields[0]

	if len(fields) == 1 {
		return baseCmd, ""
	}

	if multiSubCmdTools[baseCmd] {
		for i := 1; i < len(fields); i++ {
			if !strings.HasPrefix(fields[i], "-") {
				return baseCmd, fields[i]
			}
		}
		return baseCmd, ""
	}

	if strings.HasPrefix(fields[1], "-") {
		return baseCmd, fields[1]
	}

	return baseCmd, ""
}

// generateBashPattern generates a pattern from a bash command.
// The pattern uses "baseCmd subCmd *" format for prefix matching.
// For commands with file path arguments, it preserves the path structure.
func generateBashPattern(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}

	if containsCompoundOperator(command) {
		return ""
	}

	baseCmd, subCmd := extractBaseAndSub(command)

	if baseCmd == "" {
		return ""
	}

	// For multi-sub-cmd tools (go, npm, git, etc.), subCmd is meaningful
	if multiSubCmdTools[baseCmd] && subCmd != "" {
		return baseCmd + " " + subCmd + " *"
	}

	// For commands with file path arguments, preserve flags + path pattern
	// e.g., "open /Users/jaylen/demo/game/index.html" → "open /Users/jaylen/demo/game/*.html"
	// e.g., "ls -la /tmp" → "ls -la /tmp/*"
	fields := strings.Fields(command)
	if len(fields) > 1 {
		var flags []string
		for i := 1; i < len(fields); i++ {
			if strings.HasPrefix(fields[i], "-") {
				flags = append(flags, fields[i])
				continue
			}
			if looksLikePath(fields[i]) {
				ext := filepath.Ext(fields[i])
				dir := filepath.Dir(fields[i])
				var pathPattern string
				if ext != "" {
					pathPattern = filepath.Join(dir, "*"+ext)
				} else {
					pathPattern = filepath.Join(fields[i], "*")
				}
				if len(flags) > 0 {
					return baseCmd + " " + strings.Join(flags, " ") + " " + pathPattern
				}
				return baseCmd + " " + pathPattern
			}
			// Non-flag, non-path argument — stop looking
			break
		}
	}

	if subCmd != "" {
		return baseCmd + " " + subCmd + " *"
	}

	return baseCmd + " *"
}

// looksLikePath checks if an argument looks like a file path.
func looksLikePath(arg string) bool {
	if strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://") {
		return false
	}
	return strings.HasPrefix(arg, "/") ||
		strings.HasPrefix(arg, "~/") ||
		strings.HasPrefix(arg, "./") ||
		(strings.Contains(arg, "/") && filepath.Ext(arg) != "")
}

// bashPrefixMatch matches a bash command against a pattern using prefix rules.
// Supports both simple prefix patterns ("go test *") and path-aware glob patterns
// ("open /Users/jaylen/demo/game/*.html").
func bashPrefixMatch(pattern, command string) bool {
	if strings.HasSuffix(pattern, " *") {
		prefix := pattern[:len(pattern)-2]
		return strings.HasPrefix(command, prefix+" ") || command == prefix
	}

	// Handle patterns with glob characters in the path part
	// e.g., "open /Users/jaylen/demo/game/*.html"
	// e.g., "ls -la /tmp/*"
	if strings.ContainsAny(pattern, "*?[") {
		globIdx := findFirstGlobIndex(pattern)
		if globIdx < 0 {
			return pattern == command
		}

		literalPrefix := pattern[:globIdx]
		if !strings.HasPrefix(command, literalPrefix) {
			return false
		}

		globSuffix := pattern[globIdx:]
		commandSuffix := command[globIdx:]
		return globMatch(globSuffix, commandSuffix)
	}

	return strings.HasPrefix(command, pattern+" ") || command == pattern
}

// findFirstGlobIndex returns the index of the first glob character in s.
func findFirstGlobIndex(s string) int {
	for i, c := range s {
		if c == '*' || c == '?' || c == '[' {
			return i
		}
	}
	return -1
}

// ============================================================================
// BashTool
// ============================================================================

// BashTool executes shell commands.
type BashTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *BashTool) Name() string {
	return "Bash"
}

// Description returns a description of the tool.
func (t *BashTool) Description(ctx context.Context) (string, error) {
	defaultTimeout := tools.EffectiveDefaultToolTimeout()
	maxTimeout := tools.EffectiveMaxToolTimeout()
	timeoutHelp := fmt.Sprintf(
		"- The timeout is an inactivity timeout: a command is terminated only after it produces no output for the timeout window (default %dms / %d minutes, max %dms / %d minutes). A command that keeps producing output keeps running, so long but actively-progressing tasks (downloads, builds) are not killed just for taking a while. You may set an optional timeout in milliseconds\n",
		defaultTimeout.Milliseconds(),
		defaultTimeout/time.Minute,
		maxTimeout.Milliseconds(),
		maxTimeout/time.Minute,
	)
	return "Executes a given bash command and returns its output.\n" +
		"\n" +
		"IMPORTANT: Avoid using this tool to run `find`, `grep`, `cat`, `head`, `tail`, `sed`, `awk`, or `echo` commands, unless explicitly instructed. Instead, use the appropriate dedicated tool as this will provide a much better experience for the user:\n" +
		"- File search: Use Glob tool (NOT find or ls)\n" +
		"- Content search: Use Grep tool (NOT grep or rg)\n" +
		"- Read files: Use Read tool (NOT cat/head/tail)\n" +
		"- Edit files: Use Edit tool (NOT sed/awk)\n" +
		"- Write files: Use Write tool (NOT echo >/cat <<EOF)\n" +
		"- Communication: Output text directly (NOT echo/printf)\n" +
		"\n" +
		"Each command starts in the current session working directory, but shell state does not persist between commands. Commands run under bash with an environment inherited from the user's login shell when available, falling back to the app environment.\n" +
		"\n" +
		"Instructions:\n" +
		"- If your command will create new directories or files, first use `ls` to verify the parent directory exists\n" +
		"- Always quote file paths that contain spaces with double quotes\n" +
		"- Try to maintain your current working directory by using absolute paths\n" +
		"- If the command may create, modify, delete, or move files, populate `expected_file_changes` with the paths you expect it to touch before execution; this is a pre-execution hint for workspace rewind, not the command result\n" +
		timeoutHelp +
		"- A foreground command that stays non-idle will not be killed, so short-to-moderate tasks can run in the foreground and you can monitor them in this turn. If such a command has produced output and stays non-idle past ~3 minutes without exiting (e.g. a dev server you forgot to background), it is automatically promoted to the background and the result returns a bash_id to follow with BashOutput/KillBash\n" +
		"- For commands that may run a long time (large downloads, installs, dev servers), set `run_in_background: true`. It returns a bash_id immediately and is not subject to the inactivity timeout. Tell the user what you started, then follow it with BashOutput (pass a few-second `wait_ms` to wait for the next update without spinning), briefly narrate progress between polls, and stop it with KillBash if it stalls so you can try a different approach\n" +
		"\n" +
		"Git operations:\n" +
		"- NEVER skip hooks (--no-verify, --no-gpg-sign) unless the user explicitly requests it\n" +
		"- NEVER run force push to main/master\n" +
		"- Always create NEW commits rather than amending\n" +
		"- When staging files, prefer adding specific files by name\n" +
		"\n" +
		"Avoid unnecessary `sleep` commands:\n" +
		"- Do not sleep between commands that can run immediately\n" +
		"- If you must poll an external process, use a check command rather than sleeping first\n" +
		"- If you must sleep, keep the duration short (1-5 seconds)", nil
}

// Category returns the tool category.
func (t *BashTool) Category() tools.ToolCategory {
	return tools.CategoryShell
}

// Call executes the bash command.
func (t *BashTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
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

	// Check for dangerous patterns
	if err := t.validateCommand(commandStr); err != nil {
		return nil, err
	}

	if runInBackground, _ := input["run_in_background"].(bool); runInBackground {
		return startBackgroundResult(bashShellPath(), []string{"-c", commandStr}, opts.WorkingDir, commandStr, "bash"), nil
	}

	idleTimeout, err := resolveBashTimeout(input, opts)
	if err != nil {
		return nil, err
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: "Executing command", Percent: 10})
	}

	proc := startManagedProcess(bashShellPath(), []string{"-c", commandStr}, opts.WorkingDir, commandStr, "bash", true)
	emitForegroundCommandUpdate(opts, proc, opts.WorkingDir)
	outcome, output, exitErr := waitForegroundOrPromote(ctx, proc, idleTimeout, foregroundPromoteThreshold())

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "Command completed", Percent: 100})
	}

	return foregroundResult(outcome, output, exitErr, proc, idleTimeout, opts.WorkingDir, commandStr), nil
}

func resolveBashTimeout(input map[string]interface{}, opts *tools.CallOptions) (time.Duration, error) {
	var configured time.Duration
	if opts != nil {
		configured = opts.Timeout
	}
	timeout := tools.ResolveToolTimeout(configured)
	if raw, ok := input["timeout"]; ok {
		timeoutInput, ok := raw.(float64)
		if !ok {
			return 0, fmt.Errorf("parameter 'timeout' must be a number of milliseconds")
		}
		if timeoutInput < 0 {
			return 0, fmt.Errorf("parameter 'timeout' must be non-negative")
		}
		timeout = tools.ResolveToolTimeout(time.Duration(timeoutInput) * time.Millisecond)
	}
	return timeout, nil
}

// validateCommand checks for potentially dangerous commands.
func (t *BashTool) validateCommand(command string) error {
	if isDangerousRootRemove(command) {
		return fmt.Errorf("command blocked for security reasons")
	}

	// Blocked patterns for security
	dangerousPatterns := []string{
		`dd\s+.*of=/dev/(sd|hd|nvme)`, // Direct disk write
		`>\s*/dev/sd`,                 // Direct disk redirect
		`mkfs\.`,                      // Format filesystem
	}

	for _, pattern := range dangerousPatterns {
		matched, _ := regexp.MatchString(pattern, command)
		if matched {
			return fmt.Errorf("command blocked for security reasons")
		}
	}

	return nil
}

func isDangerousRootRemove(command string) bool {
	for _, part := range splitCompoundCommand(command) {
		for _, segment := range strings.Split(part, "|") {
			if isDangerousRootRemoveSegment(segment) {
				return true
			}
		}
	}
	return false
}

func isDangerousRootRemoveSegment(command string) bool {
	command = strings.TrimSpace(command)
	if command == "" {
		return false
	}

	tokens := splitBashWords(command)
	tokens = stripBashPrefixTokens(tokens)
	if len(tokens) == 0 || tokens[0] != "rm" {
		return false
	}

	recursive := false
	force := false
	optionsEnded := false
	for _, token := range tokens[1:] {
		if token == "" {
			continue
		}
		if !optionsEnded && token == "--" {
			optionsEnded = true
			continue
		}
		if !optionsEnded && strings.HasPrefix(token, "-") && token != "-" {
			if token == "--recursive" {
				recursive = true
				continue
			}
			if token == "--force" {
				force = true
				continue
			}
			if strings.HasPrefix(token, "--") {
				continue
			}
			for _, flag := range token[1:] {
				switch flag {
				case 'r', 'R':
					recursive = true
				case 'f':
					force = true
				}
			}
			continue
		}
		if recursive && force && isRootRemovalTarget(token) {
			return true
		}
	}
	return false
}

func stripBashPrefixTokens(tokens []string) []string {
	for len(tokens) > 0 {
		if isShellAssignment(tokens[0]) {
			tokens = tokens[1:]
			continue
		}
		switch tokens[0] {
		case "sudo", "time", "env", "nohup", "stdbuf":
			tokens = stripCommandPrefix(tokens[1:])
		case "nice":
			tokens = stripNicePrefix(tokens[1:])
		default:
			return tokens
		}
	}
	return tokens
}

func stripCommandPrefix(tokens []string) []string {
	for len(tokens) > 0 {
		token := tokens[0]
		if isShellAssignment(token) {
			tokens = tokens[1:]
			continue
		}
		if !strings.HasPrefix(token, "-") || token == "--" {
			if token == "--" {
				return tokens[1:]
			}
			return tokens
		}
		tokens = tokens[1:]
		if takesPrefixFlagValue(token) && len(tokens) > 0 {
			tokens = tokens[1:]
		}
	}
	return tokens
}

func stripNicePrefix(tokens []string) []string {
	for len(tokens) > 0 {
		token := tokens[0]
		if token == "-n" || token == "--adjustment" {
			tokens = tokens[1:]
			if len(tokens) > 0 {
				tokens = tokens[1:]
			}
			continue
		}
		if strings.HasPrefix(token, "-n") && len(token) > 2 {
			tokens = tokens[1:]
			continue
		}
		return tokens
	}
	return tokens
}

func takesPrefixFlagValue(token string) bool {
	return token == "-u" || token == "--user" ||
		token == "-g" || token == "--group" ||
		token == "-C" || token == "--close-from" ||
		token == "-n" || token == "--name" ||
		token == "-o" || token == "--output" ||
		token == "-e" || token == "--error" ||
		token == "--argv0"
}

func isShellAssignment(token string) bool {
	if strings.HasPrefix(token, "$") {
		return true
	}
	idx := strings.Index(token, "=")
	return idx > 0 && !strings.Contains(token[:idx], "/")
}

func isRootRemovalTarget(target string) bool {
	target = strings.Trim(strings.TrimSpace(target), "\"'")
	if target == "" {
		return false
	}
	if filepath.Clean(target) == "/" {
		return true
	}
	if !strings.HasPrefix(target, "/") {
		return false
	}

	firstComponent := strings.TrimPrefix(target, "/")
	if idx := strings.Index(firstComponent, "/"); idx >= 0 {
		firstComponent = firstComponent[:idx]
	}
	return strings.ContainsAny(firstComponent, "*?[{")
}

func splitBashWords(command string) []string {
	var tokens []string
	var current strings.Builder
	inSingleQuote := false
	inDoubleQuote := false

	for _, ch := range command {
		switch {
		case ch == '\'' && !inDoubleQuote:
			inSingleQuote = !inSingleQuote
		case ch == '"' && !inSingleQuote:
			inDoubleQuote = !inDoubleQuote
		case ch == ' ' && !inSingleQuote && !inDoubleQuote:
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(ch)
		}
	}

	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}

	return tokens
}

func bashShellPath() string {
	for _, candidate := range []string{"/bin/bash", "/usr/bin/bash"} {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return candidate
		}
	}
	return "bash"
}

// Schema returns the JSON schema for the tool's input.
func (t *BashTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"command": map[string]interface{}{
				"type":        "string",
				"description": "The bash command to execute",
			},
			"timeout": map[string]interface{}{
				"type":        "number",
				"description": fmt.Sprintf("Inactivity timeout in milliseconds: terminate the command only after it produces no output for this long (default %d, max %d). Commands that stay non-idle are not killed.", tools.EffectiveDefaultToolTimeout().Milliseconds(), tools.EffectiveMaxToolTimeout().Milliseconds()),
			},
			"run_in_background": map[string]interface{}{
				"type":        "boolean",
				"description": "Run the command detached in the background; returns a bash_id immediately and is not subject to the inactivity timeout. Use this for commands that may run a long time (large downloads, installs, dev servers): poll output with BashOutput (with a few-second wait_ms) to follow and narrate progress, and stop it with KillBash if it stalls.",
			},
			"expected_file_changes": map[string]interface{}{
				"type":        "array",
				"description": "Optional pre-execution hints for files or directories this command is expected to create, modify, delete, or move. Used only to improve workspace rewind checkpoints.",
				"items": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"path": map[string]interface{}{
							"type":        "string",
							"description": "Workspace-relative or absolute file, directory, or glob path expected to be affected.",
						},
						"operation": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"create", "modify", "delete", "move", "unknown"},
							"description": "Expected operation type. This is informational and does not control rewind behavior.",
						},
						"kind": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"file", "directory", "glob"},
							"description": "Path kind. Defaults to file when omitted.",
						},
					},
					"required": []string{"path"},
				},
			},
		},
		"required": []string{"command"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns false for bash commands.
func (t *BashTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return false
}

func (t *BashTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	command, _ := input["command"].(string)
	return shellPermissionSpec(command)
}
