package app

import (
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/types"
)

func TestDeleteChatClearsInMemoryFileHistory(t *testing.T) {
	dataDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-delete-file-history"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		now := time.Now()
		s.Chats[chatID] = &state.Chat{
			ID:          chatID,
			Messages:    []*message.AgentMessage{},
			CreatedAt:   now,
			UpdatedAt:   now,
			SessionType: string(types.SessionTypeChat),
		}
		s.FileHistory[chatID] = filehistory.NewState()
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{testMsg("m1", "user", "hello")}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	if _, err := app.DeleteChat(chatID); err != nil {
		t.Fatal(err)
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := stateAfter.FileHistory[chatID]; ok {
		t.Fatalf("file history for deleted chat %q was not cleared", chatID)
	}
}

func TestDeleteProjectClearsInMemoryFileHistoryForDeletedSessions(t *testing.T) {
	dataDir := t.TempDir()
	projectDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	project, err := store.ProjectsManager().CreateProject("Project", projectDir)
	if err != nil {
		t.Fatal(err)
	}
	chatIDs := []string{"project-chat-1", "project-chat-2"}
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		now := time.Now()
		for _, chatID := range chatIDs {
			s.Chats[chatID] = &state.Chat{
				ID:          chatID,
				Messages:    []*message.AgentMessage{},
				CreatedAt:   now,
				UpdatedAt:   now,
				SessionType: string(types.SessionTypeProject),
				ProjectID:   project.ID,
				ProjectPath: project.Path,
			}
			s.FileHistory[chatID] = filehistory.NewState()
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}
	for _, chatID := range chatIDs {
		if err := store.AppendMessages(chatID, []*message.AgentMessage{testMsg(chatID+"-m1", "user", "hello")}); err != nil {
			t.Fatal(err)
		}
	}

	app := &App{store: store}
	if _, err := app.DeleteProject(project.ID); err != nil {
		t.Fatal(err)
	}

	stateAfter, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	for _, chatID := range chatIDs {
		if _, ok := stateAfter.FileHistory[chatID]; ok {
			t.Fatalf("file history for deleted project session %q was not cleared", chatID)
		}
	}
}
