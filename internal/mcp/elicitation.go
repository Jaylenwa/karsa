package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const elicitationTimeout = 10 * time.Minute

type ElicitationEvent struct {
	ID              string          `json:"id"`
	Server          string          `json:"server"`
	Mode            string          `json:"mode"`
	Message         string          `json:"message"`
	URL             string          `json:"url,omitempty"`
	Host            string          `json:"host,omitempty"`
	ElicitationID   string          `json:"elicitationId,omitempty"`
	RequestedSchema json.RawMessage `json:"requestedSchema,omitempty"`
}

type ElicitationResolveRequest struct {
	ID      string                 `json:"id"`
	Action  string                 `json:"action"`
	Content map[string]interface{} `json:"content,omitempty"`
}

type pendingElicitation struct {
	id       string
	server   string
	mode     string
	response chan ElicitationResolveRequest
}

func (s *ServerSession) handleElicitation(ctx context.Context, req *sdk.ElicitRequest) (*sdk.ElicitResult, error) {
	if s == nil || s.runtime == nil || s.runtime.manager == nil {
		return &sdk.ElicitResult{Action: "decline"}, nil
	}
	params := (*sdk.ElicitParams)(nil)
	if req != nil {
		params = req.Params
	}
	mode := "form"
	message := ""
	rawURL := ""
	elicitationID := ""
	var schema json.RawMessage
	if params != nil {
		if strings.TrimSpace(params.Mode) != "" {
			mode = params.Mode
		}
		message = params.Message
		rawURL = params.URL
		elicitationID = params.ElicitationID
		if params.RequestedSchema != nil {
			data, err := json.Marshal(params.RequestedSchema)
			if err == nil && string(data) != "null" {
				schema = data
			}
		}
	}
	if mode != "form" && mode != "url" {
		return &sdk.ElicitResult{Action: "decline"}, nil
	}
	id, err := randomURLSafe(18)
	if err != nil {
		return nil, err
	}
	pending := &pendingElicitation{
		id:       id,
		server:   s.name,
		mode:     mode,
		response: make(chan ElicitationResolveRequest, 1),
	}
	manager := s.runtime.manager
	manager.registerPendingElicitation(pending)
	defer manager.removePendingElicitation(id)

	manager.emit("mcp:elicitation_request", ElicitationEvent{
		ID:              id,
		Server:          s.name,
		Mode:            mode,
		Message:         message,
		URL:             rawURL,
		Host:            urlHost(rawURL),
		ElicitationID:   elicitationID,
		RequestedSchema: schema,
	})

	waitCtx, cancel := context.WithTimeout(ctx, elicitationTimeout)
	defer cancel()
	select {
	case reply := <-pending.response:
		action := normalizeElicitationAction(reply.Action)
		if action == "accept" && mode == "url" && rawURL != "" {
			manager.openBrowser(context.Background(), rawURL)
		}
		return &sdk.ElicitResult{Action: action, Content: reply.Content}, nil
	case <-waitCtx.Done():
		if ctx.Err() != nil {
			return &sdk.ElicitResult{Action: "cancel"}, nil
		}
		return &sdk.ElicitResult{Action: "cancel"}, nil
	}
}

func (m *Manager) registerPendingElicitation(pending *pendingElicitation) {
	m.pendingElicitationMu.Lock()
	defer m.pendingElicitationMu.Unlock()
	m.pendingElicitations[pending.id] = pending
}

func (m *Manager) removePendingElicitation(id string) {
	m.pendingElicitationMu.Lock()
	defer m.pendingElicitationMu.Unlock()
	delete(m.pendingElicitations, id)
}

func (m *Manager) ResolveElicitation(req ElicitationResolveRequest) error {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return fmt.Errorf("elicitation id is required")
	}
	action := normalizeElicitationAction(req.Action)
	m.pendingElicitationMu.Lock()
	pending := m.pendingElicitations[id]
	m.pendingElicitationMu.Unlock()
	if pending == nil {
		return fmt.Errorf("elicitation request not found or already resolved")
	}
	select {
	case pending.response <- ElicitationResolveRequest{ID: id, Action: action, Content: req.Content}:
		return nil
	default:
		return fmt.Errorf("elicitation request already resolved")
	}
}

func (m *Manager) cancelPendingElicitations() {
	m.pendingElicitationMu.Lock()
	defer m.pendingElicitationMu.Unlock()
	for id, pending := range m.pendingElicitations {
		select {
		case pending.response <- ElicitationResolveRequest{ID: id, Action: "cancel"}:
		default:
		}
		delete(m.pendingElicitations, id)
	}
}

func normalizeElicitationAction(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "accept", "decline", "cancel":
		return strings.ToLower(strings.TrimSpace(action))
	default:
		return "cancel"
	}
}
