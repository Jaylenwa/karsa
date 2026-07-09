package automation

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeRunner struct {
	mu          sync.Mutex
	calls       []RunRequest
	callbacks   []func(string, error)
	startErr    error
	chatID      string
	autoFinish  bool
	finishError error
}

func (r *fakeRunner) RunAutomation(req RunRequest, onFinish func(string, error)) (RunResult, error) {
	r.mu.Lock()
	r.calls = append(r.calls, req)
	r.callbacks = append(r.callbacks, onFinish)
	r.mu.Unlock()
	if r.startErr != nil {
		return RunResult{}, r.startErr
	}
	chatID := r.chatID
	if chatID == "" {
		chatID = req.ChatID
	}
	if chatID == "" {
		chatID = "chat-" + req.RunID
	}
	if r.autoFinish {
		onFinish(StatusCompleted, r.finishError)
	}
	return RunResult{ChatID: chatID, RunID: req.RunID}, nil
}

func (r *fakeRunner) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

func (r *fakeRunner) callback(index int) func(string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.callbacks[index]
}

func TestServiceCreateListDeletePersists(t *testing.T) {
	dir := t.TempDir()
	now := fixedTime("2026-06-18T08:00:00Z")
	svc, err := NewService(dir, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	item, err := svc.Create(CreateRequest{Title: "Daily", Prompt: "Summarize", Cron: "0 9 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	if item.ID == "" || item.NextRunAt == nil || item.PermissionProfile != "autoReview" {
		t.Fatalf("created automation = %#v", item)
	}
	if len(svc.List()) != 1 {
		t.Fatal("automation not listed")
	}

	reloaded, err := NewService(dir, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.List(); len(got) != 1 || got[0].ID != item.ID {
		t.Fatalf("reloaded list = %#v", got)
	}
	if err := reloaded.Delete(item.ID); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.List(); len(got) != 0 {
		t.Fatalf("list after delete = %#v", got)
	}
}

func TestServiceRejectsInvalidCronAndRequiredFields(t *testing.T) {
	svc := newTestService(t, time.Now(), nil)
	for _, req := range []CreateRequest{
		{Title: "", Prompt: "x", Cron: "0 9 * * *"},
		{Title: "x", Prompt: "", Cron: "0 9 * * *"},
		{Title: "x", Prompt: "x", Cron: "bad"},
	} {
		if _, err := svc.Create(req); err == nil {
			t.Fatalf("Create(%#v) succeeded, want error", req)
		}
	}
}

func TestServiceCorruptFileReturnsErrorAndBacksUp(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, defaultFilename), []byte("{bad json"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := NewService(dir)
	if err == nil {
		t.Fatal("NewService succeeded for corrupt file")
	}
	matches, globErr := filepath.Glob(filepath.Join(dir, defaultFilename+".corrupt.*"))
	if globErr != nil {
		t.Fatal(globErr)
	}
	if len(matches) != 1 {
		t.Fatalf("backup matches = %#v", matches)
	}
}

func TestStartupMissesAreSkipped(t *testing.T) {
	start := fixedTime("2026-06-18T09:00:00Z")
	svc := newTestService(t, start, nil)
	item, err := svc.Create(CreateRequest{Title: "Every minute", Prompt: "tick", Cron: "* * * * *"})
	if err != nil {
		t.Fatal(err)
	}

	later := fixedTime("2026-06-18T09:03:30Z")
	svc.clock = func() time.Time { return later }
	svc.mu.Lock()
	svc.reconcileStartupMissesLocked(later)
	_ = svc.saveLocked()
	svc.mu.Unlock()

	updated, err := svc.Get(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.MissedCount != 3 || updated.LastStatus != StatusMissed {
		t.Fatalf("missed state = %#v", updated)
	}
	if updated.NextRunAt == nil || !updated.NextRunAt.After(later) {
		t.Fatalf("nextRunAt = %v, want future after %v", updated.NextRunAt, later)
	}
}

func TestTickStartsDueRunAndFinishUpdatesStatus(t *testing.T) {
	start := fixedTime("2026-06-18T09:00:00Z")
	runner := &fakeRunner{}
	svc := newTestService(t, start, runner)
	item, err := svc.Create(CreateRequest{Title: "Every minute", Prompt: "tick", Cron: "* * * * *"})
	if err != nil {
		t.Fatal(err)
	}

	due := fixedTime("2026-06-18T09:01:00Z")
	svc.TickForTest(due)
	waitFor(t, func() bool { return runner.callCount() == 1 })
	if runner.callCount() != 1 {
		t.Fatalf("runner calls = %d, want 1", runner.callCount())
	}
	running, _ := svc.Get(item.ID)
	if running.LastStatus != StatusRunning || running.RunningRunID == "" || running.RunCount != 1 {
		t.Fatalf("running state = %#v", running)
	}
	runner.callback(0)(StatusCompleted, nil)
	done, _ := svc.Get(item.ID)
	if done.LastStatus != StatusCompleted || done.RunningRunID != "" || done.History[0].Status != StatusCompleted {
		t.Fatalf("completed state = %#v", done)
	}
}

func TestTickSkipsOverlap(t *testing.T) {
	start := fixedTime("2026-06-18T09:00:00Z")
	runner := &fakeRunner{}
	svc := newTestService(t, start, runner)
	item, err := svc.Create(CreateRequest{Title: "Every minute", Prompt: "tick", Cron: "* * * * *"})
	if err != nil {
		t.Fatal(err)
	}
	svc.TickForTest(fixedTime("2026-06-18T09:01:00Z"))
	waitFor(t, func() bool { return runner.callCount() == 1 })
	svc.TickForTest(fixedTime("2026-06-18T09:02:00Z"))
	if runner.callCount() != 1 {
		t.Fatalf("runner calls = %d, want 1", runner.callCount())
	}
	updated, _ := svc.Get(item.ID)
	if updated.SkippedOverlapCount != 1 || updated.LastStatus != StatusSkippedOverlap {
		t.Fatalf("overlap state = %#v", updated)
	}
}

func TestRunNowUsesRunnerAndFailuresAreRecorded(t *testing.T) {
	runner := &fakeRunner{startErr: errors.New("boom")}
	svc := newTestService(t, fixedTime("2026-06-18T09:00:00Z"), runner)
	item, err := svc.Create(CreateRequest{Title: "Manual", Prompt: "go", Cron: "0 9 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunNow(item.ID); err == nil {
		t.Fatal("RunNow succeeded, want error")
	}
	updated, _ := svc.Get(item.ID)
	if updated.LastStatus != StatusFailed || updated.FailureCount != 1 {
		t.Fatalf("failure state = %#v", updated)
	}
}

func TestRunNowReusesAutomationChat(t *testing.T) {
	runner := &fakeRunner{autoFinish: true}
	svc := newTestService(t, fixedTime("2026-06-18T09:00:00Z"), runner)
	item, err := svc.Create(CreateRequest{Title: "Manual", Prompt: "go", Cron: "0 9 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	if item.ChatID == "" {
		t.Fatalf("created automation chat id is empty: %#v", item)
	}

	first, err := svc.RunNow(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.RunNow(item.ID)
	if err != nil {
		t.Fatal(err)
	}

	runner.mu.Lock()
	calls := append([]RunRequest(nil), runner.calls...)
	runner.mu.Unlock()
	if len(calls) != 2 {
		t.Fatalf("runner calls = %d, want 2", len(calls))
	}
	if calls[0].ChatID != item.ChatID || calls[1].ChatID != item.ChatID {
		t.Fatalf("runner chat ids = %q, %q; want %q", calls[0].ChatID, calls[1].ChatID, item.ChatID)
	}
	if first.ChatID != item.ChatID || second.ChatID != item.ChatID {
		t.Fatalf("run chat ids = %q, %q; want %q", first.ChatID, second.ChatID, item.ChatID)
	}
	updated, _ := svc.Get(item.ID)
	if updated.LastChatID != item.ChatID || len(updated.History) != 2 {
		t.Fatalf("updated automation = %#v", updated)
	}
}

func TestDisabledAutomationDoesNotTick(t *testing.T) {
	runner := &fakeRunner{}
	svc := newTestService(t, fixedTime("2026-06-18T09:00:00Z"), runner)
	disabled := false
	_, err := svc.Create(CreateRequest{Title: "Disabled", Prompt: "tick", Cron: "* * * * *", Enabled: &disabled})
	if err != nil {
		t.Fatal(err)
	}
	svc.TickForTest(fixedTime("2026-06-18T09:01:00Z"))
	if runner.callCount() != 0 {
		t.Fatalf("runner calls = %d, want 0", runner.callCount())
	}
}

func newTestService(t *testing.T, now time.Time, runner Runner) *Service {
	t.Helper()
	svc, err := NewService(t.TempDir(), WithClock(func() time.Time { return now }), WithRunner(runner))
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func fixedTime(value string) time.Time {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return t
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition was not met before timeout")
}

var _ Runner = (*fakeRunner)(nil)
