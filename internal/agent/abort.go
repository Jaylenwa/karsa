package agent

import (
	"context"
	"sync"
	"time"
)

// AbortController manages cancellation of an in-progress agent run.
type AbortController struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.RWMutex
	aborted bool
	abortAt time.Time
	reason  string

	cutoffMessageID string
	cutoffTimestamp time.Time
	chatID          string
}

// NewAbortController creates a new abort controller for a session.
func NewAbortController(chatID string) *AbortController {
	ctx, cancel := context.WithCancel(context.Background())
	return &AbortController{
		ctx:             ctx,
		cancel:          cancel,
		chatID:          chatID,
		cutoffMessageID: "",
		cutoffTimestamp: time.Now(),
	}
}

// C returns the cancellation context.
func (ac *AbortController) C() context.Context {
	return ac.ctx
}

// ChatID returns the session ID this controller belongs to.
func (ac *AbortController) ChatID() string {
	return ac.chatID
}

// Abort marks the run as aborted with a reason. It returns true if the run had
// already been aborted before this call.
func (ac *AbortController) Abort(reason string) bool {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	alreadyAborted := ac.aborted
	if !ac.aborted {
		ac.aborted = true
		ac.abortAt = time.Now()
		ac.reason = reason
		ac.cancel()
	}
	return alreadyAborted
}

// IsAborted returns whether abort has been triggered.
func (ac *AbortController) IsAborted() bool {
	ac.mu.RLock()
	defer ac.mu.RUnlock()
	return ac.aborted
}

// Reason returns the abort reason.
func (ac *AbortController) Reason() string {
	ac.mu.RLock()
	defer ac.mu.RUnlock()
	return ac.reason
}

// AbortAt returns when the abort was triggered.
func (ac *AbortController) AbortAt() time.Time {
	ac.mu.RLock()
	defer ac.mu.RUnlock()
	return ac.abortAt
}

// SetCutoff sets the cutoff message ID and timestamp to prevent reprocessing.
func (ac *AbortController) SetCutoff(messageID string, timestamp time.Time) {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	ac.cutoffMessageID = messageID
	ac.cutoffTimestamp = timestamp
}

// ShouldSkip checks if a message should be skipped based on cutoff.
func (ac *AbortController) ShouldSkip(messageID string, messageTimestamp time.Time) bool {
	ac.mu.RLock()
	defer ac.mu.RUnlock()

	if !ac.aborted {
		return false
	}

	// Check message ID cutoff
	if ac.cutoffMessageID != "" && messageID != "" {
		if messageID <= ac.cutoffMessageID {
			return true
		}
	}

	// Check timestamp cutoff
	if !ac.cutoffTimestamp.IsZero() && !messageTimestamp.IsZero() {
		if messageTimestamp.Before(ac.cutoffTimestamp) || messageTimestamp.Equal(ac.cutoffTimestamp) {
			return true
		}
	}

	return false
}

// CutoffMessageID returns the cutoff message ID.
func (ac *AbortController) CutoffMessageID() string {
	ac.mu.RLock()
	defer ac.mu.RUnlock()
	return ac.cutoffMessageID
}

// CutoffTimestamp returns the cutoff timestamp.
func (ac *AbortController) CutoffTimestamp() time.Time {
	ac.mu.RLock()
	defer ac.mu.RUnlock()
	return ac.cutoffTimestamp
}
