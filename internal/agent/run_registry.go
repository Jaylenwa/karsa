package agent

import (
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

const guidanceInboxBufferSize = 64

var ErrGuidanceInboxFull = errors.New("guidance inbox is full")

// GuidanceMessage is a human-authored instruction delivered to a running root
// agent. The engine drains these messages at turn checkpoints and injects them
// as hidden context for the current run.
type GuidanceMessage struct {
	ID        string
	ChatID    string
	RunID     string
	Text      string
	CreatedAt time.Time
}

type GuidanceInbox struct {
	ch chan *GuidanceMessage
}

func NewGuidanceInbox() *GuidanceInbox {
	return &GuidanceInbox{ch: make(chan *GuidanceMessage, guidanceInboxBufferSize)}
}

func (i *GuidanceInbox) Send(msg *GuidanceMessage) error {
	if i == nil {
		return ErrGuidanceInboxFull
	}
	select {
	case i.ch <- msg:
		return nil
	default:
		return ErrGuidanceInboxFull
	}
}

func (i *GuidanceInbox) Drain() []*GuidanceMessage {
	if i == nil {
		return nil
	}
	var out []*GuidanceMessage
	for {
		select {
		case msg := <-i.ch:
			out = append(out, msg)
		default:
			return out
		}
	}
}

// ActiveRun represents an in-progress agent run.
type ActiveRun struct {
	RunID      string
	ChatID     string
	StartedAt  time.Time
	Controller *AbortController
	Guidance   *GuidanceInbox
}

// AbortRun describes a run touched by an abort request.
type AbortRun struct {
	RunID          string
	AlreadyAborted bool
	Reason         string
}

// RunRegistry tracks all active agent runs.
type RunRegistry struct {
	mu       sync.RWMutex
	runs     map[string]*ActiveRun // runID -> run
	byChat   map[string][]string   // chatID -> []runID
	guidance map[string]*GuidanceInbox
}

// NewRunRegistry creates a new run registry.
func NewRunRegistry() *RunRegistry {
	return &RunRegistry{
		runs:     make(map[string]*ActiveRun),
		byChat:   make(map[string][]string),
		guidance: make(map[string]*GuidanceInbox),
	}
}

// Register adds a run to the registry.
func (r *RunRegistry) Register(run *ActiveRun) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.runs[run.RunID]; ok {
		if existing.ChatID != run.ChatID {
			r.removeFromChatLocked(existing.ChatID, run.RunID)
			r.byChat[run.ChatID] = append(r.byChat[run.ChatID], run.RunID)
		}
		if run.Guidance == nil {
			run.Guidance = existing.Guidance
		}
		r.runs[run.RunID] = run
		return
	}
	if run.Guidance == nil {
		run.Guidance = r.guidance[run.RunID]
	}
	if run.Guidance == nil {
		run.Guidance = NewGuidanceInbox()
	}
	r.guidance[run.RunID] = run.Guidance
	r.runs[run.RunID] = run
	r.byChat[run.ChatID] = append(r.byChat[run.ChatID], run.RunID)
}

// Unregister removes a run from the registry.
func (r *RunRegistry) Unregister(runID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if run, ok := r.runs[runID]; ok {
		// Remove from byChat
		r.removeFromChatLocked(run.ChatID, runID)
		delete(r.runs, runID)
		delete(r.guidance, runID)
	}
}

func (r *RunRegistry) removeFromChatLocked(chatID string, runID string) {
	if ids, ok := r.byChat[chatID]; ok {
		filtered := make([]string, 0, len(ids))
		for _, id := range ids {
			if id != runID {
				filtered = append(filtered, id)
			}
		}
		if len(filtered) == 0 {
			delete(r.byChat, chatID)
		} else {
			r.byChat[chatID] = filtered
		}
	}
}

// HasActiveRun reports whether the chat currently has at least one in-progress
// run. Runs are registered for the duration of their goroutine (see engine.go:
// Register + deferred Unregister), so this returns false once an aborted or
// finished run's goroutine has exited.
func (r *RunRegistry) HasActiveRun(chatID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.byChat[chatID]) > 0
}

// Get retrieves a run by ID.
func (r *RunRegistry) Get(runID string) (*ActiveRun, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	run, ok := r.runs[runID]
	return run, ok
}

func (r *RunRegistry) GuidanceInbox(runID string) (*GuidanceInbox, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	inbox, ok := r.guidance[runID]
	return inbox, ok
}

func (r *RunRegistry) SendGuidance(chatID string, runID string, text string) (*GuidanceMessage, error) {
	r.mu.RLock()
	if runID == "" {
		ids := r.byChat[chatID]
		if len(ids) > 0 {
			runID = ids[len(ids)-1]
		}
	}
	run, ok := r.runs[runID]
	inbox := r.guidance[runID]
	r.mu.RUnlock()
	if !ok || run == nil || run.ChatID != chatID || inbox == nil {
		return nil, ErrNoActiveRun
	}

	msg := &GuidanceMessage{
		ID:        uuid.NewString(),
		ChatID:    chatID,
		RunID:     runID,
		Text:      text,
		CreatedAt: time.Now(),
	}
	if err := inbox.Send(msg); err != nil {
		return nil, err
	}
	return msg, nil
}

var ErrNoActiveRun = errors.New("no active run")

// LatestRunForChat returns the most recently registered active run ID for a
// chat. Used to attach a sub-agent's interactive events to the run the human is
// currently watching.
func (r *RunRegistry) LatestRunForChat(chatID string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := r.byChat[chatID]
	if len(ids) == 0 {
		return "", false
	}
	return ids[len(ids)-1], true
}

// AbortAllForChat aborts all active runs for a chat.
func (r *RunRegistry) AbortAllForChat(chatID string, reason string) []string {
	runs := r.AbortAllForChatDetailed(chatID, reason)
	aborted := make([]string, 0, len(runs))
	for _, run := range runs {
		aborted = append(aborted, run.RunID)
	}
	return aborted
}

// AbortAllForChatDetailed aborts all active runs for a chat and reports whether
// each run had already been aborted by a prior request.
func (r *RunRegistry) AbortAllForChatDetailed(chatID string, reason string) []AbortRun {
	r.mu.Lock()
	defer r.mu.Unlock()

	var aborted []AbortRun
	for _, runID := range r.byChat[chatID] {
		if run, ok := r.runs[runID]; ok {
			alreadyAborted := run.Controller.Abort(reason)
			aborted = append(aborted, AbortRun{
				RunID:          runID,
				AlreadyAborted: alreadyAborted,
				Reason:         run.Controller.Reason(),
			})
		}
	}
	return aborted
}

// Global run registry instance.
var GlobalRunRegistry = NewRunRegistry()
