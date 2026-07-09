package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/audit"
	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

type permissionTestTool struct {
	name            string
	class           tools.PermissionClass
	category        tools.ToolCategory
	serial          bool
	output          interface{}
	call            func(map[string]interface{})
	callWithOptions func(map[string]interface{}, *tools.CallOptions)
	err             error
}

func TestFileHistoryPathsForToolCall(t *testing.T) {
	workingDir := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one.go", "two.go"} {
		if err := os.WriteFile(filepath.Join(workingDir, name), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(workingDir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workingDir, "pkg", "a.py"), []byte("print('a')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workingDir, "pkg", "b.py"), []byte("print('b')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workingDir, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workingDir, "package-lock.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	patch := "diff --git a/old.txt b/new.txt\n--- a/old.txt\n+++ b/new.txt\n@@ -1 +1 @@\n-old\n+new\n"
	if err := os.WriteFile(filepath.Join(workingDir, "change.patch"), []byte(patch), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		toolName string
		input    map[string]interface{}
		want     []string
	}{
		{
			name:     "write file",
			toolName: "Write",
			input:    map[string]interface{}{"file_path": "a.txt"},
			want:     []string{filepath.Join(workingDir, "a.txt")},
		},
		{
			name:     "edit file",
			toolName: "Edit",
			input:    map[string]interface{}{"file_path": filepath.Join(workingDir, "b.txt")},
			want:     []string{filepath.Join(workingDir, "b.txt")},
		},
		{
			name:     "notebook edit",
			toolName: "NotebookEdit",
			input:    map[string]interface{}{"notebook_path": "analysis.ipynb"},
			want:     []string{filepath.Join(workingDir, "analysis.ipynb")},
		},
		{
			name:     "sed in place",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "sed -i '' 's/old/new/g' src/a.go"},
			want:     []string{filepath.Join(workingDir, "src/a.go")},
		},
		{
			name:     "sed multiple files",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "sed -i -e 's/old/new/g' a.go b.go"},
			want:     []string{filepath.Join(workingDir, "a.go"), filepath.Join(workingDir, "b.go")},
		},
		{
			name:     "sed backup suffix",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "sed -i .bak 's/old/new/g' a.go"},
			want:     []string{filepath.Join(workingDir, "a.go")},
		},
		{
			name:     "plain sed read only",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "sed 's/old/new/g' a.go"},
			want:     nil,
		},
		{
			name:     "sed glob",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "sed -i 's/old/new/g' *.go"},
			want:     []string{filepath.Join(workingDir, "one.go"), filepath.Join(workingDir, "two.go")},
		},
		{
			name:     "redirect create",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "printf 'hi\\n' > new.txt"},
			want:     []string{filepath.Join(workingDir, "new.txt")},
		},
		{
			name:     "redirect append without spaces",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "printf 'hi\\n'>>logs/out.txt"},
			want:     []string{filepath.Join(workingDir, "logs/out.txt")},
		},
		{
			name:     "tee target",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "printf 'hi\\n' | tee -a out.txt >/dev/null"},
			want:     []string{filepath.Join(workingDir, "out.txt")},
		},
		{
			name:     "descriptor redirect is not file",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "printf 'hi\\n' > out.txt 2>&1"},
			want:     []string{filepath.Join(workingDir, "out.txt")},
		},
		{
			name:     "touch multiple files",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "touch a.txt b.txt"},
			want:     []string{filepath.Join(workingDir, "a.txt"), filepath.Join(workingDir, "b.txt")},
		},
		{
			name:     "mv tracks source and destination",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "mv old.txt new.txt"},
			want:     []string{filepath.Join(workingDir, "new.txt"), filepath.Join(workingDir, "old.txt")},
		},
		{
			name:     "gofmt write",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "gofmt -w one.go"},
			want:     []string{filepath.Join(workingDir, "one.go")},
		},
		{
			name:     "expected file changes hint",
			toolName: "Bash",
			input: map[string]interface{}{
				"command": "python - <<'PY'\nfrom pathlib import Path\nPath('a.txt').write_text('x')\nPY",
				"expected_file_changes": []interface{}{
					map[string]interface{}{"path": "a.txt", "operation": "modify", "kind": "file"},
					map[string]interface{}{"path": "a.txt", "operation": "modify", "kind": "file"},
				},
			},
			want: []string{filepath.Join(workingDir, "a.txt")},
		},
		{
			name:     "expected glob hint",
			toolName: "Bash",
			input: map[string]interface{}{
				"command": "python update.py",
				"expected_file_changes": []interface{}{
					map[string]interface{}{"path": "*.go", "kind": "glob"},
				},
			},
			want: []string{filepath.Join(workingDir, "one.go"), filepath.Join(workingDir, "two.go")},
		},
		{
			name:     "expected directory hint",
			toolName: "Bash",
			input: map[string]interface{}{
				"command": "ruff --fix pkg",
				"expected_file_changes": []interface{}{
					map[string]interface{}{"path": "pkg", "kind": "directory"},
				},
			},
			want: []string{filepath.Join(workingDir, "pkg", "a.py"), filepath.Join(workingDir, "pkg", "b.py")},
		},
		{
			name:     "malformed and unsafe hints are ignored",
			toolName: "Bash",
			input: map[string]interface{}{
				"command": "python update.py",
				"expected_file_changes": []interface{}{
					map[string]interface{}{"path": "$OUT", "kind": "file"},
					map[string]interface{}{"path": "/dev/null", "kind": "file"},
					"bad",
				},
			},
			want: nil,
		},
		{
			name:     "go mod tidy",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "go mod tidy"},
			want:     []string{filepath.Join(workingDir, "go.mod"), filepath.Join(workingDir, "go.sum")},
		},
		{
			name:     "npm install",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "npm install"},
			want:     []string{filepath.Join(workingDir, "npm-shrinkwrap.json"), filepath.Join(workingDir, "package-lock.json"), filepath.Join(workingDir, "package.json")},
		},
		{
			name:     "prettier write",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "prettier --write one.go"},
			want:     []string{filepath.Join(workingDir, "one.go")},
		},
		{
			name:     "ruff fix directory",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "ruff --fix pkg"},
			want:     []string{filepath.Join(workingDir, "pkg", "a.py"), filepath.Join(workingDir, "pkg", "b.py")},
		},
		{
			name:     "perl in place",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "perl -pi -e 's/a/b/g' a.txt"},
			want:     []string{filepath.Join(workingDir, "a.txt")},
		},
		{
			name:     "git apply patch",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "git apply change.patch"},
			want:     []string{filepath.Join(workingDir, "new.txt"), filepath.Join(workingDir, "old.txt")},
		},
		{
			name:     "git rm",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "git rm old.txt"},
			want:     []string{filepath.Join(workingDir, "old.txt")},
		},
		{
			name:     "git mv",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "git mv old.txt new.txt"},
			want:     []string{filepath.Join(workingDir, "new.txt"), filepath.Join(workingDir, "old.txt")},
		},
		{
			name:     "git restore",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "git restore -- old.txt"},
			want:     []string{filepath.Join(workingDir, "old.txt")},
		},
		{
			name:     "git checkout path",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "git checkout -- old.txt"},
			want:     []string{filepath.Join(workingDir, "old.txt")},
		},
		{
			name:     "unknown script is not workspace snapshot",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "python - <<'PY'\nfrom pathlib import Path\nPath('a.txt').write_text('x')\nPY"},
			want:     nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fileHistoryPathsForToolCall(tt.toolName, tt.input, workingDir)
			if len(got) != len(tt.want) {
				t.Fatalf("paths = %#v, want %#v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("paths = %#v, want %#v", got, tt.want)
				}
			}
		})
	}
}

func TestBashExpectedDirectoryHintCapsExpandedFiles(t *testing.T) {
	workingDir := filepath.Join(t.TempDir(), "workspace")
	dir := filepath.Join(workingDir, "many")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxBashHintDirectoryFiles+5; i++ {
		path := filepath.Join(dir, fmt.Sprintf("%04d.txt", i))
		if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := fileHistoryPathsForToolCall("Bash", map[string]interface{}{
		"command": "python update.py",
		"expected_file_changes": []interface{}{
			map[string]interface{}{"path": "many", "kind": "directory"},
		},
	}, workingDir)
	if len(got) != maxBashHintDirectoryFiles {
		t.Fatalf("expanded paths = %d, want cap %d", len(got), maxBashHintDirectoryFiles)
	}
}

func TestExecuteToolsTracksFileHistoryFromTurnStartAcrossBashAndEdit(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(workspace, "a.txt")
	if err := os.WriteFile(file, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store := state.NewInMemoryStore()
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats["chat-1"] = &state.Chat{
			ID:          "chat-1",
			Messages:    []*message.AgentMessage{},
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
			ProjectPath: workspace,
		}
		return s
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	fhState := filehistory.NewState()
	mgr := filehistory.NewManager(fhState, dataDir, "chat-1")
	if _, err := mgr.MakeSnapshot("msg-1", workspace); err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.FileHistory["chat-1"] = fhState
		return s
	}); err != nil {
		t.Fatal(err)
	}

	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		serial: true,
		name:   "Bash",
		call: func(map[string]interface{}) {
			if err := os.WriteFile(file, []byte("bash changed\n"), 0o644); err != nil {
				t.Errorf("bash write: %v", err)
			}
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(context.Background(), permissionTestTool{
		serial: true,
		name:   "Edit",
		call: func(map[string]interface{}) {
			if err := os.WriteFile(file, []byte("edit changed\n"), 0o644); err != nil {
				t.Errorf("edit write: %v", err)
			}
		},
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	_, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{
		{
			ID:       "bash-1",
			ToolName: "Bash",
			Input: map[string]interface{}{
				"command": "printf 'bash changed\\n' > a.txt",
			},
		},
		{
			ID:       "edit-1",
			ToolName: "Edit",
			Input: map[string]interface{}{
				"file_path": file,
			},
		},
	}, "chat-1", &ToolExecutorConfig{
		WorkingDir: workspace,
		MessageID:  "msg-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	mgr = filehistory.NewManager(stateAfter.FileHistory["chat-1"], dataDir, "chat-1")
	if _, err := mgr.Rewind("msg-1"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "before\n" {
		t.Fatalf("rewind restored %q, want turn-start baseline", got)
	}
}

func TestExecuteToolsTracksBashCreatedFiles(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}

	store := seedFileHistoryStore(t, dataDir, workspace, "chat-1", "msg-1")
	newFile := filepath.Join(workspace, "new.txt")
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		serial: true,
		name:   "Bash",
		call: func(map[string]interface{}) {
			if err := os.WriteFile(newFile, []byte("new\n"), 0o644); err != nil {
				t.Errorf("bash write: %v", err)
			}
		},
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	_, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "bash-1",
		ToolName: "Bash",
		Input: map[string]interface{}{
			"command": "printf 'new\\n' > new.txt",
		},
	}}, "chat-1", &ToolExecutorConfig{
		WorkingDir: workspace,
		MessageID:  "msg-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	mgr := filehistory.NewManager(stateAfter.FileHistory["chat-1"], dataDir, "chat-1")
	stats, err := mgr.GetDiffStats("msg-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 1 || stats.FilesChanged[0].Path != "new.txt" || stats.FilesChanged[0].ChangeType != "create" {
		t.Fatalf("bash-created file diff = %+v", stats.FilesChanged)
	}
	if _, err := mgr.Rewind("msg-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(newFile); !os.IsNotExist(err) {
		t.Fatal("expected bash-created file to be deleted on rewind")
	}
}

func TestExecuteToolsTracksOnlyBashTargetFile(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	store := seedFileHistoryStore(t, dataDir, workspace, "chat-1", "msg-1")
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		serial: true,
		name:   "Bash",
		call: func(map[string]interface{}) {
			if err := os.WriteFile(filepath.Join(workspace, "a.txt"), []byte("after\n"), 0o644); err != nil {
				t.Errorf("bash write: %v", err)
			}
		},
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	_, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "bash-1",
		ToolName: "Bash",
		Input: map[string]interface{}{
			"command": "printf 'after\\n' > a.txt",
		},
	}}, "chat-1", &ToolExecutorConfig{
		WorkingDir: workspace,
		MessageID:  "msg-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := stateAfter.FileHistory["chat-1"].SnapshotByMessageID("msg-1")
	if snapshot == nil {
		t.Fatal("missing file history snapshot")
	}
	if len(snapshot.Files) != 1 {
		t.Fatalf("tracked files = %#v, want only a.txt", snapshot.Files)
	}
	if _, ok := snapshot.Files["a.txt"]; !ok {
		t.Fatalf("tracked files = %#v, want a.txt", snapshot.Files)
	}
	if _, ok := snapshot.Files["b.txt"]; ok {
		t.Fatalf("b.txt should not be tracked: %#v", snapshot.Files)
	}
	if _, ok := snapshot.Files["c.txt"]; ok {
		t.Fatalf("c.txt should not be tracked: %#v", snapshot.Files)
	}
}

func TestBackgroundGateAllows(t *testing.T) {
	pendingIDs := []string{"bash-123"}

	tests := []struct {
		name         string
		tool         tools.Tool
		input        map[string]interface{}
		acknowledged bool
		want         bool
	}{
		{
			name:  "monitoring pending command",
			tool:  permissionTestTool{name: "BashOutput"},
			input: map[string]interface{}{"bash_id": "bash-123"},
			want:  true,
		},
		{
			name:  "read only without acknowledgement",
			tool:  permissionTestTool{name: "WebSearch", class: tools.PermissionClassReadOnly},
			input: map[string]interface{}{"query": "karsa"},
			want:  true,
		},
		{
			name:  "mutating without acknowledgement",
			tool:  permissionTestTool{name: "Write"},
			input: map[string]interface{}{"file_path": "a.txt"},
			want:  false,
		},
		{
			name:         "mutating with acknowledgement",
			tool:         permissionTestTool{name: "Write"},
			input:        map[string]interface{}{"file_path": "a.txt"},
			acknowledged: true,
			want:         true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := backgroundGateAllows(tt.tool, tt.input, pendingIDs, tt.acknowledged); got != tt.want {
				t.Fatalf("backgroundGateAllows() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBatchAcknowledgesBackground(t *testing.T) {
	pendingIDs := []string{"bash-123"}

	tests := []struct {
		name  string
		calls []tools.ToolCall
		want  bool
	}{
		{
			name: "bash output for pending id",
			calls: []tools.ToolCall{{
				Tool:  permissionTestTool{name: "BashOutput"},
				Input: map[string]interface{}{"bash_id": "bash-123"},
			}},
			want: true,
		},
		{
			name: "bash output for non pending id",
			calls: []tools.ToolCall{{
				Tool:  permissionTestTool{name: "BashOutput"},
				Input: map[string]interface{}{"bash_id": "bash-other"},
			}},
			want: false,
		},
		{
			name: "no monitor tool",
			calls: []tools.ToolCall{{
				Tool:  permissionTestTool{name: "WebSearch", class: tools.PermissionClassReadOnly},
				Input: map[string]interface{}{"query": "karsa"},
			}},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := batchAcknowledgesBackground(tt.calls, pendingIDs); got != tt.want {
				t.Fatalf("batchAcknowledgesBackground() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBackgroundGateBatchPolicy(t *testing.T) {
	pendingIDs := []string{"bash-123"}
	acknowledgedBatch := []tools.ToolCall{
		{
			Tool:  permissionTestTool{name: "BashOutput"},
			Input: map[string]interface{}{"bash_id": "bash-123"},
		},
		{
			Tool:  permissionTestTool{name: "WebSearch", class: tools.PermissionClassReadOnly},
			Input: map[string]interface{}{"query": "karsa"},
		},
		{
			Tool:  permissionTestTool{name: "Write"},
			Input: map[string]interface{}{"file_path": "a.txt"},
		},
	}
	acknowledged := batchAcknowledgesBackground(acknowledgedBatch, pendingIDs)
	if !acknowledged {
		t.Fatal("acknowledged batch was not detected")
	}
	for i, call := range acknowledgedBatch {
		if !backgroundGateAllows(call.Tool, call.Input, pendingIDs, acknowledged) {
			t.Fatalf("acknowledgedBatch[%d] was denied; want allowed", i)
		}
	}

	unacknowledgedBatch := []tools.ToolCall{
		{
			Tool:  permissionTestTool{name: "WebSearch", class: tools.PermissionClassReadOnly},
			Input: map[string]interface{}{"query": "karsa"},
		},
		{
			Tool:  permissionTestTool{name: "Write"},
			Input: map[string]interface{}{"file_path": "a.txt"},
		},
	}
	acknowledged = batchAcknowledgesBackground(unacknowledgedBatch, pendingIDs)
	if acknowledged {
		t.Fatal("unacknowledged batch was incorrectly detected as acknowledged")
	}
	if !backgroundGateAllows(unacknowledgedBatch[0].Tool, unacknowledgedBatch[0].Input, pendingIDs, acknowledged) {
		t.Fatal("read-only call in unacknowledged batch was denied; want allowed")
	}
	if backgroundGateAllows(unacknowledgedBatch[1].Tool, unacknowledgedBatch[1].Input, pendingIDs, acknowledged) {
		t.Fatal("mutating call in unacknowledged batch was allowed; want denied")
	}
}

func TestExecuteToolsAllowsReadOnlyDuringBackgroundCommand(t *testing.T) {
	store := state.NewInMemoryStore()
	registry := tools.NewRegistry()
	var called bool
	if err := registry.Register(context.Background(), permissionTestTool{
		name:  "Read",
		class: tools.PermissionClassReadOnly,
		call: func(map[string]interface{}) {
			called = true
		},
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	result, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "read-1",
		ToolName: "Read",
		Input: map[string]interface{}{
			"file_path": "/tmp/example.txt",
		},
	}}, "chat-1", &ToolExecutorConfig{
		PendingBackgroundCommands: []string{"bash-123"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("read-only tool should run while a background command is pending")
	}
	if len(result.ToolCalls) != 1 || result.ToolCalls[0].ToolName != "Read" {
		t.Fatalf("ToolCalls = %+v, want Read call", result.ToolCalls)
	}
}

func TestExecuteToolsDeniesMutatingToolWithoutBackgroundAcknowledgement(t *testing.T) {
	store := state.NewInMemoryStore()
	registry := tools.NewRegistry()
	var called bool
	if err := registry.Register(context.Background(), permissionTestTool{
		name: "Write",
		call: func(map[string]interface{}) {
			called = true
		},
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	result, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "write-1",
		ToolName: "Write",
		Input: map[string]interface{}{
			"file_path": "/tmp/example.txt",
		},
	}}, "chat-1", &ToolExecutorConfig{
		PendingBackgroundCommands: []string{"bash-123"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("mutating tool ran without acknowledging the pending background command")
	}
	if len(result.ToolCalls) != 0 {
		t.Fatalf("ToolCalls len = %d, want 0 for denied call", len(result.ToolCalls))
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	msgs := stateAfter.Chats["chat-1"].Messages
	if len(msgs) != 1 {
		t.Fatalf("persisted messages = %d, want 1 denied result", len(msgs))
	}
	got := msgs[0].ContentBlocks[0].ToolResult.Content
	if !strings.Contains(got, "background command bash-123 is still running") ||
		!strings.Contains(got, "read-only tools may run directly") ||
		!strings.Contains(got, "BashOutput") {
		t.Fatalf("denied message = %q, want BashOutput monitoring guidance", got)
	}
}

func TestExecuteToolsAllowsBackgroundMonitorTool(t *testing.T) {
	store := state.NewInMemoryStore()
	registry := tools.NewRegistry()
	var called bool
	if err := registry.Register(context.Background(), permissionTestTool{
		name:   "BashOutput",
		class:  tools.PermissionClassReadOnly,
		output: "still running",
		call: func(map[string]interface{}) {
			called = true
		},
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	result, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "out-1",
		ToolName: "BashOutput",
		Input: map[string]interface{}{
			"bash_id": "bash-123",
			"wait_ms": float64(3000),
		},
	}}, "chat-1", &ToolExecutorConfig{
		PendingBackgroundCommands: []string{"bash-123"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("BashOutput should run while monitoring a pending background command")
	}
	if len(result.ToolCalls) != 1 || result.ToolCalls[0].ToolName != "BashOutput" {
		t.Fatalf("ToolCalls = %+v, want BashOutput call", result.ToolCalls)
	}
}

func TestExecuteToolsAllowsMutatingToolWhenBatchAcknowledgesBackground(t *testing.T) {
	store := state.NewInMemoryStore()
	registry := tools.NewRegistry()
	called := map[string]bool{}
	for _, tool := range []permissionTestTool{
		{name: "BashOutput", serial: true, output: "still running"},
		{name: "WebSearch", class: tools.PermissionClassReadOnly, serial: true, output: "results"},
		{name: "Write", serial: true, output: "written"},
	} {
		tool := tool
		tool.call = func(map[string]interface{}) {
			called[tool.name] = true
		}
		if err := registry.Register(context.Background(), tool); err != nil {
			t.Fatal(err)
		}
	}

	executor := newToolExecutor(registry, store, nil)
	result, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{
		{
			ID:       "out-1",
			ToolName: "BashOutput",
			Input: map[string]interface{}{
				"bash_id": "bash-123",
				"wait_ms": float64(3000),
			},
		},
		{
			ID:       "web-1",
			ToolName: "WebSearch",
			Input: map[string]interface{}{
				"query": "karsa",
			},
		},
		{
			ID:       "write-1",
			ToolName: "Write",
			Input: map[string]interface{}{
				"file_path": "/tmp/example.txt",
			},
		},
	}, "chat-1", &ToolExecutorConfig{
		PendingBackgroundCommands: []string{"bash-123"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.ToolCalls) != 3 {
		t.Fatalf("ToolCalls len = %d, want 3", len(result.ToolCalls))
	}
	for _, name := range []string{"BashOutput", "WebSearch", "Write"} {
		if !called[name] {
			t.Fatalf("%s should run when batch acknowledges the pending background command", name)
		}
	}
}

func TestExecuteToolsTracksBashExpectedFileChangesHint(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(workspace, "a.txt")
	if err := os.WriteFile(file, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store := seedFileHistoryStore(t, dataDir, workspace, "chat-1", "msg-1")
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		serial: true,
		name:   "Bash",
		call: func(map[string]interface{}) {
			if err := os.WriteFile(file, []byte("after\n"), 0o644); err != nil {
				t.Errorf("bash write: %v", err)
			}
		},
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	_, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "bash-1",
		ToolName: "Bash",
		Input: map[string]interface{}{
			"command": "python - <<'PY'\nfrom pathlib import Path\nPath('a.txt').write_text('after\\n')\nPY",
			"expected_file_changes": []interface{}{
				map[string]interface{}{"path": "a.txt", "operation": "modify", "kind": "file"},
			},
		},
	}}, "chat-1", &ToolExecutorConfig{
		WorkingDir: workspace,
		MessageID:  "msg-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	mgr := filehistory.NewManager(stateAfter.FileHistory["chat-1"], dataDir, "chat-1")
	if _, err := mgr.Rewind("msg-1"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "before\n" {
		t.Fatalf("rewind restored %q, want hinted baseline", got)
	}
}

func TestExecuteToolsIgnoresBadBashExpectedFileChangesHint(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}

	store := seedFileHistoryStore(t, dataDir, workspace, "chat-1", "msg-1")
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		serial: true,
		name:   "Bash",
		output: "ok\n",
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	result, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "bash-1",
		ToolName: "Bash",
		Input: map[string]interface{}{
			"command": "python update.py",
			"expected_file_changes": []interface{}{
				map[string]interface{}{"path": "$OUT", "kind": "file"},
				map[string]interface{}{"path": "a.txt", "kind": "nonsense"},
				"bad",
			},
		},
	}}, "chat-1", &ToolExecutorConfig{
		WorkingDir: workspace,
		MessageID:  "msg-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.ToolMessages) != 1 {
		t.Fatalf("tool messages = %d, want 1", len(result.ToolMessages))
	}
	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := stateAfter.FileHistory["chat-1"].SnapshotByMessageID("msg-1")
	if snapshot == nil {
		t.Fatal("missing file history snapshot")
	}
	if len(snapshot.Files) != 0 {
		t.Fatalf("bad hints should not track files: %#v", snapshot.Files)
	}
}

func TestExecuteToolsFailedEditWithoutDiskChangeDoesNotReportChange(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(workspace, "a.txt")
	if err := os.WriteFile(file, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store := seedFileHistoryStore(t, dataDir, workspace, "chat-1", "msg-1")
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		name: "Edit",
		err:  fmt.Errorf("edit failed before write"),
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	_, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "edit-1",
		ToolName: "Edit",
		Input: map[string]interface{}{
			"file_path": file,
		},
	}}, "chat-1", &ToolExecutorConfig{
		WorkingDir: workspace,
		MessageID:  "msg-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	mgr := filehistory.NewManager(stateAfter.FileHistory["chat-1"], dataDir, "chat-1")
	stats, err := mgr.GetDiffStats("msg-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 0 || len(stats.Skipped) != 0 {
		t.Fatalf("failed tool without disk change should not be reported: %+v", stats)
	}
}

func TestExecuteToolsFailedEditWithPartialDiskChangeIsRewindable(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(workspace, "a.txt")
	if err := os.WriteFile(file, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store := seedFileHistoryStore(t, dataDir, workspace, "chat-1", "msg-1")
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		name: "Edit",
		call: func(map[string]interface{}) {
			if err := os.WriteFile(file, []byte("partial\n"), 0o644); err != nil {
				t.Errorf("partial write: %v", err)
			}
		},
		err: fmt.Errorf("edit failed after partial write"),
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	_, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "edit-1",
		ToolName: "Edit",
		Input: map[string]interface{}{
			"file_path": file,
		},
	}}, "chat-1", &ToolExecutorConfig{
		WorkingDir: workspace,
		MessageID:  "msg-1",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	mgr := filehistory.NewManager(stateAfter.FileHistory["chat-1"], dataDir, "chat-1")
	stats, err := mgr.GetDiffStats("msg-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 1 || stats.FilesChanged[0].Path != "a.txt" {
		t.Fatalf("partial failed write should be reported: %+v", stats)
	}
	if _, err := mgr.Rewind("msg-1"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "before\n" {
		t.Fatalf("rewind after partial failure = %q", got)
	}
}

func TestExecuteToolsPreservesStringToolResultFormatting(t *testing.T) {
	store := state.NewInMemoryStore()
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats["chat-1"] = &state.Chat{
			ID:        "chat-1",
			Messages:  []*message.AgentMessage{},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		return s
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		name:   "Bash",
		output: "one\n\ttwo\n",
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	var streamed []StreamOutput
	result, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "bash-1",
		ToolName: "Bash",
		Input: map[string]interface{}{
			"command": "printf 'one\\n\\ttwo\\n'",
		},
	}}, "chat-1", &ToolExecutorConfig{}, func(output *StreamOutput) {
		streamed = append(streamed, *output)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.ToolMessages) != 1 {
		t.Fatalf("tool messages = %d, want 1", len(result.ToolMessages))
	}
	got := result.ToolMessages[0].ContentBlocks[0].ToolResult.Content
	want := "one\n\ttwo\n"
	if got != want {
		t.Fatalf("tool result content = %q, want %q", got, want)
	}
	if len(streamed) != 1 || streamed[0].Content != want {
		t.Fatalf("streamed = %+v, want content %q", streamed, want)
	}
}

func TestExecuteToolsPassesConfiguredTimeoutToTool(t *testing.T) {
	store := state.NewInMemoryStore()
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats["chat-1"] = &state.Chat{ID: "chat-1", Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	var got time.Duration
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		name:  "CaptureTimeout",
		class: tools.PermissionClassAlwaysSafe,
		callWithOptions: func(_ map[string]interface{}, opts *tools.CallOptions) {
			got = opts.Timeout
		},
	}); err != nil {
		t.Fatal(err)
	}

	executor := newToolExecutor(registry, store, nil)
	if _, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "capture-1",
		ToolName: "CaptureTimeout",
		Input:    map[string]interface{}{},
	}}, "chat-1", &ToolExecutorConfig{Timeout: 3 * time.Minute}, nil); err != nil {
		t.Fatal(err)
	}
	if got != 3*time.Minute {
		t.Fatalf("tool timeout = %v, want 3m", got)
	}
}

func TestExecuteToolsDefaultsAndClampsTimeout(t *testing.T) {
	tests := []struct {
		name    string
		timeout time.Duration
		want    time.Duration
	}{
		{name: "unset uses default", timeout: 0, want: tools.DefaultToolTimeout},
		{name: "above max clamps", timeout: tools.MaxToolTimeout + time.Minute, want: tools.MaxToolTimeout},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := state.NewInMemoryStore()
			if err := store.SetState(func(s *state.AppState) *state.AppState {
				s.Chats["chat-1"] = &state.Chat{ID: "chat-1", Messages: []*message.AgentMessage{}}
				return s
			}); err != nil {
				t.Fatalf("seed state: %v", err)
			}

			var got time.Duration
			registry := tools.NewRegistry()
			if err := registry.Register(context.Background(), permissionTestTool{
				name: "CaptureTimeout",
				callWithOptions: func(_ map[string]interface{}, opts *tools.CallOptions) {
					got = opts.Timeout
				},
			}); err != nil {
				t.Fatal(err)
			}

			executor := newToolExecutor(registry, store, nil)
			if _, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
				ID:       "capture-1",
				ToolName: "CaptureTimeout",
				Input:    map[string]interface{}{},
			}}, "chat-1", &ToolExecutorConfig{Timeout: tt.timeout}, nil); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("tool timeout = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSubmitInputPassesEngineToolExecutionTimeout(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "timeout-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	var got time.Duration
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{
		name:  "CaptureTimeout",
		class: tools.PermissionClassAlwaysSafe,
		callWithOptions: func(_ map[string]interface{}, opts *tools.CallOptions) {
			got = opts.Timeout
		},
	}); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultEngineConfig()
	cfg.ToolExecutionTimeout = 4 * time.Minute
	engine := NewEngine(cfg, &toolTimeoutClient{}, registry, store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "timeout-test", OutputTokenLimit: 4096, ContextWindow: 100000})

	resp, err := engine.SubmitInput(context.Background(), &UserInput{Text: "run tool"}, &SubmitOptions{ChatID: chatID})
	if err != nil {
		t.Fatal(err)
	}
	if got != 4*time.Minute {
		t.Fatalf("tool timeout = %v, want 4m", got)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("tool calls = %d, want 1", len(resp.ToolCalls))
	}
}

func TestFormatToolResultOutputUsesPrimaryResultFields(t *testing.T) {
	tests := []struct {
		name   string
		output interface{}
		want   string
	}{
		{
			name: "content without metadata",
			output: map[string]interface{}{
				"content":    "a.go:10:match\nb.go:20:match",
				"durationMs": float64(9665),
				"matches":    float64(2),
				"truncated":  false,
			},
			want: "a.go:10:match\nb.go:20:match",
		},
		{
			name: "filenames as lines",
			output: map[string]interface{}{
				"filenames":  []interface{}{"a.go", "b.go"},
				"durationMs": float64(15),
				"numFiles":   float64(2),
				"truncated":  false,
			},
			want: "a.go\nb.go",
		},
		{
			name: "count only",
			output: map[string]interface{}{
				"count":      float64(3),
				"durationMs": float64(10),
				"pattern":    "needle",
			},
			want: "3",
		},
		{
			name: "fallback preserves structured output",
			output: map[string]interface{}{
				"success": true,
				"path":    "a.go",
			},
			want: `{"path":"a.go","success":true}`,
		},
		{
			// Regression: a present-but-empty "output" must not short-circuit and
			// hide a meaningful "message" (e.g. a timed-out AgentResult).
			name: "empty output does not hide message",
			output: map[string]interface{}{
				"status":  "running",
				"output":  "",
				"message": "Sub-agent x is STILL RUNNING",
			},
			want: "Sub-agent x is STILL RUNNING",
		},
		{
			name: "all candidate fields empty returns empty",
			output: map[string]interface{}{
				"output":  "",
				"message": "",
			},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatToolResultOutput(tt.output); got != tt.want {
				t.Fatalf("formatToolResultOutput() = %q, want %q", got, tt.want)
			}
		})
	}
}

func seedFileHistoryStore(t *testing.T, dataDir, workspace, chatID, messageID string) *state.InMemoryStore {
	t.Helper()
	store := state.NewInMemoryStore()
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:          chatID,
			Messages:    []*message.AgentMessage{},
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
			ProjectPath: workspace,
		}
		return s
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}
	fhState := filehistory.NewState()
	mgr := filehistory.NewManager(fhState, dataDir, chatID)
	if _, err := mgr.MakeSnapshot(messageID, workspace); err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.FileHistory[chatID] = fhState
		return s
	}); err != nil {
		t.Fatal(err)
	}
	return store
}

func (t permissionTestTool) Name() string { return t.name }
func (t permissionTestTool) Description(context.Context) (string, error) {
	return t.name, nil
}
func (t permissionTestTool) Category() tools.ToolCategory {
	if t.category != "" {
		return t.category
	}
	return tools.CategoryFile
}
func (t permissionTestTool) Call(_ context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.call != nil {
		t.call(input)
	}
	if t.callWithOptions != nil {
		t.callWithOptions(input, opts)
	}
	if t.err != nil {
		return nil, t.err
	}
	if t.output != nil {
		return tools.NewToolResult(t.output), nil
	}
	return tools.NewToolResult(nil), nil
}
func (t permissionTestTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"object"}`), nil
}
func (t permissionTestTool) IsConcurrencySafe(map[string]interface{}) bool { return !t.serial }
func (t permissionTestTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	class := t.permissionClass()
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
			SuggestedPattern: fmt.Sprint(input["file_path"]),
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

func (t permissionTestTool) permissionClass() tools.PermissionClass {
	if t.class != "" {
		return t.class
	}
	switch t.name {
	case "Read", "Glob", "Grep", "ViewImage", "BashOutput", "BashList":
		return tools.PermissionClassReadOnly
	case "Write":
		return tools.PermissionClassBuiltinFileWrite
	case "Edit":
		return tools.PermissionClassBuiltinFileEdit
	case "Delete":
		return tools.PermissionClassBuiltinFileDelete
	case "Bash", "PowerShell":
		return tools.PermissionClassShell
	default:
		return tools.PermissionClassStateMutation
	}
}

type toolTimeoutClient struct {
	calls int
}

func (c *toolTimeoutClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	c.calls++
	if c.calls == 1 {
		return &toolTimeoutStream{blocks: []llm.ContentBlock{&llm.ToolUseBlock{
			ID:       "tool-1",
			ToolName: "CaptureTimeout",
			Input:    map[string]interface{}{},
		}}, stop: llm.StopReasonToolUse}, nil
	}
	return &toolTimeoutStream{blocks: []llm.ContentBlock{&llm.TextBlock{Text: "done"}}, stop: llm.StopReasonEndTurn}, nil
}
func (*toolTimeoutClient) Name() string                    { return "tool-timeout" }
func (*toolTimeoutClient) Available(context.Context) error { return nil }

type toolTimeoutStream struct {
	blocks []llm.ContentBlock
	index  int
	stop   llm.StopReason
}

func (s *toolTimeoutStream) Next(context.Context) (llm.ContentBlock, error) {
	if s.index >= len(s.blocks) {
		return nil, io.EOF
	}
	block := s.blocks[s.index]
	s.index++
	return block, nil
}
func (s *toolTimeoutStream) Usage() *llm.Usage {
	return &llm.Usage{InputTokens: 1, OutputTokens: 1}
}
func (s *toolTimeoutStream) Stop() llm.StopReason              { return s.stop }
func (s *toolTimeoutStream) ContentBlocks() []llm.ContentBlock { return s.blocks }

func permissionCtx(profile types.PermissionProfile, workspaceDir string) *types.ToolPermissionContext {
	return &types.ToolPermissionContext{
		Profile: profile,
		Scope: types.PermissionScope{
			WorkspaceRoots: []types.PermissionScopeRoot{{Path: workspaceDir, Kind: types.PermissionScopeWorkspace, Source: types.RuleSourceSession}},
		},
	}
}

func TestPlanModeDoesNotChangeFullAccessApproval(t *testing.T) {
	ctx := &types.ToolPermissionContext{
		Profile:        types.PermissionProfileFullAccess,
		PlanModeActive: true,
		PlanFilePath:   "/tmp/karsa-plan.md",
	}

	result, err := checkToolApproval(context.Background(), permissionTestTool{name: "Write"}, map[string]interface{}{
		"file_path":   "/tmp/source.go",
		"working_dir": "/tmp",
	}, ctx, "/tmp")
	if err != nil {
		t.Fatalf("check approval: %v", err)
	}
	if !result.Allowed || result.RequiresApproval || result.Reason != "full_access_mode" {
		t.Fatalf("result = %+v, want fullAccess approval despite plan mode", result)
	}
}

func TestPlanModeDoesNotChangeDefaultBuiltinFileToolAllow(t *testing.T) {
	ctx := &types.ToolPermissionContext{
		Profile:        types.PermissionProfileDefault,
		PlanModeActive: true,
		PlanFilePath:   "/tmp/karsa-plan.md",
	}

	result, err := checkToolApproval(context.Background(), permissionTestTool{name: "Write"}, map[string]interface{}{
		"file_path":   "/tmp/source.go",
		"working_dir": "/tmp",
	}, ctx, "/tmp")
	if err != nil {
		t.Fatalf("check approval: %v", err)
	}
	if !result.Allowed || result.RequiresApproval || result.Reason != "builtin_file_tool" {
		t.Fatalf("result = %+v, want default builtin file tool allow despite plan mode", result)
	}
}

func TestPlanModeDoesNotChangeAllowRules(t *testing.T) {
	ctx := &types.ToolPermissionContext{
		Profile:        types.PermissionProfileDefault,
		PlanModeActive: true,
		PlanFilePath:   "/tmp/karsa-plan.md",
		AlwaysAllowRules: map[string][]types.PermissionRule{
			"Write": {
				{
					Source:       types.RuleSourceSession,
					RuleBehavior: types.PermissionBehaviorAllow,
					RuleValue: types.PermissionRuleValue{
						ToolName:    "Write",
						RuleContent: "/tmp/**",
					},
				},
			},
		},
	}

	result, err := checkToolApproval(context.Background(), permissionTestTool{name: "Write"}, map[string]interface{}{
		"file_path":   "/tmp/source.go",
		"working_dir": "/tmp",
	}, ctx, "/tmp")
	if err != nil {
		t.Fatalf("check approval: %v", err)
	}
	if !result.Allowed || result.RequiresApproval || result.Source != string(types.RuleSourceSession) {
		t.Fatalf("result = %+v, want allow rule approval despite plan mode", result)
	}
}

func TestAutoReviewWriteToolAllowedWithoutReviewerRoute(t *testing.T) {
	workspace := t.TempDir()
	ctx := permissionCtx(types.PermissionProfileAutoReview, workspace)

	result, err := checkToolApproval(context.Background(), permissionTestTool{name: "Write"}, map[string]interface{}{
		"file_path": filepath.Join(workspace, "source.go"),
	}, ctx, workspace)
	if err != nil {
		t.Fatalf("check approval: %v", err)
	}
	if !result.Allowed || result.RequiresApproval || result.ApprovalRoute != string(types.RouteNone) {
		t.Fatalf("result = %+v, want Write allowed without auto-review route", result)
	}
}

func TestAutoReviewEditToolAllowedWithoutReviewerRoute(t *testing.T) {
	workspace := t.TempDir()
	ctx := permissionCtx(types.PermissionProfileAutoReview, workspace)

	result, err := checkToolApproval(context.Background(), permissionTestTool{name: "Edit"}, map[string]interface{}{
		"file_path": filepath.Join(workspace, "source.go"),
	}, ctx, workspace)
	if err != nil {
		t.Fatalf("check approval: %v", err)
	}
	if !result.Allowed || result.RequiresApproval || result.ApprovalRoute != string(types.RouteNone) {
		t.Fatalf("result = %+v, want Edit allowed without auto-review route", result)
	}
}

func TestAutoReviewStateMutationInsideWorkspaceUsesReviewerRoute(t *testing.T) {
	workspace := t.TempDir()
	ctx := permissionCtx(types.PermissionProfileAutoReview, workspace)

	result, err := checkToolApproval(context.Background(), permissionTestTool{name: "DangerousTool"}, map[string]interface{}{
		"file_path": filepath.Join(workspace, "data"),
	}, ctx, workspace)
	if err != nil {
		t.Fatalf("check approval: %v", err)
	}
	if result.Allowed || !result.RequiresApproval || result.ApprovalRoute != string(types.RouteAutoReview) {
		t.Fatalf("result = %+v, want auto-review route for state mutation inside workspace", result)
	}
}

func TestAutoReviewFileToolsOutsideWorkspaceUseReviewerRoute(t *testing.T) {
	workspace := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.go")
	ctx := permissionCtx(types.PermissionProfileAutoReview, workspace)

	for _, toolName := range []string{"Read", "Write", "Edit", "Delete"} {
		t.Run(toolName, func(t *testing.T) {
			result, err := checkToolApproval(context.Background(), permissionTestTool{name: toolName}, map[string]interface{}{
				"file_path": outside,
			}, ctx, workspace)
			if err != nil {
				t.Fatalf("check approval: %v", err)
			}
			if result.Allowed || !result.RequiresApproval || result.Source != "workspace_boundary" || result.ApprovalRoute != string(types.RouteAutoReview) {
				t.Fatalf("result = %+v, want auto-review workspace boundary approval", result)
			}
		})
	}
}

func TestAutoReviewSearchToolsOutsideWorkspaceUseReviewerRoute(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	ctx := permissionCtx(types.PermissionProfileAutoReview, workspace)

	for _, toolName := range []string{"Glob", "Grep"} {
		t.Run(toolName, func(t *testing.T) {
			result, err := checkToolApproval(context.Background(), permissionTestTool{name: toolName}, map[string]interface{}{
				"path": outside,
			}, ctx, workspace)
			if err != nil {
				t.Fatalf("check approval: %v", err)
			}
			if result.Allowed || !result.RequiresApproval || result.Source != "workspace_boundary" || result.ApprovalRoute != string(types.RouteAutoReview) {
				t.Fatalf("result = %+v, want auto-review workspace boundary approval", result)
			}
		})
	}
}

func TestAutoReviewBashBoundaryAndUnknownRouting(t *testing.T) {
	workspace := t.TempDir()
	ctx := permissionCtx(types.PermissionProfileAutoReview, workspace)
	tool := permissionTestTool{name: "Bash"}

	tests := []struct {
		name    string
		command string
		allowed bool
		source  string
		route   string
	}{
		{name: "inside unknown command", command: "custom-build --flag", allowed: false, source: "shell_unknown", route: string(types.RouteAutoReview)},
		{name: "outside read path", command: "cat /etc/hosts", allowed: false, source: "workspace_boundary", route: string(types.RouteAutoReview)},
		{name: "outside cd", command: "cd /tmp && ls", allowed: false, source: "workspace_boundary", route: string(types.RouteAutoReview)},
		{name: "outside redirection", command: "echo hi > /tmp/x", allowed: false, source: "workspace_boundary", route: string(types.RouteAutoReview)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := checkToolApproval(context.Background(), tool, map[string]interface{}{
				"command": tt.command,
			}, ctx, workspace)
			if err != nil {
				t.Fatalf("check approval: %v", err)
			}
			if result.Allowed != tt.allowed || !result.RequiresApproval || result.Source != tt.source || result.ApprovalRoute != tt.route {
				t.Fatalf("result = %+v, want allowed=%v source=%s route=%s", result, tt.allowed, tt.source, tt.route)
			}
		})
	}
}

func TestApprovalRequestIncludesPermissionSourceAndAudit(t *testing.T) {
	dataDir := t.TempDir()
	if err := audit.Init(dataDir); err != nil {
		t.Fatalf("audit init: %v", err)
	}

	workspace := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.go")
	registry := tools.NewRegistry()
	tool := permissionTestTool{name: "Write"}
	if err := registry.Register(context.Background(), tool); err != nil {
		t.Fatalf("register tool: %v", err)
	}

	store := state.NewInMemoryStore()
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats["chat-1"] = &state.Chat{
			ID:        "chat-1",
			Messages:  []*message.AgentMessage{},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		return s
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}
	approval := NewApprovalManager(time.Second)
	executor := newToolExecutor(registry, store, approval)
	var approvalEvent *StreamOutput
	approvalSeen := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
			ID:       "tool-1",
			ToolName: "Write",
			Input: map[string]interface{}{
				"file_path": outside,
			},
		}}, "chat-1", &ToolExecutorConfig{
			WorkingDir: workspace,
			PermCtx:    permissionCtx(types.PermissionProfileDefault, workspace),
		}, func(output *StreamOutput) {
			if output.Type == StreamOutputApprovalRequest {
				approvalEvent = output
				approvalSeen <- output.ID
			}
		})
	}()

	select {
	case toolUseID := <-approvalSeen:
		for i := 0; i < 20; i++ {
			if _, _, _, _, err := approval.ResolveDetailed(toolUseID, ApprovalDeny); err == nil {
				goto resolved
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("approval request was not registered")
	case <-time.After(2 * time.Second):
		t.Fatal("approval event was not emitted")
	}

resolved:

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ExecuteTools timed out")
	}

	if approvalEvent == nil {
		t.Fatal("approval event was not emitted")
	}
	if approvalEvent.PermissionSource != "workspace_boundary" {
		t.Fatalf("PermissionSource = %q, want workspace_boundary", approvalEvent.PermissionSource)
	}

	data, err := os.ReadFile(filepath.Join(dataDir, "audit", "events.jsonl"))
	if err != nil {
		t.Fatalf("read audit log: %v", err)
	}
	log := string(data)
	if !strings.Contains(log, `"type":"tool_permission_approval_requested"`) {
		t.Fatalf("audit log missing approval request event: %s", log)
	}
	if !strings.Contains(log, `"source":"workspace_boundary"`) {
		t.Fatalf("audit log missing workspace boundary source: %s", log)
	}
	if !strings.Contains(log, `"permissionProfile":"default"`) {
		t.Fatalf("audit log missing permission profile: %s", log)
	}
	if !strings.Contains(log, `"permissionOutcome":"ask"`) {
		t.Fatalf("audit log missing permission outcome: %s", log)
	}
	if !strings.Contains(log, `"approvalRoute":"manual"`) {
		t.Fatalf("audit log missing approval route: %s", log)
	}
}

func TestFullAccessOutsideWorkspaceAllowedButDenyRulesApply(t *testing.T) {
	workspace := t.TempDir()
	outside := filepath.Join(t.TempDir(), "source.go")
	ctx := permissionCtx(types.PermissionProfileFullAccess, workspace)

	result, err := checkToolApproval(context.Background(), permissionTestTool{name: "Write"}, map[string]interface{}{
		"file_path": outside,
	}, ctx, workspace)
	if err != nil {
		t.Fatalf("check approval: %v", err)
	}
	if !result.Allowed || result.RequiresApproval || result.Reason != "full_access_mode" {
		t.Fatalf("result = %+v, want fullAccess approval outside workspace", result)
	}

	ctx.AlwaysDenyRules = map[string][]types.PermissionRule{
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
	}
	result, err = checkToolApproval(context.Background(), permissionTestTool{name: "Write"}, map[string]interface{}{
		"file_path": outside,
	}, ctx, workspace)
	if err != nil {
		t.Fatalf("check approval: %v", err)
	}
	if result.Allowed || result.RequiresApproval || result.Source != string(types.RuleSourceSession) {
		t.Fatalf("result = %+v, want deny rule to apply in fullAccess", result)
	}
}

func TestEarlySessionPermCtxCreationKeepsChatSandboxWriteDir(t *testing.T) {
	const chatID = "chat-sandbox"
	sandboxPath := filepath.Join(t.TempDir(), "sandbox")
	store := state.NewInMemoryStore()
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:          chatID,
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
			SessionType: string(types.SessionTypeChat),
			SandboxPath: sandboxPath,
		}
		return s
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	engine := NewEngine(DefaultEngineConfig(), nil, nil, store, &types.ToolPermissionContext{
		Profile: types.PermissionProfileDefault,
	})

	engine.UpdateSessionPlanFilePath(chatID, filepath.Join(t.TempDir(), "plan.md"))
	engine.UpdateSessionPlanFilePath(chatID, "")

	permCtx := engine.getOrCreatePermCtx(chatID)
	if permCtx == nil {
		t.Fatal("permCtx is nil")
	}
	if !containsScopeRootPath(permCtx.Scope.WorkspaceRoots, sandboxPath) {
		t.Fatalf("workspace roots = %#v, want sandbox path %q", permCtx.Scope.WorkspaceRoots, sandboxPath)
	}
}

func TestSessionPermissionProfileSnapshotUpdatesOnNextRead(t *testing.T) {
	const chatID = "chat-runtime-mode"
	workspace := t.TempDir()
	engine := NewEngine(DefaultEngineConfig(), nil, nil, nil, &types.ToolPermissionContext{
		Profile: types.PermissionProfileDefault,
		Scope: types.PermissionScope{
			WorkspaceRoots: []types.PermissionScopeRoot{{Path: workspace, Kind: types.PermissionScopeWorkspace, Source: types.RuleSourceSession}},
		},
	})

	initial := engine.snapshotSessionPermCtx(chatID)
	if initial == nil {
		t.Fatal("initial snapshot is nil")
	}
	if initial.Profile != types.PermissionProfileDefault {
		t.Fatalf("initial profile = %q, want default", initial.Profile)
	}

	engine.UpdateSessionPermissionProfile(chatID, string(types.PermissionProfileAutoReview))
	afterAuto := engine.snapshotSessionPermCtx(chatID)
	if afterAuto.Profile != types.PermissionProfileAutoReview {
		t.Fatalf("profile after autoReview update = %q, want autoReview", afterAuto.Profile)
	}
	if initial.Profile != types.PermissionProfileDefault {
		t.Fatalf("old snapshot profile = %q, want it isolated at default", initial.Profile)
	}

	engine.UpdateSessionPermissionProfile(chatID, string(types.PermissionProfileFullAccess))
	afterFullAccess := engine.snapshotSessionPermCtx(chatID)
	if afterFullAccess.Profile != types.PermissionProfileFullAccess {
		t.Fatalf("profile after fullAccess update = %q, want fullAccess", afterFullAccess.Profile)
	}
}

func TestEngineInstallsApprovalReviewerForSessionAutoReview(t *testing.T) {
	engine := NewEngine(DefaultEngineConfig(), nil, nil, nil, &types.ToolPermissionContext{
		Profile: types.PermissionProfileDefault,
	})

	if engine.toolExec.approvalReviewer() == nil {
		t.Fatal("approval reviewer is nil; session-level autoReview would fail every review")
	}
}

func TestSessionPermissionProfileSwitchPreservesPlanState(t *testing.T) {
	const chatID = "chat-plan-mode"
	workspace := t.TempDir()
	planPath := filepath.Join(t.TempDir(), "plan.md")
	engine := NewEngine(DefaultEngineConfig(), nil, nil, nil, &types.ToolPermissionContext{
		Profile: types.PermissionProfileDefault,
		Scope: types.PermissionScope{
			WorkspaceRoots: []types.PermissionScopeRoot{{Path: workspace, Kind: types.PermissionScopeWorkspace, Source: types.RuleSourceSession}},
		},
	})

	engine.UpdateSessionPlanFilePath(chatID, planPath)
	engine.UpdateSessionPermissionProfile(chatID, string(types.PermissionProfileFullAccess))

	snapshot := engine.snapshotSessionPermCtx(chatID)
	if snapshot == nil {
		t.Fatal("snapshot is nil")
	}
	if snapshot.Profile != types.PermissionProfileFullAccess {
		t.Fatalf("profile = %q, want fullAccess", snapshot.Profile)
	}
	if !snapshot.PlanModeActive {
		t.Fatal("PlanModeActive = false, want true")
	}
	if snapshot.PlanFilePath != planPath {
		t.Fatalf("PlanFilePath = %q, want %q", snapshot.PlanFilePath, planPath)
	}
	if !containsScopeRootPath(snapshot.Scope.WorkspaceRoots, workspace) {
		t.Fatalf("workspace roots = %#v, want original workspace %q", snapshot.Scope.WorkspaceRoots, workspace)
	}
	if !containsScopeRootPath(snapshot.Scope.WorkspaceRoots, filepath.Dir(planPath)) {
		t.Fatalf("workspace roots = %#v, want plan dir %q", snapshot.Scope.WorkspaceRoots, filepath.Dir(planPath))
	}
}

func containsScopeRootPath(roots []types.PermissionScopeRoot, path string) bool {
	for _, root := range roots {
		if root.Path == path {
			return true
		}
	}
	return false
}

func TestMCPToolsUseReviewerRouteInAutoReviewUnlessReadOnly(t *testing.T) {
	permCtx := &types.ToolPermissionContext{Profile: types.PermissionProfileAutoReview}
	writeTool := &testPermissionTool{name: "mcp__server__write", category: tools.CategoryMCP, class: tools.PermissionClassMCP}
	result, err := checkToolApproval(context.Background(), writeTool, map[string]interface{}{}, permCtx, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Allowed || !result.RequiresApproval || result.Source != "mcp_default" || result.ApprovalRoute != string(types.RouteAutoReview) {
		t.Fatalf("write MCP result = %#v, want auto-review approval required", result)
	}

	readTool := &testPermissionTool{name: "mcp__server__read", category: tools.CategoryMCP, class: tools.PermissionClassReadOnly}
	result, err = checkToolApproval(context.Background(), readTool, map[string]interface{}{}, permCtx, "")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Allowed || result.RequiresApproval || result.Source != "default" {
		t.Fatalf("read MCP result = %#v, want read-only auto allow", result)
	}
}

func TestAutoReviewBoundaryApprovalUsesReviewerWithoutManualPrompt(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), &permissionTestTool{name: "Bash", class: tools.PermissionClassShell, category: tools.CategoryShell, output: "ok"}); err != nil {
		t.Fatal(err)
	}
	executor := newToolExecutor(registry, state.NewInMemoryStore(), NewApprovalManager())
	executor.setApprovalReviewer(fakeApprovalReviewer{result: autoReviewResult{Decision: autoReviewDecisionAllow, Reason: "outside read is okay"}})

	var events []*StreamOutput
	_, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "tool-1",
		ToolName: "Bash",
		Input: map[string]interface{}{
			"command": fmt.Sprintf("ls -la %s 2>&1 | head -50", outside),
		},
	}}, "chat-1", &ToolExecutorConfig{
		WorkingDir: workspace,
		PermCtx:    permissionCtx(types.PermissionProfileAutoReview, workspace),
	}, func(output *StreamOutput) {
		events = append(events, output)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "reviewing") || !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "allowed") {
		t.Fatalf("events = %#v, want auto-review reviewing and allowed updates", events)
	}
	for _, event := range events {
		if event.Type == StreamOutputApprovalRequest {
			t.Fatal("auto-review boundary approval emitted manual prompt before reviewer")
		}
	}
}

func TestAutoReviewMCPApprovalUsesReviewerWithoutManualPrompt(t *testing.T) {
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), &permissionTestTool{name: "mcp__server__write", category: tools.CategoryMCP, class: tools.PermissionClassMCP}); err != nil {
		t.Fatal(err)
	}
	executor := newToolExecutor(registry, state.NewInMemoryStore(), NewApprovalManager())
	executor.setApprovalReviewer(fakeApprovalReviewer{result: autoReviewResult{Decision: autoReviewDecisionAllow, Reason: "mcp write is okay"}})

	var events []*StreamOutput
	_, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "tool-1",
		ToolName: "mcp__server__write",
		Input:    map[string]interface{}{"value": "ok"},
	}}, "chat-1", &ToolExecutorConfig{
		PermCtx: permissionCtx(types.PermissionProfileAutoReview, ""),
	}, func(output *StreamOutput) {
		events = append(events, output)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "reviewing") || !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "allowed") {
		t.Fatalf("events = %#v, want auto-review reviewing and allowed updates", events)
	}
	for _, event := range events {
		if event.Type == StreamOutputApprovalRequest {
			t.Fatal("auto-review MCP approval emitted manual prompt before reviewer")
		}
	}
}

func TestAutoReviewExplicitAskRuleUsesReviewerWithoutManualPrompt(t *testing.T) {
	workspace := t.TempDir()
	target := filepath.Join(workspace, "source.go")
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), permissionTestTool{name: "Write"}); err != nil {
		t.Fatal(err)
	}
	executor := newToolExecutor(registry, state.NewInMemoryStore(), NewApprovalManager())
	executor.setApprovalReviewer(fakeApprovalReviewer{result: autoReviewResult{Decision: autoReviewDecisionAllow, Reason: "explicit ask accepted"}})
	permCtx := permissionCtx(types.PermissionProfileAutoReview, workspace)
	permCtx.AlwaysAskRules = map[string][]types.PermissionRule{
		"Write": {
			{
				Source:       types.RuleSourceSession,
				RuleBehavior: types.PermissionBehaviorAsk,
				RuleValue: types.PermissionRuleValue{
					ToolName:    "Write",
					RuleContent: target,
				},
			},
		},
	}

	var events []*StreamOutput
	_, err := executor.ExecuteTools(context.Background(), []*llm.ToolUseBlock{{
		ID:       "tool-1",
		ToolName: "Write",
		Input: map[string]interface{}{
			"file_path": target,
		},
	}}, "chat-1", &ToolExecutorConfig{
		WorkingDir: workspace,
		PermCtx:    permCtx,
	}, func(output *StreamOutput) {
		events = append(events, output)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "reviewing") || !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "allowed") {
		t.Fatalf("events = %#v, want auto-review reviewing and allowed updates", events)
	}
	for _, event := range events {
		if event.Type == StreamOutputApprovalRequest {
			t.Fatal("auto-review explicit ask approval emitted manual prompt before reviewer")
		}
	}
}

type testPermissionTool struct {
	tools.ToolDefaults
	name     string
	category tools.ToolCategory
	class    tools.PermissionClass
}

func (t *testPermissionTool) Name() string { return t.name }
func (t *testPermissionTool) Description(context.Context) (string, error) {
	return "", nil
}
func (t *testPermissionTool) Category() tools.ToolCategory { return t.category }
func (t *testPermissionTool) Call(context.Context, map[string]interface{}, *tools.CallOptions) (*tools.ToolResult, error) {
	return tools.NewToolResult(""), nil
}
func (t *testPermissionTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}
func (t *testPermissionTool) IsConcurrencySafe(map[string]interface{}) bool { return true }
func (t *testPermissionTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	if t.class != "" {
		return tools.ToolPermissionSpec{Class: t.class}
	}
	if t.category == tools.CategoryMCP {
		return tools.ToolPermissionSpec{Class: tools.PermissionClassMCP}
	}
	return tools.StateMutationPermissionSpec()
}

func containsPath(paths []string, want string) bool {
	for _, path := range paths {
		if path == want {
			return true
		}
	}
	return false
}
