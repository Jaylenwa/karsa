package channels

import (
	"context"
	"sync"
)

// FakeChannel is an in-memory Channel for tests and local wiring. It records
// every reply sent to it and lets a test inject inbound messages to drive the
// router. It performs no network I/O.
type FakeChannel struct {
	id string

	mu       sync.Mutex
	sink     InboundSink
	sent     []SentReply
	reporter StatusReporter
	ready    chan struct{} // closed once Start has installed the sink
}

// SentReply records one outbound Send call.
type SentReply struct {
	Target  Target
	Payload ReplyPayload
}

// NewFakeChannel creates a FakeChannel with the given platform ID.
func NewFakeChannel(id string) *FakeChannel {
	return &FakeChannel{id: id, ready: make(chan struct{})}
}

func (f *FakeChannel) ID() string { return f.id }

// SetStatusReporter implements StatusAware so status wiring is testable.
func (f *FakeChannel) SetStatusReporter(r StatusReporter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reporter = r
}

// EmitStatus lets a test simulate a connection-state transition.
func (f *FakeChannel) EmitStatus(state, detail string) {
	f.mu.Lock()
	r := f.reporter
	f.mu.Unlock()
	if r != nil {
		r(f.id, state, detail)
	}
}

func (f *FakeChannel) Start(ctx context.Context, sink InboundSink) error {
	f.mu.Lock()
	f.sink = sink
	f.mu.Unlock()
	close(f.ready)
	f.EmitStatus(StatusConnected, "")
	<-ctx.Done()
	return ctx.Err()
}

func (f *FakeChannel) Stop(ctx context.Context) error { return nil }

func (f *FakeChannel) Send(ctx context.Context, target Target, reply ReplyPayload) error {
	f.mu.Lock()
	f.sent = append(f.sent, SentReply{Target: target, Payload: reply})
	f.mu.Unlock()
	return nil
}

func (f *FakeChannel) Capabilities() Capabilities {
	return Capabilities{Text: true}
}

// Inject drives the router with an inbound message, as if it arrived from the
// platform. It blocks until Start has installed the sink (or ctx is done), so
// callers don't race the Start goroutine.
func (f *FakeChannel) Inject(ctx context.Context, msg InboundMessage) {
	select {
	case <-f.ready:
	case <-ctx.Done():
		return
	}
	f.mu.Lock()
	sink := f.sink
	f.mu.Unlock()
	if sink != nil {
		sink(ctx, msg)
	}
}

// Sent returns a snapshot of all replies sent so far.
func (f *FakeChannel) Sent() []SentReply {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SentReply(nil), f.sent...)
}
