package channels

import (
	"context"
	"sync"
	"testing"

	"github.com/jaylen/karsa/internal/api"
)

// fakeMediaChannel implements Channel + MediaChannel, recording sends + media.
type fakeMediaChannel struct {
	mu    sync.Mutex
	texts []string
	media []OutboundMedia
}

func (f *fakeMediaChannel) ID() string { return "media" }
func (f *fakeMediaChannel) Start(ctx context.Context, s InboundSink) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *fakeMediaChannel) Stop(ctx context.Context) error { return nil }
func (f *fakeMediaChannel) Capabilities() Capabilities     { return Capabilities{Text: true, Media: true} }
func (f *fakeMediaChannel) Send(ctx context.Context, t Target, r ReplyPayload) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.texts = append(f.texts, r.Text)
	return nil
}
func (f *fakeMediaChannel) SendMedia(ctx context.Context, t Target, m OutboundMedia) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.media = append(f.media, m)
	return nil
}

// stubResolver strips a fixed marker from the text and returns canned media.
type stubResolver struct {
	cleaned string
	media   []OutboundMedia
}

func (r stubResolver) ResolveOutbound(chatID, finalText string) (string, []OutboundMedia) {
	return r.cleaned, r.media
}

func TestSink_OutboundMediaSentAfterText(t *testing.T) {
	ch := &fakeMediaChannel{}
	res := stubResolver{
		cleaned: "here is the chart",
		media:   []OutboundMedia{{Name: "chart.png", MimeType: "image/png", Data: []byte{1, 2, 3}, IsImage: true}},
	}
	sink := newStreamSink(ch, Target{ConvID: "c1"}, res)
	sink.setChatID("chat-1")

	ctx := context.Background()
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventTextDelta, Content: "here is the chart ![c](chart.png)"})
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventDone})

	ch.mu.Lock()
	defer ch.mu.Unlock()
	if len(ch.texts) != 1 || ch.texts[0] != "here is the chart" {
		t.Fatalf("expected cleaned text once, got %+v", ch.texts)
	}
	if len(ch.media) != 1 || ch.media[0].Name != "chart.png" || !ch.media[0].IsImage {
		t.Fatalf("expected one image media, got %+v", ch.media)
	}
}

func TestSink_OutboundMediaSkippedWhenNoChatID(t *testing.T) {
	// Without a chat id the resolver isn't consulted (can't scope paths).
	ch := &fakeMediaChannel{}
	res := stubResolver{cleaned: "x", media: []OutboundMedia{{Name: "f"}}}
	sink := newStreamSink(ch, Target{ConvID: "c1"}, res)

	ctx := context.Background()
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventTextDelta, Content: "hello"})
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventDone})

	ch.mu.Lock()
	defer ch.mu.Unlock()
	if len(ch.media) != 0 {
		t.Fatalf("no chat id => no media resolution, got %+v", ch.media)
	}
	if len(ch.texts) != 1 || ch.texts[0] != "hello" {
		t.Fatalf("text should be the raw accumulated text, got %+v", ch.texts)
	}
}

func TestSink_NonMediaChannelIgnoresResolvedMedia(t *testing.T) {
	// A plain channel (no MediaChannel) still resolves text but can't send media.
	ch := NewFakeChannel("plain")
	res := stubResolver{cleaned: "done", media: []OutboundMedia{{Name: "f.png", IsImage: true}}}
	sink := newStreamSink(ch, Target{ConvID: "c1"}, res)
	sink.setChatID("chat-1")

	ctx := context.Background()
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventTextDelta, Content: "raw"})
	sink.onEvent(ctx, api.StreamEvent{Type: api.StreamEventDone})

	sent := ch.Sent()
	if len(sent) != 1 || sent[0].Payload.Text != "done" {
		t.Fatalf("plain channel should send cleaned text once, got %+v", sent)
	}
}
