package subagent

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
)

func TestEventLogSeqMonotonicAndInMemory(t *testing.T) {
	// dataDir="" → in-memory only, no file.
	log := NewEventLog("agent-1", "chat-1", "")
	if log.Path() != "" {
		t.Fatalf("Path = %q, want empty (in-memory)", log.Path())
	}

	s1 := log.RecordSpawn(AgentSpawnedPayload{AgentType: "Explore", Prompt: "find X"})
	s2 := log.RecordToolCall(ToolCalledPayload{ToolName: "Grep", ToolUseID: "t1"})
	s3 := log.RecordToolReturn(ToolReturnedPayload{ToolUseID: "t1"})
	if s1 != 1 || s2 != 2 || s3 != 3 {
		t.Fatalf("seqs = %d,%d,%d, want 1,2,3", s1, s2, s3)
	}

	events := log.Events()
	if len(events) != 3 {
		t.Fatalf("Events len = %d, want 3", len(events))
	}
	if events[0].Type != EventAgentSpawned {
		t.Errorf("events[0].Type = %q, want agent_spawned", events[0].Type)
	}
	// Mutating the snapshot must not affect the log.
	events[0] = nil
	if log.Events()[0] == nil {
		t.Error("Events() returned a non-copy: snapshot mutation leaked into log")
	}
}

func TestEventLogCausalLinking(t *testing.T) {
	log := NewEventLog("agent-1", "chat-1", "")
	callSeq := log.RecordToolCall(ToolCalledPayload{ToolName: "Read", ToolUseID: "use-42"})
	log.RecordToolReturn(ToolReturnedPayload{ToolUseID: "use-42", IsError: true})

	events := log.Events()
	ret := events[len(events)-1]
	if ret.Type != EventToolReturned {
		t.Fatalf("last event type = %q, want tool_returned", ret.Type)
	}
	if ret.ParentSeq != callSeq {
		t.Errorf("tool_returned ParentSeq = %d, want %d (its tool_called)", ret.ParentSeq, callSeq)
	}
}

func TestEventLogToolReturnUnknownIDHasNoParent(t *testing.T) {
	log := NewEventLog("agent-1", "chat-1", "")
	log.RecordToolReturn(ToolReturnedPayload{ToolUseID: "never-called"})
	ret := log.Events()[0]
	if ret.ParentSeq != 0 {
		t.Errorf("ParentSeq = %d, want 0 for an unmatched tool return", ret.ParentSeq)
	}
}

func TestEventLogPersistsJSONL(t *testing.T) {
	dataDir := t.TempDir()
	log := NewEventLog("agent-x", "chat-x", dataDir)
	if log.Path() == "" {
		t.Fatal("Path is empty, want a persistence file")
	}
	log.RecordSpawn(AgentSpawnedPayload{AgentType: "Plan"})
	log.RecordToolCall(ToolCalledPayload{ToolName: "Glob", ToolUseID: "g1"})
	log.RecordTerminal(AgentTerminatedPayload{Status: StatusCompleted, DurationMs: 5})
	log.Close()

	f, err := os.Open(log.Path())
	if err != nil {
		t.Fatalf("open events file: %v", err)
	}
	defer f.Close()

	var decoded []*Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var ev Event
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			t.Fatalf("unmarshal line: %v", err)
		}
		decoded = append(decoded, &ev)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan events file: %v", err)
	}
	if len(decoded) != 3 {
		t.Fatalf("persisted %d events, want 3", len(decoded))
	}
	if decoded[0].Type != EventAgentSpawned || decoded[2].Type != EventAgentTerminated {
		t.Errorf("persisted types = %q..%q, want spawn..terminated", decoded[0].Type, decoded[2].Type)
	}
}

func TestEventLogSpawnPayloadPersistsHierarchy(t *testing.T) {
	log := NewEventLog("agent-child", "root-chat", "")
	log.RecordSpawn(AgentSpawnedPayload{
		AgentType:       "Explore",
		Prompt:          "inspect",
		RootChatID:      "root-chat",
		ParentAgentID:   "agent-parent",
		ParentToolUseID: "toolu-agent",
		Depth:           2,
	})

	var payload AgentSpawnedPayload
	if err := json.Unmarshal(log.Events()[0].Payload, &payload); err != nil {
		t.Fatalf("unmarshal spawn payload: %v", err)
	}
	if payload.RootChatID != "root-chat" || payload.ParentAgentID != "agent-parent" || payload.ParentToolUseID != "toolu-agent" || payload.Depth != 2 {
		t.Fatalf("hierarchy payload = %#v, want root/parent/tool/depth", payload)
	}
}

func TestEventLogPreviewTruncation(t *testing.T) {
	log := NewEventLog("a", "c", "")
	long := make([]byte, contentPreviewLimit+50)
	for i := range long {
		long[i] = 'x'
	}
	log.RecordToolReturn(ToolReturnedPayload{ToolUseID: "t", ContentPreview: string(long)})

	var p ToolReturnedPayload
	if err := json.Unmarshal(log.Events()[0].Payload, &p); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	// contentPreviewLimit runes + the ellipsis rune.
	if got := len([]rune(p.ContentPreview)); got != contentPreviewLimit+1 {
		t.Errorf("preview rune len = %d, want %d", got, contentPreviewLimit+1)
	}
}

func TestReplayReconstructsState(t *testing.T) {
	log := NewEventLog("agent-r", "chat-r", "")
	log.RecordSpawn(AgentSpawnedPayload{AgentType: "general-purpose", Prompt: "do work"})
	log.RecordToolCall(ToolCalledPayload{ToolName: "Read", ToolUseID: "a"})
	log.RecordToolReturn(ToolReturnedPayload{ToolUseID: "a"})
	log.RecordToolCall(ToolCalledPayload{ToolName: "Edit", ToolUseID: "b"})
	log.RecordToolReturn(ToolReturnedPayload{ToolUseID: "b", IsError: true})
	log.RecordToolCall(ToolCalledPayload{ToolName: "Bash", ToolUseID: "c"}) // no return → pending
	log.RecordSchemaValidationFailed("missing required field summary")
	log.RecordResultSubmitted(json.RawMessage(`{"summary":"done"}`))
	log.RecordTerminal(AgentTerminatedPayload{Status: StatusCompleted, ToolUseCount: 3})

	st := Replay(log.Events())

	if st.AgentID != "agent-r" {
		t.Errorf("AgentID = %q, want agent-r", st.AgentID)
	}
	if st.AgentType != "general-purpose" {
		t.Errorf("AgentType = %q, want general-purpose", st.AgentType)
	}
	if st.ToolCalls != 3 {
		t.Errorf("ToolCalls = %d, want 3", st.ToolCalls)
	}
	if st.ToolErrors != 1 {
		t.Errorf("ToolErrors = %d, want 1", st.ToolErrors)
	}
	if st.PendingTools != 1 {
		t.Errorf("PendingTools = %d, want 1 (Bash has no return)", st.PendingTools)
	}
	if st.SchemaValidationFailures != 1 {
		t.Errorf("SchemaValidationFailures = %d, want 1", st.SchemaValidationFailures)
	}
	if string(st.StructuredResult) != `{"summary":"done"}` {
		t.Errorf("StructuredResult = %s, want {\"summary\":\"done\"}", st.StructuredResult)
	}
	if !st.Terminated || st.Status != StatusCompleted {
		t.Errorf("Terminated=%v Status=%q, want true/completed", st.Terminated, st.Status)
	}
	if st.EventCount != 9 {
		t.Errorf("EventCount = %d, want 9", st.EventCount)
	}
}

func TestReplayCountsMailboxTraffic(t *testing.T) {
	log := NewEventLog("agent-m", "chat-m", "")
	log.RecordSpawn(AgentSpawnedPayload{AgentType: "Explore"})
	log.RecordMessageReceived(MessageReceivedPayload{MessageID: "in1", FromName: "general-purpose", Kind: MessageKindText, Preview: "look here"})
	log.RecordMessageReceived(MessageReceivedPayload{MessageID: "in2", FromName: "user", Kind: MessageKindText})
	log.RecordMessageSent(MessageSentPayload{MessageID: "out1", ToName: "Plan", Kind: MessageKindText, Preview: "done"})

	st := Replay(log.Events())
	if st.MessagesReceived != 2 {
		t.Errorf("MessagesReceived = %d, want 2", st.MessagesReceived)
	}
	if st.MessagesSent != 1 {
		t.Errorf("MessagesSent = %d, want 1", st.MessagesSent)
	}
}

func TestReplayEmptyIsRunning(t *testing.T) {
	st := Replay(nil)
	if st.Terminated {
		t.Error("empty replay should not be terminated")
	}
	if st.Status != StatusRunning {
		t.Errorf("Status = %q, want running", st.Status)
	}
}
