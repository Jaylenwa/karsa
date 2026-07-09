package builtins

import (
	"regexp"
	"strings"
	"testing"

	permengine "github.com/jaylen/karsa/internal/permission"
	"github.com/jaylen/karsa/internal/processutil"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

// ============================================================================
// Bash Pattern Tests
// ============================================================================

func TestGenerateBashPattern(t *testing.T) {
	tests := []struct {
		command  string
		expected string
	}{
		// Basic commands with sub-commands
		{"go test ./...", "go test *"},
		{"go build -o bin/main .", "go build *"},
		{"go run main.go", "go run *"},
		{"go mod tidy", "go mod *"},
		{"go get github.com/foo/bar", "go get *"},

		// npm commands
		{"npm run dev", "npm run *"},
		{"npm install axios", "npm install *"},
		{"npm test", "npm test *"},

		// npx commands
		{"npx vite build", "npx vite *"},
		{"npx tsc --noEmit", "npx tsc *"},

		// git commands
		{"git status", "git status *"},
		{"git log --oneline", "git log *"},
		{"git diff HEAD", "git diff *"},
		{"git add -A", "git add *"},

		// Single commands — first flag preserved as behavior modifier
		{"ls -la /tmp", "ls -la /tmp/*"},
		{"cat file.txt", "cat *"},
		{"pwd", "pwd *"},
		{"echo hello", "echo *"},
		{"rm -rf /tmp", "rm -rf /tmp/*"},
		{"curl -s \"wttr.in/Beijing?format=%l:+%c+%t+%h+%w\"", "curl -s *"},
		{"curl https://example.com", "curl *"},
		{"find . -name '*.go'", "find *"},
		{"find -name '*.go' -type f", "find -name *"},

		// Commands with flags before sub-command (multi-sub-cmd tools)
		{"go -v test ./...", "go test *"},

		// Compound commands — should return empty
		{"cd /tmp && rm -rf *", ""},
		{"go build . ; go test ./...", ""},
		{"go test || echo failed", ""},

		// Edge cases
		{"", ""},
		{"   ", ""},
	}

	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			result := generateBashPattern(tt.command)
			if result != tt.expected {
				t.Errorf("generateBashPattern(%q) = %q, want %q", tt.command, result, tt.expected)
			}
		})
	}
}

func TestBashPrefixMatch(t *testing.T) {
	tests := []struct {
		pattern  string
		command  string
		expected bool
	}{
		{"go test *", "go test ./...", true},
		{"go test *", "go build .", false},
		{"npm run *", "npm run dev", true},
		{"npm run *", "npm install axios", false},
		{"go test", "go test ./...", true},
		{"go test", "go build .", false},

		// Path-aware glob patterns
		{"open /Users/jaylen/demo/game/*.html", "open /Users/jaylen/demo/game/index.html", true},
		{"open /Users/jaylen/demo/game/*.html", "open /Users/jaylen/demo/game/style.css", false},
		{"open /Users/jaylen/demo/game/*.html", "open /etc/passwd", false},
		{"open /Users/jaylen/demo/game/*.html", "open /Users/jaylen/demo/other/test.html", false},
		{"ls -la /tmp/*", "ls -la /tmp/build", true},
		{"ls -la /tmp/*", "ls -la /var/log", false},
		{"cat /etc/*", "cat /etc/hosts", true},
		{"cat /etc/*", "cat /tmp/test", false},
	}

	for _, tt := range tests {
		t.Run(tt.pattern+"_"+tt.command, func(t *testing.T) {
			result := bashPrefixMatch(tt.pattern, tt.command)
			if result != tt.expected {
				t.Errorf("bashPrefixMatch(%q, %q) = %v, want %v", tt.pattern, tt.command, result, tt.expected)
			}
		})
	}
}

// ============================================================================
// BashTool PermissionSpec rule tests
// ============================================================================

func TestBashToolPermissionSpecRulePattern(t *testing.T) {
	tool := &BashTool{}

	tests := []struct {
		name     string
		input    map[string]interface{}
		expected string
	}{
		{
			name:     "go test",
			input:    map[string]interface{}{"command": "go test ./..."},
			expected: "go test *",
		},
		{
			name:     "compound command",
			input:    map[string]interface{}{"command": "cd /tmp && rm -rf *"},
			expected: "",
		},
		{
			name:     "no command",
			input:    map[string]interface{}{},
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tool.PermissionSpec(tt.input, "").Rule.SuggestedPattern
			if result != tt.expected {
				t.Errorf("SuggestedPattern = %q, want %q", result, tt.expected)
			}
		})
	}
}

func TestBashToolPermissionSpecRuleMatch(t *testing.T) {
	tool := &BashTool{}

	tests := []struct {
		name     string
		pattern  string
		input    map[string]interface{}
		expected bool
	}{
		{
			name:     "empty pattern matches everything",
			pattern:  "",
			input:    map[string]interface{}{"command": "rm -rf /"},
			expected: true,
		},
		{
			name:     "prefix match",
			pattern:  "go test *",
			input:    map[string]interface{}{"command": "go test ./..."},
			expected: true,
		},
		{
			name:     "prefix no match",
			pattern:  "go test *",
			input:    map[string]interface{}{"command": "go build ."},
			expected: false,
		},
		{
			name:     "regex match",
			pattern:  "regex:^go (test|build)",
			input:    map[string]interface{}{"command": "go test ./..."},
			expected: true,
		},
		{
			name:     "regex no match",
			pattern:  "regex:^go (test|build)",
			input:    map[string]interface{}{"command": "npm run dev"},
			expected: false,
		},
		{
			name:     "no command in input",
			pattern:  "go test *",
			input:    map[string]interface{}{},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tool.PermissionSpec(tt.input, "").Rule.Matches(tt.pattern)
			if result != tt.expected {
				t.Errorf("Rule.Matches(%q) = %v, want %v", tt.pattern, result, tt.expected)
			}
		})
	}
}

// ============================================================================
// Bash Command Classification Tests
// ============================================================================

func TestClassifyBashShellMutation(t *testing.T) {
	tests := []struct {
		command  string
		expected permengine.ShellMutationClass
	}{
		{"ls", permengine.ShellReadOnly},
		{"git status", permengine.ShellReadOnly},
		{"go test ./...", permengine.ShellReadOnly},
		{"rm -rf /tmp", permengine.ShellMutatesFilesystem},
		{"cat file.txt", permengine.ShellReadOnly},
		{"echo hello", permengine.ShellReadOnly},
		{"npm run dev", permengine.ShellReadOnly},
		{"go build .", permengine.ShellReadOnly},
		{"", permengine.ShellUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			result := permengine.ClassifyShellMutation(tt.command)
			if result != tt.expected {
				t.Errorf("ClassifyShellMutation(%q) = %v, want %v", tt.command, result, tt.expected)
			}
		})
	}
}

func TestBashValidateCommandRootRemove(t *testing.T) {
	tool := &BashTool{}
	tests := []struct {
		name    string
		command string
		blocked bool
	}{
		{
			name:    "workspace absolute paths allowed",
			command: "rm -rf /Users/jaylen/demo/go-tiktoken/tokenizer /Users/jaylen/demo/go-tiktoken/loader",
			blocked: false,
		},
		{name: "root directory blocked", command: "rm -rf /", blocked: true},
		{name: "root current directory blocked", command: "rm -rf /.", blocked: true},
		{name: "root wildcard blocked", command: "rm -rf /*", blocked: true},
		{name: "root hidden wildcard blocked", command: "rm -rf /.*", blocked: true},
		{name: "split recursive force flags blocked", command: "rm -r -f /", blocked: true},
		{name: "long recursive force flags blocked", command: "rm --recursive --force /", blocked: true},
		{name: "sudo prefix blocked", command: "sudo rm -rf /", blocked: true},
		{name: "sudo user prefix blocked", command: "sudo -u root rm -rf /", blocked: true},
		{name: "env prefix blocked", command: "env PATH=/bin rm -rf /", blocked: true},
		{name: "nonrecursive root remove not hard blocked", command: "rm -f /", blocked: false},
		{name: "absolute temp directory allowed", command: "rm -rf /tmp/build-output", blocked: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tool.validateCommand(tt.command)
			if tt.blocked && err == nil {
				t.Fatalf("validateCommand(%q) allowed command, want blocked", tt.command)
			}
			if !tt.blocked && err != nil {
				t.Fatalf("validateCommand(%q) = %v, want allowed", tt.command, err)
			}
		})
	}
}

// ============================================================================
// File Pattern Tests
// ============================================================================

func TestGenerateFilePattern(t *testing.T) {
	tests := []struct {
		name       string
		filePath   string
		workingDir string
		expected   string
	}{
		{
			name:       "go file in working dir",
			filePath:   "/Users/jaylen/go/src/karsa/main.go",
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "/Users/jaylen/go/src/karsa/**/*.go",
		},
		{
			name:       "ts file in working dir",
			filePath:   "/Users/jaylen/go/src/karsa/frontend/src/App.tsx",
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "/Users/jaylen/go/src/karsa/**/*.tsx",
		},
		{
			name:       "file outside working dir",
			filePath:   "/Users/jaylen/.karsa/config.json",
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "/Users/jaylen/.karsa/*.json",
		},
		{
			name:       "no extension in working dir",
			filePath:   "/Users/jaylen/go/src/karsa/Makefile",
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "/Users/jaylen/go/src/karsa/**/Makefile",
		},
		{
			name:       "empty path",
			filePath:   "",
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "",
		},
		{
			name:       "no working dir",
			filePath:   "/Users/jaylen/go/src/karsa/main.go",
			workingDir: "",
			expected:   "/Users/jaylen/go/src/karsa/*.go",
		},
		{
			name:       "sandbox session file",
			filePath:   "/Users/jaylen/.karsa/sessions/2ddc4390-cb1f-4593-a1e5-86941753132c/sandbox/snake.html",
			workingDir: "/Users/jaylen/.karsa/sessions/2ddc4390-cb1f-4593-a1e5-86941753132c/sandbox",
			expected:   "/Users/jaylen/.karsa/sessions/2ddc4390-cb1f-4593-a1e5-86941753132c/sandbox/**/*.html",
		},
		{
			name:       "sandbox session nested file",
			filePath:   "/Users/jaylen/.karsa/sessions/abc-123/sandbox/subdir/style.css",
			workingDir: "/Users/jaylen/.karsa/sessions/abc-123/sandbox",
			expected:   "/Users/jaylen/.karsa/sessions/abc-123/sandbox/**/*.css",
		},
		{
			name:       "project session uses workingDir prefix",
			filePath:   "/Users/jaylen/go/src/karsa/main.go",
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "/Users/jaylen/go/src/karsa/**/*.go",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := generateFilePattern(tt.filePath, tt.workingDir)
			if result != tt.expected {
				t.Errorf("generateFilePattern(%q, %q) = %q, want %q", tt.filePath, tt.workingDir, result, tt.expected)
			}
		})
	}
}

func TestGlobMatch(t *testing.T) {
	tests := []struct {
		pattern  string
		str      string
		expected bool
	}{
		// Exact match
		{"hello", "hello", true},
		{"hello", "world", false},
		// Single * in file paths
		{"*.go", "main.go", true},
		{"*.go", "main.ts", false},
		// Double ** (recursive)
		{"**/*.go", "/Users/jaylen/go/src/karsa/main.go", true},
		{"**/*.go", "/Users/jaylen/go/src/karsa/internal/app.go", true},
		{"**/*.go", "/Users/jaylen/go/src/karsa/main.ts", false},
		{"**/test/**", "/Users/jaylen/go/src/karsa/test/main.go", true},
		// ? single char
		{"test?.go", "test1.go", true},
		{"test?.go", "test12.go", false},
	}

	for _, tt := range tests {
		t.Run(tt.pattern+"_"+tt.str, func(t *testing.T) {
			result := globMatch(tt.pattern, tt.str)
			if result != tt.expected {
				t.Errorf("globMatch(%q, %q) = %v, want %v", tt.pattern, tt.str, result, tt.expected)
			}
		})
	}
}

// ============================================================================
// FileReadTool PermissionSpec rule tests
// ============================================================================

func TestFileReadToolPermissionSpecRulePattern(t *testing.T) {
	tool := &FileReadTool{}

	tests := []struct {
		name       string
		input      map[string]interface{}
		workingDir string
		expected   string
	}{
		{
			name:       "file in working dir",
			input:      map[string]interface{}{"file_path": "/Users/jaylen/go/src/karsa/main.go"},
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "/Users/jaylen/go/src/karsa/**/*.go",
		},
		{
			name:       "file outside working dir",
			input:      map[string]interface{}{"file_path": "/Users/jaylen/.karsa/config.json"},
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "/Users/jaylen/.karsa/*.json",
		},
		{
			name:       "filePath alias",
			input:      map[string]interface{}{"filePath": "/Users/jaylen/go/src/karsa/main.go"},
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "/Users/jaylen/go/src/karsa/**/*.go",
		},
		{
			name:       "no file path",
			input:      map[string]interface{}{},
			workingDir: "/Users/jaylen/go/src/karsa",
			expected:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tool.PermissionSpec(tt.input, tt.workingDir).Rule.SuggestedPattern
			if result != tt.expected {
				t.Errorf("SuggestedPattern = %q, want %q", result, tt.expected)
			}
		})
	}
}

func TestFileReadToolPermissionSpecRuleMatch(t *testing.T) {
	tool := &FileReadTool{}

	tests := []struct {
		name     string
		pattern  string
		input    map[string]interface{}
		expected bool
	}{
		{
			name:     "empty pattern matches everything",
			pattern:  "",
			input:    map[string]interface{}{"file_path": "/tmp/file.go"},
			expected: true,
		},
		{
			name:     "glob match",
			pattern:  "**/*.go",
			input:    map[string]interface{}{"file_path": "/Users/jaylen/go/src/karsa/main.go"},
			expected: true,
		},
		{
			name:     "glob no match different ext",
			pattern:  "**/*.go",
			input:    map[string]interface{}{"file_path": "/Users/jaylen/go/src/karsa/main.ts"},
			expected: false,
		},
		{
			name:     "absolute glob match",
			pattern:  "/Users/jaylen/.karsa/*.json",
			input:    map[string]interface{}{"file_path": "/Users/jaylen/.karsa/config.json"},
			expected: true,
		},
		{
			name:     "regex match",
			pattern:  "regex:\\.go$",
			input:    map[string]interface{}{"file_path": "/Users/jaylen/go/src/karsa/main.go"},
			expected: true,
		},
		{
			name:     "filePath alias",
			pattern:  "**/*.go",
			input:    map[string]interface{}{"filePath": "/Users/jaylen/go/src/karsa/main.go"},
			expected: true,
		},
		{
			name:     "no file path in input",
			pattern:  "**/*.go",
			input:    map[string]interface{}{},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tool.PermissionSpec(tt.input, "").Rule.Matches(tt.pattern)
			if result != tt.expected {
				t.Errorf("Rule.Matches(%q) = %v, want %v", tt.pattern, result, tt.expected)
			}
		})
	}
}

// ============================================================================
// Interface Compliance Tests
// ============================================================================

func TestBashToolImplementsTool(t *testing.T) {
	var _ tools.Tool = (*BashTool)(nil)
}

func TestFileReadToolImplementsTool(t *testing.T) {
	var _ tools.Tool = (*FileReadTool)(nil)
}

func TestFileEditToolImplementsTool(t *testing.T) {
	var _ tools.Tool = (*FileEditTool)(nil)
}

func TestFileWriteToolImplementsTool(t *testing.T) {
	var _ tools.Tool = (*FileWriteTool)(nil)
}

// ============================================================================
// MatchStrategy Type Tests (verify types.MatchStrategy works)
// ============================================================================

func TestMatchStrategyValues(t *testing.T) {
	if types.MatchPrefix != 0 {
		t.Errorf("MatchPrefix should be 0, got %d", types.MatchPrefix)
	}
	if types.MatchGlob != 1 {
		t.Errorf("MatchGlob should be 1, got %d", types.MatchGlob)
	}
	if types.MatchExact != 2 {
		t.Errorf("MatchExact should be 2, got %d", types.MatchExact)
	}
}

// ============================================================================
// Bash Environment Tests
// ============================================================================

func TestParseNullEnv(t *testing.T) {
	env := processutil.ParseNullEnv([]byte("PATH=/custom/bin\x00HOME=/tmp/home\x00EMPTY=\x00invalid\x00"))
	want := []string{"PATH=/custom/bin", "HOME=/tmp/home", "EMPTY="}
	if strings.Join(env, "\n") != strings.Join(want, "\n") {
		t.Fatalf("parseNullEnv() = %#v, want %#v", env, want)
	}
}

func TestCommandEnvIncludesPathHomeAndShell(t *testing.T) {
	env := processutil.CommandEnv()
	required := []string{"PATH=", "HOME=", "SHELL="}
	for _, want := range required {
		if !envContainsPrefix(env, want) {
			t.Fatalf("environment missing %q: %#v", want, env)
		}
	}
}

func TestMergeEnvsPreservesAppVariablesAndLetsLoginOverridePath(t *testing.T) {
	env := processutil.MergeEnvs(
		[]string{"PATH=/app/bin", "HOME=/app/home", "APP_ONLY=1"},
		[]string{"PATH=/login/bin", "SHELL=/bin/zsh"},
	)
	for _, want := range []string{"PATH=/login/bin", "HOME=/app/home", "APP_ONLY=1", "SHELL=/bin/zsh"} {
		if !envContainsExact(env, want) {
			t.Fatalf("merged env missing %q: %#v", want, env)
		}
	}
}

// ============================================================================
// ToolDefaults Default Implementation Tests
// ============================================================================

func TestToolDefaultsPermissionSpec(t *testing.T) {
	defaults := tools.ToolDefaults{}
	spec := defaults.PermissionSpec(map[string]interface{}{"foo": "bar"}, "/tmp")
	if spec.Class != tools.PermissionClassStateMutation {
		t.Errorf("ToolDefaults.PermissionSpec class = %q, want state_mutation", spec.Class)
	}
	if spec.Rule.Matches("some_pattern") {
		t.Error("default empty rule should not match non-empty pattern")
	}
}

func TestAgentToolPermissionSpecIsReadOnly(t *testing.T) {
	tool := &AgentTool{}
	spec := tool.PermissionSpec(map[string]interface{}{"prompt": "search the repo"}, "/tmp")
	if spec.Class != tools.PermissionClassReadOnly {
		t.Fatalf("AgentTool.PermissionSpec class = %q, want read_only", spec.Class)
	}
}

func TestWebSearchToolPermissionSpecIsReadOnly(t *testing.T) {
	tool := &WebSearchTool{}
	spec := tool.PermissionSpec(map[string]interface{}{"query": "karsa"}, "/tmp")
	if spec.Class != tools.PermissionClassReadOnly {
		t.Fatalf("WebSearchTool.PermissionSpec class = %q, want read_only", spec.Class)
	}
}

// Suppress unused import warning
var _ = regexp.MustCompile

func envContainsExact(env []string, want string) bool {
	for _, entry := range env {
		if entry == want {
			return true
		}
	}
	return false
}

func envContainsPrefix(env []string, prefix string) bool {
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			return true
		}
	}
	return false
}
