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

// Tests that drive promotion deterministically shrink the threshold via the env
// override, so they cannot run in parallel (t.Setenv forbids it).

// TestForegroundPromotesActiveCommand: a foreground command that produces output
// and stays non-idle past the (shrunken) threshold is promoted to the background,
// returning a bash_id the model can follow, instead of blocking the turn or being
// killed.
func TestForegroundPromotesActiveCommand(t *testing.T) {
	t.Setenv(ForegroundPromoteThresholdEnv, "400")

	res, err := (&BashTool{}).Call(context.Background(), map[string]interface{}{
		"command": "while true; do echo tick; sleep 0.1; done",
		"timeout": float64(2000),
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	if res.IsError {
		t.Fatalf("promotion returned an error result: %v", res.ErrorMessage)
	}

	id, _ := res.Metadata["bash_id"].(string)
	if id == "" {
		t.Fatal("expected a bash_id from a promoted command")
	}
	defer (&KillBashTool{}).Call(context.Background(), map[string]interface{}{"bash_id": id}, nil)

	if follow, _ := res.Metadata["requires_follow_up"].(bool); !follow {
		t.Fatal("promoted result should set requires_follow_up=true")
	}
	if status, _ := res.Metadata["status"].(string); status != bgStatusRunning {
		t.Fatalf("status = %q, want running", status)
	}
	if text, _ := res.Output.(string); !strings.Contains(text, "moved to the background") {
		t.Fatalf("output = %q, want a promotion note", text)
	}

	// The promoted command is still live; BashOutput sees its output.
	out, status := waitForBackgroundStatusUntilOutput(t, id, "tick", 3*time.Second)
	if !strings.Contains(out, "tick") {
		t.Fatalf("BashOutput after promotion = %q, want tick (status %q)", out, status)
	}
}

func TestForegroundCommandEmitsUIUpdateBeforeCompletion(t *testing.T) {
	var events []map[string]interface{}
	res, err := (&BashTool{}).Call(context.Background(), map[string]interface{}{
		"command": "echo hello",
	}, &tools.CallOptions{
		WorkingDir: t.TempDir(),
		Context: map[string]interface{}{
			"toolUseID": "toolu-foreground",
		},
		StreamCallback: func(event map[string]interface{}) {
			events = append(events, event)
		},
	})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	if res.IsError {
		t.Fatalf("foreground command returned error: %v", res.ErrorMessage)
	}
	if len(events) != 1 {
		t.Fatalf("events len = %d, want 1", len(events))
	}
	event := events[0]
	if event["type"] != "tool_update" || event["id"] != "toolu-foreground" {
		t.Fatalf("event = %#v, want tool_update for toolu-foreground", event)
	}
	meta, ok := event["metadata"].(map[string]interface{})
	if !ok {
		t.Fatalf("metadata = %#v, want map", event["metadata"])
	}
	id, _ := meta["bash_id"].(string)
	if id == "" {
		t.Fatalf("metadata = %#v, want bash_id", meta)
	}
	if uiOnly, _ := meta["ui_only"].(bool); !uiOnly {
		t.Fatalf("metadata ui_only = %#v, want true", meta["ui_only"])
	}
	if follow, _ := meta["requires_follow_up"].(bool); follow {
		t.Fatal("foreground UI update must not require model follow-up")
	}
	if res.Metadata["bash_id"] != id {
		t.Fatalf("result bash_id = %v, want %s to preserve command card identity", res.Metadata["bash_id"], id)
	}
	if status, _ := res.Metadata["status"].(string); status != bgStatusCompleted {
		t.Fatalf("result status = %q, want completed", status)
	}
}

// waitForBackgroundStatusUntilOutput polls BashOutput until the wanted substring
// appears or the deadline passes, accumulating output across reads.
func waitForBackgroundStatusUntilOutput(t *testing.T, id, want string, deadline time.Duration) (string, string) {
	t.Helper()
	bashOut := &BashOutputTool{}
	acc := &strings.Builder{}
	stop := time.Now().Add(deadline)
	var status string
	for time.Now().Before(stop) {
		res, err := bashOut.Call(context.Background(), map[string]interface{}{"bash_id": id}, nil)
		if err != nil {
			t.Fatalf("BashOutput error: %v", err)
		}
		if s, ok := res.Output.(string); ok {
			acc.WriteString(s)
		}
		status, _ = res.Metadata["status"].(string)
		if strings.Contains(acc.String(), want) {
			return acc.String(), status
		}
		time.Sleep(20 * time.Millisecond)
	}
	return acc.String(), status
}

// TestSilentCommandIdledNotPromoted: a command that produces no output is killed
// by the idle path even when the promote threshold is shorter than the idle
// timeout, so silent hangs are never promoted.
func TestSilentCommandIdledNotPromoted(t *testing.T) {
	t.Setenv(ForegroundPromoteThresholdEnv, "400")

	res, err := (&BashTool{}).Call(context.Background(), map[string]interface{}{
		"command": "sleep 30",
		"timeout": float64(500),
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("silent command should idle out, got %#v", res)
	}
	if !strings.Contains(res.ErrorMessage, "no output") {
		t.Fatalf("error = %q, want a no-output hang message", res.ErrorMessage)
	}
	if follow, _ := res.Metadata["requires_follow_up"].(bool); follow {
		t.Fatal("an idled command must not require model follow-up")
	}
	if uiOnly, _ := res.Metadata["ui_only"].(bool); !uiOnly {
		t.Fatalf("idled command metadata ui_only = %v, want true", res.Metadata["ui_only"])
	}
}

// TestForegroundFinishedFastNoPromotion: a quick command finishes in the
// foreground under the default (3 min) threshold with only a UI-only bash_id.
func TestForegroundFinishedFastNoPromotion(t *testing.T) {
	res, err := (&BashTool{}).Call(context.Background(), map[string]interface{}{
		"command": "printf 'a\\nb\\n'",
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	if res.IsError {
		t.Fatalf("fast command returned error: %v", res.ErrorMessage)
	}
	if follow, _ := res.Metadata["requires_follow_up"].(bool); follow {
		t.Fatal("a fast foreground command must not require model follow-up")
	}
	if uiOnly, _ := res.Metadata["ui_only"].(bool); !uiOnly {
		t.Fatalf("fast foreground command metadata ui_only = %v, want true", res.Metadata["ui_only"])
	}
	out, _ := res.Output.(string)
	if !strings.Contains(out, "a") || !strings.Contains(out, "b") {
		t.Fatalf("output = %q, want both a and b", out)
	}
}

// TestForegroundErrorMergesStreams: a failed command merges stdout and stderr in
// the error message (single combined buffer).
func TestForegroundErrorMergesStreams(t *testing.T) {
	res, err := (&BashTool{}).Call(context.Background(), map[string]interface{}{
		"command": "printf out; echo err 1>&2; exit 3",
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("nonzero exit should be an error result, got %#v", res)
	}
	if !strings.Contains(res.ErrorMessage, "out") || !strings.Contains(res.ErrorMessage, "err") {
		t.Fatalf("error = %q, want both stdout 'out' and stderr 'err'", res.ErrorMessage)
	}
}

// TestPromotionFlipsBashListVisibility: a foreground command is hidden from
// BashList while awaited, then appears once promoted.
func TestPromotionFlipsBashListVisibility(t *testing.T) {
	t.Setenv(ForegroundPromoteThresholdEnv, "400")

	res, err := (&BashTool{}).Call(context.Background(), map[string]interface{}{
		"command": "while true; do echo tick; sleep 0.1; done",
		"timeout": float64(2000),
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)
	if id == "" {
		t.Fatal("expected a bash_id from a promoted command")
	}
	defer (&KillBashTool{}).Call(context.Background(), map[string]interface{}{"bash_id": id}, nil)

	list := &BashListTool{}
	lr, err := list.Call(context.Background(), map[string]interface{}{}, nil)
	if err != nil {
		t.Fatalf("BashList error: %v", err)
	}
	out, _ := lr.Output.(string)
	if !strings.Contains(out, id) {
		t.Fatalf("BashList = %q, want to include promoted id %s", out, id)
	}
}

// TestListBackgroundProcessesHidesForeground: a synthetic foreground proc is
// hidden from listing until its foreground flag is cleared.
func TestListBackgroundProcessesHidesForeground(t *testing.T) {
	proc := &bgProcess{
		ID:         "bash-synthetic-foreground",
		Command:    "synthetic",
		Shell:      "bash",
		StartedAt:  time.Now(),
		status:     bgStatusRunning,
		out:        &syncBuffer{},
		cancel:     func() {},
		foreground: true,
		done:       make(chan struct{}),
	}
	bgProcLock.Lock()
	bgProcs[proc.ID] = proc
	bgProcLock.Unlock()
	defer removeBackgroundProc(proc.ID)

	listed := func() bool {
		for _, p := range listBackgroundProcesses() {
			if p.ID == proc.ID {
				return true
			}
		}
		return false
	}
	if listed() {
		t.Fatal("foreground proc should be hidden from listBackgroundProcesses")
	}

	bgProcLock.Lock()
	proc.foreground = false
	bgProcLock.Unlock()
	if !listed() {
		t.Fatal("promoted proc should appear in listBackgroundProcesses")
	}
}

// TestSyncBufferLastWriteAt: lastWriteAt returns the fallback before any write
// and advances to a real timestamp afterwards.
func TestSyncBufferLastWriteAt(t *testing.T) {
	b := &syncBuffer{}
	fallback := time.Now().Add(-time.Hour)
	if got := b.lastWriteAt(fallback); !got.Equal(fallback) {
		t.Fatalf("lastWriteAt before write = %v, want fallback %v", got, fallback)
	}
	if b.producedOutput() {
		t.Fatal("producedOutput should be false before any write")
	}

	before := time.Now()
	b.Write([]byte("x"))
	got := b.lastWriteAt(fallback)
	if got.Before(before) {
		t.Fatalf("lastWriteAt after write = %v, want >= %v", got, before)
	}
	if !b.producedOutput() {
		t.Fatal("producedOutput should be true after a write")
	}
}

// TestForegroundAbortKillsProcess: cancelling the caller ctx before promotion
// kills the process group, so a child cannot outlive the abort.
func TestForegroundAbortKillsProcess(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan *tools.ToolResult, 1)
	go func() {
		res, err := (&BashTool{}).Call(ctx, map[string]interface{}{
			"command": "sh -c 'echo go; sleep 2; echo child-survived > \"$1\"' sh " + shellQuote(marker),
			"timeout": float64(5000),
		}, &tools.CallOptions{WorkingDir: dir})
		if err != nil {
			t.Errorf("Call error: %v", err)
		}
		done <- res
	}()

	time.Sleep(150 * time.Millisecond)
	cancel()

	select {
	case res := <-done:
		if res == nil || !res.IsError || !strings.Contains(res.ErrorMessage, "aborted") {
			t.Fatalf("result = %#v, want aborted tool error", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("command did not return after caller cancellation")
	}

	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("child survived abort and wrote %s", marker)
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat marker: %v", err)
	}
}

// TestPowerShellPromotesActiveCommand mirrors the Bash promotion test on
// PowerShell where available.
func TestPowerShellPromotesActiveCommand(t *testing.T) {
	if powershellPath() == "" {
		t.Skip("PowerShell not installed")
	}
	t.Setenv(ForegroundPromoteThresholdEnv, "400")

	res, err := (&PowerShellTool{}).Call(context.Background(), map[string]interface{}{
		"command": "while ($true) { Write-Output tick; Start-Sleep -Milliseconds 100 }",
		"timeout": float64(2000),
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	if res.IsError {
		t.Fatalf("promotion returned error: %v", res.ErrorMessage)
	}
	id, _ := res.Metadata["bash_id"].(string)
	if id == "" {
		t.Fatal("expected a bash_id from a promoted PowerShell command")
	}
	defer (&KillBashTool{}).Call(context.Background(), map[string]interface{}{"bash_id": id}, nil)

	if status, _ := res.Metadata["status"].(string); status != bgStatusRunning {
		t.Fatalf("status = %q, want running", status)
	}
	out, _ := waitForBackgroundStatusUntilOutput(t, id, "tick", 5*time.Second)
	if !strings.Contains(out, "tick") {
		t.Fatalf("BashOutput after promotion = %q, want tick", out)
	}
}
