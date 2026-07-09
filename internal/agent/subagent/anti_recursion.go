package subagent

import (
	"fmt"
	"sync"
)

const MaxRecursionDepth = 3

// RecursionGuard tracks sub-agent nesting depth per chat session.
// It prevents runaway recursive agent spawning.
type RecursionGuard struct {
	mu    sync.Mutex
	depth map[string]int // chatID -> current depth
}

// GlobalRecursionGuard is the process-wide recursion guard.
var GlobalRecursionGuard = &RecursionGuard{
	depth: make(map[string]int),
}

// Enter increments the recursion depth for a chat session.
// Returns the new depth. Returns an error if MaxRecursionDepth is exceeded.
func (g *RecursionGuard) Enter(chatID string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	newDepth := g.depth[chatID] + 1
	if newDepth > MaxRecursionDepth {
		return newDepth, fmt.Errorf("max sub-agent recursion depth (%d) exceeded for session %s", MaxRecursionDepth, chatID)
	}
	g.depth[chatID] = newDepth
	return newDepth, nil
}

// Leave decrements the recursion depth for a chat session.
func (g *RecursionGuard) Leave(chatID string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.depth[chatID] > 0 {
		g.depth[chatID]--
	}
	if g.depth[chatID] == 0 {
		delete(g.depth, chatID)
	}
}
