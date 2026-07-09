package subagent

import (
	"log/slog"
	"sync"
)

// CleanupManager manages resource cleanup functions for a sub-agent.
// Register cleanup functions during setup; RunAll is called in a defer
// after the agent finishes (success or failure).
type CleanupManager struct {
	agentID    string
	cleanupFns []func() error
	mu         sync.Mutex
}

// NewCleanupManager creates a new cleanup manager for the given agent ID.
func NewCleanupManager(agentID string) *CleanupManager {
	return &CleanupManager{
		agentID:    agentID,
		cleanupFns: make([]func() error, 0),
	}
}

// RunAll executes all registered cleanup functions in reverse order (LIFO).
// Errors are logged but do not stop subsequent cleanups.
func (m *CleanupManager) RunAll() error {
	m.mu.Lock()
	fns := make([]func() error, len(m.cleanupFns))
	copy(fns, m.cleanupFns)
	m.mu.Unlock()

	var firstErr error
	for i := len(fns) - 1; i >= 0; i-- {
		if err := fns[i](); err != nil {
			slog.Warn("sub-agent cleanup function failed",
				"agentID", m.agentID,
				"error", err,
			)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}
