package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
)

func TestRewindBothUsesTranscriptWhenTargetMessageWasCompactedOutOfMemory(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	chatID := "chat-compact-rewind"
	root := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "a.txt")
	if err := os.WriteFile(filePath, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m1 := testMsg("m1", "user", "first")
	a1 := testMsg("a1", "assistant", "ok")
	m2 := testMsg("m2", "user", "change file")
	a2 := testMsg("a2", "assistant", "changed")
	recent := testMsg("m3", "user", "recent")
	fullTranscript := []*message.AgentMessage{m1, a1, m2, a2, recent}

	fhState := filehistory.NewState()
	mgr := filehistory.NewManager(fhState, dataDir, chatID)
	if _, err := mgr.MakeSnapshot(m2.ID, root); err != nil {
		t.Fatal(err)
	}
	snapshot, changed, err := mgr.TrackPath(m2.ID, root, filePath)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected a.txt to be tracked")
	}
	objectName := snapshot.Files["a.txt"].BackupFileName
	if objectName == "" {
		t.Fatal("snapshot did not create backup object")
	}
	if err := os.WriteFile(filePath, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	summary := testMsg("summary", "user", "summary")
	summary.Subtype = "compact_summary"
	summary.IsMeta = true
	compactedMemory := []*message.AgentMessage{summary, recent}

	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:          chatID,
			Title:       "compact rewind",
			Messages:    compactedMemory,
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
			SessionType: "project",
			ProjectPath: root,
		}
		s.FileHistory[chatID] = fhState
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, fullTranscript); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordFileHistorySnapshot(chatID, snapshot); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.Rewind(chatID, m2.ID, "both")
	if errText, ok := result["error"].(string); ok && errText != "" {
		t.Fatalf("rewind failed: %s", errText)
	}

	if got, err := os.ReadFile(filePath); err != nil || string(got) != "before\n" {
		t.Fatalf("file content after rewind = %q, %v", string(got), err)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].ID != "m1" || msgs[1].ID != "a1" {
		t.Fatalf("transcript messages after rewind = %#v", msgIDs(msgs))
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	if len(stateAfter.Chats[chatID].Messages) != 2 || stateAfter.Chats[chatID].Messages[0].ID != "m1" {
		t.Fatalf("memory messages after rewind = %#v", msgIDs(stateAfter.Chats[chatID].Messages))
	}
	if fh := stateAfter.FileHistory[chatID]; fh != nil && len(fh.Snapshots) != 0 {
		t.Fatalf("expected target snapshot to be pruned, got %#v", fh.Snapshots)
	}
	if _, err := os.Stat(filehistory.ObjectPath(dataDir, chatID, objectName)); !os.IsNotExist(err) {
		t.Fatal("expected unreferenced file-history object to be garbage collected")
	}
}

func TestRewindCodePrunesSnapshotsAndKeepsConversation(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-code-only-rewind"
	root := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "a.txt")
	if err := os.WriteFile(filePath, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m1 := testMsg("m1", "user", "change file")
	a1 := testMsg("a1", "assistant", "changed")
	fhState := filehistory.NewState()
	mgr := filehistory.NewManager(fhState, dataDir, chatID)
	if _, err := mgr.MakeSnapshot(m1.ID, root); err != nil {
		t.Fatal(err)
	}
	snapshot, changed, err := mgr.TrackPath(m1.ID, root, filePath)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected a.txt to be tracked")
	}
	objectName := snapshot.Files["a.txt"].BackupFileName
	if objectName == "" {
		t.Fatal("snapshot did not create backup object")
	}
	if err := os.WriteFile(filePath, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:          chatID,
			Title:       "code only rewind",
			Messages:    []*message.AgentMessage{m1, a1},
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
			SessionType: "project",
			ProjectPath: root,
		}
		s.FileHistory[chatID] = fhState
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{m1, a1}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordFileHistorySnapshot(chatID, snapshot); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.Rewind(chatID, m1.ID, "code")
	if errText, ok := result["error"].(string); ok && errText != "" {
		t.Fatalf("rewind failed: %s", errText)
	}

	if got, err := os.ReadFile(filePath); err != nil || string(got) != "before\n" {
		t.Fatalf("file content after rewind = %q, %v", string(got), err)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].ID != "m1" || msgs[1].ID != "a1" {
		t.Fatalf("conversation messages after code rewind = %#v", msgIDs(msgs))
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	if fh := stateAfter.FileHistory[chatID]; fh != nil && len(fh.Snapshots) != 0 {
		t.Fatalf("expected code-only rewind to prune target snapshot, got %#v", fh.Snapshots)
	}
	if _, err := os.Stat(filehistory.ObjectPath(dataDir, chatID, objectName)); !os.IsNotExist(err) {
		t.Fatal("expected code-only rewind to garbage collect the unreferenced object")
	}

	reloaded, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	reloadedState, err := reloaded.GetState()
	if err != nil {
		t.Fatal(err)
	}
	if fh := reloadedState.FileHistory[chatID]; fh != nil && len(fh.Snapshots) != 0 {
		t.Fatalf("expected persisted file-history snapshots to be removed, got %#v", fh.Snapshots)
	}
}

func TestRewindCodeUsesRangeSnapshotsForTimelineRewind(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-range-code-rewind"
	root := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	aPath := filepath.Join(root, "a.txt")
	bPath := filepath.Join(root, "b.txt")
	cPath := filepath.Join(root, "c.txt")
	if err := os.WriteFile(aPath, []byte("A0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fhState := filehistory.NewState()
	mgr := filehistory.NewManager(fhState, dataDir, chatID)
	finalizeTurn := func(messageID string, mutate func()) *filehistory.Snapshot {
		t.Helper()
		if _, err := mgr.MakeSnapshot(messageID, root); err != nil {
			t.Fatal(err)
		}
		mutate()
		snapshot, _, err := mgr.FinalizeSnapshot(messageID)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}

	m1 := testMsg("m1", "user", "change a to A1")
	a1 := testMsg("a1", "assistant", "changed")
	m2 := testMsg("m2", "user", "create b")
	a2 := testMsg("a2", "assistant", "created")
	m3 := testMsg("m3", "user", "change a to A3")
	a3 := testMsg("a3", "assistant", "changed")
	m4 := testMsg("m4", "user", "create c")
	a4 := testMsg("a4", "assistant", "created")
	m5 := testMsg("m5", "user", "delete b")
	a5 := testMsg("a5", "assistant", "deleted")
	messages := []*message.AgentMessage{m1, a1, m2, a2, m3, a3, m4, a4, m5, a5}

	snapshots := []*filehistory.Snapshot{
		finalizeTurn(m1.ID, func() {
			if err := os.WriteFile(aPath, []byte("A1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}),
		finalizeTurn(m2.ID, func() {
			if err := os.WriteFile(bPath, []byte("B2\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}),
		finalizeTurn(m3.ID, func() {
			if err := os.WriteFile(aPath, []byte("A3\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}),
		finalizeTurn(m4.ID, func() {
			if err := os.WriteFile(cPath, []byte("C4\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}),
		finalizeTurn(m5.ID, func() {
			if err := os.Remove(bPath); err != nil {
				t.Fatal(err)
			}
		}),
	}

	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:          chatID,
			Title:       "range code rewind",
			Messages:    messages,
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
			SessionType: "project",
			ProjectPath: root,
		}
		s.FileHistory[chatID] = fhState
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, messages); err != nil {
		t.Fatal(err)
	}
	for _, snapshot := range snapshots {
		if err := store.RecordFileHistorySnapshot(chatID, snapshot); err != nil {
			t.Fatal(err)
		}
	}

	app := &App{store: store}
	result := app.Rewind(chatID, m2.ID, "code")
	if errText, ok := result["error"].(string); ok && errText != "" {
		t.Fatalf("rewind failed: %s", errText)
	}
	if got := result["restored"]; got != 1 {
		t.Fatalf("restored = %#v, want 1", got)
	}
	if got := result["deleted"]; got != 1 {
		t.Fatalf("deleted = %#v, want 1", got)
	}
	if got, err := os.ReadFile(aPath); err != nil || string(got) != "A1\n" {
		t.Fatalf("a.txt after rewind = %q, %v", string(got), err)
	}
	if _, err := os.Stat(bPath); !os.IsNotExist(err) {
		t.Fatalf("b.txt should not exist, stat err = %v", err)
	}
	if _, err := os.Stat(cPath); !os.IsNotExist(err) {
		t.Fatalf("c.txt should be removed, stat err = %v", err)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != len(messages) {
		t.Fatalf("code-only rewind should keep conversation, got %#v", msgIDs(msgs))
	}
	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	fh := stateAfter.FileHistory[chatID]
	if fh == nil || len(fh.Snapshots) != 1 || fh.Snapshots[0].MessageID != m1.ID {
		t.Fatalf("expected only pre-target snapshot to remain, got %+v", fh)
	}
}

func TestRewindCodeTreatsMissingSnapshotAsNoOp(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-code-missing-snapshot"
	m1 := testMsg("m1", "user", "hello")
	a1 := testMsg("a1", "assistant", "hi")
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Title:     "missing code snapshot",
			Messages:  []*message.AgentMessage{m1, a1},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		s.FileHistory[chatID] = filehistory.NewState()
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{m1, a1}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.Rewind(chatID, m1.ID, "code")
	if errText, ok := result["error"].(string); ok && errText != "" {
		t.Fatalf("rewind failed: %s", errText)
	}
	if got := result["restored"]; got != 0 {
		t.Fatalf("restored = %#v, want 0", got)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].ID != "m1" || msgs[1].ID != "a1" {
		t.Fatalf("conversation messages after code rewind = %#v", msgIDs(msgs))
	}
}

func TestRewindCodeWithoutFileHistoryIsNoOp(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-code-no-file-history"
	m1 := testMsg("m1", "user", "hello")
	a1 := testMsg("a1", "assistant", "hi")
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Title:     "no file history",
			Messages:  []*message.AgentMessage{m1, a1},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{m1, a1}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.Rewind(chatID, m1.ID, "code")
	if errText, ok := result["error"].(string); ok && errText != "" {
		t.Fatalf("rewind failed: %s", errText)
	}
	if got := result["restored"]; got != 0 {
		t.Fatalf("restored = %#v, want 0", got)
	}
	if got := result["deleted"]; got != 0 {
		t.Fatalf("deleted = %#v, want 0", got)
	}
}

func TestRewindCodeWithoutFileHistoryStillRequiresMessage(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-code-no-history-missing-message"
	m1 := testMsg("m1", "user", "hello")
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Title:     "no file history missing message",
			Messages:  []*message.AgentMessage{m1},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{m1}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.Rewind(chatID, "missing", "code")
	if errText, ok := result["error"].(string); !ok || errText == "" {
		t.Fatalf("expected missing message error, got %+v", result)
	}
}

func TestRewindCodeWithoutFileHistoryStillRequiresChat(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	app := &App{store: store}
	result := app.Rewind("missing-chat", "m1", "code")
	if errText, ok := result["error"].(string); !ok || errText == "" {
		t.Fatalf("expected missing chat error, got %+v", result)
	}
}

func TestGetRewindDiffStatsWithoutFileHistoryIsEmpty(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store := state.NewInMemoryStore()
	chatID := "chat-no-file-history-stats"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Messages:  []*message.AgentMessage{testMsg("m1", "user", "hello")},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.GetRewindDiffStats(chatID, "m1")
	if errText, ok := result["error"].(string); ok && errText != "" {
		t.Fatalf("expected empty stats, got error %q", errText)
	}
	if got := result["insertions"]; got != 0 {
		t.Fatalf("insertions = %#v, want 0", got)
	}
	if got := result["deletions"]; got != 0 {
		t.Fatalf("deletions = %#v, want 0", got)
	}
}

func TestRewindRejectsActiveRun(t *testing.T) {
	chatID := "chat-active-run-rewind"
	runID := "run-active-rewind"
	agent.GlobalRunRegistry.Register(&agent.ActiveRun{RunID: runID, ChatID: chatID})
	defer agent.GlobalRunRegistry.Unregister(runID)

	app := &App{}
	result := app.Rewind(chatID, "m1", "conversation")
	if errText, ok := result["error"].(string); !ok || errText == "" {
		t.Fatalf("expected active run error, got %+v", result)
	}
}

func TestRewindInvalidModeWinsBeforeActiveRun(t *testing.T) {
	chatID := "chat-active-run-invalid-rewind"
	runID := "run-active-invalid-rewind"
	agent.GlobalRunRegistry.Register(&agent.ActiveRun{RunID: runID, ChatID: chatID})
	defer agent.GlobalRunRegistry.Unregister(runID)

	app := &App{}
	result := app.Rewind(chatID, "m1", "nonsense")
	if got := result["error"]; got != "invalid rewind mode" {
		t.Fatalf("error = %#v, want invalid rewind mode", got)
	}
}

func TestRewindBothWithoutFileHistoryStillRewindsConversation(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-both-no-file-history"
	m1 := testMsg("m1", "user", "first")
	a1 := testMsg("a1", "assistant", "ok")
	m2 := testMsg("m2", "user", "undo me")
	a2 := testMsg("a2", "assistant", "done")
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Title:     "both no file history",
			Messages:  []*message.AgentMessage{m1, a1, m2, a2},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{m1, a1, m2, a2}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.Rewind(chatID, m2.ID, "both")
	if errText, ok := result["error"].(string); ok && errText != "" {
		t.Fatalf("rewind failed: %s", errText)
	}
	if got := result["conversationRewound"]; got != true {
		t.Fatalf("conversationRewound = %#v, want true", got)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].ID != "m1" || msgs[1].ID != "a1" {
		t.Fatalf("transcript messages after rewind = %#v", msgIDs(msgs))
	}
}

func TestRewindBothDoesNotRestoreCodeWhenConversationTargetIsMissing(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-missing-conversation-target"
	root := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "a.txt")
	if err := os.WriteFile(filePath, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m1 := testMsg("m1", "user", "change file")
	fhState := filehistory.NewState()
	mgr := filehistory.NewManager(fhState, dataDir, chatID)
	if _, err := mgr.MakeSnapshot(m1.ID, root); err != nil {
		t.Fatal(err)
	}
	snapshot, changed, err := mgr.TrackPath(m1.ID, root, filePath)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected file to be tracked")
	}
	if err := os.WriteFile(filePath, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:          chatID,
			Title:       "missing conversation target",
			Messages:    []*message.AgentMessage{},
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
			SessionType: "project",
			ProjectPath: root,
		}
		s.FileHistory[chatID] = fhState
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordFileHistorySnapshot(chatID, snapshot); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.Rewind(chatID, m1.ID, "both")
	if errText, ok := result["error"].(string); !ok || errText == "" {
		t.Fatalf("expected rewind error, got %+v", result)
	}
	if got, err := os.ReadFile(filePath); err != nil || string(got) != "after\n" {
		t.Fatalf("file should not be restored after preflight failure, got %q, %v", string(got), err)
	}
}

func TestRewindConversationDoesNotPersistWhenChatMissingFromState(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-transcript-only"
	m1 := testMsg("m1", "user", "first")
	a1 := testMsg("a1", "assistant", "ok")
	m2 := testMsg("m2", "user", "target")
	a2 := testMsg("a2", "assistant", "done")
	if err := store.AppendMessages(chatID, []*message.AgentMessage{m1, a1, m2, a2}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.Rewind(chatID, m2.ID, "conversation")
	if errText, ok := result["error"].(string); !ok || errText == "" {
		t.Fatalf("expected rewind error, got %+v", result)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 || msgs[0].ID != "m1" || msgs[3].ID != "a2" {
		t.Fatalf("transcript should remain unchanged after failed rewind, got %#v", msgIDs(msgs))
	}
}

func TestGetRewindDiffStatsTreatsMissingSnapshotAsEmpty(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store := state.NewInMemoryStore()
	chatID := "chat-missing-snapshot"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Messages:  []*message.AgentMessage{testMsg("m1", "user", "hello")},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		s.FileHistory[chatID] = filehistory.NewState()
		return s
	}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	result := app.GetRewindDiffStats(chatID, "m1")
	if errText, ok := result["error"].(string); ok && errText != "" {
		t.Fatalf("expected missing snapshot to be empty stats, got error %q", errText)
	}
	if got := result["insertions"]; got != 0 {
		t.Fatalf("insertions = %#v, want 0", got)
	}
	if got := result["deletions"]; got != 0 {
		t.Fatalf("deletions = %#v, want 0", got)
	}
}

func testMsg(id, typ, content string) *message.AgentMessage {
	return &message.AgentMessage{
		ID:        id,
		Type:      typ,
		Role:      typ,
		Content:   content,
		Timestamp: time.Now(),
	}
}

func msgIDs(msgs []*message.AgentMessage) []string {
	ids := make([]string, len(msgs))
	for i, msg := range msgs {
		ids[i] = msg.ID
	}
	return ids
}
