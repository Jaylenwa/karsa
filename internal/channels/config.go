package channels

import (
	"fmt"
	"sort"
	"sync"
)

// ChannelConfig is a platform-neutral channel configuration. Anything specific
// to a platform lives in Settings (feishu: "app_id"/"app_secret"; telegram:
// "bot_token"; ...), so adding a new platform never changes this type or the
// manager — only a new Channel implementation and its factory registration.
type ChannelConfig struct {
	Platform string            // factory key, e.g. "feishu"
	Enabled  bool              // disabled configs are skipped by BuildFromConfig
	Settings map[string]string // platform-specific settings
}

// Get returns a setting value, or "" if absent.
func (c ChannelConfig) Get(key string) string {
	if c.Settings == nil {
		return ""
	}
	return c.Settings[key]
}

// Factory constructs a Channel from its config. Each platform package registers
// one via RegisterFactory (typically in an init function).
type Factory func(cfg ChannelConfig) (Channel, error)

var (
	factoriesMu sync.RWMutex
	factories   = map[string]Factory{}
)

// RegisterFactory registers the factory for a platform. It is safe for
// concurrent use and panics on a duplicate platform ID, which is a programmer
// error (two packages claiming the same platform).
func RegisterFactory(platform string, f Factory) {
	factoriesMu.Lock()
	defer factoriesMu.Unlock()
	if _, exists := factories[platform]; exists {
		panic("channels: duplicate factory registration for platform " + platform)
	}
	factories[platform] = f
}

// RegisteredPlatforms returns the sorted list of platforms with a factory. Useful
// for diagnostics and settings UIs.
func RegisteredPlatforms() []string {
	factoriesMu.RLock()
	defer factoriesMu.RUnlock()
	out := make([]string, 0, len(factories))
	for id := range factories {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// buildChannel constructs a Channel for a config via its registered factory.
func buildChannel(cfg ChannelConfig) (Channel, error) {
	factoriesMu.RLock()
	f, ok := factories[cfg.Platform]
	factoriesMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("channels: no factory registered for platform %q", cfg.Platform)
	}
	return f(cfg)
}
