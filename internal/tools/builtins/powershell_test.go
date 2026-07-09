package builtins

import (
	"context"
	"testing"

	permengine "github.com/jaylen/karsa/internal/permission"
	"github.com/jaylen/karsa/internal/tools"
)

func TestClassifyPowerShellCommand(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    permengine.ShellMutationClass
	}{
		{"empty", "", permengine.ShellUnknown},
		{"get-childitem is read only", "Get-ChildItem", permengine.ShellReadOnly},
		{"case-insensitive cmdlet", "get-process", permengine.ShellReadOnly},
		{"alias ls is read only", "ls", permengine.ShellReadOnly},
		{"version check is read only", "node --version", permengine.ShellReadOnly},
		{"git status is read only", "git status", permengine.ShellReadOnly},
		{"git push is unknown", "git push", permengine.ShellUnknown},
		{"remove-item mutates filesystem", "Remove-Item foo.txt", permengine.ShellMutatesFilesystem},
		{"rm alias mutates filesystem", "rm bar", permengine.ShellMutatesFilesystem},
		{"stop-process is unknown", "Stop-Process -Name notepad", permengine.ShellUnknown},
		{"unknown native cmd", "my-custom.exe arg", permengine.ShellUnknown},
		{"output redirect mutates files", "Get-ChildItem > out.txt", permengine.ShellMutatesFilesystem},
		{"redirect to null stays read only", "Get-Process > $null", permengine.ShellReadOnly},
		{"set-content mutates files", "Set-Content -Path a.txt -Value x", permengine.ShellMutatesFilesystem},
		{"pipeline read only then mutation", "Get-ChildItem | Remove-Item", permengine.ShellMutatesFilesystem},
		{"pipeline of read only stays read only", "Get-Process | Sort-Object CPU", permengine.ShellReadOnly},
		{"compound takes most restrictive", "Get-ChildItem; Remove-Item foo", permengine.ShellMutatesFilesystem},
		{"compound read only then unknown", "Get-ChildItem; git push", permengine.ShellUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := permengine.ClassifyShellMutation(tt.command); got != tt.want {
				t.Fatalf("ClassifyShellMutation(%q) = %v, want %v", tt.command, got, tt.want)
			}
		})
	}
}

func TestPowerShellToolPermissionSpec(t *testing.T) {
	tool := &PowerShellTool{}

	spec := tool.PermissionSpec(map[string]interface{}{"command": "Get-ChildItem"}, "")
	if spec.Class != tools.PermissionClassShell {
		t.Fatalf("PermissionSpec class = %q, want shell", spec.Class)
	}
	if got := permengine.ClassifyShellMutation(spec.ShellCommand); got != permengine.ShellReadOnly {
		t.Fatalf("ClassifyShellMutation = %q, want read_only", got)
	}

	spec = tool.PermissionSpec(map[string]interface{}{"command": "Remove-Item foo"}, "")
	if got := permengine.ClassifyShellMutation(spec.ShellCommand); got != permengine.ShellMutatesFilesystem {
		t.Fatalf("ClassifyShellMutation = %q, want mutates_filesystem", got)
	}
}

func TestPowerShellValidateCommandBlocksDangerous(t *testing.T) {
	tool := &PowerShellTool{}
	blocked := []string{
		`Remove-Item C:\ -Recurse -Force`,
		`Remove-Item -Path C:\* -Recurse -Force`,
		"Format-Volume -DriveLetter D",
		"Clear-Disk -Number 0",
	}
	for _, cmd := range blocked {
		if err := tool.validateCommand(cmd); err == nil {
			t.Errorf("validateCommand(%q) = nil, want blocked", cmd)
		}
	}

	allowed := []string{
		"Remove-Item .\\build -Recurse -Force",
		"Get-ChildItem",
		"git status",
	}
	for _, cmd := range allowed {
		if err := tool.validateCommand(cmd); err != nil {
			t.Errorf("validateCommand(%q) = %v, want nil", cmd, err)
		}
	}
}

func TestPowerShellToolRuleMatching(t *testing.T) {
	tool := &PowerShellTool{}

	spec := tool.PermissionSpec(map[string]interface{}{"command": "git status"}, "")
	pattern := spec.Rule.SuggestedPattern
	if pattern != "git status *" {
		t.Fatalf("SuggestedPattern = %q, want %q", pattern, "git status *")
	}
	spec = tool.PermissionSpec(map[string]interface{}{"command": "git status --short"}, "")
	if !spec.Rule.Matches(pattern) {
		t.Error("pattern should match git status --short")
	}
	spec = tool.PermissionSpec(map[string]interface{}{"command": "git push"}, "")
	if spec.Rule.Matches(pattern) {
		t.Error("pattern should not match git push")
	}
	spec = tool.PermissionSpec(map[string]interface{}{"command": "Get-ChildItem"}, "")
	if !spec.Rule.Matches("regex:^Get-") {
		t.Error("regex rule should match Get-ChildItem")
	}
}

func TestPowerShellCallMissingExecutable(t *testing.T) {
	if powershellPath() != "" {
		t.Skip("PowerShell is installed; skipping not-found path")
	}
	result, err := (&PowerShellTool{}).Call(context.Background(), map[string]interface{}{
		"command": "Get-ChildItem",
	}, &tools.CallOptions{})
	if err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	if result == nil || !result.IsError {
		t.Fatalf("expected error result when PowerShell is missing, got %#v", result)
	}
}
