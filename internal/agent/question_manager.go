package agent

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// QuestionResponse is the user's response to an AskUser request.
type QuestionResponse struct {
	Answers     map[string]string
	Annotations map[string]map[string]any
}

// QuestionRequest represents a pending question request.
type QuestionRequest struct {
	ToolUseID string
	ChatID    string
	Questions []QuestionData
	CreatedAt time.Time
	resultCh  chan *QuestionResponse
}

// QuestionManager coordinates AskUser requests between the agent loop and the frontend.
// This is separate from ApprovalManager — question requests are not approval requests.
type QuestionManager struct {
	mu      sync.RWMutex
	pending map[string]*QuestionRequest // key=toolUseID
}

// GlobalQuestionManager is the shared question manager instance.
var GlobalQuestionManager = NewQuestionManager()

// NewQuestionManager creates a new QuestionManager.
func NewQuestionManager(_ ...time.Duration) *QuestionManager {
	return &QuestionManager{
		pending: make(map[string]*QuestionRequest),
	}
}

// Register creates a pending question request.
func (m *QuestionManager) Register(chatID, toolUseID string, questions []QuestionData) *QuestionRequest {
	req := &QuestionRequest{
		ToolUseID: toolUseID,
		ChatID:    chatID,
		Questions: questions,
		CreatedAt: time.Now(),
		resultCh:  make(chan *QuestionResponse, 1),
	}
	m.mu.Lock()
	m.pending[toolUseID] = req
	m.mu.Unlock()
	return req
}

// Wait blocks until the question is resolved or the context is cancelled.
func (m *QuestionManager) Wait(ctx context.Context, req *QuestionRequest) (*QuestionResponse, error) {
	select {
	case resp := <-req.resultCh:
		return resp, nil
	case <-ctx.Done():
		m.remove(req.ToolUseID)
		return nil, ctx.Err()
	}
}

// Resolve delivers the user's answers for a pending question request.
func (m *QuestionManager) Resolve(toolUseID string, answers map[string]string, annotations map[string]map[string]any) error {
	m.mu.Lock()
	req, ok := m.pending[toolUseID]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("no pending question request found for tool_use_id %s", toolUseID)
	}
	delete(m.pending, toolUseID)
	m.mu.Unlock()

	req.resultCh <- &QuestionResponse{
		Answers:     answers,
		Annotations: annotations,
	}
	return nil
}

// CancelAllForChatDetailed cancels pending question requests and returns the
// cancelled requests for audit/logging callers.
func (m *QuestionManager) CancelAllForChatDetailed(chatID string) []*QuestionRequest {
	m.mu.Lock()
	var toCancel []*QuestionRequest
	for id, req := range m.pending {
		if req.ChatID == chatID {
			toCancel = append(toCancel, req)
			delete(m.pending, id)
		}
	}
	m.mu.Unlock()

	for _, req := range toCancel {
		req.resultCh <- &QuestionResponse{
			Answers:     map[string]string{},
			Annotations: map[string]map[string]any{},
		}
	}
	return toCancel
}

func (m *QuestionManager) remove(toolUseID string) {
	m.mu.Lock()
	delete(m.pending, toolUseID)
	m.mu.Unlock()
}
