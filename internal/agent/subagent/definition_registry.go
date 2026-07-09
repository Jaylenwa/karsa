package subagent

import (
	"strings"
	"sync"
)

// The agent-definition registry holds the merged set of agent definitions
// (built-in + file-based) loaded once at startup. It is distinct from
// SubAgentRegistry, which tracks running/completed sub-agent instances.
var (
	defLoadOnce sync.Once
	defMu       sync.RWMutex
	loadedDefs  []*AgentDefinition
)

// EnsureAgentsLoaded loads agent definitions from disk exactly once (built-in +
// user + project, with project/user overriding built-in by AgentType). Safe to
// call repeatedly; only the first call does work. Call ResetAgentsLoaded to
// force a reload (e.g. when the working directory / project changes).
func EnsureAgentsLoaded(cwd string) error {
	defLoadOnce.Do(func() {
		defs := LoadAllAgents(cwd)
		defMu.Lock()
		loadedDefs = defs
		defMu.Unlock()
	})
	return nil
}

// ResetAgentsLoaded clears the load guard so the next EnsureAgentsLoaded reloads
// definitions from disk. Mirrors skills.ResetSkillsLoaded.
func ResetAgentsLoaded() {
	defMu.Lock()
	loadedDefs = nil
	defMu.Unlock()
	defLoadOnce = sync.Once{}
}

// AllAgentDefinitions returns the full ordered list of agent definitions. If
// definitions have not been loaded yet, it lazily loads built-in + user agents
// (cwd="") so callers always get a usable result.
func AllAgentDefinitions() []*AgentDefinition {
	defMu.RLock()
	defs := loadedDefs
	defMu.RUnlock()
	if defs != nil {
		return defs
	}

	lazy := LoadAllAgents("")
	defMu.Lock()
	if loadedDefs == nil {
		loadedDefs = lazy
	}
	defs = loadedDefs
	defMu.Unlock()
	return defs
}

// availableAgentTypes returns a comma-separated list of all known agent type
// names, for use in user-facing error messages.
func availableAgentTypes() string {
	defs := AllAgentDefinitions()
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		names = append(names, d.AgentType)
	}
	return strings.Join(names, ", ")
}

// FindAgentDefinition looks up an agent definition by type name across built-in
// and file-based agents.
func FindAgentDefinition(agentType string) *AgentDefinition {
	for _, d := range AllAgentDefinitions() {
		if d.AgentType == agentType {
			return d
		}
	}
	return nil
}
