package channels

import (
	"context"
	"sync"
	"testing"

	"github.com/jaylen/karsa/internal/api"
)

type stubCommandHandler struct {
	mu          sync.Mutex
	reply       string
	handled     bool
	calls       int
	lastConvKey string
	lastText    string
}

func (h *stubCommandHandler) HandleCommand(ctx context.Context, convKey string, msg InboundMessage) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls++
	h.lastConvKey = convKey
	h.lastText = msg.Text
	return h.reply, h.handled
}

func (h *stubCommandHandler) callCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls
}

func runnerWithReply() *stubRunner {
	return &stubRunner{
		newChat: "chat-1",
		events:  []api.StreamEvent{{Type: api.StreamEventTextDelta, Content: "ran"}, {Type: api.StreamEventDone}},
	}
}

func TestManager_CommandHandledNotRun(t *testing.T) {
	runner := runnerWithReply()
	mgr := NewChannelManager()
	fake := NewFakeChannel("feishu")
	mgr.Register(fake)
	mgr.SetRunner(runner)
	mgr.SetStore(newFakeStore())
	cmd := &stubCommandHandler{reply: "已绑定", handled: true}
	mgr.SetCommandHandler(cmd)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = mgr.Stop(context.Background()) })
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	fake.Inject(ctx, dmMessage("/bind proj"))

	if runner.callCount() != 0 {
		t.Fatalf("a handled command must not start a run, calls=%d", runner.callCount())
	}
	if cmd.callCount() != 1 {
		t.Fatalf("command handler should be invoked once, calls=%d", cmd.callCount())
	}
	sent := fake.Sent()
	if len(sent) != 1 || sent[0].Payload.Text != "已绑定" {
		t.Fatalf("command reply should be sent, got %+v", sent)
	}
}

func TestManager_UnhandledCommandFallsThrough(t *testing.T) {
	runner := runnerWithReply()
	mgr := NewChannelManager()
	fake := NewFakeChannel("feishu")
	mgr.Register(fake)
	mgr.SetRunner(runner)
	mgr.SetStore(newFakeStore())
	mgr.SetCommandHandler(&stubCommandHandler{handled: false}) // declines

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = mgr.Stop(context.Background()) })
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	fake.Inject(ctx, dmMessage("/unknown thing"))
	mgr.DrainActorQueue()

	if runner.callCount() != 1 {
		t.Fatalf("an unhandled command should fall through to a run, calls=%d", runner.callCount())
	}
}

func TestManager_NonCommandSkipsHandler(t *testing.T) {
	runner := runnerWithReply()
	mgr := NewChannelManager()
	fake := NewFakeChannel("feishu")
	mgr.Register(fake)
	mgr.SetRunner(runner)
	mgr.SetStore(newFakeStore())
	cmd := &stubCommandHandler{reply: "x", handled: true}
	mgr.SetCommandHandler(cmd)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = mgr.Stop(context.Background()) })
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	fake.Inject(ctx, dmMessage("just a normal message"))
	mgr.DrainActorQueue()

	if cmd.callCount() != 0 {
		t.Fatalf("non-command text must not reach the command handler, calls=%d", cmd.callCount())
	}
	if runner.callCount() != 1 {
		t.Fatalf("normal message should drive a run, calls=%d", runner.callCount())
	}
}

func TestManager_CommandUnreachableForUnallowed(t *testing.T) {
	runner := runnerWithReply()
	mgr := NewChannelManager()
	fake := NewFakeChannel("feishu")
	mgr.Register(fake)
	mgr.SetRunner(runner)
	store := newFakeStore()
	store.allowAll = false // sender not allowed
	mgr.SetStore(store)
	cmd := &stubCommandHandler{reply: "x", handled: true}
	mgr.SetCommandHandler(cmd)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = mgr.Stop(context.Background()) })
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	fake.Inject(ctx, dmMessage("/bind proj"))

	if cmd.callCount() != 0 {
		t.Fatalf("commands must be unreachable for un-allowed senders, calls=%d", cmd.callCount())
	}
	if len(fake.Sent()) != 0 {
		t.Fatalf("un-allowed sender must get no reply")
	}
}
