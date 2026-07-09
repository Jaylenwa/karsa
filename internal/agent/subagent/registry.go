package subagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/message"
)

// SubAgentStatus represents the current state of a sub-agent.
type SubAgentStatus string

const (
	StatusRunning   SubAgentStatus = "running"
	StatusCompleted SubAgentStatus = "completed"
	StatusFailed    SubAgentStatus = "failed"
	StatusAborted   SubAgentStatus = "aborted"
)

// isTerminal reports whether a status is a final (non-running) state.
func isTerminal(s SubAgentStatus) bool {
	return s == StatusCompleted || s == StatusFailed || s == StatusAborted
}

// SubAgentResult holds the output of a completed sub-agent execution.
type SubAgentResult struct {
	Output           string
	StructuredOutput json.RawMessage
	TotalTokens      int
	ToolUseCount     int
	DurationMs       int64
	IsError          bool
	ErrorMessage     string
}

// SubAgentEntry tracks a running or completed sub-agent.
type SubAgentEntry struct {
	ID              string
	AgentType       string
	Description     string
	Prompt          string
	Status          SubAgentStatus
	StartedAt       time.Time
	CompletedAt     time.Time
	AbortCtrl       *agent.AbortController
	Result          *SubAgentResult
	ParentID        string // parent chat/session ID
	ParentAgentID   string // direct sub-agent parent, empty for root-launched agents
	ParentToolUseID string
	Transcript      *TranscriptRecorder
	EventLog        *EventLog
	Mailbox         *Mailbox // in-memory inbox for actor-style messaging (2c)
}

// SubAgentRegistry tracks all active and completed sub-agents.
// It is safe for concurrent use.
type SubAgentRegistry struct {
	mu      sync.RWMutex
	agents  map[string]*SubAgentEntry         // id -> entry
	byChat  map[string][]string               // chatID -> []agentID
	waiters map[string][]chan *SubAgentResult // id -> completion waiters
}

// GlobalSubAgentRegistry is the process-wide sub-agent registry.
var GlobalSubAgentRegistry = NewSubAgentRegistry()

// NewSubAgentRegistry creates a new registry.
func NewSubAgentRegistry() *SubAgentRegistry {
	return &SubAgentRegistry{
		agents:  make(map[string]*SubAgentEntry),
		byChat:  make(map[string][]string),
		waiters: make(map[string][]chan *SubAgentResult),
	}
}

// Register adds a new sub-agent entry to the registry.
func (r *SubAgentRegistry) Register(entry *SubAgentEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.agents[entry.ID]; exists {
		return fmt.Errorf("sub-agent %s already registered", entry.ID)
	}

	// Every running sub-agent gets a mailbox so it can receive mail the moment
	// it is registered, before its engine loop even starts.
	if entry.Mailbox == nil {
		entry.Mailbox = NewMailbox(entry.ID)
	}

	r.agents[entry.ID] = entry
	r.byChat[entry.ParentID] = append(r.byChat[entry.ParentID], entry.ID)
	return nil
}

// Unregister removes a sub-agent entry from the registry.
func (r *SubAgentRegistry) Unregister(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, exists := r.agents[id]
	if !exists {
		return
	}

	delete(r.agents, id)

	chatIDs := r.byChat[entry.ParentID]
	for i, aid := range chatIDs {
		if aid == id {
			r.byChat[entry.ParentID] = append(chatIDs[:i], chatIDs[i+1:]...)
			break
		}
	}
	if len(r.byChat[entry.ParentID]) == 0 {
		delete(r.byChat, entry.ParentID)
	}
}

// UpdateStatus updates the status and optional result of a sub-agent.
// If the new status is terminal (completed/failed/aborted), any goroutines
// waiting via WaitForCompletion are notified.
func (r *SubAgentRegistry) UpdateStatus(id string, status SubAgentStatus, result *SubAgentResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, exists := r.agents[id]
	if !exists {
		return fmt.Errorf("sub-agent %s not found", id)
	}

	entry.Status = status
	if result != nil {
		entry.Result = result
	}
	if isTerminal(status) {
		entry.CompletedAt = time.Now()
		// Notify all waiters
		if waiters, ok := r.waiters[id]; ok {
			for _, ch := range waiters {
				ch <- result
			}
			delete(r.waiters, id)
		}
	}
	return nil
}

// RunningSince returns when the sub-agent was spawned. found is false if no
// such agent is registered. Used to enforce a wall-clock wait cap across
// multiple AgentResult calls.
func (r *SubAgentRegistry) RunningSince(id string) (time.Time, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.agents[id]
	if !ok {
		return time.Time{}, false
	}
	return entry.StartedAt, true
}

// Abort cancels a running sub-agent: it signals the agent's AbortController,
// marks it StatusAborted, and wakes any WaitForCompletion waiters so a blocked
// AgentResult call returns immediately. Returns false if no such agent exists.
// A no-op (already terminal) still returns true.
func (r *SubAgentRegistry) Abort(id, reason string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, exists := r.agents[id]
	if !exists {
		return false
	}
	if isTerminal(entry.Status) {
		return true
	}
	if entry.AbortCtrl != nil {
		entry.AbortCtrl.Abort(reason)
	}
	entry.Status = StatusAborted
	entry.CompletedAt = time.Now()
	if entry.Result == nil {
		entry.Result = &SubAgentResult{
			IsError:      true,
			ErrorMessage: fmt.Sprintf("sub-agent stopped: %s", reason),
		}
	}
	if waiters, ok := r.waiters[id]; ok {
		for _, ch := range waiters {
			ch <- entry.Result
		}
		delete(r.waiters, id)
	}
	return true
}

// Lookup returns a non-blocking snapshot of a sub-agent's status and result.
// found is false if no such agent is registered.
func (r *SubAgentRegistry) Lookup(id string) (SubAgentStatus, *SubAgentResult, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.agents[id]
	if !ok {
		return "", nil, false
	}
	return entry.Status, entry.Result, true
}

// WaitForCompletion blocks until the sub-agent reaches a terminal state and
// returns its result and final status. If the agent is already terminal it
// returns immediately. If ctx is cancelled (e.g. caller timeout) before the
// agent finishes, it returns (nil, StatusRunning, true) — the agent is still
// running. found is false only when no such agent is registered.
func (r *SubAgentRegistry) WaitForCompletion(ctx context.Context, id string) (*SubAgentResult, SubAgentStatus, bool) {
	r.mu.Lock()
	entry, ok := r.agents[id]
	if !ok {
		r.mu.Unlock()
		return nil, "", false
	}
	if isTerminal(entry.Status) {
		res, st := entry.Result, entry.Status
		r.mu.Unlock()
		return res, st, true
	}
	// Buffered so UpdateStatus's send never blocks, even if we bail on ctx
	// timeout before reading: the value lands in the buffer and the channel is
	// then garbage-collected.
	ch := make(chan *SubAgentResult, 1)
	r.waiters[id] = append(r.waiters[id], ch)
	r.mu.Unlock()

	select {
	case res := <-ch:
		// Re-read the final status set by UpdateStatus.
		r.mu.RLock()
		st := StatusCompleted
		if e, ok := r.agents[id]; ok {
			st = e.Status
		}
		r.mu.RUnlock()
		return res, st, true
	case <-ctx.Done():
		return nil, StatusRunning, true
	}
}

// SetTranscript sets the TranscriptRecorder for a sub-agent (thread-safe).
func (r *SubAgentRegistry) SetTranscript(id string, transcript *TranscriptRecorder) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, exists := r.agents[id]
	if !exists {
		return fmt.Errorf("sub-agent %s not found", id)
	}

	entry.Transcript = transcript
	return nil
}

// SetEventLog sets the EventLog for a sub-agent (thread-safe).
func (r *SubAgentRegistry) SetEventLog(id string, log *EventLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, exists := r.agents[id]
	if !exists {
		return fmt.Errorf("sub-agent %s not found", id)
	}

	entry.EventLog = log
	return nil
}

// Mailbox returns the mailbox for a sub-agent, or nil if not found.
func (r *SubAgentRegistry) Mailbox(id string) *Mailbox {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if entry, ok := r.agents[id]; ok {
		return entry.Mailbox
	}
	return nil
}

// AgentType returns the agent type for a sub-agent, or "" if not found.
func (r *SubAgentRegistry) AgentType(id string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if entry, ok := r.agents[id]; ok {
		return entry.AgentType
	}
	return ""
}

// EventLog returns the event log for a sub-agent, or nil if not found.
func (r *SubAgentRegistry) EventLog(id string) *EventLog {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if entry, ok := r.agents[id]; ok {
		return entry.EventLog
	}
	return nil
}

// Siblings returns the other running sub-agents that share the sender's parent,
// excluding the sender itself. These plus the parent form the sender's reachable
// peer set for messaging.
func (r *SubAgentRegistry) Siblings(senderID string) []*SubAgentEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.siblingsLocked(senderID)
}

func (r *SubAgentRegistry) siblingsLocked(senderID string) []*SubAgentEntry {
	sender, ok := r.agents[senderID]
	if !ok {
		return nil
	}
	var out []*SubAgentEntry
	for _, aid := range r.byChat[sender.ParentID] {
		if aid == senderID {
			continue
		}
		if e, ok := r.agents[aid]; ok && e.Status == StatusRunning {
			out = append(out, e)
		}
	}
	return out
}

// ErrParentIsRoot indicates the sender's parent is the root/main session rather
// than another sub-agent, so it has no mailbox. Callers should route such
// messages through the human/question path instead.
var ErrParentIsRoot = errors.New("parent is the root agent (no mailbox); use the human/question path")

// agentLabel is the disambiguating address shown to senders: AgentType#<idPrefix>.
func agentLabel(e *SubAgentEntry) string {
	id := e.ID
	if len(id) > 8 {
		id = id[:8]
	}
	return e.AgentType + "#" + id
}

// ResolveRecipients maps a sender's "to" address to concrete recipient entries.
// Addressing is scoped to the sender's sibling group (same parent) plus the
// parent. Supported forms:
//
//	"*"                  → all running siblings (broadcast), excluding self
//	"parent"             → the parent sub-agent, or ErrParentIsRoot if root/main
//	"<AgentType>"        → the unique running sibling of that type; ambiguity is
//	                       an error listing AgentType#<idPrefix> candidates
//	"<AgentType>#<id>"   → a specific sibling by type + id prefix
//	"<uuid>"             → a specific sibling by full id
func (r *SubAgentRegistry) ResolveRecipients(senderID, to string) ([]*SubAgentEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	sender, ok := r.agents[senderID]
	if !ok {
		return nil, fmt.Errorf("sender %s is not a registered sub-agent", senderID)
	}

	siblings := r.siblingsLocked(senderID)

	switch {
	case to == "*":
		if len(siblings) == 0 {
			return nil, fmt.Errorf("no running sibling agents to broadcast to")
		}
		return siblings, nil

	case to == "parent":
		if sender.ParentAgentID != "" {
			if parent, ok := r.agents[sender.ParentAgentID]; ok {
				return []*SubAgentEntry{parent}, nil
			}
		}
		return nil, ErrParentIsRoot
	}

	// "<AgentType>#<idPrefix>" or raw id: match a sibling whose label or id
	// (prefix) matches exactly.
	for _, e := range siblings {
		if e.ID == to || agentLabel(e) == to {
			return []*SubAgentEntry{e}, nil
		}
	}

	// Bare AgentType: unique match required.
	var matches []*SubAgentEntry
	for _, e := range siblings {
		if e.AgentType == to {
			matches = append(matches, e)
		}
	}
	switch len(matches) {
	case 1:
		return matches, nil
	case 0:
		return nil, fmt.Errorf("no running agent matches %q among siblings", to)
	default:
		labels := make([]string, len(matches))
		for i, e := range matches {
			labels[i] = agentLabel(e)
		}
		return nil, fmt.Errorf("ambiguous recipient %q matches %d agents; address one specifically: %v", to, len(matches), labels)
	}
}

// SubAgentInfo is a lightweight, read-only snapshot of a running sub-agent,
// suitable for handing to the UI as a messaging target.
type SubAgentInfo struct {
	ID              string `json:"id"`
	AgentType       string `json:"agent_type"`
	Description     string `json:"description"`
	ParentID        string `json:"parent_id"`
	ParentAgentID   string `json:"parent_agent_id,omitempty"`
	ParentToolUseID string `json:"parent_tool_use_id,omitempty"`
}

// SubAgentSnapshot is a read-only snapshot of a sub-agent entry, including
// terminal status and transcript messages when still present in memory.
type SubAgentSnapshot struct {
	ID              string
	AgentType       string
	Description     string
	ParentID        string
	ParentAgentID   string
	ParentToolUseID string
	Status          SubAgentStatus
	StartedAt       time.Time
	CompletedAt     time.Time
	Messages        []*message.AgentMessage
}

// Snapshot returns a stable copy of a sub-agent entry for UI inspection.
func (r *SubAgentRegistry) Snapshot(id string) (*SubAgentSnapshot, bool) {
	r.mu.RLock()
	entry, ok := r.agents[id]
	if !ok {
		r.mu.RUnlock()
		return nil, false
	}
	snapshot := &SubAgentSnapshot{
		ID:              entry.ID,
		AgentType:       entry.AgentType,
		Description:     entry.Description,
		ParentID:        entry.ParentID,
		ParentAgentID:   entry.ParentAgentID,
		ParentToolUseID: entry.ParentToolUseID,
		Status:          entry.Status,
		StartedAt:       entry.StartedAt,
		CompletedAt:     entry.CompletedAt,
	}
	transcript := entry.Transcript
	r.mu.RUnlock()

	if transcript != nil {
		snapshot.Messages = transcript.Messages()
	}
	return snapshot, true
}

// ListRunning returns a snapshot of all currently running sub-agents in a
// stable order (launch time, then ID). Iterating r.agents directly would use
// Go's randomized map order, making the UI list flip between refreshes.
func (r *SubAgentRegistry) ListRunning() []SubAgentInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	running := make([]*SubAgentEntry, 0, len(r.agents))
	for _, e := range r.agents {
		if e.Status == StatusRunning {
			running = append(running, e)
		}
	}
	sort.Slice(running, func(i, j int) bool {
		if running[i].StartedAt.Equal(running[j].StartedAt) {
			return running[i].ID < running[j].ID
		}
		return running[i].StartedAt.Before(running[j].StartedAt)
	})
	out := make([]SubAgentInfo, 0, len(running))
	for _, e := range running {
		out = append(out, SubAgentInfo{
			ID:              e.ID,
			AgentType:       e.AgentType,
			Description:     e.Description,
			ParentID:        e.ParentID,
			ParentAgentID:   e.ParentAgentID,
			ParentToolUseID: e.ParentToolUseID,
		})
	}
	return out
}

// CleanupCompleted removes all terminal entries older than maxAge.
// Returns the number of entries removed.
func (r *SubAgentRegistry) CleanupCompleted(maxAge time.Duration) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	cutoff := time.Now().Add(-maxAge)
	removed := 0

	for id, entry := range r.agents {
		if entry.Status != StatusRunning && !entry.CompletedAt.IsZero() && entry.CompletedAt.Before(cutoff) {
			delete(r.agents, id)
			// Clean up byChat index
			chatIDs := r.byChat[entry.ParentID]
			for i, aid := range chatIDs {
				if aid == id {
					r.byChat[entry.ParentID] = append(chatIDs[:i], chatIDs[i+1:]...)
					break
				}
			}
			if len(r.byChat[entry.ParentID]) == 0 {
				delete(r.byChat, entry.ParentID)
			}
			removed++
		}
	}
	return removed
}
