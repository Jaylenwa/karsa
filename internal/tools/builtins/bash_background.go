package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/processutil"
	"github.com/jaylen/karsa/internal/tools"
)

// ============================================================================
// Background shell process execution
// ============================================================================

// BackgroundToolTimeout is the fallback cap for background commands. Unlike the
// foreground timeout it is intentionally large so long-running downloads or dev
// servers can run, while still preventing leaked processes from living forever.
const BackgroundToolTimeout = 2 * time.Hour

// BackgroundToolTimeoutEnv overrides BackgroundToolTimeout in milliseconds.
const BackgroundToolTimeoutEnv = "KARSA_BASH_BACKGROUND_TIMEOUT_MS"

// backgroundCompletedTTL is how long terminal entries are retained for output
// polling before lazy cleanup removes them.
const backgroundCompletedTTL = time.Hour

const (
	bgStatusRunning   = "running"
	bgStatusCompleted = "completed"
	bgStatusFailed    = "failed"
)

// maxBackgroundBufferBytes is the amount of a background command's output that is
// retained in memory. Only the most recent bytes are kept; older output is
// dropped so long, chatty commands (dev servers, verbose builds) cannot grow the
// buffer without bound.
const maxBackgroundBufferBytes = 256 * 1024

// syncBuffer is a concurrency-safe, bounded tail buffer that collects a
// background command's combined stdout/stderr while it is read incrementally.
// Offsets are tracked in absolute terms (total bytes ever written), so a reader's
// stored offset stays valid even after the oldest output is trimmed away.
type syncBuffer struct {
	mu        sync.Mutex
	buf       []byte    // most recent bytes, capped at maxBackgroundBufferBytes
	total     int       // cumulative bytes ever written (absolute offset space)
	lastWrite time.Time // timestamp of the most recent write, for idle detection
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.total += len(p)
	b.lastWrite = time.Now()
	b.buf = append(b.buf, p...)
	if len(b.buf) > maxBackgroundBufferBytes {
		// Keep the newest bytes; copy into a fresh slice so the old (larger)
		// backing array can be garbage collected.
		trimmed := make([]byte, maxBackgroundBufferBytes)
		copy(trimmed, b.buf[len(b.buf)-maxBackgroundBufferBytes:])
		b.buf = trimmed
	}
	return len(p), nil
}

// lastWriteAt reports when output was last produced. It returns fallback (the
// process start time) while no output has been written yet, so a command that has
// printed nothing is treated as idle from the start rather than active.
func (b *syncBuffer) lastWriteAt(fallback time.Time) time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lastWrite.IsZero() {
		return fallback
	}
	return b.lastWrite
}

// producedOutput reports whether any output has ever been written. Promotion
// also requires the command not to have gone idle; this check only prevents a
// fully silent command from being treated as active long-running work.
func (b *syncBuffer) producedOutput() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.total > 0
}

// since returns the bytes written after the absolute offset and the new absolute
// total. If offset points at output that has already been trimmed, it resyncs to
// the oldest retained byte.
func (b *syncBuffer) since(offset int) (string, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	base := b.total - len(b.buf) // absolute index of buf[0]
	if offset < base {
		offset = base
	}
	if offset > b.total {
		offset = b.total
	}
	return string(b.buf[offset-base:]), b.total
}

func (b *syncBuffer) snapshot() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// bgProcess tracks a single background command.
type bgProcess struct {
	ID          string
	Command     string
	Shell       string // "bash" | "powershell"
	StartedAt   time.Time
	CompletedAt time.Time
	status      string
	exitErr     error
	out         *syncBuffer
	readOffset  int
	cancel      context.CancelFunc
	// foreground is true while a command is still being awaited synchronously by
	// the Bash/PowerShell tool and has not been promoted to a real background
	// command. Such procs are hidden from BashList and the supervisor until they
	// are promoted (foreground set to false) or removed.
	foreground bool
	// done is closed once the command reaches a terminal state, so a synchronous
	// waiter can return immediately when a fast command finishes.
	done chan struct{}
}

var (
	bgProcLock sync.RWMutex
	bgProcs    = make(map[string]*bgProcess)
)

// backgroundTimeout returns the configured background cap after env override.
func backgroundTimeout() time.Duration {
	return durationFromBackgroundEnv(BackgroundToolTimeoutEnv, BackgroundToolTimeout)
}

// durationFromBackgroundEnv mirrors the env-parsing used for tool timeouts.
func durationFromBackgroundEnv(name string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	millis, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || millis <= 0 || millis > 9_223_372_036_854 {
		return fallback
	}
	return time.Duration(millis) * time.Millisecond
}

// startManagedProcess launches a command bound to an independent background ctx
// (detached from the tool-call lifetime) and registers it in bgProcs. Both stdout
// and stderr are captured into a single syncBuffer. When foreground is true the
// proc is hidden from BashList/the supervisor until it is promoted; the caller is
// expected to await it synchronously via waitForegroundOrPromote.
func startManagedProcess(shellPath string, args []string, dir, command, shell string, foreground bool) *bgProcess {
	pruneBackgroundProcs()

	bgCtx, cancel := context.WithTimeout(context.Background(), backgroundTimeout())
	cmd := exec.CommandContext(bgCtx, shellPath, args...)
	cmd.Dir = dir
	cmd.Env = processutil.CommandEnv()
	out := &syncBuffer{}
	cmd.Stdout = out
	cmd.Stderr = out

	proc := &bgProcess{
		ID:         fmt.Sprintf("bash-%d", time.Now().UnixNano()),
		Command:    command,
		Shell:      shell,
		StartedAt:  time.Now(),
		status:     bgStatusRunning,
		out:        out,
		cancel:     cancel,
		foreground: foreground,
		done:       make(chan struct{}),
	}

	bgProcLock.Lock()
	bgProcs[proc.ID] = proc
	bgProcLock.Unlock()

	go func() {
		defer cancel()
		defer close(proc.done)
		err := runBashCommand(bgCtx, cmd)

		bgProcLock.Lock()
		defer bgProcLock.Unlock()
		proc.CompletedAt = time.Now()
		if err != nil {
			proc.status = bgStatusFailed
			proc.exitErr = err
		} else {
			proc.status = bgStatusCompleted
		}
	}()

	return proc
}

// startBackgroundProcess launches the command detached from the foreground
// timeout and returns its id. Both stdout and stderr are captured.
func startBackgroundProcess(shellPath string, args []string, dir, command, shell string) string {
	return startManagedProcess(shellPath, args, dir, command, shell, false).ID
}

func startBackgroundResult(shellPath string, args []string, dir, command, shell string) *tools.ToolResult {
	id := startBackgroundProcess(shellPath, args, dir, command, shell)
	result := tools.NewToolResult(fmt.Sprintf("Command running in background with bash_id: %s\nUse BashOutput to read its output and KillBash to stop it.", id))
	setBackgroundResultMetadata(result, command, id, shell, dir)
	return result
}

// setBackgroundResultMetadata stamps the metadata the agent and the background
// supervisor rely on to track a running background command.
func setBackgroundResultMetadata(result *tools.ToolResult, command, id, shell, dir string) {
	result.Metadata["command"] = command
	result.Metadata["bash_id"] = id
	result.Metadata["status"] = bgStatusRunning
	result.Metadata["exited"] = false
	result.Metadata["shell"] = shell
	result.Metadata["requires_follow_up"] = true
	if dir != "" {
		result.Metadata["working_dir"] = dir
	}
}

func emitForegroundCommandUpdate(opts *tools.CallOptions, proc *bgProcess, dir string) {
	if opts == nil || opts.StreamCallback == nil || proc == nil {
		return
	}
	toolUseID, _ := opts.Context["toolUseID"].(string)
	if toolUseID == "" {
		return
	}
	metadata := map[string]interface{}{
		"bash_id":            proc.ID,
		"command":            proc.Command,
		"status":             bgStatusRunning,
		"exited":             false,
		"shell":              proc.Shell,
		"foreground":         true,
		"ui_only":            true,
		"requires_follow_up": false,
	}
	if dir != "" {
		metadata["working_dir"] = dir
	}
	opts.StreamCallback(map[string]interface{}{
		"type":        "tool_update",
		"id":          toolUseID,
		"tool_use_id": toolUseID,
		"tool_name":   proc.ShellToolName(),
		"metadata":    metadata,
	})
}

func (p *bgProcess) ShellToolName() string {
	if p != nil && p.Shell == "powershell" {
		return "PowerShell"
	}
	return "Bash"
}

func setForegroundUIResultMetadata(result *tools.ToolResult, proc *bgProcess, dir string) {
	if result == nil || proc == nil {
		return
	}
	result.Metadata["command"] = proc.Command
	result.Metadata["bash_id"] = proc.ID
	result.Metadata["status"] = proc.status
	result.Metadata["exited"] = proc.status != bgStatusRunning
	result.Metadata["shell"] = proc.Shell
	result.Metadata["foreground"] = true
	result.Metadata["ui_only"] = true
	result.Metadata["requires_follow_up"] = false
	if dir != "" {
		result.Metadata["working_dir"] = dir
	}
}

// ============================================================================
// Foreground execution with delayed promotion to background
// ============================================================================

// ForegroundPromoteThreshold is how long a foreground command may run after it
// has produced output, without going idle, before it is promoted to a background
// command instead of blocking the turn. It is intentionally large so ordinary
// long builds, tests, and downloads finish in the foreground; only genuinely
// long-lived processes (dev servers, watchers) should outlive it.
const ForegroundPromoteThreshold = 3 * time.Minute

// ForegroundPromoteThresholdEnv overrides ForegroundPromoteThreshold in ms.
const ForegroundPromoteThresholdEnv = "KARSA_BASH_FOREGROUND_PROMOTE_MS"

// foregroundPollInterval bounds how often the foreground wait loop re-checks idle
// and wall-clock state between process-done/cancel signals.
const foregroundPollInterval = time.Second

func foregroundPromoteThreshold() time.Duration {
	return durationFromBackgroundEnv(ForegroundPromoteThresholdEnv, ForegroundPromoteThreshold)
}

// foregroundOutcome is how a synchronously-awaited foreground command resolved.
type foregroundOutcome int

const (
	fgFinished foregroundOutcome = iota // reached a terminal state
	fgIdled                             // produced no output for the idle window; killed
	fgPromoted                          // produced output and outlived the promote threshold without going idle; detached
	fgAborted                           // caller ctx cancelled; killed
)

// waitForegroundOrPromote awaits a foreground proc and reports how it resolved.
// A fast command returns as soon as it finishes (via proc.done). A command that
// produces no output, or stops producing output for the idle window, is killed as
// idle. A command that has produced output and remains non-idle past promoteAfter
// is promoted (left running, detached) rather than killed. A caller cancellation
// kills the process. Output is read from the buffer snapshot so nothing produced
// before resolution is lost.
func waitForegroundOrPromote(callerCtx context.Context, proc *bgProcess, idle, promoteAfter time.Duration) (foregroundOutcome, string, error) {
	interval := foregroundPollInterval
	for _, d := range []time.Duration{idle / 4, promoteAfter / 4} {
		if d > 0 && d < interval {
			interval = d
		}
	}
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		bgProcLock.RLock()
		status := proc.status
		exitErr := proc.exitErr
		bgProcLock.RUnlock()
		if status != bgStatusRunning {
			return fgFinished, proc.out.snapshot(), exitErr
		}

		now := time.Now()
		if now.Sub(proc.out.lastWriteAt(proc.StartedAt)) >= idle {
			proc.cancel()
			<-proc.done
			return fgIdled, proc.out.snapshot(), nil
		}
		if proc.out.producedOutput() && now.Sub(proc.StartedAt) >= promoteAfter {
			bgProcLock.Lock()
			proc.foreground = false
			bgProcLock.Unlock()
			return fgPromoted, proc.out.snapshot(), nil
		}

		select {
		case <-proc.done:
			// Loop to read the terminal status and full output.
		case <-callerCtx.Done():
			proc.cancel()
			<-proc.done
			return fgAborted, proc.out.snapshot(), nil
		case <-ticker.C:
		}
	}
}

// promotedBackgroundResult builds the ToolResult returned when a foreground
// command is auto-promoted. It carries the same metadata shape as
// startBackgroundResult so the agent and supervisor pick it up as background work.
func promotedBackgroundResult(proc *bgProcess, dir string) *tools.ToolResult {
	text := fmt.Sprintf("Command produced output and stayed active past the foreground limit, so it was moved to the background with bash_id: %s\nUse BashOutput to keep following it and KillBash to stop it.", proc.ID)
	result := tools.NewToolResult(text)
	setBackgroundResultMetadata(result, proc.Command, proc.ID, proc.Shell, dir)
	return result
}

// foregroundResult maps a resolved foreground outcome to a ToolResult, shared by
// the Bash and PowerShell tools. Non-promoted procs are removed from the registry;
// a promoted proc is left registered as live background work.
func foregroundResult(outcome foregroundOutcome, output string, exitErr error, proc *bgProcess, idle time.Duration, dir, command string) *tools.ToolResult {
	if outcome != fgPromoted {
		removeBackgroundProc(proc.ID)
	}
	switch outcome {
	case fgPromoted:
		return promotedBackgroundResult(proc, dir)
	case fgIdled:
		result := tools.NewToolError(fmt.Sprintf("Command produced no output for %v and was terminated as a likely hang. If this is a legitimately long-running command, run it with run_in_background: true.", idle))
		setForegroundUIResultMetadata(result, proc, dir)
		result.Metadata["status"] = bgStatusFailed
		result.Metadata["exited"] = true
		return result
	case fgAborted:
		result := tools.NewToolError("Command aborted")
		setForegroundUIResultMetadata(result, proc, dir)
		result.Metadata["status"] = bgStatusFailed
		result.Metadata["exited"] = true
		return result
	default: // fgFinished
		if exitErr != nil {
			result := tools.NewToolError(output)
			setForegroundUIResultMetadata(result, proc, dir)
			result.Metadata["status"] = bgStatusFailed
			result.Metadata["exited"] = true
			return result
		}
		result := tools.NewToolResult(output)
		setForegroundUIResultMetadata(result, proc, dir)
		result.Metadata["command"] = command
		result.Metadata["status"] = bgStatusCompleted
		result.Metadata["exited"] = true
		return result
	}
}

// removeBackgroundProc drops a proc from the registry. Used for foreground
// commands that finished, idled out, or were aborted (never exposed as a bash_id).
func removeBackgroundProc(id string) {
	bgProcLock.Lock()
	delete(bgProcs, id)
	bgProcLock.Unlock()
}

// maxBashOutputWait caps how long a single BashOutput call will block when
// wait_ms is set, so a blocking read can never itself become a hang.
const maxBashOutputWait = 60 * time.Second

// bashOutputPollInterval is how often waitForBackgroundOutput re-checks for new
// output while blocking.
const bashOutputPollInterval = 250 * time.Millisecond

// waitForBackground blocks until the read function reports new output, the
// process exits, the wait budget elapses, or ctx is cancelled — whichever comes
// first. The read function selects the read semantics (consuming incremental vs
// non-consuming snapshot).
func waitForBackground(ctx context.Context, id string, wait time.Duration, read func(string) (string, string, bool, error, bool)) (string, string, bool, error, bool) {
	if wait > maxBashOutputWait {
		wait = maxBashOutputWait
	}
	deadline := time.Now().Add(wait)
	for {
		out, status, exited, exitErr, found := read(id)
		if !found {
			return "", "", false, nil, false
		}
		if out != "" || exited || !time.Now().Before(deadline) {
			return out, status, exited, exitErr, true
		}
		select {
		case <-ctx.Done():
			// Return whatever we have; the command is still running.
			return out, status, exited, exitErr, true
		case <-time.After(bashOutputPollInterval):
		}
	}
}

// waitForBackgroundOutput is the consuming (incremental) blocking read used by
// the BashOutput tool.
func waitForBackgroundOutput(ctx context.Context, id string, wait time.Duration) (string, string, bool, error, bool) {
	return waitForBackground(ctx, id, wait, readBackgroundOutput)
}

// waitForBackgroundSnapshot is the non-consuming blocking read used by the UI.
func waitForBackgroundSnapshot(ctx context.Context, id string, wait time.Duration) (string, string, bool, error, bool) {
	return waitForBackground(ctx, id, wait, snapshotBackgroundOutput)
}

func snapshotBackgroundOutput(id string) (string, string, bool, error, bool) {
	bgProcLock.RLock()
	defer bgProcLock.RUnlock()

	proc, ok := bgProcs[id]
	if !ok {
		return "", "", false, nil, false
	}

	exited := proc.status != bgStatusRunning
	return proc.out.snapshot(), proc.status, exited, proc.exitErr, true
}

// readBackgroundOutput returns output produced since the previous read, the
// current status, whether the process has exited, and any exit error.
func readBackgroundOutput(id string) (string, string, bool, error, bool) {
	bgProcLock.Lock()
	defer bgProcLock.Unlock()

	proc, ok := bgProcs[id]
	if !ok {
		return "", "", false, nil, false
	}

	newOutput, total := proc.out.since(proc.readOffset)
	proc.readOffset = total

	exited := proc.status != bgStatusRunning
	return newOutput, proc.status, exited, proc.exitErr, true
}

// ReadBackgroundCommandOutput returns a non-consuming output snapshot and status
// for a background command. It is used by the UI to keep background command
// cards fresh without routing through the model, so it does not advance the
// BashOutput incremental read offset.
func ReadBackgroundCommandOutput(ctx context.Context, id string, wait time.Duration) (string, string, bool, error, bool) {
	if wait > 0 {
		return waitForBackgroundSnapshot(ctx, id, wait)
	}
	return snapshotBackgroundOutput(id)
}

// killBackgroundProcess stops a running background command. It returns false if
// the id is unknown.
func killBackgroundProcess(id string) bool {
	bgProcLock.RLock()
	proc, ok := bgProcs[id]
	bgProcLock.RUnlock()
	if !ok {
		return false
	}
	proc.cancel()
	return true
}

// pruneBackgroundProcs drops terminal entries older than backgroundCompletedTTL.
func pruneBackgroundProcs() {
	cutoff := time.Now().Add(-backgroundCompletedTTL)
	bgProcLock.Lock()
	defer bgProcLock.Unlock()
	for id, proc := range bgProcs {
		if proc.status != bgStatusRunning && !proc.CompletedAt.IsZero() && proc.CompletedAt.Before(cutoff) {
			delete(bgProcs, id)
		}
	}
}

// backgroundProcInfo is a read-only snapshot of a tracked background command.
type backgroundProcInfo struct {
	ID        string
	Command   string
	Shell     string
	Status    string
	StartedAt time.Time
	Exited    bool
}

// listBackgroundProcesses returns a snapshot of all tracked background commands,
// oldest first. Terminal entries past their TTL are pruned first.
func listBackgroundProcesses() []backgroundProcInfo {
	pruneBackgroundProcs()

	bgProcLock.RLock()
	defer bgProcLock.RUnlock()

	out := make([]backgroundProcInfo, 0, len(bgProcs))
	for _, proc := range bgProcs {
		// Foreground commands still being awaited synchronously are not yet
		// recoverable background work; hide them until they are promoted.
		if proc.foreground {
			continue
		}
		out = append(out, backgroundProcInfo{
			ID:        proc.ID,
			Command:   proc.Command,
			Shell:     proc.Shell,
			Status:    proc.status,
			StartedAt: proc.StartedAt,
			Exited:    proc.status != bgStatusRunning,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartedAt.Before(out[j].StartedAt)
	})
	return out
}

// ============================================================================
// BashOutputTool
// ============================================================================

// BashOutputTool retrieves incremental output from a background command.
type BashOutputTool struct {
	tools.ToolDefaults
}

var _ tools.Tool = (*BashOutputTool)(nil)

func (t *BashOutputTool) Name() string { return "BashOutput" }

func (t *BashOutputTool) Description(ctx context.Context) (string, error) {
	return "Retrieves output from a background command started with run_in_background.\n" +
		"\n" +
		"Takes a bash_id (returned when the command was started) and returns any output\n" +
		"produced since the previous call, along with the command's status (running,\n" +
		"completed, or failed). Call repeatedly to follow a long-running command; stop it\n" +
		"with KillBash.", nil
}

func (t *BashOutputTool) Category() tools.ToolCategory { return tools.CategoryShell }

func (t *BashOutputTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"bash_id": map[string]interface{}{
				"type":        "string",
				"description": "The id returned when the background command was started",
			},
			"wait_ms": map[string]interface{}{
				"type":        "number",
				"description": "Optional: block up to this many ms (capped at 60000) waiting for new output or for the command to exit, then return. Use a few seconds to follow a long-running command without spinning. Omit or 0 for an immediate, non-blocking read.",
			},
		},
		"required": []string{"bash_id"},
	}
	return json.Marshal(schema)
}

func (t *BashOutputTool) IsConcurrencySafe(input map[string]interface{}) bool { return true }

func (t *BashOutputTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

func (t *BashOutputTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	id, ok := input["bash_id"].(string)
	if !ok || id == "" {
		return nil, fmt.Errorf("missing required parameter: bash_id")
	}

	var (
		output  string
		status  string
		exited  bool
		exitErr error
		found   bool
	)
	if waitMS, _ := input["wait_ms"].(float64); waitMS > 0 {
		output, status, exited, exitErr, found = waitForBackgroundOutput(ctx, id, time.Duration(waitMS)*time.Millisecond)
	} else {
		output, status, exited, exitErr, found = readBackgroundOutput(id)
	}
	if !found {
		return tools.NewToolError(fmt.Sprintf("unknown bash_id: %s", id)), nil
	}

	result := tools.NewToolResult(output)
	result.Metadata["bash_id"] = id
	result.Metadata["status"] = status
	result.Metadata["exited"] = exited
	if exitErr != nil {
		result.Metadata["exit_error"] = exitErr.Error()
	}
	return result, nil
}

// ============================================================================
// KillBashTool
// ============================================================================

// KillBashTool stops a running background command.
type KillBashTool struct {
	tools.ToolDefaults
}

var _ tools.Tool = (*KillBashTool)(nil)

func (t *KillBashTool) Name() string { return "KillBash" }

func (t *KillBashTool) Description(ctx context.Context) (string, error) {
	return "Stops a background command started with run_in_background.\n" +
		"\n" +
		"Takes a bash_id and terminates the corresponding process (and its process\n" +
		"group). Returns an error if the id is unknown.", nil
}

func (t *KillBashTool) Category() tools.ToolCategory { return tools.CategoryShell }

func (t *KillBashTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"bash_id": map[string]interface{}{
				"type":        "string",
				"description": "The id of the background command to stop",
			},
		},
		"required": []string{"bash_id"},
	}
	return json.Marshal(schema)
}

func (t *KillBashTool) IsConcurrencySafe(input map[string]interface{}) bool { return false }

func (t *KillBashTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.StateMutationPermissionSpec()
}

func (t *KillBashTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	id, ok := input["bash_id"].(string)
	if !ok || id == "" {
		return nil, fmt.Errorf("missing required parameter: bash_id")
	}

	if !killBackgroundProcess(id) {
		return tools.NewToolError(fmt.Sprintf("unknown bash_id: %s", id)), nil
	}

	result := tools.NewToolResult(fmt.Sprintf("Sent termination signal to background command %s", id))
	result.Metadata["bash_id"] = id
	return result, nil
}

// ============================================================================
// BashListTool
// ============================================================================

// BashListTool enumerates the background commands the agent is currently
// tracking, so a lost bash_id can be recovered.
type BashListTool struct {
	tools.ToolDefaults
}

var _ tools.Tool = (*BashListTool)(nil)

func (t *BashListTool) Name() string { return "BashList" }

func (t *BashListTool) Description(ctx context.Context) (string, error) {
	return "Lists background commands started with run_in_background.\n" +
		"\n" +
		"Takes no parameters and returns each tracked command's bash_id, status\n" +
		"(running, completed, or failed), shell, how long it has been running, and the\n" +
		"command itself. Use it to recover a bash_id you have lost track of, then follow\n" +
		"the command with BashOutput or stop it with KillBash.", nil
}

func (t *BashListTool) Category() tools.ToolCategory { return tools.CategoryShell }

func (t *BashListTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type":       "object",
		"properties": map[string]interface{}{},
	}
	return json.Marshal(schema)
}

func (t *BashListTool) IsConcurrencySafe(input map[string]interface{}) bool { return true }

func (t *BashListTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

func (t *BashListTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	now := time.Now()
	ids := make([]string, 0)
	var b strings.Builder
	b.WriteString("Background commands:\n")
	for _, proc := range listBackgroundProcesses() {
		// Only still-running commands are actionable for follow-up; terminal
		// entries are retained briefly for output polling but are not listed.
		if proc.Exited {
			continue
		}
		ids = append(ids, proc.ID)
		b.WriteString(fmt.Sprintf("- bash_id: %s\n", proc.ID))
		b.WriteString(fmt.Sprintf("  status: %s\n", proc.Status))
		b.WriteString(fmt.Sprintf("  shell: %s\n", proc.Shell))
		b.WriteString(fmt.Sprintf("  running_for_seconds: %.0f\n", now.Sub(proc.StartedAt).Seconds()))
		if proc.Command != "" {
			b.WriteString(fmt.Sprintf("  command: %s\n", proc.Command))
		}
	}

	if len(ids) == 0 {
		return tools.NewToolResult("No background commands are currently running."), nil
	}

	result := tools.NewToolResult(strings.TrimRight(b.String(), "\n"))
	result.Metadata["bash_ids"] = ids
	return result, nil
}
