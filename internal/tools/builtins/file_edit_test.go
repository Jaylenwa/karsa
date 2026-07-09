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

func callEdit(t *testing.T, workingDir string, input map[string]interface{}) *tools.ToolResult {
	t.Helper()
	result, err := (&FileEditTool{}).Call(context.Background(), input, &tools.CallOptions{WorkingDir: workingDir})
	if err != nil {
		t.Fatalf("Edit returned error: %v", err)
	}
	return result
}

func callEditWithState(t *testing.T, workingDir string, input map[string]interface{}, state *filestate.State) *tools.ToolResult {
	t.Helper()
	result, err := (&FileEditTool{}).Call(context.Background(), input, &tools.CallOptions{
		WorkingDir: workingDir,
		Context: map[string]interface{}{
			filestate.ContextKey: state,
		},
	})
	if err != nil {
		t.Fatalf("Edit returned error: %v", err)
	}
	return result
}

func requireEditSuccess(t *testing.T, result *tools.ToolResult) map[string]interface{} {
	t.Helper()
	if result.IsError {
		t.Fatalf("Edit failed: %s", result.ErrorMessage)
	}
	output, ok := result.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("Edit output = %#v, want map", result.Output)
	}
	return output
}

func requireEditError(t *testing.T, result *tools.ToolResult, contains string) {
	t.Helper()
	if !result.IsError {
		t.Fatalf("Edit succeeded unexpectedly: %#v", result.Output)
	}
	if !strings.Contains(result.ErrorMessage, contains) {
		t.Fatalf("Edit error = %q, want substring %q", result.ErrorMessage, contains)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	return string(content)
}

func TestFileEditToolReplaceUniqueOnlyByDefault(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("foo\nbar\nfoo\n"), 0644); err != nil {
		t.Fatal(err)
	}

	result := callEdit(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "foo",
		"new_string": "qux",
	})

	requireEditError(t, result, "multiple matches")
	if got := readTestFile(t, file); got != "foo\nbar\nfoo\n" {
		t.Fatalf("file content changed after failed edit: %q", got)
	}
}

func TestFileEditToolReplaceAll(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("foo\nbar\nfoo\n"), 0644); err != nil {
		t.Fatal(err)
	}

	output := requireEditSuccess(t, callEdit(t, dir, map[string]interface{}{
		"file_path":   file,
		"old_string":  "foo",
		"new_string":  "qux",
		"replace_all": true,
	}))

	if got := readTestFile(t, file); got != "qux\nbar\nqux\n" {
		t.Fatalf("file content = %q", got)
	}
	if output["replacements"] != 2 {
		t.Fatalf("replacements = %#v, want 2", output["replacements"])
	}
}

func TestFileEditToolResolvesRelativePathAgainstWorkingDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("old\n"), 0644); err != nil {
		t.Fatal(err)
	}

	output := requireEditSuccess(t, callEdit(t, dir, map[string]interface{}{
		"file_path":  "file.txt",
		"old_string": "old",
		"new_string": "new",
	}))

	if got := readTestFile(t, file); got != "new\n" {
		t.Fatalf("file content = %q", got)
	}
	if output["file_path"] != file {
		t.Fatalf("file_path = %#v, want %q", output["file_path"], file)
	}
}

func TestFileEditToolCreatesFileWithEmptyOldString(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "nested", "file.txt")

	output := requireEditSuccess(t, callEdit(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "",
		"new_string": "created\n",
	}))

	if got := readTestFile(t, file); got != "created\n" {
		t.Fatalf("file content = %q", got)
	}
	if output["created"] != true {
		t.Fatalf("created = %#v, want true", output["created"])
	}
}

func TestFileEditToolRejectsLegacyCreateShape(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "legacy.txt")

	result := callEdit(t, dir, map[string]interface{}{
		"file_path":  file,
		"edit_type":  "create",
		"new_string": "created\n",
	})

	requireEditError(t, result, "old_string")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("legacy create path should not create file, stat err = %v", err)
	}
}

func TestFileEditToolPreservesCRLFLineEndings(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("alpha\r\nbeta\r\ngamma\r\n"), 0644); err != nil {
		t.Fatal(err)
	}

	requireEditSuccess(t, callEdit(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "alpha\nbeta\ngamma",
		"new_string": "alpha\nbeta-updated\ngamma",
	}))

	if got := readTestFile(t, file); got != "alpha\r\nbeta-updated\r\ngamma\r\n" {
		t.Fatalf("file content = %q", got)
	}
}

func TestFileEditToolPreservesBOM(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte(utf8BOM+"alpha\n"), 0644); err != nil {
		t.Fatal(err)
	}

	requireEditSuccess(t, callEdit(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "alpha",
		"new_string": "beta",
	}))

	if got := readTestFile(t, file); got != utf8BOM+"beta\n" {
		t.Fatalf("file content = %q", got)
	}
}

func TestFileEditToolUsesWhitespaceFallback(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("call(  alpha,    beta  )\n"), 0644); err != nil {
		t.Fatal(err)
	}

	output := requireEditSuccess(t, callEdit(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "call( alpha, beta )",
		"new_string": "call(gamma)",
	}))

	if got := readTestFile(t, file); got != "call(gamma)\n" {
		t.Fatalf("file content = %q", got)
	}
	if output["strategy"] != "whitespace_normalized" {
		t.Fatalf("strategy = %#v, want whitespace_normalized", output["strategy"])
	}
}

func TestFileEditToolUsesIndentationFallback(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("func main() {\n\tif ready {\n\t\trun()\n\t}\n}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	requireEditSuccess(t, callEdit(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "if ready {\n\trun()\n}",
		"new_string": "\tif ready {\n\t\tship()\n\t}",
	}))

	if got := readTestFile(t, file); got != "func main() {\n\tif ready {\n\t\tship()\n\t}\n}\n" {
		t.Fatalf("file content = %q", got)
	}
}

func TestFileEditToolRequiresReadWhenStateIsProvided(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("old\n"), 0644); err != nil {
		t.Fatal(err)
	}

	state := filestate.New()
	result := callEditWithState(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "old",
		"new_string": "new",
	}, state)
	requireEditError(t, result, "has not been read")

	size, modTime, hash, err := filestate.Snapshot(file)
	if err != nil {
		t.Fatal(err)
	}
	state.RecordRead(file, size, modTime, hash, 1, 1, true)
	requireEditSuccess(t, callEditWithState(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "old",
		"new_string": "new",
	}, state))
}

func TestFileEditToolRejectsStaleReadWhenStateIsProvided(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("old\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state := filestate.New()
	size, modTime, hash, err := filestate.Snapshot(file)
	if err != nil {
		t.Fatal(err)
	}
	state.RecordRead(file, size, modTime, hash, 1, 1, true)
	if err := os.WriteFile(file, []byte("old\nchanged\n"), 0644); err != nil {
		t.Fatal(err)
	}

	result := callEditWithState(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "old",
		"new_string": "new",
	}, state)
	requireEditError(t, result, "changed since it was read")
}

func TestFileEditToolAllowsObservedPartialWindow(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("one\ntwo\nthree\n"), 0644); err != nil {
		t.Fatal(err)
	}
	state := filestate.New()
	size, modTime, hash, err := filestate.Snapshot(file)
	if err != nil {
		t.Fatal(err)
	}
	state.RecordRead(file, size, modTime, hash, 2, 2, false)

	requireEditSuccess(t, callEditWithState(t, dir, map[string]interface{}{
		"file_path":  file,
		"old_string": "two",
		"new_string": "TWO",
	}, state))
	if got := readTestFile(t, file); got != "one\nTWO\nthree\n" {
		t.Fatalf("file content = %q", got)
	}
}
