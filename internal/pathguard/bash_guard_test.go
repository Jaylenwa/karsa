package pathguard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jaylen/karsa/internal/types"
)

func TestCheckBashScopeBoundary(t *testing.T) {
	sandboxDir, err := os.MkdirTemp("", "karsa_bash_guard_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sandboxDir)

	insideFile := filepath.Join(sandboxDir, "file.txt")
	scope := types.PermissionScope{
		WorkspaceRoots: []types.PermissionScopeRoot{{Path: sandboxDir, Kind: types.PermissionScopeWorkspace}},
	}

	tests := []struct {
		name    string
		command string
		status  BashBoundaryStatus
	}{
		{"unknown inside cwd", "custom-build --flag", BashBoundaryInside},
		{"read inside absolute path", "cat " + insideFile, BashBoundaryInside},
		{"read outside absolute path", "cat /etc/hosts", BashBoundaryOutside},
		{"cd outside then read", "cd /tmp && ls", BashBoundaryOutside},
		{"relative path inside", "cat ./file.txt", BashBoundaryInside},
		{"parent path outside", "cat ../outside.txt", BashBoundaryOutside},
		{"redirection outside", "echo hello > /tmp/test.txt", BashBoundaryOutside},
		{"tee outside", "echo hello | tee /tmp/test.txt", BashBoundaryOutside},
		{"https ignored", "curl https://example.com/path", BashBoundaryInside},
		{"assignment ignored", "NODE_ENV=production npm test", BashBoundaryInside},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := CheckBashScopeBoundary(tt.command, scope, sandboxDir)
			if result.Status != tt.status {
				t.Errorf("CheckBashScopeBoundary(%q) = %+v, want status=%v", tt.command, result, tt.status)
			}
		})
	}
}

func TestValidateScopePathSymlinkAndRelative(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}

	insideLink := filepath.Join(root, "inside-link")
	if err := os.Symlink(workspace, insideLink); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	outsideLink := filepath.Join(workspace, "outside-link")
	if err := os.Symlink(outside, outsideLink); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	access := &PathAccess{
		Scope:      types.PermissionScope{WorkspaceRoots: []types.PermissionScopeRoot{{Path: workspace, Kind: types.PermissionScopeWorkspace}}},
		WorkingDir: workspace,
	}
	if err := ValidateReadPath("./file.txt", access); err != nil {
		t.Fatalf("relative path in workspace rejected: %v", err)
	}
	if err := ValidateReadPath(filepath.Join(insideLink, "file.txt"), access); err != nil {
		t.Fatalf("symlink to workspace rejected: %v", err)
	}
	if err := ValidateReadPath(filepath.Join(outsideLink, "file.txt"), access); err == nil {
		t.Fatal("symlink escape accepted, want rejection")
	}
}

func TestValidateScopeAllowsScratchWriteAndRejectsAssetWrite(t *testing.T) {
	scratch := t.TempDir()
	asset := t.TempDir()
	access := &PathAccess{
		Scope: types.PermissionScope{
			ScratchRoots: []types.PermissionScopeRoot{{Path: scratch, Kind: types.PermissionScopeScratch}},
			AssetRoots:   []types.PermissionScopeRoot{{Path: asset, Kind: types.PermissionScopeAssets}},
		},
		WorkingDir: scratch,
	}
	if err := ValidateWritePath(filepath.Join(scratch, "out.txt"), access); err != nil {
		t.Fatalf("scratch write rejected: %v", err)
	}
	if err := ValidateReadPath(filepath.Join(asset, "input.txt"), access); err != nil {
		t.Fatalf("asset read rejected: %v", err)
	}
	if err := ValidateWritePath(filepath.Join(asset, "input.txt"), access); err == nil {
		t.Fatal("asset write accepted, want rejection")
	}
}

func TestCheckBashScopeBoundaryReadableModeAllowsAssets(t *testing.T) {
	workspace := t.TempDir()
	asset := t.TempDir()
	assetFile := filepath.Join(asset, "input.mp4")
	scope := types.PermissionScope{
		WorkspaceRoots: []types.PermissionScopeRoot{{Path: workspace, Kind: types.PermissionScopeWorkspace}},
		AssetRoots:     []types.PermissionScopeRoot{{Path: asset, Kind: types.PermissionScopeAssets}},
	}

	read := CheckBashScopeBoundaryForAccess("ffprobe "+assetFile+" | head -60", scope, workspace, BashScopeReadable)
	if read.Status != BashBoundaryInside {
		t.Fatalf("read status = %+v, want inside", read)
	}

	write := CheckBashScopeBoundaryForAccess("echo hi > "+assetFile, scope, workspace, BashScopeWritable)
	if write.Status != BashBoundaryOutside {
		t.Fatalf("write status = %+v, want outside", write)
	}
}

func TestResolveCdTarget(t *testing.T) {
	home, _ := os.UserHomeDir()

	tests := []struct {
		name        string
		command     string
		currentDir  string
		expectedDir string
	}{
		{"cd absolute", "cd /etc", "/home/user", "/etc"},
		{"cd relative", "cd subdir", "/home/user", "/home/user/subdir"},
		{"cd parent", "cd ..", "/home/user/subdir", "/home/user"},
		{"cd home", "cd", "/home/user", home},
		{"non-cd command", "ls /etc", "/home/user", "/home/user"},
		{"cd with flags", "cd -P /etc", "/home/user", "/etc"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := resolveCdTarget(tt.command, tt.currentDir)
			if result != tt.expectedDir {
				t.Errorf("resolveCdTarget(%q, %q) = %q, want %q", tt.command, tt.currentDir, result, tt.expectedDir)
			}
		})
	}
}

func TestTokenizeBash(t *testing.T) {
	tests := []struct {
		name     string
		command  string
		expected []string
	}{
		{"simple", "echo hello", []string{"echo", "hello"}},
		{"redirect", "echo hello > /tmp/test.txt", []string{"echo", "hello", ">", "/tmp/test.txt"}},
		{"double quotes", `echo "hello world" > /tmp/test.txt`, []string{"echo", "hello world", ">", "/tmp/test.txt"}},
		{"single quotes", "echo 'hello world' > /tmp/test.txt", []string{"echo", "hello world", ">", "/tmp/test.txt"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tokenizeBash(tt.command)
			if len(result) != len(tt.expected) {
				t.Errorf("tokenizeBash(%q) = %v, want %v", tt.command, result, tt.expected)
				return
			}
			for i, token := range result {
				if token != tt.expected[i] {
					t.Errorf("tokenizeBash(%q)[%d] = %q, want %q", tt.command, i, token, tt.expected[i])
				}
			}
		})
	}
}
