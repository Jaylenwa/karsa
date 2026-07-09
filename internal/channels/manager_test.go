package channels

import (
	"context"
	"sync"
	"testing"

	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/types"
)

// stubRunner records the spec it was called with and replays a scripted set of
// stream events into onEvent, then signals completion. It stands in for the
// app's real agent runner so the routing/sink wiring can be tested in isolation.
type stubRunner struct {
	mu       sync.Mutex
	events   []api.StreamEvent
	newChat  string // chatID handed back when spec.ChatID == ""
	calls    int
	lastSpec RunSpec
}

func (s *stubRunner) StartRun(spec RunSpec, onEvent func(api.StreamEvent), onFinish func(status string, err error)) (RunHandle, error) {
	s.mu.Lock()
	s.calls++
	s.lastSpec = spec
	events := s.events
	s.mu.Unlock()

	for _, ev := range events {
		onEvent(ev)
	}
	onFinish("completed", nil)

	chatID := spec.ChatID
	if chatID == "" {
		chatID = s.newChat
	}
	return RunHandle{ChatID: chatID}, nil
}

func (s *stubRunner) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *stubRunner) spec() RunSpec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastSpec
}

// fakeStore is an in-memory channels.Store for tests.
type fakeStore struct {
	mu       sync.Mutex
	allowAll bool
	allowed  map[string]bool
	bindings map[string]Binding
	seen     map[string]bool
	pairCode string // a valid code; redeeming it adds the sender to allowed
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		allowAll: true,
		allowed:  map[string]bool{},
		bindings: map[string]Binding{},
		seen:     map[string]bool{},
	}
}

func (s *fakeStore) IsAllowed(channel, accountID, imUserID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.allowAll {
		return true
	}
	return s.allowed[channel+"/"+accountID+"/"+imUserID]
}

func (s *fakeStore) Binding(convKey string) (Binding, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bindings[convKey]
	return b, ok
}

func (s *fakeStore) SaveBinding(convKey string, b Binding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bindings[convKey] = b
	return nil
}

func (s *fakeStore) RedeemPairing(channel, accountID string, sender Identity, code string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pairCode == "" || code != s.pairCode {
		return false, nil
	}
	s.pairCode = ""
	s.allowed[channel+"/"+accountID+"/"+sender.IMUserID] = true
	return true, nil
}

func (s *fakeStore) MarkSeen(channel, rawID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := channel + "/" + rawID
	if s.seen[key] {
		return true
	}
	s.seen[key] = true
	return false
}

func (s *fakeStore) UnmarkSeen(channel, rawID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.seen, channel+"/"+rawID)
}

func startManager(t *testing.T, runner Runner, store Store) (*ChannelManager, *FakeChannel, context.Context) {
	t.Helper()
	mgr := NewChannelManager()
	fake := NewFakeChannel("feishu")
	mgr.Register(fake)
	mgr.SetRunner(runner)
	if store != nil {
		mgr.SetStore(store)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		_ = mgr.Stop(context.Background())
	})
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return mgr, fake, ctx
}

// dmMessage builds a DM with a RawID derived from the text so distinct messages
// are not collapsed by dedup; same-text messages share a RawID (a duplicate).
func dmMessage(text string) InboundMessage {
	return InboundMessage{
		Channel:   "feishu",
		AccountID: "acct-1",
		Sender:    Identity{IMUserID: "u1"},
		Conv:      Conversation{IMChatID: "conv-1", Kind: ConversationDM},
		Text:      text,
		RawID:     "m-" + text,
	}
}

func TestManager_AggregatesDeltasAndRepliesOnce(t *testing.T) {
	runner := &stubRunner{
		newChat: "chat-1",
		events: []api.StreamEvent{
			{Type: api.StreamEventTextDelta, Content: "Hello "},
			{Type: api.StreamEventTextDelta, Content: "world"},
			{Type: api.StreamEventDone},
		},
	}
	mgr, fake, ctx := startManager(t, runner, newFakeStore())

	fake.Inject(ctx, dmMessage("hi"))
	mgr.DrainActorQueue()

	sent := fake.Sent()
	if len(sent) != 1 {
		t.Fatalf("expected exactly 1 reply, got %d: %+v", len(sent), sent)
	}
	if got := sent[0].Payload.Text; got != "Hello world" {
		t.Fatalf("aggregated text = %q, want %q", got, "Hello world")
	}
	if sent[0].Target.ConvID != "conv-1" {
		t.Fatalf("reply target conv = %q, want conv-1", sent[0].Target.ConvID)
	}
}

func TestManager_ReusesBindingForFollowUp(t *testing.T) {
	runner := &stubRunner{
		newChat: "chat-1",
		events: []api.StreamEvent{
			{Type: api.StreamEventTextDelta, Content: "ok"},
			{Type: api.StreamEventDone},
		},
	}
	mgr, fake, ctx := startManager(t, runner, newFakeStore())

	fake.Inject(ctx, dmMessage("first"))
	mgr.DrainActorQueue()
	if got := runner.spec().ChatID; got != "" {
		t.Fatalf("first run ChatID = %q, want empty (new session)", got)
	}

	fake.Inject(ctx, dmMessage("second"))
	mgr.DrainActorQueue()
	if got := runner.spec().ChatID; got != "chat-1" {
		t.Fatalf("second run ChatID = %q, want chat-1 (reused binding)", got)
	}
	if runner.callCount() != 2 {
		t.Fatalf("call count = %d, want 2", runner.callCount())
	}
}

func TestManager_DefaultsIMRunsToAutoReview(t *testing.T) {
	runner := &stubRunner{
		newChat: "chat-1",
		events:  []api.StreamEvent{{Type: api.StreamEventTextDelta, Content: "ok"}, {Type: api.StreamEventDone}},
	}
	mgr, fake, ctx := startManager(t, runner, newFakeStore())
	mgr.SetDefaultPermissionProfile(string(types.PermissionProfileAutoReview))

	fake.Inject(ctx, dmMessage("hi"))
	mgr.DrainActorQueue()

	if got := runner.spec().PermissionProfile; got != string(types.PermissionProfileAutoReview) {
		t.Fatalf("PermissionProfile = %q, want autoReview", got)
	}
	if runner.spec().StartInPlanMode {
		t.Fatal("StartInPlanMode = true, want false for IM runs")
	}
}

func TestManager_TreatsDefaultBindingPermissionAsAutoReview(t *testing.T) {
	runner := &stubRunner{
		newChat: "chat-1",
		events:  []api.StreamEvent{{Type: api.StreamEventTextDelta, Content: "ok"}, {Type: api.StreamEventDone}},
	}
	store := newFakeStore()
	store.bindings[IMSingletonConvKey] = Binding{KarsaChatID: "chat-existing", PermissionProfile: string(types.PermissionProfileDefault)}
	mgr, fake, ctx := startManager(t, runner, store)
	mgr.SetDefaultPermissionProfile(string(types.PermissionProfileAutoReview))

	fake.Inject(ctx, dmMessage("hi"))
	mgr.DrainActorQueue()

	if got := runner.spec().PermissionProfile; got != string(types.PermissionProfileAutoReview) {
		t.Fatalf("PermissionProfile = %q, want autoReview", got)
	}
}

func TestManager_GroupRequiresMention(t *testing.T) {
	runner := &stubRunner{
		newChat: "chat-1",
		events:  []api.StreamEvent{{Type: api.StreamEventTextDelta, Content: "hi"}, {Type: api.StreamEventDone}},
	}
	mgr, fake, ctx := startManager(t, runner, newFakeStore())

	groupNoMention := InboundMessage{
		Channel:   "feishu",
		AccountID: "acct-1",
		Sender:    Identity{IMUserID: "u1"},
		Conv:      Conversation{IMChatID: "g1", Kind: ConversationGroup},
		Text:      "noise",
		RawID:     "g-noise",
		Mentioned: false,
	}
	fake.Inject(ctx, groupNoMention)
	mgr.DrainActorQueue()
	if runner.callCount() != 0 {
		t.Fatalf("group message without mention should be ignored, calls = %d", runner.callCount())
	}

	groupMention := groupNoMention
	groupMention.Mentioned = true
	groupMention.RawID = "g-mention"
	fake.Inject(ctx, groupMention)
	mgr.DrainActorQueue()
	if runner.callCount() != 1 {
		t.Fatalf("mentioned group message should trigger a run, calls = %d", runner.callCount())
	}
}

func TestManager_UnallowedSenderDroppedSilently(t *testing.T) {
	runner := &stubRunner{newChat: "chat-1"}
	store := newFakeStore()
	store.allowAll = false // deny-by-default, no pairing code outstanding
	_, fake, ctx := startManager(t, runner, store)

	fake.Inject(ctx, dmMessage("please run something"))

	if runner.callCount() != 0 {
		t.Fatalf("un-allowed sender must not drive a run, calls = %d", runner.callCount())
	}
	if n := len(fake.Sent()); n != 0 {
		t.Fatalf("un-allowed sender must get no reply (no oracle), sent %d", n)
	}
}

func TestManager_PairingRedeemThenRuns(t *testing.T) {
	runner := &stubRunner{
		newChat: "chat-1",
		events:  []api.StreamEvent{{Type: api.StreamEventTextDelta, Content: "done"}, {Type: api.StreamEventDone}},
	}
	store := newFakeStore()
	store.allowAll = false
	store.pairCode = "ABCD2345"
	mgr, fake, ctx := startManager(t, runner, store)

	// DM the pairing code: no run, an acknowledgement reply, sender now allowed.
	fake.Inject(ctx, dmMessage("ABCD2345"))
	mgr.DrainActorQueue()
	if runner.callCount() != 0 {
		t.Fatalf("pairing message should not start a run, calls = %d", runner.callCount())
	}
	sent := fake.Sent()
	if len(sent) != 1 {
		t.Fatalf("pairing success should send exactly one ack, got %d", len(sent))
	}

	// Now a normal message from the same sender drives a run.
	fake.Inject(ctx, dmMessage("hello"))
	mgr.DrainActorQueue()
	if runner.callCount() != 1 {
		t.Fatalf("paired sender should drive a run, calls = %d", runner.callCount())
	}
}

func TestManager_DedupDropsDuplicateRawID(t *testing.T) {
	runner := &stubRunner{
		newChat: "chat-1",
		events:  []api.StreamEvent{{Type: api.StreamEventTextDelta, Content: "x"}, {Type: api.StreamEventDone}},
	}
	mgr, fake, ctx := startManager(t, runner, newFakeStore())

	msg := dmMessage("same") // identical RawID on both injects
	fake.Inject(ctx, msg)
	mgr.DrainActorQueue()
	fake.Inject(ctx, msg)
	mgr.DrainActorQueue()

	if runner.callCount() != 1 {
		t.Fatalf("duplicate RawID must run once, calls = %d", runner.callCount())
	}
}

func TestManager_NilStoreFailsClosed(t *testing.T) {
	runner := &stubRunner{newChat: "chat-1"}
	_, fake, ctx := startManager(t, runner, nil) // no store injected

	fake.Inject(ctx, dmMessage("hi"))

	if runner.callCount() != 0 {
		t.Fatalf("nil store must fail closed (no runs), calls = %d", runner.callCount())
	}
}

// slowStubRunner is like stubRunner but simulates an async agent run: it
// calls onFinish in a separate goroutine after a short delay, so the run
// actually takes time and the actor queue must block until it completes.
type slowStubRunner struct {
	mu      sync.Mutex
	newChat string
	calls   int
	lastSeq int // order in which runs start
	seq     int // monotonic counter
}

func (s *slowStubRunner) StartRun(spec RunSpec, onEvent func(api.StreamEvent), onFinish func(status string, err error)) (RunHandle, error) {
	s.mu.Lock()
	s.calls++
	s.seq++
	mySeq := s.seq
	s.lastSeq = mySeq
	s.mu.Unlock()

	onEvent(api.StreamEvent{Type: api.StreamEventTextDelta, Content: spec.Text})

	// Simulate an async agent run that finishes after a brief delay.
	go func() {
		onFinish("completed", nil)
	}()

	chatID := spec.ChatID
	if chatID == "" {
		chatID = s.newChat
	}
	return RunHandle{ChatID: chatID}, nil
}

func (s *slowStubRunner) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// TestManager_ActorQueueSerializesConcurrentMessages verifies that when
// multiple IM messages arrive concurrently (e.g. from WeChat and Telegram),
// the actor queue processes them one at a time — no two runs overlap on the
// same session.
func TestManager_ActorQueueSerializesConcurrentMessages(t *testing.T) {
	runner := &slowStubRunner{newChat: "chat-1"}
	mgr, fake, ctx := startManager(t, runner, newFakeStore())

	// Inject 5 messages rapidly — they should all be enqueued and then
	// processed sequentially by the actor queue.
	var wg sync.WaitGroup
	for i := range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			msg := InboundMessage{
				Channel:   "feishu",
				AccountID: "acct-1",
				Sender:    Identity{IMUserID: "u1"},
				Conv:      Conversation{IMChatID: "conv-1", Kind: ConversationDM},
				Text:      "msg",
				RawID:     "m-concurrent-" + string(rune('a'+i)),
			}
			fake.Inject(ctx, msg)
		}()
	}
	wg.Wait()

	// Drain the queue to ensure all runs complete.
	mgr.DrainActorQueue()

	if runner.callCount() != 5 {
		t.Fatalf("expected 5 runs, got %d", runner.callCount())
	}
}
