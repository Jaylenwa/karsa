package telegram

import (
	"testing"

	"github.com/jaylen/karsa/internal/channels"
)

func TestNormalizeStartText(t *testing.T) {
	tests := map[string]string{
		"/start ABCD2345":       "ABCD2345",
		"/start@karsa_bot CODE": "CODE",
		"ordinary text":         "ordinary text",
	}
	for in, want := range tests {
		if got := normalizeStartText(in); got != want {
			t.Fatalf("normalizeStartText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestToInboundPrivateStart(t *testing.T) {
	ch := &Channel{botID: "bot-1", username: "karsa_bot"}
	msg, ok := ch.toInbound(update{
		UpdateID: 10,
		Message: &message{
			MessageID: 20,
			From:      &User{ID: 42, FirstName: "Ada", Username: "ada"},
			Chat:      chat{ID: 42, Type: "private"},
			Text:      "/start ABCD2345",
		},
	})
	if !ok {
		t.Fatal("toInbound returned ok=false")
	}
	if msg.Channel != Platform || msg.AccountID != "bot-1" || msg.Sender.IMUserID != "42" {
		t.Fatalf("unexpected identity: %+v", msg)
	}
	if msg.Conv.IMChatID != "42" || msg.Conv.Kind != channels.ConversationDM {
		t.Fatalf("unexpected conversation: %+v", msg.Conv)
	}
	if msg.Text != "ABCD2345" {
		t.Fatalf("msg.Text = %q, want pairing code", msg.Text)
	}
	if !msg.Mentioned {
		t.Fatalf("private message should be treated as mentioned")
	}
}

func TestToInboundPrivatePhotoWithoutText(t *testing.T) {
	ch := &Channel{botID: "bot-1", username: "karsa_bot"}
	msg, ok := ch.toInbound(update{
		UpdateID: 11,
		Message: &message{
			MessageID: 21,
			From:      &User{ID: 42, FirstName: "Ada", Username: "ada"},
			Chat:      chat{ID: 42, Type: "private"},
			Photo: []photoSize{
				{FileID: "small", Width: 90, Height: 90, FileSize: 1000},
				{FileID: "large", Width: 1280, Height: 720, FileSize: 500000},
			},
		},
	})
	if !ok {
		t.Fatal("photo-only message should be accepted")
	}
	if msg.Text != "" {
		t.Fatalf("msg.Text = %q, want empty text for photo-only message", msg.Text)
	}
	if !msg.Mentioned {
		t.Fatalf("private photo message should be treated as mentioned")
	}
}

func TestLargestPhoto(t *testing.T) {
	got, ok := largestPhoto([]photoSize{
		{FileID: "small", Width: 100, Height: 100, FileSize: 1000},
		{FileID: "wide", Width: 500, Height: 100, FileSize: 2000},
		{FileID: "large", Width: 300, Height: 300, FileSize: 1500},
	})
	if !ok {
		t.Fatal("largestPhoto returned ok=false")
	}
	if got.FileID != "large" {
		t.Fatalf("largestPhoto picked %q, want large", got.FileID)
	}
}

func TestTelegramFileURL(t *testing.T) {
	got := telegramFileURL("https://api.telegram.org/", "123:abc", "/photos/file.jpg")
	want := "https://api.telegram.org/file/bot123:abc/photos/file.jpg"
	if got != want {
		t.Fatalf("telegramFileURL = %q, want %q", got, want)
	}
}
