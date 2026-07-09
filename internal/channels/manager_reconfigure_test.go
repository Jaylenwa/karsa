package channels

import (
	"context"
	"sync"
	"testing"
	"time"
)

func init() {
	// Two factories so a Reconfigure diff test can run two independent channels.
	// Each returns a FakeChannel whose ID matches the requested platform, so the
	// manager keys entries (and tags status events) per platform.
	RegisterFactory("rcfg_a", func(cfg ChannelConfig) (Channel, error) {
		return NewFakeChannel(cfg.Platform), nil
	})
	RegisterFactory("rcfg_b", func(cfg ChannelConfig) (Channel, error) {
		return NewFakeChannel(cfg.Platform), nil
	})
}

// TestReconfigure_UnchangedChannelNotRestarted is the regression test for the
// bug where reconfiguring one IM platform (e.g. Telegram) tore down and
// restarted every other channel (e.g. WeChat). With per-channel lifecycle, a
// channel whose config is unchanged must keep running untouched across a
// Reconfigure that only changes a different channel.
func TestReconfigure_UnchangedChannelNotRestarted(t *testing.T) {
	mgr := NewChannelManager()
	mgr.SetRunner(&stubRunner{})
	mgr.SetStore(newFakeStore())

	var mu sync.Mutex
	connected := map[string]int{}
	mgr.SetStatusReporter(func(id, state, _ string) {
		if state == StatusConnected {
			mu.Lock()
			connected[id]++
			mu.Unlock()
		}
	})

	count := func(id string) int {
		mu.Lock()
		defer mu.Unlock()
		return connected[id]
	}
	waitCount := func(id string, want int) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			if count(id) >= want {
				return
			}
			select {
			case <-deadline:
				t.Fatalf("%s never reached %d connected events (got %d)", id, want, count(id))
			case <-time.After(10 * time.Millisecond):
			}
		}
	}

	ctx := context.Background()
	t.Cleanup(func() { _ = mgr.Stop(context.Background()) })

	// Bring up both channels.
	if err := mgr.Reconfigure(ctx, []ChannelConfig{
		{Platform: "rcfg_a", Enabled: true, Settings: map[string]string{"k": "1"}},
		{Platform: "rcfg_b", Enabled: true, Settings: map[string]string{"k": "1"}},
	}); err != nil {
		t.Fatalf("Reconfigure(up): %v", err)
	}
	waitCount("rcfg_a", 1)
	waitCount("rcfg_b", 1)

	// Capture A's channel instance so we can prove it is the very same one after
	// the reconfigure (i.e. it was never stopped/rebuilt).
	mgr.mu.Lock()
	chABefore := mgr.entries["rcfg_a"].ch
	mgr.mu.Unlock()

	// Reconfigure changing ONLY B's settings. A's config is identical.
	if err := mgr.Reconfigure(ctx, []ChannelConfig{
		{Platform: "rcfg_a", Enabled: true, Settings: map[string]string{"k": "1"}},
		{Platform: "rcfg_b", Enabled: true, Settings: map[string]string{"k": "2"}},
	}); err != nil {
		t.Fatalf("Reconfigure(change B): %v", err)
	}

	// B must have reconnected (a second connected event from a fresh instance).
	waitCount("rcfg_b", 2)

	// A must NOT have reconnected: still exactly one connected event, and the
	// same channel instance as before.
	if c := count("rcfg_a"); c != 1 {
		t.Fatalf("unchanged channel A was restarted: %d connected events, want 1", c)
	}
	mgr.mu.Lock()
	chAAfter := mgr.entries["rcfg_a"].ch
	mgr.mu.Unlock()
	if chABefore != chAAfter {
		t.Fatalf("unchanged channel A was rebuilt (instance changed)")
	}
}
