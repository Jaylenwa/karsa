package channels

import (
	"context"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/api"
)

func feedSink(events []api.StreamEvent) *FakeChannel {
	fake := NewFakeChannel("feishu")
	sink := newStreamSink(fake, Target{Channel: "feishu", ConvID: "c1"}, nil)
	ctx := context.Background()
	for _, ev := range events {
		sink.onEvent(ctx, ev)
	}
	return fake
}

func TestSink_ErrorFlushesAccumulatedPlusError(t *testing.T) {
	fake := feedSink([]api.StreamEvent{
		{Type: api.StreamEventTextDelta, Content: "partial output"},
		{Type: api.StreamEventError, Error: "boom"},
	})
	sent := fake.Sent()
	if len(sent) != 1 {
		t.Fatalf("expected 1 reply on error, got %d", len(sent))
	}
	text := sent[0].Payload.Text
	if !strings.Contains(text, "partial output") || !strings.Contains(text, "boom") {
		t.Fatalf("error reply should include partial output and error, got %q", text)
	}
}

func TestSink_AbortedFlushesNotice(t *testing.T) {
	fake := feedSink([]api.StreamEvent{
		{Type: api.StreamEventTextDelta, Content: "doing work"},
		{Type: api.StreamEventAborted},
	})
	sent := fake.Sent()
	if len(sent) != 1 {
		t.Fatalf("expected 1 reply on abort, got %d", len(sent))
	}
	if !strings.Contains(sent[0].Payload.Text, "已中止") {
		t.Fatalf("aborted reply should contain abort notice, got %q", sent[0].Payload.Text)
	}
}

func TestSink_SendsExactlyOnce(t *testing.T) {
	// A done after content, then a stray second terminal event, must not
	// produce a second outbound message.
	fake := feedSink([]api.StreamEvent{
		{Type: api.StreamEventTextDelta, Content: "hi"},
		{Type: api.StreamEventDone},
		{Type: api.StreamEventDone},
	})
	if got := len(fake.Sent()); got != 1 {
		t.Fatalf("sink must send exactly once, sent %d", got)
	}
}

func TestSink_EmptyOutputSendsNothing(t *testing.T) {
	// No text deltas, just done -> nothing to say, no spam back to the user.
	fake := feedSink([]api.StreamEvent{
		{Type: api.StreamEventDone},
	})
	if got := len(fake.Sent()); got != 0 {
		t.Fatalf("empty run should send nothing, sent %d", got)
	}
}

func TestSink_IgnoresNonTerminalNoise(t *testing.T) {
	// Tool calls / thoughts are not text and must not be relayed or counted.
	fake := feedSink([]api.StreamEvent{
		{Type: api.StreamEventThought, Content: "thinking"},
		{Type: api.StreamEventToolCall, ToolName: "Bash"},
		{Type: api.StreamEventTextDelta, Content: "answer"},
		{Type: api.StreamEventDone},
	})
	sent := fake.Sent()
	if len(sent) != 1 || sent[0].Payload.Text != "answer" {
		t.Fatalf("only the assistant text should be relayed, got %+v", sent)
	}
}
