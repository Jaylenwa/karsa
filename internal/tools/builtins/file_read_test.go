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

func callRead(t *testing.T, workingDir string, input map[string]interface{}, state *filestate.State) *tools.ToolResult {
	t.Helper()
	opts := &tools.CallOptions{WorkingDir: workingDir, Context: map[string]interface{}{}}
	if state != nil {
		opts.Context[filestate.ContextKey] = state
	}
	result, err := (&FileReadTool{}).Call(context.Background(), input, opts)
	if err != nil {
		t.Fatalf("Read returned error: %v", err)
	}
	return result
}

func requireReadSuccess(t *testing.T, result *tools.ToolResult) map[string]interface{} {
	t.Helper()
	if result.IsError {
		t.Fatalf("Read failed: %s", result.ErrorMessage)
	}
	output, ok := result.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("Read output = %#v, want map", result.Output)
	}
	return output
}

func requireReadError(t *testing.T, result *tools.ToolResult, contains string) {
	t.Helper()
	if !result.IsError {
		t.Fatalf("Read succeeded unexpectedly: %#v", result.Output)
	}
	if !strings.Contains(result.ErrorMessage, contains) {
		t.Fatalf("Read error = %q, want substring %q", result.ErrorMessage, contains)
	}
}

func TestFileReadToolReturnsLineWindowWithNextOffset(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("one\ntwo\nthree\nfour\n"), 0644); err != nil {
		t.Fatal(err)
	}

	output := requireReadSuccess(t, callRead(t, dir, map[string]interface{}{
		"file_path": "file.txt",
		"offset":    2,
		"limit":     2,
	}, nil))

	content := output["content"].(string)
	if !strings.HasPrefix(content, "2: two\n3: three") || !strings.Contains(content, "Use offset=4 to continue") {
		t.Fatalf("content = %#v", output["content"])
	}
	if output["start_line"] != 2 || output["end_line"] != 3 || output["total_lines"] != 4 {
		t.Fatalf("line metadata = %#v", output)
	}
	if output["has_more"] != true || output["next_offset"] != 4 || output["truncated"] != false {
		t.Fatalf("pagination metadata = %#v", output)
	}
}

func TestFileReadToolDefaultLimitIsTwoThousandLines(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "big.txt")
	var b strings.Builder
	for i := 0; i < defaultReadLineLimit+3; i++ {
		b.WriteString("line\n")
	}
	if err := os.WriteFile(file, []byte(b.String()), 0644); err != nil {
		t.Fatal(err)
	}

	output := requireReadSuccess(t, callRead(t, dir, map[string]interface{}{
		"file_path": file,
	}, nil))

	if output["lines_read"] != defaultReadLineLimit {
		t.Fatalf("lines_read = %#v, want %d", output["lines_read"], defaultReadLineLimit)
	}
	if output["has_more"] != true || output["next_offset"] != defaultReadLineLimit+1 {
		t.Fatalf("pagination metadata = %#v", output)
	}
}

func TestFileReadToolEmptyFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(file, nil, 0644); err != nil {
		t.Fatal(err)
	}

	output := requireReadSuccess(t, callRead(t, dir, map[string]interface{}{
		"file_path": file,
	}, nil))

	if output["content"] != "(file is empty)" || output["lines_read"] != 0 || output["total_lines"] != 0 {
		t.Fatalf("empty output = %#v", output)
	}
}

func TestFileReadToolTruncatesLongLine(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(file, []byte(strings.Repeat("x", maxReadLineChars+50)+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	output := requireReadSuccess(t, callRead(t, dir, map[string]interface{}{
		"file_path": file,
	}, nil))

	content := output["content"].(string)
	if !strings.Contains(content, "[line truncated]") || output["truncated"] != true {
		t.Fatalf("long line output = %#v", output)
	}
}

func TestFileReadToolHandlesLineLongerThanScannerLimit(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "huge-line.txt")
	if err := os.WriteFile(file, []byte(strings.Repeat("x", readBufferSize*2)+"\nnext\n"), 0644); err != nil {
		t.Fatal(err)
	}

	output := requireReadSuccess(t, callRead(t, dir, map[string]interface{}{
		"file_path": file,
		"limit":     2,
	}, nil))

	content := output["content"].(string)
	if !strings.Contains(content, "[line truncated]") || !strings.Contains(content, "2: next") {
		t.Fatalf("huge line output = %#v", output)
	}
}

func TestFileReadToolResolvesRelativePathAgainstWorkingDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("hello\n"), 0644); err != nil {
		t.Fatal(err)
	}

	output := requireReadSuccess(t, callRead(t, dir, map[string]interface{}{
		"file_path": "file.txt",
	}, nil))
	if output["file_path"] != file {
		t.Fatalf("file_path = %#v, want %q", output["file_path"], file)
	}
}

func TestFileReadToolRejectsDirectoryAndBinary(t *testing.T) {
	dir := t.TempDir()
	requireReadError(t, callRead(t, dir, map[string]interface{}{
		"file_path": dir,
	}, nil), "directory")

	binary := filepath.Join(dir, "bin.dat")
	if err := os.WriteFile(binary, []byte{0x01, 0x00, 0x02}, 0644); err != nil {
		t.Fatal(err)
	}
	requireReadError(t, callRead(t, dir, map[string]interface{}{
		"file_path": binary,
	}, nil), "binary")
}
