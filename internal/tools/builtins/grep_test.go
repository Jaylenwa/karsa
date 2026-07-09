package builtins

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

func callGrep(t *testing.T, workingDir string, input map[string]interface{}, permCtx *types.ToolPermissionContext) *tools.ToolResult {
	t.Helper()
	opts := &tools.CallOptions{WorkingDir: workingDir, Context: map[string]interface{}{}}
	if permCtx != nil {
		opts.Context["permission_context"] = permCtx
	}
	result, err := (&GrepTool{}).Call(context.Background(), input, opts)
	if err != nil {
		t.Fatalf("Grep returned error: %v", err)
	}
	return result
}

func requireGrepSuccess(t *testing.T, result *tools.ToolResult) map[string]interface{} {
	t.Helper()
	if result.IsError {
		t.Fatalf("Grep failed: %s", result.ErrorMessage)
	}
	output, ok := result.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("Grep output = %#v, want map", result.Output)
	}
	return output
}

func requireGrepFilenames(t *testing.T, output map[string]interface{}) []string {
	t.Helper()
	raw, ok := output["filenames"].([]string)
	if !ok {
		t.Fatalf("filenames = %#v, want []string", output["filenames"])
	}
	got := append([]string(nil), raw...)
	sort.Strings(got)
	return got
}

func writeGrepTestFile(t *testing.T, root string, rel string, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestGrepFilesWithMatchesReturnsAllMatchingFiles(t *testing.T) {
	root := t.TempDir()
	writeGrepTestFile(t, root, "a.txt", "needle\n")
	writeGrepTestFile(t, root, "b.txt", "needle\n")
	writeGrepTestFile(t, root, "c.txt", "nope\n")

	output := requireGrepSuccess(t, callGrep(t, root, map[string]interface{}{
		"pattern": "needle",
	}, nil))

	got := requireGrepFilenames(t, output)
	want := []string{"a.txt", "b.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}

func TestGrepGlobMatchesPathPatterns(t *testing.T) {
	root := t.TempDir()
	writeGrepTestFile(t, root, "src/app.ts", "needle\n")
	writeGrepTestFile(t, root, "src/components/Button.ts", "needle\n")
	writeGrepTestFile(t, root, "test/app.ts", "needle\n")
	writeGrepTestFile(t, root, "src/app.js", "needle\n")

	output := requireGrepSuccess(t, callGrep(t, root, map[string]interface{}{
		"pattern": "needle",
		"glob":    "src/**/*.ts",
	}, nil))

	got := requireGrepFilenames(t, output)
	want := []string{"src/app.ts", "src/components/Button.ts"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}

func TestGrepContentSupportsContextAndLineNumbers(t *testing.T) {
	root := t.TempDir()
	writeGrepTestFile(t, root, "notes.txt", "before\nneedle\nmiddle\nneedle again\nafter\n")

	output := requireGrepSuccess(t, callGrep(t, root, map[string]interface{}{
		"pattern":     "needle",
		"output_mode": "content",
		"context":     float64(1),
		"head_limit":  float64(0),
	}, nil))

	content, _ := output["content"].(string)
	for _, want := range []string{"notes.txt:1:before", "notes.txt:2:needle", "notes.txt:3:middle", "notes.txt:4:needle again", "notes.txt:5:after"} {
		if !strings.Contains(content, want) {
			t.Fatalf("content missing %q:\n%s", want, content)
		}
	}
}

func TestGrepCountModeReportsCounts(t *testing.T) {
	root := t.TempDir()
	writeGrepTestFile(t, root, "a.txt", "needle\nneedle\n")
	writeGrepTestFile(t, root, "b.txt", "needle\n")
	writeGrepTestFile(t, root, "c.txt", "nope\n")

	output := requireGrepSuccess(t, callGrep(t, root, map[string]interface{}{
		"pattern":     "needle",
		"output_mode": "count",
		"head_limit":  float64(0),
	}, nil))

	if got := output["count"]; got != 3 {
		t.Fatalf("count = %#v, want 3", got)
	}
	content, _ := output["content"].(string)
	for _, want := range []string{"a.txt:2", "b.txt:1"} {
		if !strings.Contains(content, want) {
			t.Fatalf("content missing %q:\n%s", want, content)
		}
	}
}

func TestGrepDefaultHeadLimitTruncatesResults(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 260; i++ {
		writeGrepTestFile(t, root, filepath.ToSlash(filepath.Join("files", fmt.Sprintf("file-%03d.txt", i))), "needle\n")
	}

	output := requireGrepSuccess(t, callGrep(t, root, map[string]interface{}{
		"pattern": "needle",
	}, nil))

	filenames, ok := output["filenames"].([]string)
	if !ok {
		t.Fatalf("filenames = %#v, want []string", output["filenames"])
	}
	if len(filenames) != grepDefaultHeadLimit {
		t.Fatalf("len(filenames) = %d, want %d", len(filenames), grepDefaultHeadLimit)
	}
	if truncated, _ := output["truncated"].(bool); !truncated {
		t.Fatalf("truncated = false, want true")
	}
}

func TestGrepHonorsReadDenyRules(t *testing.T) {
	root := t.TempDir()
	writeGrepTestFile(t, root, "allowed.txt", "needle\n")
	writeGrepTestFile(t, root, "secrets/hidden.txt", "needle\n")
	permCtx := &types.ToolPermissionContext{
		AlwaysDenyRules: map[string][]types.PermissionRule{
			"Read": {
				{
					Source:       types.RuleSourceSession,
					RuleBehavior: types.PermissionBehaviorDeny,
					RuleValue: types.PermissionRuleValue{
						ToolName:    "Read",
						RuleContent: "secrets/**",
					},
				},
			},
		},
	}

	output := requireGrepSuccess(t, callGrep(t, root, map[string]interface{}{
		"pattern": "needle",
	}, permCtx))

	got := requireGrepFilenames(t, output)
	want := []string{"allowed.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}

func TestGrepFallbackMatchesPathGlobSemantics(t *testing.T) {
	root := t.TempDir()
	writeGrepTestFile(t, root, "src/app.ts", "needle\n")
	writeGrepTestFile(t, root, "src/components/Button.ts", "needle\n")
	writeGrepTestFile(t, root, "test/app.ts", "needle\n")

	output, err := findGrepMatchesWithWalk(context.Background(), grepSearchSpec{
		pattern:      "needle",
		searchPath:   root,
		outputMode:   "files_with_matches",
		globPatterns: []string{"src/**/*.ts"},
		lineNumbers:  true,
	}, grepSearchOptions{workingDir: root})
	if err != nil {
		t.Fatal(err)
	}

	got := append([]string(nil), output.filenames...)
	sort.Strings(got)
	want := []string{"src/app.ts", "src/components/Button.ts"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filenames = %#v, want %#v", got, want)
	}
}
