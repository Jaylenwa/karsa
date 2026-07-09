package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
)

func TestEngineFinalizesFileHistoryWithWorkspaceScan(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(workspace, "generated.txt")
	if err := os.WriteFile(file, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store := state.NewInMemoryStore()
	chatID := "chat-workspace-scan"
	messageID := "msg-workspace-scan"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:          chatID,
			Messages:    []*message.AgentMessage{},
			CreatedAt:   time.Now(),
			UpdatedAt:   time.Now(),
			ProjectPath: workspace,
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	engine := &Engine{store: store}
	if ok := engine.makeFileHistorySnapshot(chatID, messageID, workspace); !ok {
		t.Fatal("expected snapshot to be created")
	}

	if err := os.WriteFile(file, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	engine.finalizeFileHistorySnapshot(chatID, messageID)

	s, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	snap := s.FileHistory[chatID].SnapshotByMessageID(messageID)
	if snap == nil {
		t.Fatal("snapshot missing")
	}
	if _, ok := snap.Files["generated.txt"]; !ok {
		t.Fatalf("generated.txt was not finalized into snapshot: %+v", snap.Files)
	}
	if _, ok := snap.Files["new.txt"]; !ok {
		t.Fatalf("new.txt was not finalized into snapshot: %+v", snap.Files)
	}

	mgr := filehistory.NewManager(s.FileHistory[chatID], config.GetDataDir(), chatID)
	result, err := mgr.Rewind(messageID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 1 || result.Deleted != 1 {
		t.Fatalf("restore result = %+v", result)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "before\n" {
		t.Fatalf("generated.txt after rewind = %q, %v", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("new.txt should be removed, stat err = %v", err)
	}
}
