package tools

import (
	"testing"
	"time"
)

func TestDefaultCallOptionsUseToolTimeoutDefaults(t *testing.T) {
	opts := DefaultCallOptions()
	if opts.Timeout != 2*time.Minute {
		t.Fatalf("default timeout = %v, want 2m", opts.Timeout)
	}
	if DefaultToolTimeout != 2*time.Minute {
		t.Fatalf("DefaultToolTimeout = %v, want 2m", DefaultToolTimeout)
	}
	if MaxToolTimeout != 10*time.Minute {
		t.Fatalf("MaxToolTimeout = %v, want 10m", MaxToolTimeout)
	}
}

func TestToolTimeoutEnvOverrides(t *testing.T) {
	t.Setenv(DefaultToolTimeoutEnv, "180000")
	t.Setenv(MaxToolTimeoutEnv, "600000")

	if got := EffectiveDefaultToolTimeout(); got != 3*time.Minute {
		t.Fatalf("effective default timeout = %v, want 3m", got)
	}
	if got := EffectiveMaxToolTimeout(); got != 10*time.Minute {
		t.Fatalf("effective max timeout = %v, want 10m", got)
	}
	if got := DefaultCallOptions().Timeout; got != 3*time.Minute {
		t.Fatalf("default call timeout = %v, want 3m", got)
	}
	if got := ResolveToolTimeout(20 * time.Minute); got != 10*time.Minute {
		t.Fatalf("clamped timeout = %v, want 10m", got)
	}
}

func TestToolTimeoutEnvIgnoresInvalidValues(t *testing.T) {
	t.Setenv(DefaultToolTimeoutEnv, "nope")
	t.Setenv(MaxToolTimeoutEnv, "-1")

	if got := EffectiveDefaultToolTimeout(); got != DefaultToolTimeout {
		t.Fatalf("effective default timeout = %v, want %v", got, DefaultToolTimeout)
	}
	if got := EffectiveMaxToolTimeout(); got != MaxToolTimeout {
		t.Fatalf("effective max timeout = %v, want %v", got, MaxToolTimeout)
	}
}

func TestEffectiveMaxToolTimeoutIsAtLeastDefault(t *testing.T) {
	t.Setenv(DefaultToolTimeoutEnv, "180000")
	t.Setenv(MaxToolTimeoutEnv, "120000")

	if got := EffectiveMaxToolTimeout(); got != 3*time.Minute {
		t.Fatalf("effective max timeout = %v, want default 3m", got)
	}
}

func TestResolveToolTimeout(t *testing.T) {
	tests := []struct {
		name    string
		timeout time.Duration
		want    time.Duration
	}{
		{name: "unset uses default", timeout: 0, want: DefaultToolTimeout},
		{name: "negative uses default", timeout: -time.Second, want: DefaultToolTimeout},
		{name: "custom under max", timeout: 3 * time.Minute, want: 3 * time.Minute},
		{name: "above max clamps", timeout: MaxToolTimeout + time.Second, want: MaxToolTimeout},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveToolTimeout(tt.timeout); got != tt.want {
				t.Fatalf("ResolveToolTimeout(%v) = %v, want %v", tt.timeout, got, tt.want)
			}
		})
	}
}
