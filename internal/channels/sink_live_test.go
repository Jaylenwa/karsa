package channels

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/api"
)

// fakeLiveChannel implements Channel + LiveChannel and records the live calls.
type fakeLiveChannel struct {
	mu      sync.Mutex
	sends   []ReplyPayload // Send + SendLive calls
	edits   []ReplyPayload // EditLive calls
	nextID  int
	editErr error // when set, EditLive fails (simulates non-card patch rejection)
}

func (f *fakeLiveChannel) ID() string { return "live" }
func (f *fakeLiveChannel) Start(ctx context.Context, sink InboundSink) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *fakeLiveChannel) Stop(ctx context.Context) error { return nil }
func (f *fakeLiveChannel) Capabilities() Capabilities     { return Capabilities{Text: true} }
func (f *fakeLiveChannel) Send(ctx context.Context, t Target, r ReplyPayload) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends = append(f.sends, r)
	return nil
}
func (f *fakeLiveChannel) SendLive(ctx context.Context, t Target, r ReplyPayload) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends = append(f.sends, r)
	f.nextID++
	return "m1", nil
}
func (f *fakeLiveChannel) EditLive(ctx context.Context, t Target, id string, r ReplyPayload) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edits = append(f.edits, r)
	return f.editErr
}

func (f *fakeLiveChannel) snapshot() (sends, edits []ReplyPayload) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ReplyPayload(nil), f.sends...), append([]ReplyPayload(nil), f.edits...)
}

func TestSink_LivePlaceholderProgressAndFinal(t *testing.T) {
	ch := &fakeLiveChannel{}
	sink := newStreamSink(ch, Target{ConvID: "c1"}, nil)
	// Deterministic clock so the progress throttle always allows the edit.
	base := time.Unix(1000, 0)
	clock := base
	sink.now = func() time.Time { return clock }

	ctx := context.Background()
	sink.start(ctx) // posts placeholder

	// A tool call advances the clock past the throttle -> one progress edit.
	clock = base.Add(2 * time.Second)
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventToolCall, ToolName: "Bash"})

	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventTextDelta, Content: "the answer"})
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventDone})

	sends, edits := ch.snapshot()
	if len(sends) != 1 || sends[0].Text != placeholderText {
		t.Fatalf("expected one placeholder send, got %+v", sends)
	}
	if len(edits) < 2 {
		t.Fatalf("expected a progress edit and a final edit, got %d: %+v", len(edits), edits)
	}
	// Progress edit mentions the running tool.
	if want := "Bash"; !strings.Contains(edits[0].Text, want) {
		t.Fatalf("progress edit should mention %q, got %q", want, edits[0].Text)
	}
	// Final edit is the assistant text.
	if got := edits[len(edits)-1].Text; got != "the answer" {
		t.Fatalf("final edit = %q, want %q", got, "the answer")
	}
}

func TestSink_LiveEmptyOutputStillClearsPlaceholder(t *testing.T) {
	ch := &fakeLiveChannel{}
	sink := newStreamSink(ch, Target{ConvID: "c1"}, nil)
	ctx := context.Background()
	sink.start(ctx)
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventDone}) // no text

	_, edits := ch.snapshot()
	if len(edits) != 1 || edits[0].Text != "(完成)" {
		t.Fatalf("empty live run should edit placeholder to a completion marker, got %+v", edits)
	}
}

func TestSink_FinalEditFailureFallsBackToSend(t *testing.T) {
	// Regression: Feishu can't patch a non-card message, so the final EditLive
	// fails. The result must still be delivered as a fresh message, not lost.
	ch := &fakeLiveChannel{editErr: errors.New("This message is NOT a card")}
	sink := newStreamSink(ch, Target{ConvID: "c1"}, nil)
	ctx := context.Background()
	sink.start(ctx) // placeholder via SendLive -> sends[0]
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventTextDelta, Content: "the result"})
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventDone})

	sends, _ := ch.snapshot()
	if len(sends) != 2 {
		t.Fatalf("expected placeholder + fallback send, got %d: %+v", len(sends), sends)
	}
	if sends[1].Text != "the result" {
		t.Fatalf("fallback message should carry the result, got %q", sends[1].Text)
	}
}

func TestSink_NonLiveStillSendsOnceOnDone(t *testing.T) {
	// A plain channel (no LiveChannel) keeps the original buffer-and-send-once
	// behavior: start() is a no-op, no edits, exactly one final Send.
	ch := NewFakeChannel("plain")
	sink := newStreamSink(ch, Target{ConvID: "c1"}, nil)
	ctx := context.Background()
	sink.start(ctx)
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventTextDelta, Content: "hi"})
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventDone})

	sent := ch.Sent()
	if len(sent) != 1 || sent[0].Payload.Text != "hi" {
		t.Fatalf("non-live channel should send exactly the final text once, got %+v", sent)
	}
}
