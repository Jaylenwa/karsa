package agent

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// ApprovalDecision represents the user's decision on a tool approval request.
type ApprovalDecision string

const (
	ApprovalAllow        ApprovalDecision = "allow"
	ApprovalAllowSession ApprovalDecision = "allow_session"
	ApprovalDeny         ApprovalDecision = "deny"
	ApprovalCancel       ApprovalDecision = "cancel"
)

// ApprovalRequest represents a pending approval request.
type ApprovalRequest struct {
	ToolUseID   string
	ToolName    string
	ToolArgs    map[string]interface{}
	ChatID      string
	Reason      string
	RulePattern string
	Source      string
	CreatedAt   time.Time
	resultCh    chan *ApprovalResponse
}

// ApprovalResponse is the user's response to an approval request.
type ApprovalResponse struct {
	Decision    ApprovalDecision
	RulePattern string
}

// ApprovalManager coordinates approval requests between the agent loop and the frontend.
type ApprovalManager struct {
	mu      sync.RWMutex
	pending map[string]*ApprovalRequest // key=toolUseID
}

// GlobalApprovalManager is the shared approval manager instance.
var GlobalApprovalManager = NewApprovalManager()

// GlobalPlanApprovalManager coordinates plan approval requests separately from
// tool execution approvals.
var GlobalPlanApprovalManager = NewApprovalManager()

// NewApprovalManager creates a new ApprovalManager.
func NewApprovalManager(_ ...time.Duration) *ApprovalManager {
	return &ApprovalManager{
		pending: make(map[string]*ApprovalRequest),
	}
}

// Register creates a pending approval request.
func (m *ApprovalManager) Register(chatID, toolUseID, toolName string, toolArgs map[string]interface{}, reason string, rulePattern string) *ApprovalRequest {
	return m.RegisterWithSource(chatID, toolUseID, toolName, toolArgs, reason, rulePattern, "")
}

// RegisterWithSource creates a pending approval request with a permission source.
func (m *ApprovalManager) RegisterWithSource(chatID, toolUseID, toolName string, toolArgs map[string]interface{}, reason string, rulePattern string, source string) *ApprovalRequest {
	req := &ApprovalRequest{
		ToolUseID:   toolUseID,
		ToolName:    toolName,
		ToolArgs:    toolArgs,
		ChatID:      chatID,
		Reason:      reason,
		RulePattern: rulePattern,
		Source:      source,
		CreatedAt:   time.Now(),
		resultCh:    make(chan *ApprovalResponse, 1), // buffered(1) to avoid race with Resolve before Wait
	}
	m.mu.Lock()
	m.pending[toolUseID] = req
	m.mu.Unlock()
	return req
}

// Wait blocks until the approval is resolved or the context is cancelled.
func (m *ApprovalManager) Wait(ctx context.Context, req *ApprovalRequest) (*ApprovalResponse, error) {
	select {
	case resp := <-req.resultCh:
		return resp, nil
	case <-ctx.Done():
		m.remove(req.ToolUseID)
		return &ApprovalResponse{Decision: ApprovalDeny}, ctx.Err()
	}
}

// Resolve delivers the user's decision for a pending approval request.
// Returns the tool name, tool args, and rule pattern of the resolved request, or an error if not found.
func (m *ApprovalManager) Resolve(toolUseID string, decision ApprovalDecision) (string, map[string]interface{}, string, error) {
	toolName, toolArgs, rulePattern, _, err := m.ResolveDetailed(toolUseID, decision)
	return toolName, toolArgs, rulePattern, err
}

// ResolveDetailed delivers the user's decision and returns request metadata.
func (m *ApprovalManager) ResolveDetailed(toolUseID string, decision ApprovalDecision) (string, map[string]interface{}, string, string, error) {
	m.mu.Lock()
	req, ok := m.pending[toolUseID]
	if !ok {
		m.mu.Unlock()
		return "", nil, "", "", fmt.Errorf("no pending approval request found for tool_use_id %s", toolUseID)
	}
	delete(m.pending, toolUseID)
	m.mu.Unlock()

	req.resultCh <- &ApprovalResponse{Decision: decision, RulePattern: req.RulePattern}
	return req.ToolName, req.ToolArgs, req.RulePattern, req.Source, nil
}

// CancelAllForChat cancels all pending approvals for a chat (called on abort).
func (m *ApprovalManager) CancelAllForChat(chatID string) {
	m.CancelAllForChatWithDecision(chatID, ApprovalDeny)
}

// CancelAllForChatWithDecision cancels all pending approvals for a chat with a
// caller-specified decision.
func (m *ApprovalManager) CancelAllForChatWithDecision(chatID string, decision ApprovalDecision) {
	m.CancelAllForChatWithDecisionDetailed(chatID, decision)
}

// CancelAllForChatWithDecisionDetailed cancels pending approvals and returns
// the cancelled requests for audit/logging callers.
func (m *ApprovalManager) CancelAllForChatWithDecisionDetailed(chatID string, decision ApprovalDecision) []*ApprovalRequest {
	m.mu.Lock()
	var toCancel []*ApprovalRequest
	for id, req := range m.pending {
		if req.ChatID == chatID {
			toCancel = append(toCancel, req)
			delete(m.pending, id)
		}
	}
	m.mu.Unlock()

	for _, req := range toCancel {
		req.resultCh <- &ApprovalResponse{Decision: decision}
	}
	return toCancel
}

func (m *ApprovalManager) remove(toolUseID string) {
	m.mu.Lock()
	delete(m.pending, toolUseID)
	m.mu.Unlock()
}

// PendingApprovalInfo is the public representation of a pending approval request.
type PendingApprovalInfo struct {
	ToolUseID        string                 `json:"toolUseId"`
	ToolName         string                 `json:"toolName"`
	ToolArgs         map[string]interface{} `json:"toolArgs"`
	Reason           string                 `json:"reason"`
	PermissionSource string                 `json:"permissionSource,omitempty"`
}

// GetPendingApprovals returns all pending approval requests for a given chatID.
func (m *ApprovalManager) GetPendingApprovals(chatID string) []PendingApprovalInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []PendingApprovalInfo
	for _, req := range m.pending {
		if req.ChatID == chatID {
			result = append(result, PendingApprovalInfo{
				ToolUseID:        req.ToolUseID,
				ToolName:         req.ToolName,
				ToolArgs:         req.ToolArgs,
				Reason:           req.Reason,
				PermissionSource: req.Source,
			})
		}
	}
	return result
}
