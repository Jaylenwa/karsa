package app

import (
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
)

func TestPersistImageSummariesUpdatesMatchingImageBlocks(t *testing.T) {
	store, err := state.NewSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-image-summary"
	msg := &message.AgentMessage{
		ID:        "m1",
		Type:      "user",
		Role:      "user",
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{
			{
				Type: string(message.ContentBlockTypeImage),
				Image: &message.ImageBlockData{
					AttachmentID: "att-new",
					Name:         "new.png",
					MimeType:     "image/png",
				},
			},
			{
				Type: string(message.ContentBlockTypeImage),
				Image: &message.ImageBlockData{
					AttachmentID: "att-existing",
					Name:         "existing.png",
					MimeType:     "image/png",
					Summary:      "keep me",
				},
			},
		},
	}
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{msg}}
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{msg}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	if err := app.persistImageSummaries(chatID, "m1", map[string]string{
		"att-new":      "new summary",
		"att-existing": "replacement should not overwrite",
	}); err != nil {
		t.Fatal(err)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	blocks := msgs[0].ContentBlocks
	if got := blocks[0].Image.Summary; got != "new summary" {
		t.Fatalf("new summary = %q, want new summary", got)
	}
	if got := blocks[1].Image.Summary; got != "keep me" {
		t.Fatalf("existing summary = %q, want keep me", got)
	}
}
