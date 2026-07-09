package permission

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

func TestEngineDenyRulesOverrideFullAccess(t *testing.T) {
	workspace := t.TempDir()
	outside := filepath.Join(t.TempDir(), "source.go")
	engine := NewEngine()

	result, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool: testTool{name: "Write", class: tools.PermissionClassBuiltinFileWrite},
		Input: map[string]interface{}{
			"file_path": outside,
		},
		Context: &types.ToolPermissionContext{
			Profile: types.PermissionProfileFullAccess,
			Scope:   testScope(workspace),
			AlwaysDenyRules: map[string][]types.PermissionRule{
				"Write": {
					{
						Source:       types.RuleSourceSession,
						RuleBehavior: types.PermissionBehaviorDeny,
						RuleValue: types.PermissionRuleValue{
							ToolName:    "Write",
							RuleContent: outside,
						},
					},
				},
			},
		},
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Allowed || result.RequiresApproval || result.Source != string(types.RuleSourceSession) || result.Outcome != string(types.OutcomeDeny) {
		t.Fatalf("result = %#v, want session deny before full access", result)
	}
}

func TestEngineDefaultAllowsBuiltinFileToolsInsideWorkspace(t *testing.T) {
	workspace := t.TempDir()
	engine := NewEngine()
	tests := []struct {
		name string
		tool tools.Tool
	}{
		{"Write", testTool{name: "Write", class: tools.PermissionClassBuiltinFileWrite}},
		{"Edit", testTool{name: "Edit", class: tools.PermissionClassBuiltinFileEdit}},
		{"Delete", testTool{name: "Delete", class: tools.PermissionClassBuiltinFileDelete}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := engine.Evaluate(context.Background(), EvaluateRequest{
				Tool:       tt.tool,
				Input:      map[string]interface{}{"file_path": filepath.Join(workspace, "source.go")},
				Context:    permCtx(types.PermissionProfileDefault, workspace),
				WorkingDir: workspace,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !result.Allowed || result.RequiresApproval || result.Reason != reasonBuiltinFileTool || result.ApprovalRoute != string(types.RouteNone) {
				t.Fatalf("result = %#v, want builtin file tool allow", result)
			}
		})
	}
}

func TestEngineAllowsAgentToolLikeReadOnlyTool(t *testing.T) {
	workspace := t.TempDir()
	engine := NewEngine()
	for _, profile := range []types.PermissionProfile{
		types.PermissionProfileDefault,
		types.PermissionProfileAutoReview,
	} {
		t.Run(string(profile), func(t *testing.T) {
			result, err := engine.Evaluate(context.Background(), EvaluateRequest{
				Tool:       testTool{name: "Agent", class: tools.PermissionClassReadOnly},
				Input:      map[string]interface{}{"prompt": "search the repo"},
				Context:    permCtx(profile, workspace),
				WorkingDir: workspace,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !result.Allowed || result.RequiresApproval || result.ApprovalRoute != string(types.RouteNone) {
				t.Fatalf("result = %#v, want Agent tool allowed without approval", result)
			}
		})
	}
}

func TestEngineAllowsWebSearchLikeReadOnlyTool(t *testing.T) {
	workspace := t.TempDir()
	engine := NewEngine()
	for _, profile := range []types.PermissionProfile{
		types.PermissionProfileDefault,
		types.PermissionProfileAutoReview,
	} {
		t.Run(string(profile), func(t *testing.T) {
			result, err := engine.Evaluate(context.Background(), EvaluateRequest{
				Tool:       testTool{name: "WebSearch", class: tools.PermissionClassReadOnly, category: tools.CategoryWeb},
				Input:      map[string]interface{}{"query": "karsa"},
				Context:    permCtx(profile, workspace),
				WorkingDir: workspace,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !result.Allowed || result.RequiresApproval || result.ApprovalRoute != string(types.RouteNone) {
				t.Fatalf("result = %#v, want WebSearch allowed without approval", result)
			}
		})
	}
}

func TestEngineDefaultAllowsScratchRootWrites(t *testing.T) {
	workspace := t.TempDir()
	scratch := t.TempDir()
	engine := NewEngine()
	ctx := permCtx(types.PermissionProfileDefault, workspace)
	ctx.Scope.ScratchRoots = []types.PermissionScopeRoot{{Path: scratch, Kind: types.PermissionScopeScratch, Source: types.RuleSourcePolicySettings}}

	result, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Write", class: tools.PermissionClassBuiltinFileWrite},
		Input:      map[string]interface{}{"file_path": filepath.Join(scratch, "frame.png")},
		Context:    ctx,
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Allowed || result.RequiresApproval {
		t.Fatalf("result = %#v, want scratch write allow", result)
	}
}

func TestEngineDefaultAllowsAssetReadButNotWrite(t *testing.T) {
	workspace := t.TempDir()
	assets := t.TempDir()
	engine := NewEngine()
	ctx := permCtx(types.PermissionProfileDefault, workspace)
	ctx.Scope.AssetRoots = []types.PermissionScopeRoot{{Path: assets, Kind: types.PermissionScopeAssets, Source: types.RuleSourceSession}}

	read, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Read"},
		Input:      map[string]interface{}{"file_path": filepath.Join(assets, "input.txt")},
		Context:    ctx,
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !read.Allowed || read.RequiresApproval {
		t.Fatalf("read = %#v, want asset read allow", read)
	}

	write, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Write", class: tools.PermissionClassBuiltinFileWrite},
		Input:      map[string]interface{}{"file_path": filepath.Join(assets, "input.txt")},
		Context:    ctx,
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if write.Allowed || !write.RequiresApproval || write.Source != string(sourceWorkspaceBoundary) {
		t.Fatalf("write = %#v, want asset write boundary approval", write)
	}
}

func TestEngineDefaultAllowsReadOnlyShellAgainstAssetRoot(t *testing.T) {
	workspace := t.TempDir()
	assets := t.TempDir()
	assetFile := filepath.Join(assets, "input.mp4")
	engine := NewEngine()
	ctx := permCtx(types.PermissionProfileDefault, workspace)
	ctx.Scope.AssetRoots = []types.PermissionScopeRoot{{Path: assets, Kind: types.PermissionScopeAssets, Source: types.RuleSourceSession}}

	result, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Bash", class: tools.PermissionClassShell, category: tools.CategoryShell},
		Input:      map[string]interface{}{"command": "ffprobe -v error -show_format -show_streams " + assetFile + " 2>&1 | head -60"},
		Context:    ctx,
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Allowed || result.RequiresApproval {
		t.Fatalf("result = %#v, want read-only shell asset access allow", result)
	}
}

func TestEngineDefaultAsksForMutatingShellAgainstAssetRoot(t *testing.T) {
	workspace := t.TempDir()
	assets := t.TempDir()
	assetFile := filepath.Join(assets, "input.mp4")
	engine := NewEngine()
	ctx := permCtx(types.PermissionProfileDefault, workspace)
	ctx.Scope.AssetRoots = []types.PermissionScopeRoot{{Path: assets, Kind: types.PermissionScopeAssets, Source: types.RuleSourceSession}}

	result, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Bash", class: tools.PermissionClassShell, category: tools.CategoryShell},
		Input:      map[string]interface{}{"command": "echo hi > " + assetFile},
		Context:    ctx,
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Allowed || !result.RequiresApproval || result.Source != string(sourceWorkspaceBoundary) {
		t.Fatalf("result = %#v, want mutating shell asset access approval", result)
	}
}

func TestEngineDefaultAllowsReadOnlyShellCommands(t *testing.T) {
	workspace := t.TempDir()
	engine := NewEngine()
	for _, command := range []string{
		"pwd",
		"ls",
		"cat go.mod",
		"git status",
		"git diff",
		"printf hi >/dev/null",
		"gofmt one.go",
		"prettier --check one.go",
		"Get-Process > $null",
	} {
		t.Run(command, func(t *testing.T) {
			result, err := engine.Evaluate(context.Background(), EvaluateRequest{
				Tool:       testTool{name: "Bash", class: tools.PermissionClassShell, category: tools.CategoryShell},
				Input:      map[string]interface{}{"command": command},
				Context:    permCtx(types.PermissionProfileDefault, workspace),
				WorkingDir: workspace,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !result.Allowed || result.RequiresApproval || result.Reason != reasonShellReadOnly {
				t.Fatalf("result = %#v, want read-only shell allow", result)
			}
		})
	}
}

func TestEngineDefaultAsksForBashFilesystemMutation(t *testing.T) {
	workspace := t.TempDir()
	engine := NewEngine()
	for _, command := range []string{
		"rm old.txt",
		"touch new.txt",
		"mkdir dir",
		"find . -delete",
		"sed -i 's/a/b/g' file.txt",
		"sed --in-place 's/a/b/g' file.txt",
		"echo hi > file.txt",
		"printf hi >> file.txt",
		"cat > file.txt",
		"cat <<'EOF' > file.txt\nhi\nEOF",
		"cat file.txt 2>&1 > out.txt",
		"tee file.txt",
		"gofmt -w one.go",
		"go mod tidy",
		"npm install",
		"prettier --write one.go",
		"ruff --fix pkg",
		"black pkg",
		"git reset --hard",
		"git clean -fd",
		"git restore -- file.txt",
		"echo $(touch generated.txt)",
		"(rm old.txt)",
		"`touch generated.txt`",
	} {
		t.Run(command, func(t *testing.T) {
			result, err := engine.Evaluate(context.Background(), EvaluateRequest{
				Tool:       testTool{name: "Bash", class: tools.PermissionClassShell, category: tools.CategoryShell},
				Input:      map[string]interface{}{"command": command},
				Context:    permCtx(types.PermissionProfileDefault, workspace),
				WorkingDir: workspace,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.Allowed || !result.RequiresApproval || result.Reason != reasonShellMutation || result.ApprovalRoute != string(types.RouteManual) {
				t.Fatalf("result = %#v, want manual approval for shell mutation", result)
			}
		})
	}
}

func TestEngineDefaultAsksForPowerShellFilesystemMutation(t *testing.T) {
	workspace := t.TempDir()
	engine := NewEngine()
	for _, command := range []string{
		"Remove-Item old.txt",
		"New-Item file.txt",
		"Set-Content file.txt hi",
		"Add-Content file.txt hi",
		"Clear-Content file.txt",
		"Rename-Item old.txt new.txt",
		"echo hi > file.txt",
		"Get-Content file.txt | Out-File out.txt",
	} {
		t.Run(command, func(t *testing.T) {
			result, err := engine.Evaluate(context.Background(), EvaluateRequest{
				Tool:       testTool{name: "PowerShell", class: tools.PermissionClassShell, category: tools.CategoryShell},
				Input:      map[string]interface{}{"command": command},
				Context:    permCtx(types.PermissionProfileDefault, workspace),
				WorkingDir: workspace,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.Allowed || !result.RequiresApproval || result.Reason != reasonShellMutation || result.ApprovalRoute != string(types.RouteManual) {
				t.Fatalf("result = %#v, want manual approval for PowerShell mutation", result)
			}
		})
	}
}

func TestEngineDefaultAsksForUnknownShellCommand(t *testing.T) {
	workspace := t.TempDir()
	engine := NewEngine()
	for _, command := range []string{
		"python update.py",
		"python - <<'PY'\nfrom pathlib import Path\nPath('a.txt').write_text('x')\nPY",
		"echo \"$(pwd)\"",
		"echo $(python maybe.py)",
		"(ls)",
		"(python maybe.py)",
		"kill 123",
		"Stop-Process -Name notepad",
	} {
		t.Run(command, func(t *testing.T) {
			result, err := engine.Evaluate(context.Background(), EvaluateRequest{
				Tool:       testTool{name: "Bash", class: tools.PermissionClassShell, category: tools.CategoryShell},
				Input:      map[string]interface{}{"command": command},
				Context:    permCtx(types.PermissionProfileDefault, workspace),
				WorkingDir: workspace,
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.Allowed || !result.RequiresApproval || result.Reason != reasonShellUnknown || result.ApprovalRoute != string(types.RouteManual) {
				t.Fatalf("result = %#v, want manual approval for unknown shell", result)
			}
		})
	}
}

func TestEngineAutoReviewRoutesOnlyDefaultAskDecisions(t *testing.T) {
	workspace := t.TempDir()
	engine := NewEngine()

	allowed, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Write", class: tools.PermissionClassBuiltinFileWrite},
		Input:      map[string]interface{}{"file_path": filepath.Join(workspace, "source.go")},
		Context:    permCtx(types.PermissionProfileAutoReview, workspace),
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !allowed.Allowed || allowed.RequiresApproval || allowed.ApprovalRoute != string(types.RouteNone) {
		t.Fatalf("allowed = %#v, want no auto-review for default allow", allowed)
	}

	asked, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Bash", class: tools.PermissionClassShell, category: tools.CategoryShell},
		Input:      map[string]interface{}{"command": "touch new.txt"},
		Context:    permCtx(types.PermissionProfileAutoReview, workspace),
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if asked.Allowed || !asked.RequiresApproval || asked.ApprovalRoute != string(types.RouteAutoReview) || asked.Source != string(sourceShellMutation) {
		t.Fatalf("asked = %#v, want auto-review route for shell mutation", asked)
	}

	explicitAsk, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Write", class: tools.PermissionClassBuiltinFileWrite},
		Input:      map[string]interface{}{"file_path": filepath.Join(workspace, "ask.go")},
		Context:    explicitAskCtx(types.PermissionProfileAutoReview, workspace, "Write", filepath.Join(workspace, "ask.go")),
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if explicitAsk.Allowed || !explicitAsk.RequiresApproval || explicitAsk.ApprovalRoute != string(types.RouteAutoReview) || explicitAsk.Source != string(sourceExplicitAsk) {
		t.Fatalf("explicitAsk = %#v, want auto-review route for explicit ask rule", explicitAsk)
	}
}

func TestEngineAutoReviewRoutesAllDefaultAskDecisionsToReviewer(t *testing.T) {
	workspace := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.go")
	engine := NewEngine()

	boundary, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Read"},
		Input:      map[string]interface{}{"file_path": outside},
		Context:    permCtx(types.PermissionProfileAutoReview, workspace),
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if boundary.Allowed || !boundary.RequiresApproval || boundary.Source != string(sourceWorkspaceBoundary) || boundary.ApprovalRoute != string(types.RouteAutoReview) {
		t.Fatalf("boundary = %#v, want auto-review boundary approval", boundary)
	}

	mcp, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "mcp__server__write", category: tools.CategoryMCP, class: tools.PermissionClassMCP},
		Input:      map[string]interface{}{},
		Context:    permCtx(types.PermissionProfileAutoReview, workspace),
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if mcp.Allowed || !mcp.RequiresApproval || mcp.Source != string(sourceMCPDefault) || mcp.ApprovalRoute != string(types.RouteAutoReview) {
		t.Fatalf("mcp = %#v, want auto-review MCP approval", mcp)
	}
}

func TestEngineFullAccessAllowsShellMutation(t *testing.T) {
	workspace := t.TempDir()
	engine := NewEngine()

	result, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Bash", class: tools.PermissionClassShell, category: tools.CategoryShell},
		Input:      map[string]interface{}{"command": "rm old.txt"},
		Context:    permCtx(types.PermissionProfileFullAccess, workspace),
		WorkingDir: workspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Allowed || result.RequiresApproval || result.Reason != reasonFullAccessMode {
		t.Fatalf("result = %#v, want fullAccess allow", result)
	}
}

func TestWorkspaceBoundaryUsesWorkingDirForSearchToolsWithoutPath(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	engine := NewEngine()

	result, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Grep"},
		Input:      map[string]interface{}{},
		Context:    permCtx(types.PermissionProfileDefault, workspace),
		WorkingDir: outside,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Allowed || !result.RequiresApproval || result.Source != string(sourceWorkspaceBoundary) {
		t.Fatalf("result = %#v, want workspace boundary approval for search working dir", result)
	}
}

func TestEngineNilContextUsesDefaultProfile(t *testing.T) {
	engine := NewEngine()

	result, err := engine.Evaluate(context.Background(), EvaluateRequest{
		Tool:       testTool{name: "Bash", class: tools.PermissionClassShell, category: tools.CategoryShell},
		Input:      map[string]interface{}{"command": "python update.py"},
		WorkingDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Allowed || !result.RequiresApproval || result.Reason != reasonShellUnknown || result.ApprovalRoute != string(types.RouteManual) {
		t.Fatalf("result = %#v, want default-profile approval", result)
	}
}

func permCtx(profile types.PermissionProfile, workspace string) *types.ToolPermissionContext {
	return &types.ToolPermissionContext{
		Profile: profile,
		Scope:   testScope(workspace),
	}
}

func testScope(workspace string) types.PermissionScope {
	return types.PermissionScope{
		WorkspaceRoots: []types.PermissionScopeRoot{{Path: workspace, Kind: types.PermissionScopeWorkspace, Source: types.RuleSourceSession}},
	}
}

func explicitAskCtx(profile types.PermissionProfile, workspace, toolName, pattern string) *types.ToolPermissionContext {
	ctx := permCtx(profile, workspace)
	ctx.AlwaysAskRules = map[string][]types.PermissionRule{
		toolName: {
			{
				Source:       types.RuleSourceSession,
				RuleBehavior: types.PermissionBehaviorAsk,
				RuleValue: types.PermissionRuleValue{
					ToolName:    toolName,
					RuleContent: pattern,
				},
			},
		},
	}
	return ctx
}

type testTool struct {
	tools.ToolDefaults
	name     string
	category tools.ToolCategory
	class    tools.PermissionClass
}

func (t testTool) Name() string { return t.name }

func (t testTool) Description(context.Context) (string, error) {
	return t.name, nil
}

func (t testTool) Category() tools.ToolCategory {
	if t.category != "" {
		return t.category
	}
	return tools.CategoryFile
}

func (t testTool) Call(context.Context, map[string]interface{}, *tools.CallOptions) (*tools.ToolResult, error) {
	return tools.NewToolResult(nil), nil
}

func (t testTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"object"}`), nil
}

func (t testTool) IsConcurrencySafe(map[string]interface{}) bool { return true }
func (t testTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	class := t.class
	if class == "" {
		switch t.name {
		case "Read", "Glob", "Grep":
			class = tools.PermissionClassReadOnly
		case "Write":
			class = tools.PermissionClassBuiltinFileWrite
		case "Edit":
			class = tools.PermissionClassBuiltinFileEdit
		case "Delete":
			class = tools.PermissionClassBuiltinFileDelete
		case "Bash", "PowerShell":
			class = tools.PermissionClassShell
		default:
			class = tools.PermissionClassStateMutation
		}
	}

	filePath, _ := input["file_path"].(string)
	if filePath == "" && (t.name == "Glob" || t.name == "Grep") {
		filePath, _ = input["path"].(string)
		if filePath == "" {
			filePath = workingDir
		}
	}
	spec := tools.ToolPermissionSpec{
		Class: class,
		Rule: tools.ToolRuleSpec{
			Content:          filePath,
			SuggestedPattern: filePath,
			MatchStrategy:    types.MatchGlob,
			Matcher: func(pattern string) bool {
				if filePath == "" {
					return false
				}
				if strings.HasSuffix(pattern, "/**") {
					prefix := strings.TrimSuffix(pattern, "/**")
					rel, err := filepath.Rel(prefix, filePath)
					return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
				}
				return pattern == filePath
			},
		},
	}
	if filePath != "" {
		kind := tools.PermissionPathFile
		if t.name == "Glob" || t.name == "Grep" {
			kind = tools.PermissionPathSearch
		}
		spec.Paths = []tools.PermissionPathRef{{Path: filePath, Kind: kind}}
	}
	if class == tools.PermissionClassShell {
		command, _ := input["command"].(string)
		spec.ShellCommand = command
		spec.Rule.Content = command
		spec.Rule.SuggestedPattern = command
	}
	return spec
}
