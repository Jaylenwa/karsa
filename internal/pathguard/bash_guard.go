package pathguard

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/jaylen/karsa/internal/types"
)

// BashBoundaryStatus describes whether a Bash command clearly stays inside or
// leaves the configured permission scope.
type BashBoundaryStatus int

const (
	BashBoundaryInside BashBoundaryStatus = iota
	BashBoundaryOutside
	BashBoundaryUnknown
)

// BashBoundaryResult contains the result of checking a Bash command against
// the active permission scope.
type BashBoundaryResult struct {
	Status BashBoundaryStatus
	Reason string
}

type BashScopeAccessMode string

const (
	BashScopeReadable BashScopeAccessMode = "readable"
	BashScopeWritable BashScopeAccessMode = "writable"
)

func CheckBashScopeBoundary(command string, scope types.PermissionScope, workingDir string) BashBoundaryResult {
	return CheckBashScopeBoundaryForAccess(command, scope, workingDir, BashScopeWritable)
}

func CheckBashScopeBoundaryForAccess(command string, scope types.PermissionScope, workingDir string, accessMode BashScopeAccessMode) BashBoundaryResult {
	if command == "" || permissionScopeEmpty(scope) {
		return BashBoundaryResult{Status: BashBoundaryUnknown}
	}
	if isPathOutsideScope(workingDir, scope, "", accessMode) {
		return BashBoundaryResult{
			Status: BashBoundaryOutside,
			Reason: fmt.Sprintf("bash working directory is outside %s permission scope: %s", accessMode, workingDir),
		}
	}

	currentDir := workingDir
	for _, segment := range splitBashSegments(command) {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		if isCdCommand(segment) {
			currentDir = resolveCdTarget(segment, currentDir)
			if isPathOutsideScope(currentDir, scope, "", accessMode) {
				return BashBoundaryResult{
					Status: BashBoundaryOutside,
					Reason: fmt.Sprintf("bash cd targets path outside %s permission scope: %s", accessMode, currentDir),
				}
			}
			continue
		}
		if result := checkSingleBashPathScopeBoundary(segment, scope, currentDir, accessMode); result.Status == BashBoundaryOutside {
			return result
		}
	}

	return BashBoundaryResult{Status: BashBoundaryInside}
}

func splitBashSegments(command string) []string {
	var segments []string
	for _, compound := range splitBashCompound(command) {
		for _, piped := range strings.Split(compound, "|") {
			segments = append(segments, piped)
		}
	}
	return segments
}

func checkSingleBashPathScopeBoundary(command string, scope types.PermissionScope, workingDir string, accessMode BashScopeAccessMode) BashBoundaryResult {
	command = strings.TrimSpace(stripBashPrefixes(command))
	if command == "" {
		return BashBoundaryResult{Status: BashBoundaryInside}
	}

	tokens := tokenizeBash(command)
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if token == ">" || token == ">>" {
			if i+1 >= len(tokens) {
				continue
			}
			target := tokens[i+1]
			if target == "/dev/null" {
				continue
			}
			if isPathOutsideWritableScope(target, scope, workingDir) {
				return BashBoundaryResult{
					Status: BashBoundaryOutside,
					Reason: fmt.Sprintf("bash redirection targets path outside writable permission scope: %s", target),
				}
			}
			i++
			continue
		}
		if strings.HasPrefix(token, "-") || isAssignmentToken(token) || isURLToken(token) {
			continue
		}
		if !looksLikeBoundaryPath(token) {
			continue
		}
		if isPathOutsideScope(token, scope, workingDir, accessMode) {
			return BashBoundaryResult{
				Status: BashBoundaryOutside,
				Reason: fmt.Sprintf("bash command references path outside %s permission scope: %s", accessMode, token),
			}
		}
	}
	return BashBoundaryResult{Status: BashBoundaryInside}
}

func isCdCommand(command string) bool {
	fields := strings.Fields(stripBashPrefixes(strings.TrimSpace(command)))
	return len(fields) > 0 && fields[0] == "cd"
}

func isAssignmentToken(token string) bool {
	if strings.HasPrefix(token, "$") {
		return true
	}
	idx := strings.Index(token, "=")
	return idx > 0 && !strings.Contains(token[:idx], "/")
}

func isURLToken(token string) bool {
	return strings.HasPrefix(token, "http://") || strings.HasPrefix(token, "https://")
}

func looksLikeBoundaryPath(token string) bool {
	token = strings.Trim(token, "\"'")
	if token == "" {
		return false
	}
	if strings.HasPrefix(token, "/") ||
		strings.HasPrefix(token, "~/") ||
		strings.HasPrefix(token, "./") ||
		strings.HasPrefix(token, "../") ||
		strings.Contains(token, "/") {
		return true
	}
	// On Windows, also recognize drive-letter and backslash paths. Gated by GOOS
	// because '\' is a legitimate escape/character in Unix shell tokens and would
	// otherwise cause false positives.
	if runtime.GOOS == "windows" {
		if len(token) >= 2 && token[1] == ':' { // C:\, D:/, ...
			return true
		}
		if strings.HasPrefix(token, `\`) || strings.Contains(token, `\`) {
			return true
		}
	}
	return false
}

func isPathOutsideWritableScope(path string, scope types.PermissionScope, workingDir string) bool {
	return isPathOutsideScope(path, scope, workingDir, BashScopeWritable)
}

func isPathOutsideScope(path string, scope types.PermissionScope, workingDir string, accessMode BashScopeAccessMode) bool {
	access := &PathAccess{Scope: scope, WorkingDir: workingDir}
	if accessMode == BashScopeReadable {
		return ValidateReadPath(path, access) != nil
	}
	return ValidateWritePath(path, access) != nil
}

func permissionScopeEmpty(scope types.PermissionScope) bool {
	return len(scope.WorkspaceRoots) == 0 &&
		len(scope.ScratchRoots) == 0 &&
		len(scope.AssetRoots) == 0 &&
		len(scope.ExplicitReadRoots) == 0
}

// resolveCdTarget returns the new working directory if the command is a cd command.
// If the command is not cd, it returns the current workingDir unchanged.
func resolveCdTarget(command string, currentDir string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return currentDir
	}

	// Strip prefixes
	command = stripBashPrefixes(command)

	fields := strings.Fields(command)
	if len(fields) == 0 || fields[0] != "cd" {
		return currentDir
	}

	// cd without argument → home directory
	if len(fields) == 1 {
		home, err := os.UserHomeDir()
		if err != nil {
			return currentDir
		}
		return home
	}

	// cd with path argument
	target := fields[1]
	// Skip flags like cd -P, cd -L
	for i := 1; i < len(fields); i++ {
		if !strings.HasPrefix(fields[i], "-") {
			target = fields[i]
			break
		}
	}

	return ExpandPath(target, currentDir)
}

// tokenizeBash splits a bash command into tokens, respecting quotes.
// This is a simplified tokenizer — it handles single and double quotes
// but not complex shell syntax like $() or backticks.
func tokenizeBash(command string) []string {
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

// stripBashPrefixes removes common command prefixes (sudo, time, nice, env, nohup).
func stripBashPrefixes(command string) string {
	prefixes := []string{"sudo ", "time ", "nice ", "env ", "nohup ", "stdbuf "}
	for {
		stripped := false
		for _, prefix := range prefixes {
			if strings.HasPrefix(command, prefix) {
				command = strings.TrimSpace(command[len(prefix):])
				stripped = true
			}
		}
		if !stripped {
			break
		}
	}
	return command
}

// splitBashCompound splits a command on &&, ;, || operators.
func splitBashCompound(command string) []string {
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
