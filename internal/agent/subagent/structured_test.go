package subagent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStructuredTypeDiscriminator(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want StructuredType
	}{
		{"empty", "", StructuredTypeNote},
		{"no type", `{"foo":"bar"}`, StructuredTypeNote},
		{"unparseable", `not json`, StructuredTypeNote},
		{"note", `{"type":"note"}`, StructuredTypeNote},
		{"shutdown", `{"type":"shutdown","reason":"done"}`, StructuredTypeShutdown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := structuredType(json.RawMessage(c.raw)); got != c.want {
				t.Errorf("structuredType(%q) = %q, want %q", c.raw, got, c.want)
			}
		})
	}

	if got := structuredReason(json.RawMessage(`{"type":"shutdown","reason":"wrap up"}`)); got != "wrap up" {
		t.Errorf("structuredReason = %q, want %q", got, "wrap up")
	}
}

func TestMailboxMessageTextShutdownGuidance(t *testing.T) {
	m := &Message{
		Kind:       MessageKindStructured,
		Structured: json.RawMessage(`{"type":"shutdown","reason":"budget exceeded"}`),
		Text:       "please hurry",
	}
	got := mailboxMessageText(m)
	if strings.Contains(got, "{") {
		t.Errorf("shutdown text leaked raw JSON: %q", got)
	}
	for _, want := range []string{"shutdown request", "budget exceeded", "please hurry"} {
		if !strings.Contains(got, want) {
			t.Errorf("shutdown guidance missing %q in: %q", want, got)
		}
	}
	if !isShutdownMessage(m) {
		t.Error("isShutdownMessage = false, want true")
	}

	// A plain structured note is surfaced verbatim, not as shutdown guidance.
	note := &Message{Kind: MessageKindStructured, Structured: json.RawMessage(`{"type":"note","k":1}`)}
	if isShutdownMessage(note) {
		t.Error("note classified as shutdown")
	}
	if got := mailboxMessageText(note); got != `{"type":"note","k":1}` {
		t.Errorf("note text = %q, want raw JSON", got)
	}
}
