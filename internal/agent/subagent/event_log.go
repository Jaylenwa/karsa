package subagent

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// EventLog is an append-only causal event stream for a single sub-agent run.
// It is the event-sourcing pilot (roadmap phase 2b): every meaningful action is
// recorded as an immutable Event, and the run's state can be reconstructed by
// replaying the log (see Replay in projection.go).
//
// The log keeps events in memory and, when a dataDir is provided, mirrors them
// to a JSONL file alongside the sidechain transcript
// (<sessionDir>/subagents/agent-<agentID>.events.jsonl). It never touches the
// main state store — sub-agent observability stays fully isolated.
type EventLog struct {
	mu      sync.Mutex
	agentID string
	seq     int
	events  []*Event
	path    string
	file    *os.File

	// toolUseSeq maps a tool_use ID to the Seq of its EventToolCalled, so a later
	// EventToolReturned can record its causal parent.
	toolUseSeq map[string]int
}

// NewEventLog creates an event log for agentID. If dataDir is empty, events are
// kept in memory only (not persisted). A failure to open the persistence file
// degrades gracefully to in-memory mode.
func NewEventLog(agentID, parentChatID, dataDir string) *EventLog {
	l := &EventLog{
		agentID:    agentID,
		events:     make([]*Event, 0),
		toolUseSeq: make(map[string]int),
	}
	if dataDir != "" {
		l.path = resolveEventLogPath(dataDir, parentChatID, agentID)
		if err := l.openFile(); err != nil {
			slog.Warn("event_log: failed to open events file, events will be in-memory only",
				"agentID", agentID, "error", err)
			l.path = ""
		}
	}
	return l
}

// resolveEventLogPath returns the JSONL path for an agent's event stream,
// derived from the sidechain transcript path by swapping the suffix.
func resolveEventLogPath(dataDir, parentChatID, agentID string) string {
	base := resolveSidechainPath(dataDir, parentChatID, agentID)
	return strings.TrimSuffix(base, ".jsonl") + ".events.jsonl"
}

func (l *EventLog) openFile() error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	l.file = f
	return nil
}

// append builds, stores, and persists an event. Caller must hold l.mu.
func (l *EventLog) appendLocked(typ EventType, parentSeq int, payload interface{}) *Event {
	l.seq++
	var raw json.RawMessage
	if payload != nil {
		if data, err := json.Marshal(payload); err != nil {
			slog.Warn("event_log: failed to marshal payload", "agentID", l.agentID, "type", typ, "error", err)
		} else {
			raw = data
		}
	}
	ev := &Event{
		Seq:       l.seq,
		AgentID:   l.agentID,
		ParentSeq: parentSeq,
		Type:      typ,
		Timestamp: time.Now(),
		Payload:   raw,
	}
	l.events = append(l.events, ev)
	l.persistLocked(ev)
	return ev
}

func (l *EventLog) persistLocked(ev *Event) {
	if l.file == nil {
		return
	}
	data, err := json.Marshal(ev)
	if err != nil {
		slog.Warn("event_log: failed to marshal event", "agentID", l.agentID, "error", err)
		return
	}
	data = append(data, '\n')
	if _, err := l.file.Write(data); err != nil {
		slog.Warn("event_log: failed to write event", "agentID", l.agentID, "error", err)
	}
}

// RecordSpawn appends the genesis EventAgentSpawned and returns its Seq.
func (l *EventLog) RecordSpawn(p AgentSpawnedPayload) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.appendLocked(EventAgentSpawned, 0, p).Seq
}

// RecordToolCall appends an EventToolCalled and remembers the tool_use ID so a
// later RecordToolReturn can link back to it causally. Returns the event Seq.
func (l *EventLog) RecordToolCall(p ToolCalledPayload) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	ev := l.appendLocked(EventToolCalled, 0, p)
	if p.ToolUseID != "" {
		l.toolUseSeq[p.ToolUseID] = ev.Seq
	}
	return ev.Seq
}

// RecordToolReturn appends an EventToolReturned causally linked to the matching
// EventToolCalled (by tool_use ID), if one was seen.
func (l *EventLog) RecordToolReturn(p ToolReturnedPayload) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	p.ContentPreview = truncatePreview(p.ContentPreview)
	parentSeq := 0
	if p.ToolUseID != "" {
		parentSeq = l.toolUseSeq[p.ToolUseID]
	}
	return l.appendLocked(EventToolReturned, parentSeq, p).Seq
}

// RecordSchemaValidationFailed appends an EventSchemaValidationFailed.
func (l *EventLog) RecordSchemaValidationFailed(errMsg string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.appendLocked(EventSchemaValidationFailed, 0, SchemaValidationFailedPayload{Error: errMsg}).Seq
}

// RecordResultSubmitted appends an EventResultSubmitted carrying the validated result.
func (l *EventLog) RecordResultSubmitted(result json.RawMessage) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.appendLocked(EventResultSubmitted, 0, ResultSubmittedPayload{Result: result}).Seq
}

// RecordMessageSent appends an EventMessageSent on the sender's log.
func (l *EventLog) RecordMessageSent(p MessageSentPayload) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	p.Preview = truncatePreview(p.Preview)
	return l.appendLocked(EventMessageSent, 0, p).Seq
}

// RecordMessageReceived appends an EventMessageReceived on the recipient's log.
func (l *EventLog) RecordMessageReceived(p MessageReceivedPayload) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	p.Preview = truncatePreview(p.Preview)
	return l.appendLocked(EventMessageReceived, 0, p).Seq
}

// RecordTerminal appends the final EventAgentTerminated.
func (l *EventLog) RecordTerminal(p AgentTerminatedPayload) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.appendLocked(EventAgentTerminated, 0, p).Seq
}

// Events returns a snapshot copy of all recorded events.
func (l *EventLog) Events() []*Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]*Event, len(l.events))
	copy(out, l.events)
	return out
}

// Len returns the number of events recorded so far.
func (l *EventLog) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.events)
}

// Path returns the persistence file path (empty when in-memory only).
func (l *EventLog) Path() string {
	return l.path
}

// Close closes the persistence file. Safe to call when in-memory only.
func (l *EventLog) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		if err := l.file.Close(); err != nil {
			slog.Warn("event_log: failed to close events file", "agentID", l.agentID, "error", err)
		}
		l.file = nil
	}
}
