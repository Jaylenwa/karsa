package app

import (
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/agent/subagent"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
)

func TestGetSubAgentTranscriptReadsRunningRegistrySnapshot(t *testing.T) {
	dataDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	parentChatID := "parent-running"
	agentID := "agent-running"
	recorder := subagent.NewTranscriptRecorder(agentID, parentChatID, "")
	recorder.Record(&message.AgentMessage{
		ID:        "m1",
		Type:      "assistant",
		Role:      "assistant",
		Content:   "working",
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{{
			Type: string(message.ContentBlockTypeText),
			Text: "working",
		}},
	})

	reg := subagent.GlobalSubAgentRegistry
	_ = reg.Register(&subagent.SubAgentEntry{
		ID:              agentID,
		AgentType:       "Explore",
		Description:     "inspect files",
		ParentID:        parentChatID,
		ParentAgentID:   "parent-agent",
		ParentToolUseID: "toolu-agent",
		Status:          subagent.StatusRunning,
		StartedAt:       time.Now(),
		Transcript:      recorder,
	})
	defer reg.Unregister(agentID)

	app := &App{store: store, dataDir: dataDir}
	resp, err := app.GetSubAgentTranscript(parentChatID, agentID)
	if err != nil {
		t.Fatalf("GetSubAgentTranscript: %v", err)
	}
	if resp.AgentID != agentID || resp.ParentChatID != parentChatID {
		t.Fatalf("response ids = %q/%q, want %q/%q", resp.AgentID, resp.ParentChatID, agentID, parentChatID)
	}
	if resp.ParentAgentID != "parent-agent" || resp.ParentToolUseID != "toolu-agent" {
		t.Fatalf("response parent fields = %q/%q, want parent-agent/toolu-agent", resp.ParentAgentID, resp.ParentToolUseID)
	}
	if resp.AgentType != "Explore" || resp.Description != "inspect files" || resp.Status != "running" {
		t.Fatalf("metadata = %q/%q/%q", resp.AgentType, resp.Description, resp.Status)
	}
	if len(resp.Messages) != 1 || resp.Messages[0].Content != "working" {
		t.Fatalf("messages = %#v, want one restored assistant message", resp.Messages)
	}
}

func TestGetSubAgentTranscriptReadsPersistedSidechain(t *testing.T) {
	dataDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	parentChatID := "parent-persisted"
	agentID := "agent-persisted"
	recorder := subagent.NewTranscriptRecorder(agentID, parentChatID, dataDir)
	recorder.Record(&message.AgentMessage{
		ID:        "u1",
		Type:      "user",
		Role:      "user",
		Content:   "go inspect",
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{{
			Type: string(message.ContentBlockTypeText),
			Text: "go inspect",
		}},
	})
	recorder.Record(&message.AgentMessage{
		ID:        "a1",
		Type:      "assistant",
		Role:      "assistant",
		Content:   "done",
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{{
			Type: string(message.ContentBlockTypeText),
			Text: "done",
		}},
	})
	recorder.Close()
	if err := subagent.WriteAgentMetadata(dataDir, parentChatID, agentID, &subagent.AgentMetadata{
		AgentType:   "Plan",
		Description: "make plan",
		Status:      "completed",
		StartedAt:   "2026-01-01T00:00:00Z",
		CompletedAt: "2026-01-01T00:00:05Z",
	}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store, dataDir: dataDir}
	resp, err := app.GetSubAgentTranscript(parentChatID, agentID)
	if err != nil {
		t.Fatalf("GetSubAgentTranscript: %v", err)
	}
	if resp.AgentType != "Plan" || resp.Description != "make plan" {
		t.Fatalf("metadata = %q/%q", resp.AgentType, resp.Description)
	}
	if resp.Status != "completed" || resp.StartedAt == "" || resp.CompletedAt == "" {
		t.Fatalf("status/timestamps = %q/%q/%q", resp.Status, resp.StartedAt, resp.CompletedAt)
	}
	if len(resp.Messages) != 2 {
		t.Fatalf("message count = %d, want 2", len(resp.Messages))
	}
	if resp.Messages[0].Content != "go inspect" || resp.Messages[1].Content != "done" {
		t.Fatalf("messages = %#v", resp.Messages)
	}
}

func TestGetSubAgentTranscriptReadsNestedPersistedSidechainFromRootSession(t *testing.T) {
	dataDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	rootChatID := "root-persisted"
	parentAgentID := "parent-agent"
	childAgentID := "child-agent"
	recorder := subagent.NewTranscriptRecorder(childAgentID, rootChatID, dataDir)
	recorder.Record(&message.AgentMessage{
		ID:        "u1",
		Type:      "user",
		Role:      "user",
		Content:   "inspect nested",
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{{
			Type: string(message.ContentBlockTypeText),
			Text: "inspect nested",
		}},
	})
	recorder.Close()
	if err := subagent.WriteAgentMetadata(dataDir, rootChatID, childAgentID, &subagent.AgentMetadata{
		AgentType:       "Explore",
		Description:     "nested inspect",
		Status:          "completed",
		RootChatID:      rootChatID,
		ParentAgentID:   parentAgentID,
		ParentToolUseID: "toolu-nested",
		Depth:           2,
	}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store, dataDir: dataDir}
	resp, err := app.GetSubAgentTranscript(rootChatID, childAgentID)
	if err != nil {
		t.Fatalf("GetSubAgentTranscript: %v", err)
	}
	if resp.ParentChatID != rootChatID || resp.ParentAgentID != parentAgentID || resp.ParentToolUseID != "toolu-nested" {
		t.Fatalf("parent fields = %q/%q/%q, want root/parent/tool", resp.ParentChatID, resp.ParentAgentID, resp.ParentToolUseID)
	}
	if resp.AgentType != "Explore" || resp.Description != "nested inspect" {
		t.Fatalf("metadata = %q/%q, want Explore/nested inspect", resp.AgentType, resp.Description)
	}
	if len(resp.Messages) != 1 || resp.Messages[0].Content != "inspect nested" {
		t.Fatalf("messages = %#v, want nested transcript message", resp.Messages)
	}
}

func TestGetSubAgentTranscriptRejectsWrongParent(t *testing.T) {
	dataDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	agentID := "agent-wrong-parent"
	reg := subagent.GlobalSubAgentRegistry
	_ = reg.Register(&subagent.SubAgentEntry{
		ID:        agentID,
		AgentType: "Explore",
		ParentID:  "actual-parent",
		Status:    subagent.StatusRunning,
	})
	defer reg.Unregister(agentID)

	app := &App{store: store, dataDir: dataDir}
	if _, err := app.GetSubAgentTranscript("other-parent", agentID); err == nil {
		t.Fatal("expected wrong-parent error")
	}
}
