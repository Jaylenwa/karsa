package builtins

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/tools/filestate"
)

func callWrite(t *testing.T, workingDir string, input map[string]interface{}, state *filestate.State) *tools.ToolResult {
	t.Helper()
	opts := &tools.CallOptions{WorkingDir: workingDir, Context: map[string]interface{}{}}
	if state != nil {
		opts.Context[filestate.ContextKey] = state
	}
	result, err := (&FileWriteTool{}).Call(context.Background(), input, opts)
	if err != nil {
		t.Fatalf("Write returned error: %v", err)
	}
	return result
}

func requireWriteSuccess(t *testing.T, result *tools.ToolResult) map[string]interface{} {
	t.Helper()
	if result.IsError {
		t.Fatalf("Write failed: %s", result.ErrorMessage)
	}
	output, ok := result.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("Write output = %#v, want map", result.Output)
	}
	return output
}

func requireWriteError(t *testing.T, result *tools.ToolResult, contains string) {
	t.Helper()
	if !result.IsError {
		t.Fatalf("Write succeeded unexpectedly: %#v", result.Output)
	}
	if !strings.Contains(result.ErrorMessage, contains) {
		t.Fatalf("Write error = %q, want substring %q", result.ErrorMessage, contains)
	}
}

func TestFileWriteToolCreatesNewFileWithoutRead(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "new.txt")
	output := requireWriteSuccess(t, callWrite(t, dir, map[string]interface{}{
		"file_path": file,
		"content":   "hello\n",
	}, filestate.New()))

	if output["created"] != true {
		t.Fatalf("created = %#v, want true", output["created"])
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "hello\n" {
		t.Fatalf("file = %q, err = %v", got, err)
	}
}

func TestFileWriteToolRequiresFullReadBeforeOverwrite(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("old\n"), 0644); err != nil {
		t.Fatal(err)
	}

	state := filestate.New()
	requireWriteError(t, callWrite(t, dir, map[string]interface{}{
		"file_path": file,
		"content":   "new\n",
	}, state), "has not been read")

	size, modTime, hash, err := filestate.Snapshot(file)
	if err != nil {
		t.Fatal(err)
	}
	state.RecordRead(file, size, modTime, hash, 1, 1, false)
	requireWriteError(t, callWrite(t, dir, map[string]interface{}{
		"file_path": file,
		"content":   "new\n",
	}, state), "partially read")

	state.RecordRead(file, size, modTime, hash, 1, 1, true)
	requireWriteSuccess(t, callWrite(t, dir, map[string]interface{}{
		"file_path": file,
		"content":   "new\n",
	}, state))
}
