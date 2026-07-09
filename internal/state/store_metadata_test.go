package state

import (
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/message"
)

func TestSessionStorePersistsToolResultMetadata(t *testing.T) {
	store, err := NewSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	chatID := "metadata-chat"
	msg := &message.AgentMessage{
		ID:        "tr1",
		Type:      "tool_result",
		Role:      "tool_result",
		ToolUseID: "tool-1",
		ToolName:  "Agent",
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{{
			Type: string(message.ContentBlockTypeToolResult),
			ToolResult: &message.ToolResultBlockData{
				ToolUseID: "tool-1",
				Content:   `{"id":"agent-1"}`,
				Metadata: map[string]interface{}{
					"agent_id":   "agent-1",
					"agent_type": "Explore",
				},
			},
		}},
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{msg}); err != nil {
		t.Fatal(err)
	}

	reloaded, err := NewSessionStore(store.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := reloaded.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages len = %d, want 1", len(messages))
	}
	got := messages[0].ContentBlocks[0].ToolResult.Metadata
	if got["agent_id"] != "agent-1" || got["agent_type"] != "Explore" {
		t.Fatalf("metadata = %#v", got)
	}
}
