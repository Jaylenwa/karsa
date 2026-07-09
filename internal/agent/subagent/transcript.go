package subagent

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state/sessions"
)

// TranscriptRecorder records sub-agent sidechain messages to an independent
// file (<dataDir>/sessions/<parentChatID>/subagents/agent-<agentID>.jsonl).
// This is the zero-pollution design: sub-agent messages never touch the main
// state store (Chats map) or the main session transcript. The main session
// list never sees sub-agent entries, and reloading a session never creates
// ghost sub-agent chats.
//
// The recorder also maintains an in-memory message list used by the sub-agent
// Engine for LLM context building (via the Messages() method).
type TranscriptRecorder struct {
	agentID      string
	parentChatID string
	dataDir      string
	mu           sync.Mutex
	msgs         []*message.AgentMessage
	writer       *sessions.TranscriptWriter
	path         string
}

// NewTranscriptRecorder creates a new recorder that writes to an independent
// sidechain file. dataDir and parentChatID are used to compute the file path.
// If dataDir is empty, messages are only kept in memory (not persisted).
func NewTranscriptRecorder(agentID, parentChatID, dataDir string) *TranscriptRecorder {
	r := &TranscriptRecorder{
		agentID:      agentID,
		parentChatID: parentChatID,
		dataDir:      dataDir,
		msgs:         make([]*message.AgentMessage, 0),
	}

	if dataDir != "" {
		r.path = resolveSidechainPath(dataDir, parentChatID, agentID)
		if err := r.openWriter(); err != nil {
			slog.Warn("transcript_recorder: failed to open sidechain file, messages will be in-memory only", "agentID", agentID, "error", err)
			r.path = ""
		}
	}

	return r
}

// resolveSidechainPath returns the file path for a sub-agent's sidechain
// transcript, under the parent session's directory (project-aware):
// <sessionDir>/subagents/agent-<agentID>.jsonl
func resolveSidechainPath(dataDir, parentChatID, agentID string) string {
	return filepath.Join(sessions.ResolveSessionDir(dataDir, parentChatID), "subagents", "agent-"+agentID+".jsonl")
}

// openWriter opens or creates the sidechain transcript file.
func (r *TranscriptRecorder) openWriter() error {
	dir := filepath.Dir(r.path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	w, err := sessions.OpenTranscript(r.path)
	if err != nil {
		return err
	}
	r.writer = w
	return nil
}

// Record appends a single message to the transcript and persists it.
func (r *TranscriptRecorder) Record(msg *message.AgentMessage) {
	r.mu.Lock()
	r.msgs = append(r.msgs, msg)
	r.persistOne(msg)
	r.mu.Unlock()
	r.notifyUpdated()
}

// RecordBatch appends multiple messages to the transcript and persists them.
func (r *TranscriptRecorder) RecordBatch(msgs []*message.AgentMessage) {
	if len(msgs) == 0 {
		return
	}
	r.mu.Lock()
	r.msgs = append(r.msgs, msgs...)
	r.persistBatch(msgs)
	r.mu.Unlock()
	r.notifyUpdated()
}

func (r *TranscriptRecorder) ReplaceMessages(msgs []*message.AgentMessage) {
	r.mu.Lock()
	r.msgs = append([]*message.AgentMessage(nil), msgs...)
	r.replaceTranscriptLocked(msgs)
	r.mu.Unlock()
	r.notifyUpdated()
}

// Messages returns a copy of all recorded messages (for LLM context building).
func (r *TranscriptRecorder) Messages() []*message.AgentMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*message.AgentMessage, len(r.msgs))
	copy(out, r.msgs)
	return out
}

// AgentID returns the agent ID this recorder is associated with.
func (r *TranscriptRecorder) AgentID() string {
	return r.agentID
}

// Len returns the number of recorded messages.
func (r *TranscriptRecorder) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.msgs)
}

// Close flushes and closes the sidechain file writer.
func (r *TranscriptRecorder) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.writer != nil {
		if err := r.writer.Close(); err != nil {
			slog.Warn("transcript_recorder: failed to close sidechain file", "agentID", r.agentID, "error", err)
		}
		r.writer = nil
	}
}

// Path returns the sidechain file path (empty if not persisted).
func (r *TranscriptRecorder) Path() string {
	return r.path
}

func (r *TranscriptRecorder) notifyUpdated() {
	if r.agentID == "" || r.parentChatID == "" {
		return
	}
	emitTranscriptUpdate(r.parentChatID, r.agentID)
}

// persistOne writes a single message to the sidechain file.
func (r *TranscriptRecorder) persistOne(msg *message.AgentMessage) {
	if r.writer == nil {
		return
	}
	tm := agentMsgToTranscriptMsg(msg)
	if _, err := r.writer.Append(tm); err != nil {
		slog.Warn("transcript_recorder: failed to persist message", "agentID", r.agentID, "error", err)
	}
}

// persistBatch writes multiple messages to the sidechain file.
func (r *TranscriptRecorder) persistBatch(msgs []*message.AgentMessage) {
	if r.writer == nil || len(msgs) == 0 {
		return
	}
	tms := make([]*sessions.TranscriptMessage, len(msgs))
	for i, m := range msgs {
		tms[i] = agentMsgToTranscriptMsg(m)
	}
	if _, err := r.writer.AppendBatch(tms); err != nil {
		slog.Warn("transcript_recorder: failed to persist batch", "agentID", r.agentID, "error", err)
	}
}

func (r *TranscriptRecorder) replaceTranscriptLocked(msgs []*message.AgentMessage) {
	if r.path == "" {
		return
	}
	if r.writer != nil {
		if err := r.writer.Close(); err != nil {
			slog.Warn("transcript_recorder: failed to close sidechain before replace", "agentID", r.agentID, "error", err)
		}
		r.writer = nil
	}
	tms := make([]*sessions.TranscriptMessage, 0, len(msgs))
	for _, msg := range msgs {
		if tm := agentMsgToTranscriptMsg(msg); tm != nil {
			tms = append(tms, tm)
		}
	}
	if err := sessions.WriteTranscript(r.path, tms); err != nil {
		slog.Warn("transcript_recorder: failed to replace sidechain transcript", "agentID", r.agentID, "error", err)
		return
	}
	if err := r.openWriter(); err != nil {
		slog.Warn("transcript_recorder: failed to reopen sidechain transcript", "agentID", r.agentID, "error", err)
	}
}

// agentMsgToTranscriptMsg converts an AgentMessage to a TranscriptMessage for
// sidechain persistence. This mirrors SessionStore.messageToTranscript but is
// self-contained to avoid importing the state store.
func agentMsgToTranscriptMsg(msg *message.AgentMessage) *sessions.TranscriptMessage {
	if msg == nil {
		return nil
	}
	tm := &sessions.TranscriptMessage{
		ID:                msg.ID,
		Type:              msg.Type,
		Role:              msg.Role,
		Subtype:           msg.Subtype,
		Content:           msg.Content,
		OriginalInput:     msg.OriginalInput,
		OriginalMessageID: msg.OriginalMessageID,
		Timestamp:         msg.Timestamp.UnixMilli(),
		ToolUseID:         msg.ToolUseID,
		ToolName:          msg.ToolName,
		IsMeta:            msg.IsMeta,
	}
	if msg.CompactMarker != nil {
		if !msg.CompactMarker.CompactedAt.IsZero() {
			tm.CompactMarker = &sessions.CompactMarker{
				CompactedAt: msg.CompactMarker.CompactedAt.UnixMilli(),
			}
		} else {
			tm.CompactMarker = &sessions.CompactMarker{}
		}
		tm.CompactMarker.SummarizedThroughMessageID = msg.CompactMarker.SummarizedThroughMessageID
		tm.CompactMarker.RetainedFromMessageID = msg.CompactMarker.RetainedFromMessageID
		tm.CompactMarker.OriginalTokens = msg.CompactMarker.OriginalTokens
		tm.CompactMarker.CompactedTokens = msg.CompactMarker.CompactedTokens
	}
	if len(msg.ContentBlocks) > 0 {
		tm.ContentBlocks = make([]sessions.ContentBlock, len(msg.ContentBlocks))
		for i, b := range msg.ContentBlocks {
			tm.ContentBlocks[i] = sessions.ContentBlock{Type: b.Type, Text: b.Text, Thinking: b.Thinking}
			if b.ToolCall != nil {
				tm.ContentBlocks[i].ToolCall = &sessions.ToolCallBlock{
					ID:    b.ToolCall.ID,
					Name:  b.ToolCall.Name,
					Input: b.ToolCall.Input,
				}
			}
			if b.ToolResult != nil {
				tm.ContentBlocks[i].ToolResult = &sessions.ToolResultBlock{
					ToolUseID: b.ToolResult.ToolUseID,
					Content:   b.ToolResult.Content,
					IsError:   b.ToolResult.IsError,
					Metadata:  b.ToolResult.Metadata,
				}
			}
			if b.Image != nil {
				tm.ContentBlocks[i].Image = &sessions.ImageBlock{
					AttachmentID: b.Image.AttachmentID,
					Name:         b.Image.Name,
					MimeType:     b.Image.MimeType,
					SizeBytes:    b.Image.SizeBytes,
					AssetRelPath: b.Image.AssetRelPath,
					Summary:      b.Image.Summary,
				}
			}
			if b.File != nil {
				tm.ContentBlocks[i].File = &sessions.FileBlock{
					AttachmentID: b.File.AttachmentID,
					Name:         b.File.Name,
					MimeType:     b.File.MimeType,
					SizeBytes:    b.File.SizeBytes,
					AssetRelPath: b.File.AssetRelPath,
				}
			}
		}
	}
	return tm
}

// WriteAgentMetadata persists the agentType used to launch a subagent.
// Read by resume to route correctly when subagent_type is omitted.
// Stored as a sidecar .meta.json file next to the sidechain transcript.
func WriteAgentMetadata(dataDir, parentChatID, agentID string, metadata *AgentMetadata) error {
	if dataDir == "" {
		return nil
	}
	path := resolveSidechainPath(dataDir, parentChatID, agentID)
	metaPath := path[:len(path)-len(".jsonl")] + ".meta.json"
	dir := filepath.Dir(metaPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	return os.WriteFile(metaPath, data, 0644)
}

// ReadAgentMetadata loads metadata persisted beside a sub-agent sidechain
// transcript. A missing file returns an empty metadata object.
func ReadAgentMetadata(dataDir, parentChatID, agentID string) (*AgentMetadata, error) {
	if dataDir == "" {
		return &AgentMetadata{}, nil
	}
	path := resolveSidechainPath(dataDir, parentChatID, agentID)
	metaPath := path[:len(path)-len(".jsonl")] + ".meta.json"
	data, err := os.ReadFile(metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return &AgentMetadata{}, nil
		}
		return nil, err
	}
	var metadata AgentMetadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return nil, err
	}
	return &metadata, nil
}

// ReadAgentTranscript loads a persisted sub-agent sidechain transcript.
func ReadAgentTranscript(dataDir, parentChatID, agentID string) ([]*sessions.TranscriptMessage, error) {
	if dataDir == "" {
		return []*sessions.TranscriptMessage{}, nil
	}
	return sessions.ReadTranscript(resolveSidechainPath(dataDir, parentChatID, agentID))
}

// AgentTranscriptExists reports whether a sidechain transcript has been
// persisted for this parent/agent pair.
func AgentTranscriptExists(dataDir, parentChatID, agentID string) bool {
	if dataDir == "" {
		return false
	}
	_, err := os.Stat(resolveSidechainPath(dataDir, parentChatID, agentID))
	return err == nil
}

// AgentMetadata holds metadata about a sub-agent launch, persisted alongside
// the sidechain transcript for resume support.
type AgentMetadata struct {
	AgentType       string `json:"agentType"`
	Description     string `json:"description,omitempty"`
	Status          string `json:"status,omitempty"`
	StartedAt       string `json:"startedAt,omitempty"`
	CompletedAt     string `json:"completedAt,omitempty"`
	RootChatID      string `json:"rootChatId,omitempty"`
	ParentAgentID   string `json:"parentAgentId,omitempty"`
	ParentToolUseID string `json:"parentToolUseId,omitempty"`
	Depth           int    `json:"depth,omitempty"`
}
