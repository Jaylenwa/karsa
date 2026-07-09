package builtins

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
)

func callDelete(t *testing.T, workingDir string, input map[string]interface{}) *tools.ToolResult {
	t.Helper()
	result, err := (&FileDeleteTool{}).Call(t.Context(), input, &tools.CallOptions{WorkingDir: workingDir})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestFileDeleteToolDeletesFile(t *testing.T) {
	workspace := t.TempDir()
	file := filepath.Join(workspace, "old.txt")
	if err := os.WriteFile(file, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result := callDelete(t, workspace, map[string]interface{}{"file_path": "old.txt"})
	if result.IsError {
		t.Fatalf("delete returned error: %s", result.ErrorMessage)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("file still exists after delete: %v", err)
	}
}

func TestFileDeleteToolRequiresRecursiveForNonEmptyDirectory(t *testing.T) {
	workspace := t.TempDir()
	dir := filepath.Join(workspace, "dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "child.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result := callDelete(t, workspace, map[string]interface{}{"file_path": "dir"})
	if !result.IsError {
		t.Fatal("delete succeeded, want non-empty directory error")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("directory was deleted despite error: %v", err)
	}
}

func TestFileDeleteToolDeletesDirectoryRecursively(t *testing.T) {
	workspace := t.TempDir()
	dir := filepath.Join(workspace, "dir")
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "child.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result := callDelete(t, workspace, map[string]interface{}{"file_path": "dir", "recursive": true})
	if result.IsError {
		t.Fatalf("delete returned error: %s", result.ErrorMessage)
	}
	output, ok := result.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("output = %#v, want map", result.Output)
	}
	if output["target_type"] != "directory" || output["recursive"] != true {
		t.Fatalf("output = %#v, want directory recursive metadata", output)
	}
	if got, _ := output["deleted_items"].(int); got != 3 {
		t.Fatalf("deleted_items = %#v, want 3", output["deleted_items"])
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("directory still exists after delete: %v", err)
	}
}
