package subagent

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/tools"
)

func TestNotifyAgentSpawnedCallsCallbacks(t *testing.T) {
	oldHook := TranscriptUpdateHook
	defer func() { TranscriptUpdateHook = oldHook }()

	var spawned struct {
		id          string
		agentType   string
		description string
	}
	var transcript struct {
		rootChatID string
		agentID    string
	}
	TranscriptUpdateHook = func(rootChatID, agentID string) {
		transcript.rootChatID = rootChatID
		transcript.agentID = agentID
	}

	notifyAgentSpawned(&RunConfig{
		ParentChatID: "parent-chat",
		Description:  "inspect code",
		OnSpawn: func(agentID, agentType, description string) {
			spawned.id = agentID
			spawned.agentType = agentType
			spawned.description = description
		},
	}, "agent-123", "Explore")

	if spawned.id != "agent-123" || spawned.agentType != "Explore" || spawned.description != "inspect code" {
		t.Fatalf("spawned = %#v, want callback metadata", spawned)
	}
	if transcript.rootChatID != "parent-chat" || transcript.agentID != "agent-123" {
		t.Fatalf("transcript update = %#v, want parent-chat/agent-123", transcript)
	}
}

func TestCaptureStructuredOutputExtractsLastSubmit(t *testing.T) {
	resp := &agent.AgentResponse{
		ToolCalls: []*agent.ToolCall{
			{ToolName: "Read", Input: map[string]interface{}{"file_path": "x"}},
			{
				ToolName: submitResultToolName,
				Input:    map[string]interface{}{"summary": "done", "steps": []interface{}{"a"}},
				Result:   tools.NewToolResult("Result recorded."),
			},
		},
	}

	raw := captureStructuredOutput(resp)
	if raw == nil {
		t.Fatal("expected structured output, got nil")
	}
	var got map[string]interface{}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got["summary"] != "done" {
		t.Fatalf("summary = %v, want done", got["summary"])
	}
}

func TestCaptureStructuredOutputSkipsErrorResult(t *testing.T) {
	resp := &agent.AgentResponse{
		ToolCalls: []*agent.ToolCall{
			{
				ToolName: submitResultToolName,
				Input:    map[string]interface{}{"summary": "bad"},
				Result:   tools.NewToolError("submit_result rejected: missing steps"),
			},
		},
	}

	if raw := captureStructuredOutput(resp); raw != nil {
		t.Fatalf("expected nil for error-only submit_result, got %s", raw)
	}
}

func TestCaptureStructuredOutputNoSubmit(t *testing.T) {
	resp := &agent.AgentResponse{
		ToolCalls: []*agent.ToolCall{
			{ToolName: "Read", Input: map[string]interface{}{"file_path": "x"}},
		},
	}

	if raw := captureStructuredOutput(resp); raw != nil {
		t.Fatalf("expected nil when no submit_result call, got %s", raw)
	}
}

func TestSubAgentResultFromRunResultPreservesErrorMessage(t *testing.T) {
	result := subAgentResultFromRunResult(&RunResult{
		Success: false,
		Error:   "provider exhausted retries",
		Status:  StatusFailed,
	})

	if result == nil {
		t.Fatal("expected result, got nil")
	}
	if !result.IsError {
		t.Fatal("expected IsError for failed run")
	}
	if result.ErrorMessage != "provider exhausted retries" {
		t.Fatalf("ErrorMessage = %q, want provider exhausted retries", result.ErrorMessage)
	}
}

func TestUpdateAgentMetadataStatusPreservesHierarchy(t *testing.T) {
	dataDir := t.TempDir()
	rootChatID := "root-chat"
	agentID := "child-agent"
	if err := WriteAgentMetadata(dataDir, rootChatID, agentID, &AgentMetadata{
		AgentType:       "Explore",
		Description:     "nested inspect",
		Status:          string(StatusRunning),
		RootChatID:      rootChatID,
		ParentAgentID:   "parent-agent",
		ParentToolUseID: "toolu-agent",
		Depth:           2,
	}); err != nil {
		t.Fatal(err)
	}

	updateAgentMetadataStatus(dataDir, rootChatID, agentID, StatusCompleted, time.Unix(10, 0))

	got, err := ReadAgentMetadata(dataDir, rootChatID, agentID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != string(StatusCompleted) || got.CompletedAt == "" {
		t.Fatalf("status fields = %q/%q, want completed with completedAt", got.Status, got.CompletedAt)
	}
	if got.RootChatID != rootChatID || got.ParentAgentID != "parent-agent" || got.ParentToolUseID != "toolu-agent" || got.Depth != 2 {
		t.Fatalf("hierarchy metadata = %#v, want preserved root/parent/tool/depth", got)
	}
}
