package builtins

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/tools"
)

// A foreground command that keeps producing output must not be killed even when
// it runs longer than the inactivity timeout, because no single gap exceeds it.
func TestForegroundActiveCommandSurvivesIdleTimeout(t *testing.T) {
	t.Parallel()

	res, err := (&BashTool{}).Call(context.Background(), map[string]interface{}{
		// ~2s total, output every 0.2s; idle window below is 1s so no gap trips it.
		"command": "for i in $(seq 1 10); do echo tick $i; sleep 0.2; done",
		"timeout": float64(1000),
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	if res.IsError {
		t.Fatalf("active command was killed: %v", res.ErrorMessage)
	}
	out, _ := res.Output.(string)
	if !strings.Contains(out, "tick 1") || !strings.Contains(out, "tick 10") {
		t.Fatalf("output missing expected ticks: %q", out)
	}
}

// A foreground command that produces no output for longer than the inactivity
// timeout must be terminated and reported as a likely hang.
func TestForegroundSilentCommandHitsIdleTimeout(t *testing.T) {
	t.Parallel()

	start := time.Now()
	res, err := (&BashTool{}).Call(context.Background(), map[string]interface{}{
		"command": "sleep 30",
		"timeout": float64(1000),
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	if !res.IsError {
		t.Fatal("silent hang should have returned a tool error")
	}
	if !strings.Contains(res.ErrorMessage, "no output") {
		t.Fatalf("error = %q, want idle-timeout message", res.ErrorMessage)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("idle timeout took too long to fire: %v", elapsed)
	}
}
