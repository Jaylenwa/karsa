package builtins

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/tools"
)

func TestBashCancelKillsChildProcesses(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan *tools.ToolResult, 1)
	go func() {
		result, err := (&BashTool{}).Call(ctx, map[string]interface{}{
			"command": "sh -c 'sleep 2; echo child-survived > \"$1\"' sh " + shellQuote(marker),
			"timeout": float64(5000),
		}, &tools.CallOptions{WorkingDir: dir})
		if err != nil {
			t.Errorf("BashTool.Call returned error: %v", err)
		}
		done <- result
	}()

	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case result := <-done:
		if result == nil || !result.IsError || !strings.Contains(result.ErrorMessage, "aborted") {
			t.Fatalf("result = %#v, want aborted tool error", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bash command did not return after context cancellation")
	}

	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("child process survived cancellation and wrote %s", marker)
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat marker: %v", err)
	}
}

func TestResolveBashTimeout(t *testing.T) {
	tests := []struct {
		name  string
		input map[string]interface{}
		opts  *tools.CallOptions
		want  time.Duration
	}{
		{
			name:  "uses tool default when unset",
			input: map[string]interface{}{},
			opts:  &tools.CallOptions{},
			want:  tools.DefaultToolTimeout,
		},
		{
			name:  "uses configured call timeout",
			input: map[string]interface{}{},
			opts:  &tools.CallOptions{Timeout: 3 * time.Minute},
			want:  3 * time.Minute,
		},
		{
			name:  "input overrides call timeout",
			input: map[string]interface{}{"timeout": float64(5000)},
			opts:  &tools.CallOptions{Timeout: 3 * time.Minute},
			want:  5 * time.Second,
		},
		{
			name:  "input timeout clamps to max",
			input: map[string]interface{}{"timeout": float64((tools.MaxToolTimeout + time.Minute).Milliseconds())},
			opts:  &tools.CallOptions{},
			want:  tools.MaxToolTimeout,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveBashTimeout(tt.input, tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("timeout = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolveBashTimeoutRejectsInvalidInput(t *testing.T) {
	if _, err := resolveBashTimeout(map[string]interface{}{"timeout": "soon"}, &tools.CallOptions{}); err == nil {
		t.Fatal("expected non-numeric timeout to fail")
	}
	if _, err := resolveBashTimeout(map[string]interface{}{"timeout": float64(-1)}, &tools.CallOptions{}); err == nil {
		t.Fatal("expected negative timeout to fail")
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}
