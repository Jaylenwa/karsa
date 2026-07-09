package app

import (
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/types"
)

func TestPersistSessionRequestOverridesWritesPermissionProfile(t *testing.T) {
	dataDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	const chatID = "chat-1"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		now := time.Now()
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Messages:  []*message.AgentMessage{},
			CreatedAt: now,
			UpdatedAt: now,
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	if err := persistSessionRequestOverrides(store, chatID, "", string(types.PermissionProfileFullAccess)); err != nil {
		t.Fatal(err)
	}

	rules := store.GetSessionRules(chatID)
	if rules == nil {
		t.Fatal("session rules were not persisted")
	}
	if rules.PermissionProfile != string(types.PermissionProfileFullAccess) {
		t.Fatalf("PermissionProfile = %q, want %q", rules.PermissionProfile, types.PermissionProfileFullAccess)
	}
}

func TestNewSessionRulesCarriesRequestedPermissionProfile(t *testing.T) {
	rules := newSessionRules(
		"chat-1",
		string(types.SessionTypeChat),
		"",
		"/tmp/sandbox",
		"openai/gpt-5",
		string(types.PermissionProfileFullAccess),
	)

	if rules.PermissionProfile != string(types.PermissionProfileFullAccess) {
		t.Fatalf("PermissionProfile = %q, want %q", rules.PermissionProfile, types.PermissionProfileFullAccess)
	}
}

func TestNormalizeRequestedPermissionProfileRejectsInvalidValues(t *testing.T) {
	if got, ok := normalizeRequestedPermissionProfile("fullAccess"); !ok || got != string(types.PermissionProfileFullAccess) {
		t.Fatalf("normalize fullAccess = %q, %v", got, ok)
	}
	if got, ok := normalizeRequestedPermissionProfile(""); !ok || got != "" {
		t.Fatalf("normalize empty = %q, %v", got, ok)
	}
	if got, ok := normalizeRequestedPermissionProfile("root"); ok || got != "" {
		t.Fatalf("normalize invalid = %q, %v", got, ok)
	}
}
