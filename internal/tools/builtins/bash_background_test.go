package builtins

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/tools"
)

// waitForBackgroundStatus polls BashOutput until the process reaches a terminal
// state or the deadline passes. It returns the accumulated output and final status.
func waitForBackgroundStatus(t *testing.T, id string, deadline time.Duration) (string, string) {
	t.Helper()
	output := &strings.Builder{}
	bashOut := &BashOutputTool{}
	stop := time.Now().Add(deadline)
	for time.Now().Before(stop) {
		res, err := bashOut.Call(context.Background(), map[string]interface{}{"bash_id": id}, nil)
		if err != nil {
			t.Fatalf("BashOutput error: %v", err)
		}
		if s, ok := res.Output.(string); ok {
			output.WriteString(s)
		}
		status, _ := res.Metadata["status"].(string)
		if exited, _ := res.Metadata["exited"].(bool); exited {
			return output.String(), status
		}
		time.Sleep(20 * time.Millisecond)
	}
	return output.String(), bgStatusRunning
}

func TestBashBackgroundRunCollectsOutput(t *testing.T) {
	bash := &BashTool{}
	res, err := bash.Call(context.Background(), map[string]interface{}{
		"command":           "printf 'hi\\n'; sleep 0.3; printf 'bye\\n'",
		"run_in_background": true,
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)
	if id == "" {
		t.Fatal("expected a bash_id in metadata")
	}

	output, status := waitForBackgroundStatus(t, id, 5*time.Second)
	if status != bgStatusCompleted {
		t.Fatalf("status = %q, want completed", status)
	}
	if !strings.Contains(output, "hi") || !strings.Contains(output, "bye") {
		t.Fatalf("output = %q, want both hi and bye", output)
	}
}

func TestBashBackgroundIncrementalReads(t *testing.T) {
	bash := &BashTool{}
	res, err := bash.Call(context.Background(), map[string]interface{}{
		"command":           "printf 'first\\n'; sleep 0.4; printf 'second\\n'",
		"run_in_background": true,
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)

	bashOut := &BashOutputTool{}

	// First read should eventually capture "first" while still running.
	var firstSeen bool
	stop := time.Now().Add(2 * time.Second)
	for time.Now().Before(stop) {
		r, _ := bashOut.Call(context.Background(), map[string]interface{}{"bash_id": id}, nil)
		if s, _ := r.Output.(string); strings.Contains(s, "first") {
			firstSeen = true
			if strings.Contains(s, "second") {
				t.Fatal("second arrived in the same read as first; timing too coarse")
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !firstSeen {
		t.Fatal("never observed 'first' output")
	}

	// A subsequent read returns only the new output, not "first" again.
	rest, status := waitForBackgroundStatus(t, id, 3*time.Second)
	if strings.Contains(rest, "first") {
		t.Fatalf("incremental read returned old output: %q", rest)
	}
	if !strings.Contains(rest, "second") {
		t.Fatalf("incremental read missing 'second': %q", rest)
	}
	if status != bgStatusCompleted {
		t.Fatalf("status = %q, want completed", status)
	}
}

func TestBackgroundSnapshotDoesNotConsumeIncrementalOutput(t *testing.T) {
	bash := &BashTool{}
	res, err := bash.Call(context.Background(), map[string]interface{}{
		"command":           "printf 'snapshot-read\\n'",
		"run_in_background": true,
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)
	if id == "" {
		t.Fatal("expected a bash_id in metadata")
	}

	snapshot, status, exited, _, found := ReadBackgroundCommandOutput(context.Background(), id, 2*time.Second)
	if !found {
		t.Fatalf("background command %s was not found", id)
	}
	if !exited || status != bgStatusCompleted {
		t.Fatalf("snapshot status = %q exited=%v, want completed exited=true", status, exited)
	}
	if !strings.Contains(snapshot, "snapshot-read") {
		t.Fatalf("snapshot output = %q, want snapshot-read", snapshot)
	}

	result, err := (&BashOutputTool{}).Call(context.Background(), map[string]interface{}{"bash_id": id}, nil)
	if err != nil {
		t.Fatalf("BashOutput error: %v", err)
	}
	incremental, _ := result.Output.(string)
	if !strings.Contains(incremental, "snapshot-read") {
		t.Fatalf("incremental output after snapshot = %q, want snapshot-read", incremental)
	}
}

func TestKillBashStopsRunningCommand(t *testing.T) {
	bash := &BashTool{}
	res, err := bash.Call(context.Background(), map[string]interface{}{
		"command":           "sleep 30",
		"run_in_background": true,
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)

	kill := &KillBashTool{}
	killRes, err := kill.Call(context.Background(), map[string]interface{}{"bash_id": id}, nil)
	if err != nil {
		t.Fatalf("KillBash error: %v", err)
	}
	if killRes.IsError {
		t.Fatalf("KillBash returned error result: %v", killRes.ErrorMessage)
	}

	_, status := waitForBackgroundStatus(t, id, 3*time.Second)
	if status == bgStatusRunning {
		t.Fatal("command still running after KillBash")
	}
}

func TestBackgroundToolsUnknownID(t *testing.T) {
	out, err := (&BashOutputTool{}).Call(context.Background(), map[string]interface{}{"bash_id": "bash-does-not-exist"}, nil)
	if err != nil {
		t.Fatalf("BashOutput error: %v", err)
	}
	if !out.IsError {
		t.Fatal("BashOutput on unknown id should be an error result")
	}

	killed, err := (&KillBashTool{}).Call(context.Background(), map[string]interface{}{"bash_id": "bash-does-not-exist"}, nil)
	if err != nil {
		t.Fatalf("KillBash error: %v", err)
	}
	if !killed.IsError {
		t.Fatal("KillBash on unknown id should be an error result")
	}
}

// Without run_in_background, ordinary foreground commands are not exposed as
// model-followable background work just because they look long-running. They may
// carry a UI-only bash_id so the frontend can render live command output, but
// only a command that has produced output and remains non-idle past the promote
// threshold is promoted to real background work.
func TestBashRunsForegroundWithoutBackgroundFlag(t *testing.T) {
	for _, command := range []string{
		"printf ordinary",
		`echo "pretend this mentions git clone and curl"`,
	} {
		res, err := (&BashTool{}).Call(context.Background(), map[string]interface{}{
			"command": command,
		}, &tools.CallOptions{WorkingDir: t.TempDir()})
		if err != nil {
			t.Fatalf("Call(%q) error: %v", command, err)
		}
		if follow, _ := res.Metadata["requires_follow_up"].(bool); follow {
			t.Fatalf("command %q should not require model follow-up", command)
		}
		if uiOnly, _ := res.Metadata["ui_only"].(bool); !uiOnly {
			t.Fatalf("command %q metadata ui_only = %v, want true", command, res.Metadata["ui_only"])
		}
	}
}

// A blocking BashOutput (wait_ms) returns as soon as new output appears rather
// than waiting out the full budget, and incremental reads still work.
func TestBashOutputWaitReturnsEarlyOnOutput(t *testing.T) {
	bash := &BashTool{}
	res, err := bash.Call(context.Background(), map[string]interface{}{
		"command":           "printf 'a\\n'; sleep 0.4; printf 'b\\n'",
		"run_in_background": true,
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)

	bashOut := &BashOutputTool{}

	start := time.Now()
	r, err := bashOut.Call(context.Background(), map[string]interface{}{"bash_id": id, "wait_ms": float64(2000)}, nil)
	if err != nil {
		t.Fatalf("BashOutput error: %v", err)
	}
	if s, _ := r.Output.(string); !strings.Contains(s, "a") {
		t.Fatalf("first wait returned %q, want it to contain 'a'", s)
	}
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Fatalf("wait did not return early on output: %v", elapsed)
	}

	// A subsequent blocking read returns the later output and reaches completion.
	r2, err := bashOut.Call(context.Background(), map[string]interface{}{"bash_id": id, "wait_ms": float64(2000)}, nil)
	if err != nil {
		t.Fatalf("BashOutput error: %v", err)
	}
	if s, _ := r2.Output.(string); !strings.Contains(s, "b") {
		t.Fatalf("second wait returned %q, want it to contain 'b'", s)
	}
}

// A blocking BashOutput on a silent command returns when its wait budget elapses
// instead of blocking for the command's whole duration.
func TestBashOutputWaitHonorsBudgetOnSilentCommand(t *testing.T) {
	bash := &BashTool{}
	res, err := bash.Call(context.Background(), map[string]interface{}{
		"command":           "sleep 5",
		"run_in_background": true,
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)
	defer (&KillBashTool{}).Call(context.Background(), map[string]interface{}{"bash_id": id}, nil)

	start := time.Now()
	r, err := (&BashOutputTool{}).Call(context.Background(), map[string]interface{}{"bash_id": id, "wait_ms": float64(300)}, nil)
	if err != nil {
		t.Fatalf("BashOutput error: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed < 250*time.Millisecond {
		t.Fatalf("wait returned too early (%v); should have honored the ~300ms budget", elapsed)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("wait blocked far past its budget: %v", elapsed)
	}
	if s, _ := r.Output.(string); s != "" {
		t.Fatalf("silent command produced output %q, want empty", s)
	}
	if status, _ := r.Metadata["status"].(string); status != bgStatusRunning {
		t.Fatalf("status = %q, want running", status)
	}
}

// A blocking BashOutput returns promptly once the command exits, well before its
// wait budget would otherwise elapse.
func TestBashOutputWaitReturnsOnExit(t *testing.T) {
	bash := &BashTool{}
	res, err := bash.Call(context.Background(), map[string]interface{}{
		"command":           "sleep 0.2",
		"run_in_background": true,
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)

	start := time.Now()
	r, err := (&BashOutputTool{}).Call(context.Background(), map[string]interface{}{"bash_id": id, "wait_ms": float64(5000)}, nil)
	if err != nil {
		t.Fatalf("BashOutput error: %v", err)
	}
	if elapsed := time.Since(start); elapsed >= 5*time.Second {
		t.Fatalf("wait did not return on exit: %v", elapsed)
	}
	if status, _ := r.Metadata["status"].(string); status != bgStatusCompleted {
		t.Fatalf("status = %q, want completed", status)
	}
}

// syncBuffer retains only the most recent maxBackgroundBufferBytes, while total
// keeps the full cumulative count so absolute offsets stay valid after trimming.
func TestSyncBufferCapsRetainedBytes(t *testing.T) {
	b := &syncBuffer{}
	total := maxBackgroundBufferBytes + 10*1024
	chunk := make([]byte, 4096)
	for i := range chunk {
		chunk[i] = 'x'
	}
	written := 0
	for written < total {
		n := len(chunk)
		if written+n > total {
			n = total - written
		}
		b.Write(chunk[:n])
		written += n
	}

	snap := b.snapshot()
	if len(snap) != maxBackgroundBufferBytes {
		t.Fatalf("snapshot length = %d, want %d", len(snap), maxBackgroundBufferBytes)
	}
	if b.total != total {
		t.Fatalf("total = %d, want %d", b.total, total)
	}

	// since() with an absolute offset that has been trimmed away resyncs to the
	// oldest retained byte and returns through the cumulative total.
	tail, newTotal := b.since(total - 100)
	if newTotal != total {
		t.Fatalf("since total = %d, want %d", newTotal, total)
	}
	if len(tail) != 100 {
		t.Fatalf("since(total-100) length = %d, want 100", len(tail))
	}

	// An offset older than what is retained does not error; it resyncs forward.
	resync, _ := b.since(0)
	if len(resync) != maxBackgroundBufferBytes {
		t.Fatalf("since(0) length = %d, want %d (resync to oldest retained)", len(resync), maxBackgroundBufferBytes)
	}
}

// A background command emitting more than the buffer cap can still be read
// incrementally to completion without error.
func TestBashBackgroundIncrementalReadsOverCap(t *testing.T) {
	bash := &BashTool{}
	// Emit well over maxBackgroundBufferBytes of output.
	res, err := bash.Call(context.Background(), map[string]interface{}{
		"command":           "for i in $(seq 1 6000); do printf 'line-%06d-padding-padding-padding-padding\\n' \"$i\"; done",
		"run_in_background": true,
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)
	if id == "" {
		t.Fatal("expected a bash_id in metadata")
	}

	_, status := waitForBackgroundStatus(t, id, 10*time.Second)
	if status != bgStatusCompleted {
		t.Fatalf("status = %q, want completed", status)
	}
}

func TestBashListEnumeratesBackgroundCommands(t *testing.T) {
	bash := &BashTool{}
	start := func(cmd string) string {
		res, err := bash.Call(context.Background(), map[string]interface{}{
			"command":           cmd,
			"run_in_background": true,
		}, &tools.CallOptions{WorkingDir: t.TempDir()})
		if err != nil {
			t.Fatalf("Call error: %v", err)
		}
		id, _ := res.Metadata["bash_id"].(string)
		if id == "" {
			t.Fatal("expected a bash_id in metadata")
		}
		return id
	}

	id1 := start("sleep 30")
	id2 := start("sleep 30")

	list := &BashListTool{}
	res, err := list.Call(context.Background(), map[string]interface{}{}, nil)
	if err != nil {
		t.Fatalf("BashList error: %v", err)
	}
	out, _ := res.Output.(string)
	if !strings.Contains(out, id1) || !strings.Contains(out, id2) {
		t.Fatalf("BashList output = %q, want both %s and %s", out, id1, id2)
	}
	ids, _ := res.Metadata["bash_ids"].([]string)
	seen := map[string]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	if !seen[id1] || !seen[id2] {
		t.Fatalf("bash_ids = %v, want to include both %s and %s", ids, id1, id2)
	}

	// After killing both and letting them terminate, they drop off the list.
	kill := &KillBashTool{}
	kill.Call(context.Background(), map[string]interface{}{"bash_id": id1}, nil)
	kill.Call(context.Background(), map[string]interface{}{"bash_id": id2}, nil)
	waitForBackgroundStatus(t, id1, 3*time.Second)
	waitForBackgroundStatus(t, id2, 3*time.Second)

	res2, err := list.Call(context.Background(), map[string]interface{}{}, nil)
	if err != nil {
		t.Fatalf("BashList error: %v", err)
	}
	out2, _ := res2.Output.(string)
	if strings.Contains(out2, id1) || strings.Contains(out2, id2) {
		t.Fatalf("BashList still lists terminated commands: %q", out2)
	}
}

func TestPowerShellBackgroundRun(t *testing.T) {
	if powershellPath() == "" {
		t.Skip("PowerShell not installed")
	}
	ps := &PowerShellTool{}
	res, err := ps.Call(context.Background(), map[string]interface{}{
		"command":           "Write-Output hi",
		"run_in_background": true,
	}, &tools.CallOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Call error: %v", err)
	}
	id, _ := res.Metadata["bash_id"].(string)
	if id == "" {
		t.Fatal("expected a bash_id in metadata")
	}
	output, status := waitForBackgroundStatus(t, id, 10*time.Second)
	if status != bgStatusCompleted {
		t.Fatalf("status = %q, want completed", status)
	}
	if !strings.Contains(output, "hi") {
		t.Fatalf("output = %q, want hi", output)
	}
}
