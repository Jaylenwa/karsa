package agent

import (
	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/retry"
)

// SessionContext holds per-session overrides that should NOT be stored
// in the global Engine or contextManager. Each chat session gets its own
// SessionContext, keyed by chatID in Engine.sessionCtxs.
type SessionContext struct {
	// Model override (from session rules). Nil/empty = use global default.
	ModelName     string
	Client        llm.Client
	ModelSpec     *llm.ModelSpec
	StreamRetryer *retry.StreamRetryer
	CompactSvc    *compact.LLMCompactService

	// AllowedTools override (from plan mode, skills). Nil = all tools allowed.
	AllowedTools []string

	// ExposedTools are deferred dynamic tools that have been fetched for this
	// session by ToolSearch. Nil/empty means only immediate dynamic tools appear.
	ExposedTools []string

	// PrePlanConfig saved before entering plan mode. Nil = no snapshot.
	PrePlanConfig *ContextManagerConfig

	// SessionPrompt is the session context text (working dir, write boundaries)
	// merged into the SystemPrompt at each LLM call.
	SessionPrompt string
}

// SetModel sets the session-level model override and rebuilds derived services.
func (sc *SessionContext) SetModel(client llm.Client, spec *llm.ModelSpec, compactConfig *CompactConfig) {
	sc.ModelName = spec.Name
	sc.Client = client
	sc.ModelSpec = spec
	sc.StreamRetryer = retry.NewStreamRetryer(client, retry.DefaultStreamRetryOptions())
	if compactConfig != nil && compactConfig.Enabled {
		sc.CompactSvc = compact.NewLLMCompactService(client, spec.Name)
	} else {
		sc.CompactSvc = nil
	}
}

// ClearModel removes the session-level model override.
func (sc *SessionContext) ClearModel() {
	sc.ModelName = ""
	sc.Client = nil
	sc.ModelSpec = nil
	sc.StreamRetryer = nil
	sc.CompactSvc = nil
}

// SetAllowedTools sets the session-level tool restriction.
func (sc *SessionContext) SetAllowedTools(tools []string) {
	sc.AllowedTools = tools
}

func (sc *SessionContext) AddExposedTools(toolNames []string) {
	if len(toolNames) == 0 {
		return
	}
	seen := make(map[string]bool, len(sc.ExposedTools)+len(toolNames))
	for _, name := range sc.ExposedTools {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
	}
	for _, name := range toolNames {
		if name == "" || seen[name] {
			continue
		}
		sc.ExposedTools = append(sc.ExposedTools, name)
		seen[name] = true
	}
}

// SetSessionPrompt sets the session context prompt (working dir, write boundaries).
func (sc *SessionContext) SetSessionPrompt(prompt string) { sc.SessionPrompt = prompt }

// ClearSessionPrompt removes the session context prompt.
func (sc *SessionContext) ClearSessionPrompt() { sc.SessionPrompt = "" }

// SavePrePlanConfig saves a snapshot of the context manager config before entering plan mode.
func (sc *SessionContext) SavePrePlanConfig(cfg *ContextManagerConfig) {
	snapshot := *cfg
	sc.PrePlanConfig = &snapshot
}

// RestorePrePlanConfig returns the saved pre-plan config and clears it.
// Returns nil if no config was saved.
func (sc *SessionContext) RestorePrePlanConfig() *ContextManagerConfig {
	cfg := sc.PrePlanConfig
	sc.PrePlanConfig = nil
	return cfg
}
