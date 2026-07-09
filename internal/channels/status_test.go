package channels

import (
	"context"
	"testing"
	"time"
)

func init() {
	// A factory so Reconfigure/BuildFromConfig can construct a channel in tests.
	RegisterFactory("faketest", func(cfg ChannelConfig) (Channel, error) {
		return NewFakeChannel("faketest"), nil
	})
}

func TestManager_StatusReporterTagsChannelID(t *testing.T) {
	mgr := NewChannelManager()
	mgr.Register(NewFakeChannel("feishu"))
	mgr.SetRunner(&stubRunner{})
	mgr.SetStore(newFakeStore())

	states := make(chan string, 8)
	mgr.SetStatusReporter(func(id, state, detail string) {
		if id == "feishu" {
			select {
			case states <- state:
			default:
			}
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = mgr.Stop(context.Background()) })
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	select {
	case s := <-states:
		if s != StatusConnected {
			t.Fatalf("first status = %q, want %q", s, StatusConnected)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no status event observed (reporter not injected into channel)")
	}
}

func TestManager_ReconfigureSwapsChannels(t *testing.T) {
	mgr := NewChannelManager()
	mgr.SetRunner(&stubRunner{})
	mgr.SetStore(newFakeStore())

	states := make(chan string, 8)
	mgr.SetStatusReporter(func(id, state, detail string) {
		if id == "faketest" {
			select {
			case states <- state:
			default:
			}
		}
	})

	ctx := context.Background()
	t.Cleanup(func() { _ = mgr.Stop(context.Background()) })

	// Hot-start one channel via config (no app restart).
	if err := mgr.Reconfigure(ctx, []ChannelConfig{{Platform: "faketest", Enabled: true}}); err != nil {
		t.Fatalf("Reconfigure(add): %v", err)
	}
	select {
	case s := <-states:
		if s != StatusConnected {
			t.Fatalf("status after add = %q, want connected", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reconfigured channel never reported connected")
	}

	// Reconfigure to empty: stops the channel set without deadlocking on the
	// shared WaitGroup / reconfigMu.
	if err := mgr.Reconfigure(ctx, nil); err != nil {
		t.Fatalf("Reconfigure(empty): %v", err)
	}
}
