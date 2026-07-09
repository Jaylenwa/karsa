package channels

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"sync"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/api"
)

// ChannelManager owns the set of registered channels and routes their inbound
// messages through the security gate to the injected Runner, fanning each run's
// output back to the origin conversation via a streamSink.
//
// Inbound messages are serialized per-session through a SessionActorQueue so
// that concurrent messages (e.g. from WeChat and Telegram simultaneously) are
// processed one at a time in FIFO order, preventing races on the shared
// session state.
type ChannelManager struct {
	mu       sync.Mutex
	entries  map[string]*channelEntry // keyed by ch.ID() (== platform)
	runner   Runner
	store    Store
	commands CommandHandler
	outbound OutboundResolver
	actorQ   *SessionActorQueue

	// defaultPermissionProfile is applied to IM-driven runs when a binding does
	// not pin one. It should be an unattended profile (autoReview) so IM runs do
	// not block on desktop approval prompts.
	defaultPermissionProfile string

	// statusReporter, if set, receives connection-state transitions for any
	// channel that implements StatusAware.
	statusReporter StatusReporter
	queueReporter  QueueReporter

	// reconfigMu serializes the stop→rebuild→start lifecycle so a hot
	// Reconfigure never interleaves with another Reconfigure or with Stop. It is
	// distinct from mu (which guards field access) and is always held for the
	// full duration of a lifecycle transition.
	reconfigMu sync.Mutex

	// baseCtx is the long-lived parent context for all channels, established on
	// the first Start/Reconfigure and cancelled only by Stop. Each channel
	// derives its own child context from it (see channelEntry.cancel), so a hot
	// Reconfigure can stop one channel without disturbing the others.
	baseCtx    context.Context
	baseCancel context.CancelFunc
}

// channelEntry tracks one channel's independent lifecycle so that channels can
// be started/stopped individually (a single platform's reconfigure must not
// tear down the others).
type channelEntry struct {
	ch     Channel
	cfg    ChannelConfig      // config it was built from (zero value if Register'd directly)
	cancel context.CancelFunc // this channel's own cancel; nil until started
	done   chan struct{}      // closed when its Start goroutine returns
}

// NewChannelManager creates an empty manager.
func NewChannelManager() *ChannelManager {
	return &ChannelManager{
		entries: map[string]*channelEntry{},
		actorQ:  NewSessionActorQueue(),
	}
}

// SetRunner injects the agent runner. Must be called before Start.
func (m *ChannelManager) SetRunner(r Runner) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runner = r
}

// SetStore injects the security/persistence backend. Must be called before
// Start; without it the manager fails closed (processes nothing).
func (m *ChannelManager) SetStore(s Store) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store = s
}

// SetCommandHandler injects the slash-command handler. Optional; without it
// "/"-prefixed messages are treated as ordinary input.
func (m *ChannelManager) SetCommandHandler(h CommandHandler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.commands = h
}

// SetOutboundResolver injects the resolver that turns agent-referenced local
// files into outbound media. Optional; without it, runs reply with text only.
func (m *ChannelManager) SetOutboundResolver(r OutboundResolver) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.outbound = r
}

// SetDefaultPermissionProfile sets the permission profile for IM-driven runs.
func (m *ChannelManager) SetDefaultPermissionProfile(profile string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.defaultPermissionProfile = profile
}

// SetStatusReporter injects a connection-status sink. Channels implementing
// StatusAware will be wired to it (tagged with their channel ID) at Start.
func (m *ChannelManager) SetStatusReporter(r StatusReporter) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.statusReporter = r
}

// SetQueueReporter injects an observer for IM actor-queue transitions.
func (m *ChannelManager) SetQueueReporter(r QueueReporter) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queueReporter = r
}

// Register adds a channel. Must be called before Start.
func (m *ChannelManager) Register(ch Channel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[ch.ID()] = &channelEntry{ch: ch}
}

// BuildFromConfig constructs and registers a channel for every enabled config
// via the platform factory registry, so the manager stays oblivious to concrete
// platforms. Disabled configs are skipped (deny-by-default: an empty/absent
// config means no channel). Errors building individual channels are joined and
// returned but do not prevent other channels from being registered.
func (m *ChannelManager) BuildFromConfig(cfgs []ChannelConfig) error {
	var errs []error
	for _, cfg := range cfgs {
		if !cfg.Enabled {
			continue
		}
		ch, err := buildChannel(cfg)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		m.mu.Lock()
		m.entries[ch.ID()] = &channelEntry{ch: ch, cfg: cfg}
		m.mu.Unlock()
		slog.Info("registered IM channel", "platform", cfg.Platform)
	}
	return errors.Join(errs...)
}

// ensureBaseCtx establishes the long-lived parent context once, the first time
// the manager is started (via Start or a Reconfigure that runs before Start).
// Caller must hold reconfigMu so two transitions cannot race to create it.
func (m *ChannelManager) ensureBaseCtx(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.baseCtx == nil {
		m.baseCtx, m.baseCancel = context.WithCancel(ctx)
	}
}

// startEntry launches one channel's Start goroutine on its own child context,
// recording the cancel/done handles so it can later be stopped independently.
// Caller must hold m.mu (this only kicks off a goroutine; it does not block).
func (m *ChannelManager) startEntry(e *channelEntry) {
	cctx, ccancel := context.WithCancel(m.baseCtx)
	e.cancel = ccancel
	e.done = make(chan struct{})
	reporter := m.statusReporter
	ch := e.ch

	// Auto-inject the status reporter (tagged with the channel ID) into any
	// channel that opts into reporting, before Start so its connection callbacks
	// can fire. Done here — not at Register — so channels created by a hot
	// Reconfigure are wired too.
	if reporter != nil {
		if sa, ok := ch.(StatusAware); ok {
			id := ch.ID()
			sa.SetStatusReporter(func(_ /*channelID overridden*/ string, state, detail string) {
				reporter(id, state, detail)
			})
		}
	}

	done := e.done
	go func() {
		defer close(done)
		if err := ch.Start(cctx, m.handleInbound); err != nil && cctx.Err() == nil {
			slog.Warn("channel start returned error", "channel", ch.ID(), "err", err)
			if reporter != nil {
				reporter(ch.ID(), StatusError, err.Error())
			}
		}
	}()
}

// stopEntry cancels one channel and waits for its Start goroutine to drain.
// Caller must NOT hold m.mu: the Start goroutine may call handleInbound (which
// takes m.mu), so waiting on done while holding m.mu would deadlock.
func (m *ChannelManager) stopEntry(ctx context.Context, e *channelEntry) {
	if e.cancel != nil {
		e.cancel()
	}
	if err := e.ch.Stop(ctx); err != nil {
		slog.Warn("channel stop returned error", "channel", e.ch.ID(), "err", err)
	}
	if e.done != nil {
		<-e.done
	}
}

// Start launches every registered-but-not-yet-started channel, each delivering
// inbound messages to the shared router. It returns once all channels have been
// launched; the channels keep running until Stop or ctx cancellation.
func (m *ChannelManager) Start(ctx context.Context) error {
	m.reconfigMu.Lock()
	defer m.reconfigMu.Unlock()
	m.ensureBaseCtx(ctx)

	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.entries {
		if e.cancel == nil {
			m.startEntry(e)
		}
	}
	return nil
}

// Stop cancels all channels and waits for them to drain. It serializes against
// Reconfigure via reconfigMu so a shutdown can't interleave with a hot reload.
func (m *ChannelManager) Stop(ctx context.Context) error {
	m.reconfigMu.Lock()
	defer m.reconfigMu.Unlock()

	m.mu.Lock()
	if m.baseCancel != nil {
		m.baseCancel()
	}
	entries := make([]*channelEntry, 0, len(m.entries))
	for _, e := range m.entries {
		entries = append(entries, e)
	}
	m.entries = map[string]*channelEntry{}
	m.baseCtx = nil
	m.baseCancel = nil
	m.mu.Unlock()

	for _, e := range entries {
		m.stopEntry(ctx, e)
	}
	return nil
}

// Reconfigure hot-swaps the running channel set without restarting the app. It
// diffs the desired config against the running channels and only touches the
// ones that changed: a channel whose config is unchanged keeps running
// untouched, so reconfiguring one platform never reconnects the others. The
// whole transition holds reconfigMu so concurrent Reconfigure/Stop calls are
// serialized.
//
// Note: each successful (re)start leaves one parked larkws goroutine behind (the
// SDK's Start ends in select{}); it is reclaimed at process exit. This is
// acceptable for an interactive desktop app where reconfiguration is rare.
func (m *ChannelManager) Reconfigure(ctx context.Context, cfgs []ChannelConfig) error {
	m.reconfigMu.Lock()
	defer m.reconfigMu.Unlock()
	m.ensureBaseCtx(ctx)

	desired := map[string]ChannelConfig{}
	for _, cfg := range cfgs {
		if cfg.Enabled {
			desired[cfg.Platform] = cfg
		}
	}

	// Phase 1: collect channels to stop (removed, or config changed) and remove
	// them from the map under the lock; stop them outside the lock (stopEntry
	// waits on the Start goroutine, which itself takes m.mu).
	m.mu.Lock()
	var toStop []*channelEntry
	for id, e := range m.entries {
		d, ok := desired[id]
		if !ok || !reflect.DeepEqual(e.cfg, d) {
			toStop = append(toStop, e)
			delete(m.entries, id)
		}
	}
	m.mu.Unlock()

	for _, e := range toStop {
		m.stopEntry(ctx, e)
	}

	// Phase 2: build and start channels that are newly desired (or were just
	// stopped because their config changed). Unchanged channels are still in the
	// map and are left running.
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, d := range desired {
		if _, ok := m.entries[id]; ok {
			continue
		}
		ch, err := buildChannel(d)
		if err != nil {
			slog.Warn("reconfigure: failed to build channel", "platform", id, "err", err)
			continue
		}
		e := &channelEntry{ch: ch, cfg: d}
		m.entries[id] = e
		m.startEntry(e)
		slog.Info("reconfigured IM channel", "platform", id)
	}
	return nil
}

// handleInbound is the InboundSink shared by all channels. The ordering of the
// gates is security-critical (IM runs execute remotely without a human at the
// desktop): the allowlist gate runs before any dedup/run state is touched, so an
// un-allowed sender can never drive state, and pairing/allowlist failures are
// silent (no brute-force oracle).
//
// After the security gates pass, the actual agent run is dispatched through the
// per-session actor queue so that concurrent messages (e.g. from WeChat and
// Telegram at the same time) are processed one at a time in FIFO order.
func (m *ChannelManager) handleInbound(ctx context.Context, msg InboundMessage) {
	m.mu.Lock()
	runner := m.runner
	store := m.store
	commands := m.commands
	outbound := m.outbound
	queueReporter := m.queueReporter
	ch := m.channelByID(msg.Channel)
	profile := m.defaultPermissionProfile
	m.mu.Unlock()

	if runner == nil || ch == nil {
		slog.Warn("dropping inbound message: no runner or channel", "channel", msg.Channel)
		return
	}

	target := Target{
		Channel:   msg.Channel,
		AccountID: msg.AccountID,
		ConvID:    msg.Conv.IMChatID,
	}

	// (1) Cheap, stateless group gate: groups require an explicit @-mention.
	if msg.Conv.Kind == ConversationGroup && !msg.Mentioned {
		return
	}

	// (2) Fail closed: no store => deny everything. Never default-open, because
	// the allowlist is the only thing gating unattended remote execution.
	if store == nil {
		slog.Error("dropping inbound message: no IM store injected (fail-closed)", "channel", msg.Channel)
		return
	}

	// (3) Allowlist gate. An un-allowed sender does not touch dedup/run state.
	if !store.IsAllowed(msg.Channel, msg.AccountID, msg.Sender.IMUserID) {
		// A DM from an un-allowed sender may be a pairing-code redemption. On
		// success acknowledge; on failure stay silent. Either way, stop here.
		if msg.Conv.Kind == ConversationDM {
			if ok, err := store.RedeemPairing(msg.Channel, msg.AccountID, msg.Sender, msg.Text); err != nil {
				slog.Warn("pairing redemption error", "channel", msg.Channel, "err", err)
			} else if ok {
				_ = ch.Send(ctx, target, ReplyPayload{Text: "✅ Karsa已配对，现在可以直接对话了"})
			}
		}
		return
	}

	// (4) Dedup: claim the message before starting a run so a redelivery can't
	// double-execute. Released below if the run fails to start.
	if store.MarkSeen(msg.Channel, msg.RawID) {
		return
	}

	// All IM input — every platform, every source conversation (DM or group) —
	// funnels into a single karsa conversation, so the binding lookup uses one
	// fixed key. The reply target stays per-message (see `target` above), so
	// replies still go back to whoever sent each message.
	key := IMSingletonConvKey

	// (5) Commands: a "/"-prefixed message from an allowed sender is handled by
	// the injected command handler (e.g. /bind) instead of starting a run.
	// Commands run immediately outside the actor queue since they are quick and
	// do not start agent runs.
	if commands != nil && looksLikeCommand(msg.Text) {
		if reply, handled := commands.HandleCommand(ctx, key, msg); handled {
			if reply != "" {
				_ = ch.Send(ctx, target, ReplyPayload{Text: reply})
			}
			return
		}
	}

	// (6) Serialize the agent run through the per-session actor queue so that
	// concurrent IM messages are processed one at a time. The queue task blocks
	// until the run completes, so the next queued message only starts a run
	// after the previous one finishes — no concurrent runs on the same session.
	queueID := uuid.NewString()
	if queueReporter != nil {
		queueReporter(QueueEvent{
			Type:        QueueEventQueued,
			ID:          queueID,
			Text:        msg.Text,
			Channel:     msg.Channel,
			AccountID:   msg.AccountID,
			Sender:      msg.Sender,
			Conv:        msg.Conv,
			Attachments: msg.Attachments,
		})
	}
	m.actorQ.Enqueue(key, func() error {
		m.executeRun(msg, ch, runner, store, outbound, profile, key, target, func() {
			if queueReporter != nil {
				queueReporter(QueueEvent{
					Type: QueueEventDequeued,
					ID:   queueID,
				})
			}
		})
		return nil
	})
}

// executeRun starts an agent run and blocks until it completes. It is called
// from the actor queue so that concurrent messages never produce concurrent
// runs on the same session.
func (m *ChannelManager) executeRun(
	msg InboundMessage,
	ch Channel,
	runner Runner,
	store Store,
	outbound OutboundResolver,
	profile string,
	key string,
	target Target,
	onStarted func(),
) {
	binding, _ := store.Binding(key)
	if binding.PermissionProfile != "" && binding.PermissionProfile != "default" {
		profile = binding.PermissionProfile
	}

	sink := newStreamSink(ch, target, outbound)
	// Use the manager's long-lived context instead of the event callback's
	// short-lived eventCtx. The eventCtx may be cancelled before the agent
	// run finishes, causing the final Send to fail with a cancelled context.
	longCtx := m.longLivedCtx()
	// Post the "working…" placeholder up front (no-op on non-live channels).
	sink.start(longCtx)

	runDone := make(chan struct{})
	handle, err := runner.StartRun(
		RunSpec{
			Text:              msg.Text,
			ChatID:            binding.KarsaChatID,
			ProjectID:         binding.ProjectID,
			ProjectPath:       binding.ProjectPath,
			PermissionProfile: profile,
			StartInPlanMode:   false,
			Attachments:       msg.Attachments,
		},
		func(ev api.StreamEvent) { sink.onEvent(longCtx, ev) },
		func(status string, err error) {
			if err != nil {
				slog.Warn("IM run finished with error", "status", status, "err", err)
			}
			close(runDone)
		},
	)
	if err != nil {
		// Run never started: release the dedup claim so a retry is processed.
		store.UnmarkSeen(msg.Channel, msg.RawID)
		slog.Warn("failed to start IM run", "channel", msg.Channel, "err", err)
		if onStarted != nil {
			onStarted()
		}
		return
	}
	if onStarted != nil {
		onStarted()
	}

	// Give the sink the resolved chat id so outbound media can scope file paths
	// to this session's working directory.
	sink.setChatID(handle.ChatID)

	// Persist/refresh the binding so follow-up messages continue the same chat.
	if handle.ChatID != "" && handle.ChatID != binding.KarsaChatID {
		updated := binding
		updated.KarsaChatID = handle.ChatID
		if updated.WorkspaceMode == "" {
			updated.WorkspaceMode = "sandbox"
		}
		if updated.PermissionProfile == "" || updated.PermissionProfile == "default" {
			updated.PermissionProfile = profile
		}
		if err := store.SaveBinding(key, updated); err != nil {
			slog.Warn("failed to persist IM binding", "channel", msg.Channel, "err", err)
		}
	}

	// Block until the run completes. This ensures the next queued message does
	// not start a new run while this one is still in progress, preventing
	// concurrent runs from racing on the same session's state.
	<-runDone
}

// longLivedCtx returns the manager's long-lived context that lives until Stop
// is called. It is safe to use for operations that outlive a single event
// callback (e.g. sending a reply after an agent run finishes).
func (m *ChannelManager) longLivedCtx() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.baseCtx
}

// DrainActorQueue blocks until all currently-enqueued actor-queue tasks for
// the singleton IM session have completed. It is intended for tests that need
// to wait for async inbound processing to settle before making assertions.
func (m *ChannelManager) DrainActorQueue() {
	m.actorQ.Drain(IMSingletonConvKey)
}

// channelByID returns the registered channel with the given ID, or nil. Caller
// must hold m.mu.
func (m *ChannelManager) channelByID(id string) Channel {
	if e, ok := m.entries[id]; ok {
		return e.ch
	}
	return nil
}

// IMSingletonConvKey is the single binding key all IM input funnels into, so
// every platform and source conversation continues the same karsa chat. The app
// references it too (to expose that one chat to the desktop UI).
const IMSingletonConvKey = "im:singleton"
