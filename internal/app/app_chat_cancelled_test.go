package app

import (
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
)

// TestGetChatMarksOrphanedToolCallCancelled verifies the read-side fallback: an
// assistant tool_call with no matching tool_result and no active run is rendered
// with a terminal "cancelled" status so the UI stops spinning.
func TestGetChatMarksOrphanedToolCallCancelled(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	chatID := "chat-cancelled"
	user := testMsg("u1", "user", "run a long command")
	assistant := &message.AgentMessage{
		ID:        "a1",
		Type:      "assistant",
		Role:      "assistant",
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{{
			Type:     string(message.ContentBlockTypeToolCall),
			ToolCall: &message.ToolCallBlockData{ID: "call_1", Name: "Bash"},
		}},
	}
	// No tool_result for call_1 — the user aborted before it completed.

	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Title:     "cancelled",
			Messages:  []*message.AgentMessage{user, assistant},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{user, assistant}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	resp, err := app.GetChat(chatID)
	if err != nil {
		t.Fatalf("GetChat failed: %v", err)
	}

	var found bool
	for _, m := range resp.Chat.Messages {
		for _, b := range m.StreamBlocks {
			if b.Type == "tool_call" && b.ID == "call_1" {
				found = true
				if b.Status != "cancelled" {
					t.Errorf("orphaned tool_call status = %q, want cancelled", b.Status)
				}
				if !b.IsError {
					t.Errorf("cancelled tool_call should be marked IsError")
				}
			}
		}
	}
	if !found {
		t.Fatal("tool_call block call_1 not found in GetChat response")
	}
}

func TestGetChatRestoresPlanApprovalIDContentAndCancelledStatus(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	chatID := "chat-plan-cancelled"
	planFilePath := "/tmp/plan.md"
	planContent := "# Plan\n"
	toolUseID := "toolu_plan_submit"
	user := testMsg("u1", "user", "make a plan")
	assistant := &message.AgentMessage{
		ID:        "a1",
		Type:      "assistant",
		Role:      "assistant",
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{
			{
				Type: string(message.ContentBlockTypeToolCall),
				ToolCall: &message.ToolCallBlockData{
					ID:    toolUseID,
					Name:  "PlanSubmit",
					Input: map[string]interface{}{"approved": true},
				},
			},
			{
				Type:           string(message.ContentBlockTypePlanApproval),
				PlanFilePath:   planFilePath,
				PlanApprovalID: toolUseID,
				PlanContent:    planContent,
			},
		},
	}
	toolResult := &message.AgentMessage{
		ID:        "tr1",
		Type:      "tool_result",
		Role:      "user",
		Timestamp: time.Now(),
		ToolUseID: toolUseID,
		ToolName:  "PlanSubmit",
		ContentBlocks: []message.ContentBlock{{
			Type: string(message.ContentBlockTypeToolResult),
			ToolResult: &message.ToolResultBlockData{
				ToolUseID: toolUseID,
				Content:   `{"plan_file_path":"/tmp/plan.md","status":"plan_cancelled"}`,
			},
		}},
	}

	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Title:     "plan",
			Messages:  []*message.AgentMessage{user, assistant, toolResult},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{user, assistant, toolResult}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	resp, err := app.GetChat(chatID)
	if err != nil {
		t.Fatalf("GetChat failed: %v", err)
	}

	var found bool
	for _, m := range resp.Chat.Messages {
		for _, b := range m.StreamBlocks {
			if b.Type != "plan_approval_request" {
				continue
			}
			found = true
			if b.ID != toolUseID {
				t.Fatalf("plan approval id = %q, want %q", b.ID, toolUseID)
			}
			if b.Content != planContent {
				t.Fatalf("plan approval content = %q, want %q", b.Content, planContent)
			}
			if b.Status != "cancelled" {
				t.Fatalf("plan approval status = %q, want cancelled", b.Status)
			}
		}
	}
	if !found {
		t.Fatal("plan_approval_request block not found in GetChat response")
	}
}
