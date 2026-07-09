package permission

import (
	"path/filepath"
	"strings"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

type ShellMutationClass string

const (
	ShellReadOnly          ShellMutationClass = "read_only"
	ShellMutatesFilesystem ShellMutationClass = "mutates_filesystem"
	ShellUnknown           ShellMutationClass = "unknown"
)

func permissionSpec(tool tools.Tool, input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	if tool == nil {
		return tools.StateMutationPermissionSpec()
	}
	spec := tool.PermissionSpec(input, workingDir).Normalized()
	if spec.Class == tools.PermissionClassMCP && tool.Category() != tools.CategoryMCP {
		spec.Class = tools.PermissionClassStateMutation
	}
	return spec
}

func decideByClass(profile types.PermissionProfile, spec tools.ToolPermissionSpec, routeFor func(decisionSource) types.ApprovalRoute) *Decision {
	class := spec.Class
	switch class {
	case tools.PermissionClassAlwaysSafe:
		return allow(reasonAlwaysSafe, sourceDefault)
	case tools.PermissionClassReadOnly:
		return allow(reasonReadOnly, sourceDefault)
	case tools.PermissionClassBuiltinFileWrite, tools.PermissionClassBuiltinFileEdit, tools.PermissionClassBuiltinFileDelete:
		return allow(reasonBuiltinFileTool, sourceDefault)
	case tools.PermissionClassShell:
		switch ClassifyShellMutation(spec.ShellCommand) {
		case ShellReadOnly:
			return allow(reasonShellReadOnly, sourceDefault)
		case ShellMutatesFilesystem:
			return ask(reasonShellMutation, string(sourceShellMutation), routeFor(sourceShellMutation))
		default:
			return ask(reasonShellUnknown, string(sourceShellUnknown), routeFor(sourceShellUnknown))
		}
	case tools.PermissionClassMCP:
		return ask(reasonMCPRequiresApproval, string(sourceMCPDefault), routeFor(sourceMCPDefault))
	default:
		return ask(reasonRequiresApproval, string(sourceDefault), routeFor(sourceDefault))
	}
}

func ClassifyShellMutation(command string) ShellMutationClass {
	return classifyShellMutation(command, 0)
}

func classifyShellMutation(command string, depth int) ShellMutationClass {
	command = strings.TrimSpace(command)
	if command == "" {
		return ShellUnknown
	}
	if depth > 4 {
		return ShellUnknown
	}
	result := ShellReadOnly
	if class, found := classifyShellEvaluationSyntax(command, depth); found {
		if class == ShellMutatesFilesystem {
			return ShellMutatesFilesystem
		}
		result = ShellUnknown
	}
	if containsShellMutationSyntax(command) {
		return ShellMutatesFilesystem
	}
	segments := splitShellSegments(command)
	if len(segments) == 0 {
		return ShellUnknown
	}
	for _, segment := range segments {
		class := classifyShellSegment(segment)
		if class == ShellMutatesFilesystem {
			return ShellMutatesFilesystem
		}
		if class == ShellUnknown {
			result = ShellUnknown
		}
	}
	return result
}

func containsShellMutationSyntax(command string) bool {
	lower := strings.ToLower(command)
	if hasFileOutputRedirection(command) {
		return true
	}
	for _, marker := range []string{
		" sed -i", "sed -i", " sed --in-place", "sed --in-place",
		" perl -pi", "perl -pi",
		" out-file", "out-file", " set-content", "set-content",
		" add-content", "add-content", " clear-content", "clear-content",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	for _, token := range shellWordsWithOperators(command) {
		if isPowerShellMutatingToken(token) {
			return true
		}
	}
	return false
}

func hasFileOutputRedirection(command string) bool {
	tokens := shellWordsWithOperators(command)
	for i, token := range tokens {
		if token == ">" || token == ">>" || token == "&>" || token == "&>>" {
			if isDescriptorRedirection(tokens, i) {
				continue
			}
			if i+1 < len(tokens) && isNullRedirectionTarget(tokens[i+1]) {
				continue
			}
			return true
		}
		if strings.HasPrefix(token, ">") || strings.HasPrefix(token, ">>") || strings.HasPrefix(token, "&>") || strings.HasPrefix(token, "&>>") {
			target := strings.TrimLeft(strings.TrimPrefix(token, "&"), ">")
			if target != "" && isNullRedirectionTarget(target) {
				continue
			}
			return true
		}
	}
	return false
}

func isDescriptorRedirection(tokens []string, opIndex int) bool {
	if opIndex+1 >= len(tokens) {
		return false
	}
	target := strings.Trim(strings.TrimSpace(tokens[opIndex+1]), `"'`)
	if target == "" {
		return false
	}
	if target == "-" || strings.HasPrefix(target, "&") && isShellDescriptorToken(strings.TrimPrefix(target, "&")) {
		return true
	}
	if opIndex > 0 && isShellDescriptorToken(tokens[opIndex-1]) && strings.HasPrefix(target, "&") {
		return true
	}
	return false
}

func isShellDescriptorToken(token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	for _, r := range token {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isNullRedirectionTarget(target string) bool {
	target = strings.Trim(strings.TrimSpace(target), `"'`)
	return target == "/dev/null" || strings.EqualFold(target, "$null") || strings.EqualFold(target, "nul")
}

func splitShellSegments(command string) []string {
	var segments []string
	var current strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	flush := func() {
		part := strings.TrimSpace(current.String())
		if part != "" {
			segments = append(segments, part)
		}
		current.Reset()
	}
	for i := 0; i < len(command); i++ {
		ch := command[i]
		if escaped {
			current.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			current.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			current.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			current.WriteByte(ch)
			continue
		}
		if !inSingle && !inDouble {
			if ch == ';' || ch == '|' {
				if ch == '|' && i+1 < len(command) && command[i+1] == '|' {
					i++
				}
				flush()
				continue
			}
			if ch == '&' && i+1 < len(command) && command[i+1] == '&' {
				i++
				flush()
				continue
			}
		}
		current.WriteByte(ch)
	}
	flush()
	return segments
}

func classifyShellSegment(segment string) ShellMutationClass {
	fields := shellWordsWithOperators(strings.TrimSpace(segment))
	if len(fields) == 0 {
		return ShellUnknown
	}
	fields = stripShellCommandPrefixes(fields)
	if len(fields) == 0 {
		return ShellUnknown
	}
	cmd := strings.ToLower(filepath.Base(fields[0]))
	switch cmd {
	case "git":
		return classifyGitShellCommand(fields[1:])
	case "find":
		if findArgsMutate(fields[1:]) {
			return ShellMutatesFilesystem
		}
		return ShellReadOnly
	case "sed":
		if sedArgsMutate(fields[1:]) {
			return ShellMutatesFilesystem
		}
		return ShellReadOnly
	case "perl":
		if perlArgsMutate(fields[1:]) {
			return ShellMutatesFilesystem
		}
		return ShellUnknown
	case "gofmt":
		if shellArgsContain(fields[1:], "-w") {
			return ShellMutatesFilesystem
		}
		return ShellReadOnly
	case "go":
		return classifyGoShellCommand(fields[1:])
	case "node", "python", "python3", "ruby", "java", "rustc", "pip", "pip3", "gh", "docker", "kubectl":
		if shellArgsContainAny(fields[1:], "--version", "-version", "-V", "version", "--help", "-h", "help") {
			return ShellReadOnly
		}
		return ShellUnknown
	case "npm", "yarn", "pnpm", "bun":
		return classifyPackageManagerShellCommand(fields[1:])
	case "prettier":
		if shellArgsContainAny(fields[1:], "--write", "-w") {
			return ShellMutatesFilesystem
		}
		return ShellReadOnly
	case "eslint", "ruff":
		if shellArgsContain(fields[1:], "--fix") {
			return ShellMutatesFilesystem
		}
		return ShellReadOnly
	case "black", "isort", "rustfmt":
		return ShellMutatesFilesystem
	case "shfmt":
		if shellArgsContain(fields[1:], "-w") {
			return ShellMutatesFilesystem
		}
		return ShellReadOnly
	case "cargo":
		return classifyCargoShellCommand(fields[1:])
	case "patch":
		return ShellMutatesFilesystem
	case "pwd", "ls", "dir", "cat", "type", "head", "tail", "wc", "stat", "grep", "rg", "file", "ffprobe", "diff", "du", "df", "which", "whereis", "echo", "printf", "date", "whoami", "hostname", "uname", "id", "env", "printenv", "true", "false", "test", "[", "basename", "dirname", "realpath", "readlink", "get-location", "get-childitem", "gci", "get-content", "gc", "select-string", "sls", "get-item", "test-path", "resolve-path", "get-process", "get-service", "get-date", "get-command", "get-help", "get-member", "where-object", "where", "select-object", "select", "sort-object", "sort", "measure-object", "measure", "compare-object", "format-table", "ft", "format-list", "fl":
		return ShellReadOnly
	case "rm", "rmdir", "touch", "mkdir", "mv", "cp", "chmod", "chown", "truncate", "tee", "install", "dd", "mkfs", "fdisk", "parted",
		"del", "erase", "ni", "ri", "rd", "remove-item", "new-item", "move-item", "copy-item", "set-content", "add-content", "clear-content", "rename-item", "out-file", "tee-object", "set-item", "clear-item", "remove-itemproperty", "new-itemproperty", "set-itemproperty", "clear-itemproperty":
		return ShellMutatesFilesystem
	case "format-volume", "clear-disk", "remove-partition", "initialize-disk":
		return ShellMutatesFilesystem
	case "kill", "killall", "pkill", "shutdown", "reboot", "halt", "poweroff", "stop-process", "stop-service", "stop-computer", "restart-computer":
		return ShellUnknown
	default:
		return ShellUnknown
	}
}

func classifyGitShellCommand(args []string) ShellMutationClass {
	if len(args) == 0 {
		return ShellUnknown
	}
	subcmd := firstNonFlagShellArg(args)
	switch strings.ToLower(subcmd) {
	case "status", "diff", "log", "show", "branch", "remote", "rev-parse", "describe", "config", "tag", "blame", "ls-files", "ls-tree", "ls-remote", "merge-base", "name-rev", "for-each-ref":
		return ShellReadOnly
	case "checkout", "reset", "clean", "restore", "rm", "mv", "apply", "commit", "merge", "rebase", "stash", "switch", "pull":
		return ShellMutatesFilesystem
	default:
		return ShellUnknown
	}
}

func classifyGoShellCommand(args []string) ShellMutationClass {
	if len(args) == 0 {
		return ShellUnknown
	}
	subcmd := firstNonFlagShellArg(args)
	switch strings.ToLower(subcmd) {
	case "version", "env", "list", "test", "build":
		return ShellReadOnly
	case "fmt", "get":
		return ShellMutatesFilesystem
	case "mod":
		for _, arg := range args {
			if arg == "tidy" || arg == "download" {
				return ShellMutatesFilesystem
			}
		}
		return ShellUnknown
	default:
		return ShellUnknown
	}
}

func classifyCargoShellCommand(args []string) ShellMutationClass {
	if strings.ToLower(firstNonFlagShellArg(args)) == "fmt" {
		return ShellMutatesFilesystem
	}
	if shellArgsContainAny(args, "--version", "-V", "version") {
		return ShellReadOnly
	}
	return ShellUnknown
}

func classifyPackageManagerShellCommand(args []string) ShellMutationClass {
	if shellArgsContainAny(args, "--version", "-v", "version") {
		return ShellReadOnly
	}
	switch strings.ToLower(firstNonFlagShellArg(args)) {
	case "run", "test", "exec", "init", "create":
		return ShellReadOnly
	case "install", "i", "add", "remove", "rm", "update", "upgrade", "dedupe", "prune":
		return ShellMutatesFilesystem
	default:
		return ShellUnknown
	}
}

func firstNonFlagShellArg(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if shellFlagTakesValue(arg) {
			i++
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		return arg
	}
	return ""
}

func findArgsMutate(args []string) bool {
	for i, arg := range args {
		lower := strings.ToLower(arg)
		if lower == "-delete" {
			return true
		}
		if (lower == "-exec" || lower == "-execdir") && i+1 < len(args) {
			cmd := strings.ToLower(filepath.Base(args[i+1]))
			switch cmd {
			case "rm", "rmdir", "touch", "mkdir", "mv", "cp", "chmod", "chown", "truncate", "sed", "perl", "sh", "bash":
				return true
			}
		}
	}
	return false
}

func sedArgsMutate(args []string) bool {
	for _, arg := range args {
		lower := strings.ToLower(arg)
		if lower == "-i" || lower == "--in-place" || strings.HasPrefix(lower, "-i") {
			return true
		}
	}
	return false
}

func perlArgsMutate(args []string) bool {
	for _, arg := range args {
		lower := strings.ToLower(arg)
		if strings.HasPrefix(lower, "-") && strings.Contains(lower, "p") && strings.Contains(lower, "i") {
			return true
		}
	}
	return false
}

func shellArgsContain(args []string, needle string) bool {
	for _, arg := range args {
		if arg == needle {
			return true
		}
	}
	return false
}

func shellArgsContainAny(args []string, needles ...string) bool {
	for _, needle := range needles {
		if shellArgsContain(args, needle) {
			return true
		}
	}
	return false
}

func shellFlagTakesValue(arg string) bool {
	switch arg {
	case "-C", "-c", "-o", "-p", "-u", "-g", "--config", "--cwd", "--prefix", "--path":
		return true
	default:
		return false
	}
}

func isPowerShellMutatingToken(token string) bool {
	token = strings.Trim(strings.ToLower(token), "{}()[];,")
	switch token {
	case "remove-item", "new-item", "move-item", "copy-item", "set-content", "add-content", "clear-content", "rename-item", "out-file", "tee-object", "set-item", "clear-item", "remove-itemproperty", "new-itemproperty", "set-itemproperty", "clear-itemproperty":
		return true
	default:
		return false
	}
}

func classifyShellEvaluationSyntax(command string, depth int) (ShellMutationClass, bool) {
	found := false
	for i := 0; i < len(command); i++ {
		switch command[i] {
		case '\\':
			i++
		case '\'':
			i = skipShellQuoted(command, i, '\'')
		case '"':
			var class ShellMutationClass
			i, class, found = skipShellDoubleQuoted(command, i, depth, found)
			if class == ShellMutatesFilesystem {
				return ShellMutatesFilesystem, true
			}
		case '`':
			end := findShellBacktickEnd(command, i+1)
			if end < 0 {
				return ShellUnknown, true
			}
			class := classifyShellMutation(command[i+1:end], depth+1)
			if class == ShellMutatesFilesystem {
				return ShellMutatesFilesystem, true
			}
			found = true
			i = end
		case '$':
			if i+1 < len(command) && command[i+1] == '(' {
				end := findMatchingShellParen(command, i+1)
				if end < 0 {
					return ShellUnknown, true
				}
				class := classifyShellMutation(command[i+2:end], depth+1)
				if class == ShellMutatesFilesystem {
					return ShellMutatesFilesystem, true
				}
				found = true
				i = end
			}
		case '<', '>':
			if i+1 < len(command) && command[i+1] == '(' {
				end := findMatchingShellParen(command, i+1)
				if end < 0 {
					return ShellUnknown, true
				}
				class := classifyShellMutation(command[i+2:end], depth+1)
				if class == ShellMutatesFilesystem {
					return ShellMutatesFilesystem, true
				}
				found = true
				i = end
			}
		case '(':
			if isShellGroupStart(command, i) {
				end := findMatchingShellParen(command, i)
				if end < 0 {
					return ShellUnknown, true
				}
				class := classifyShellMutation(command[i+1:end], depth+1)
				if class == ShellMutatesFilesystem {
					return ShellMutatesFilesystem, true
				}
				found = true
				i = end
			}
		}
	}
	if found {
		return ShellUnknown, true
	}
	return "", false
}

func skipShellDoubleQuoted(command string, start int, depth int, found bool) (int, ShellMutationClass, bool) {
	for i := start + 1; i < len(command); i++ {
		switch command[i] {
		case '\\':
			i++
		case '`':
			end := findShellBacktickEnd(command, i+1)
			if end < 0 {
				return len(command) - 1, ShellUnknown, true
			}
			class := classifyShellMutation(command[i+1:end], depth+1)
			if class == ShellMutatesFilesystem {
				return end, ShellMutatesFilesystem, true
			}
			found = true
			i = end
		case '$':
			if i+1 < len(command) && command[i+1] == '(' {
				end := findMatchingShellParen(command, i+1)
				if end < 0 {
					return len(command) - 1, ShellUnknown, true
				}
				class := classifyShellMutation(command[i+2:end], depth+1)
				if class == ShellMutatesFilesystem {
					return end, ShellMutatesFilesystem, true
				}
				found = true
				i = end
			}
		case '"':
			return i, "", found
		}
	}
	return len(command) - 1, "", found
}

func skipShellQuoted(command string, start int, quote byte) int {
	for i := start + 1; i < len(command); i++ {
		if command[i] == quote {
			return i
		}
	}
	return len(command) - 1
}

func findShellBacktickEnd(command string, start int) int {
	escaped := false
	for i := start; i < len(command); i++ {
		if escaped {
			escaped = false
			continue
		}
		if command[i] == '\\' {
			escaped = true
			continue
		}
		if command[i] == '`' {
			return i
		}
	}
	return -1
}

func findMatchingShellParen(command string, openIndex int) int {
	depth := 0
	for i := openIndex; i < len(command); i++ {
		switch command[i] {
		case '\\':
			i++
		case '\'':
			i = skipShellQuoted(command, i, '\'')
		case '"':
			for j := i + 1; j < len(command); j++ {
				if command[j] == '\\' {
					j++
					continue
				}
				if command[j] == '"' {
					i = j
					break
				}
				if j == len(command)-1 {
					i = j
				}
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func isShellGroupStart(command string, index int) bool {
	if index == 0 {
		return true
	}
	for i := index - 1; i >= 0; i-- {
		switch command[i] {
		case ' ', '\t', '\n', '\r':
			continue
		case ';', '|', '&':
			return true
		default:
			return false
		}
	}
	return true
}

func stripShellCommandPrefixes(fields []string) []string {
	for len(fields) > 0 {
		cmd := strings.ToLower(filepath.Base(fields[0]))
		if cmd == "git" {
			return fields
		}
		switch cmd {
		case "sudo":
			fields = fields[1:]
			fields = stripSudoOptions(fields)
			continue
		case "env":
			fields = fields[1:]
			fields = stripEnvOptionsAndAssignments(fields)
			continue
		case "time", "nice", "nohup", "command":
			fields = fields[1:]
			continue
		}
		if isShellAssignmentToken(fields[0]) {
			fields = fields[1:]
			continue
		}
		return fields
	}
	return fields
}

func stripSudoOptions(fields []string) []string {
	for len(fields) > 0 && strings.HasPrefix(fields[0], "-") {
		option := fields[0]
		fields = fields[1:]
		switch option {
		case "-u", "--user", "-g", "--group", "-h", "--host", "-p", "--prompt":
			if len(fields) > 0 {
				fields = fields[1:]
			}
		}
	}
	return fields
}

func stripEnvOptionsAndAssignments(fields []string) []string {
	for len(fields) > 0 {
		if isShellAssignmentToken(fields[0]) {
			fields = fields[1:]
			continue
		}
		if strings.HasPrefix(fields[0], "-") {
			fields = fields[1:]
			continue
		}
		return fields
	}
	return fields
}

func isShellAssignmentToken(token string) bool {
	idx := strings.Index(token, "=")
	return idx > 0 && !strings.ContainsAny(token[:idx], `/\`)
}

func shellWordsWithOperators(command string) []string {
	var tokens []string
	var current strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	flush := func() {
		if current.Len() == 0 {
			return
		}
		tokens = append(tokens, current.String())
		current.Reset()
	}
	for _, r := range command {
		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && !inSingle {
			escaped = true
			continue
		}
		switch r {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
				continue
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
				continue
			}
		case ' ', '\t', '\n', '\r':
			if !inSingle && !inDouble {
				flush()
				continue
			}
		case '>', '|', ';':
			if !inSingle && !inDouble {
				flush()
				tokens = append(tokens, string(r))
				continue
			}
		}
		current.WriteRune(r)
	}
	flush()
	return mergeRedirectionTokens(tokens)
}

func mergeRedirectionTokens(tokens []string) []string {
	if len(tokens) == 0 {
		return tokens
	}
	out := make([]string, 0, len(tokens))
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if token == ">" && i+1 < len(tokens) && tokens[i+1] == ">" {
			out = append(out, ">>")
			i++
			continue
		}
		out = append(out, token)
	}
	return out
}
