package builtins

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
)

func callGlob(t *testing.T, workingDir string, input map[string]interface{}) *tools.ToolResult {
	t.Helper()
	result, err := (&GlobTool{}).Call(context.Background(), input, &tools.CallOptions{WorkingDir: workingDir})
	if err != nil {
		t.Fatalf("Glob returned error: %v", err)
	}
	return result
}

func requireGlobSuccess(t *testing.T, result *tools.ToolResult) map[string]interface{} {
	t.Helper()
	if result.IsError {
		t.Fatalf("Glob failed: %s", result.ErrorMessage)
	}
	output, ok := result.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("Glob output = %#v, want map", result.Output)
	}
	return output
}

func requireGlobFilenames(t *testing.T, output map[string]interface{}) []string {
	t.Helper()
	raw, ok := output["filenames"].([]string)
	if !ok {
		t.Fatalf("filenames = %#v, want []string", output["filenames"])
	}
	sort.Strings(raw)
	return raw
}

func writeGlobTestFile(t *testing.T, root string, rel string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("test\n"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestGlobToolMatchesRecursivePathPatterns(t *testing.T) {
	root := t.TempDir()
	writeGlobTestFile(t, root, "王建龙的简历.pdf")
	writeGlobTestFile(t, root, "people/resumes/王建龙的简历.pdf")
	writeGlobTestFile(t, root, "people/resumes/other.pdf")

	output := requireGlobSuccess(t, callGlob(t, root, map[string]interface{}{
		"path":    root,
		"pattern": "**/王建龙的简历.pdf",
	}))

	got := requireGlobFilenames(t, output)
	want := []string{"people/resumes/王建龙的简历.pdf", "王建龙的简历.pdf"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}

func TestGlobToolMatchesNestedExtensionPatterns(t *testing.T) {
	root := t.TempDir()
	writeGlobTestFile(t, root, "src/app.ts")
	writeGlobTestFile(t, root, "src/components/Button.ts")
	writeGlobTestFile(t, root, "test/app.ts")
	writeGlobTestFile(t, root, "src/app.js")

	output := requireGlobSuccess(t, callGlob(t, root, map[string]interface{}{
		"pattern": "src/**/*.ts",
	}))

	got := requireGlobFilenames(t, output)
	want := []string{"src/app.ts", "src/components/Button.ts"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}

func TestGlobToolBasenamePatternMatchesAnywhereUnderPath(t *testing.T) {
	root := t.TempDir()
	writeGlobTestFile(t, root, "main.go")
	writeGlobTestFile(t, root, "internal/app.go")
	writeGlobTestFile(t, root, "internal/app.ts")

	output := requireGlobSuccess(t, callGlob(t, root, map[string]interface{}{
		"pattern": "*.go",
	}))

	got := requireGlobFilenames(t, output)
	want := []string{"internal/app.go", "main.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}

func TestGlobToolAbsolutePatternOverridesSearchDir(t *testing.T) {
	workingDir := t.TempDir()
	root := t.TempDir()
	writeGlobTestFile(t, root, "docs/resume.pdf")
	writeGlobTestFile(t, root, "docs/resume.txt")

	output := requireGlobSuccess(t, callGlob(t, workingDir, map[string]interface{}{
		"pattern": filepath.Join(root, "**", "*.pdf"),
	}))

	got := requireGlobFilenames(t, output)
	want := []string{filepath.ToSlash(filepath.Join(root, "docs", "resume.pdf"))}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}

func TestFindGlobMatchesHonorsHiddenOption(t *testing.T) {
	root := t.TempDir()
	writeGlobTestFile(t, root, ".secret.txt")
	writeGlobTestFile(t, root, "visible.txt")

	spec := globSearchSpec{searchDir: root, pattern: "*.txt"}
	got, truncated, err := findGlobMatches(context.Background(), spec, root, 100, globSearchOptions{hidden: false, noIgnore: true})
	if err != nil {
		t.Fatal(err)
	}
	if truncated {
		t.Fatalf("truncated = true, want false")
	}
	want := []string{"visible.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}

func TestFindGlobMatchesReportsTruncation(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 105; i++ {
		writeGlobTestFile(t, root, fmt.Sprintf("file-%03d.txt", i))
	}

	spec := globSearchSpec{searchDir: root, pattern: "*.txt"}
	got, truncated, err := findGlobMatches(context.Background(), spec, root, 100, globSearchOptions{hidden: true, noIgnore: true})
	if err != nil {
		t.Fatal(err)
	}
	if !truncated {
		t.Fatalf("truncated = false, want true")
	}
	if len(got) != 100 {
		t.Fatalf("len(filenames) = %d, want 100", len(got))
	}
}

func TestFindGlobMatchesWithWalkMatchesRipgrepPathSemantics(t *testing.T) {
	root := t.TempDir()
	writeGlobTestFile(t, root, "src/app.ts")
	writeGlobTestFile(t, root, "src/components/Button.ts")
	writeGlobTestFile(t, root, "test/app.ts")

	spec := globSearchSpec{searchDir: root, pattern: "src/**/*.ts"}
	got, truncated, err := findGlobMatchesWithWalk(context.Background(), spec, root, 100, globSearchOptions{hidden: true, noIgnore: true})
	if err != nil {
		t.Fatal(err)
	}
	if truncated {
		t.Fatalf("truncated = true, want false")
	}
	sort.Strings(got)
	want := []string{"src/app.ts", "src/components/Button.ts"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}
