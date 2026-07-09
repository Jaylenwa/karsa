package channels

import (
	"context"
	"testing"
)

func TestBuildFromConfig_RegistersEnabledViaFactory(t *testing.T) {
	const platform = "test-platform-enabled"
	RegisterFactory(platform, func(cfg ChannelConfig) (Channel, error) {
		return NewFakeChannel(cfg.Platform), nil
	})

	mgr := NewChannelManager()
	err := mgr.BuildFromConfig([]ChannelConfig{
		{Platform: platform, Enabled: true, Settings: map[string]string{"k": "v"}},
		{Platform: platform, Enabled: false}, // disabled -> skipped
	})
	if err != nil {
		t.Fatalf("BuildFromConfig: %v", err)
	}
	if got := mgr.channelByID(platform); got == nil {
		t.Fatalf("enabled config should have registered a channel")
	}
	if n := len(mgr.entries); n != 1 {
		t.Fatalf("disabled config should be skipped, registered %d channels", n)
	}
}

func TestBuildFromConfig_UnknownPlatformErrors(t *testing.T) {
	mgr := NewChannelManager()
	err := mgr.BuildFromConfig([]ChannelConfig{{Platform: "nope-not-registered", Enabled: true}})
	if err == nil {
		t.Fatalf("expected error for unregistered platform")
	}
	if len(mgr.entries) != 0 {
		t.Fatalf("no channel should be registered for unknown platform")
	}
}

func TestRegisterFactory_PanicsOnDuplicate(t *testing.T) {
	const platform = "test-platform-dup"
	RegisterFactory(platform, func(ChannelConfig) (Channel, error) { return nil, nil })
	defer func() {
		if recover() == nil {
			t.Fatalf("duplicate registration should panic")
		}
	}()
	RegisterFactory(platform, func(ChannelConfig) (Channel, error) { return nil, nil })
}

func TestChannelConfig_Get(t *testing.T) {
	cfg := ChannelConfig{Settings: map[string]string{"app_id": "x"}}
	if cfg.Get("app_id") != "x" {
		t.Fatalf("Get returned wrong value")
	}
	if cfg.Get("missing") != "" {
		t.Fatalf("Get of missing key should be empty")
	}
	var zero ChannelConfig // nil Settings must not panic
	if zero.Get("any") != "" {
		t.Fatalf("Get on nil Settings should be empty")
	}
}

// Ensure a built channel actually wires through Start/Stop without panicking.
func TestBuildFromConfig_BuiltChannelStartStops(t *testing.T) {
	const platform = "test-platform-lifecycle"
	RegisterFactory(platform, func(cfg ChannelConfig) (Channel, error) {
		return NewFakeChannel(cfg.Platform), nil
	})
	mgr := NewChannelManager()
	mgr.SetRunner(&stubRunner{newChat: "c"})
	if err := mgr.BuildFromConfig([]ChannelConfig{{Platform: platform, Enabled: true}}); err != nil {
		t.Fatalf("BuildFromConfig: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := mgr.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	cancel()
	if err := mgr.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}
