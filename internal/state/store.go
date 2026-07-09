package state

import (
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state/projects"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/types"
)

// SessionStore implements StateStore using sessions.Manager for persistence.
// Persistence is append-only: new messages are appended to transcript files.
// The only purpose of persistence is to recover sessions on restart.
type SessionStore struct {
	*InMemoryStore // embeds in-memory store for Chats map
	sessions       *sessions.Manager
	projectsMgr    *projects.Manager
	dataDir        string
	mu             sync.RWMutex
}

// NewSessionStore creates a new session-based store
func NewSessionStore(dataDir string) (*SessionStore, error) {
	manager, err := sessions.NewManager(dataDir)
	if err != nil {
		return nil, fmt.Errorf("create session manager: %w", err)
	}

	projectsMgr, err := projects.NewManager(dataDir)
	if err != nil {
		return nil, fmt.Errorf("create projects manager: %w", err)
	}

	store := &SessionStore{
		InMemoryStore: NewInMemoryStore(),
		sessions:      manager,
		projectsMgr:   projectsMgr,
		dataDir:       dataDir,
	}

	// Load existing sessions from disk
	if err := store.loadFromDisk(); err != nil {
		fmt.Printf("warning: failed to load sessions from disk: %v\n", err)
	}

	return store, nil
}

// loadFromDisk loads all sessions and projects from disk into in-memory state
func (s *SessionStore) loadFromDisk() error {
	// Load projects
	projectEntries := s.projectsMgr.ListProjectsWithKeys()
	for id, entry := range projectEntries {
		s.state.Projects[id] = &Project{
			ID:                entry.ID,
			Name:              entry.Name,
			Path:              entry.Path,
			DefaultModel:      entry.DefaultModel,
			PermissionProfile: entry.PermissionProfile,
			GitURL:            entry.GitURL,
			DefaultBranch:     entry.DefaultBranch,
			CreatedAt:         time.UnixMilli(entry.CreatedAt),
			UpdatedAt:         time.UnixMilli(entry.UpdatedAt),
		}
	}

	sessionEntries := s.sessions.ListSessionsWithKeys()

	for chatID, entry := range sessionEntries {
		chat := &Chat{
			ID:          chatID,
			Title:       entry.Title,
			CreatedAt:   time.UnixMilli(entry.CreatedAt),
			UpdatedAt:   time.UnixMilli(entry.UpdatedAt),
			Messages:    make([]*message.AgentMessage, 0),
			SessionType: entry.SessionType,
			ProjectID:   entry.ProjectID,
			ProjectPath: entry.ProjectPath,
			SandboxPath: entry.SandboxPath,
		}
		if entry.PinnedAt > 0 {
			chat.PinnedAt = time.UnixMilli(entry.PinnedAt)
		}
		if entry.ArchivedAt > 0 {
			chat.ArchivedAt = time.UnixMilli(entry.ArchivedAt)
		}

		// Load messages from transcript
		msgs, err := s.sessions.GetMessages(chatID)
		if err != nil {
			fmt.Printf("warning: failed to load messages for session %s: %v\n", chatID, err)
			continue
		}

		fhState := filehistory.NewState()
		for _, msg := range msgs {
			if msg.Type == filehistory.TranscriptEntryType {
				if msg.FileHistorySnapshot != nil {
					applyFileHistoryTranscriptEntry(fhState, msg)
				}
				continue
			}
			agentMsg := &message.AgentMessage{
				ID:                   msg.ID,
				Type:                 msg.Type,
				Role:                 msg.Role,
				Subtype:              msg.Subtype,
				Content:              msg.Content,
				OriginalInput:        msg.OriginalInput,
				Timestamp:            time.UnixMilli(msg.Timestamp),
				IsMeta:               msg.IsMeta,
				ToolUseID:            msg.ToolUseID,
				ToolName:             msg.ToolName,
				ProcessingDurationMs: msg.ProcessingDurationMs,
				Usage:                usageFromTranscript(msg.Usage),
				ContentBlocks:        convertContentBlocksFromSessions(msg.ContentBlocks),
			}
			chat.Messages = append(chat.Messages, agentMsg)
		}

		// Load session rules
		rules, err := sessions.LoadSessionRules(s.dataDir, chatID)
		if err != nil {
			fmt.Printf("warning: failed to load rules for session %s: %v\n", chatID, err)
		}
		chat.SessionRules = rules

		s.InMemoryStore.state.Chats[chatID] = chat

		if len(fhState.Snapshots) > 0 {
			if s.InMemoryStore.state.FileHistory == nil {
				s.InMemoryStore.state.FileHistory = make(map[string]*filehistory.State)
			}
			s.InMemoryStore.state.FileHistory[chatID] = fhState
		}
	}

	return nil
}

// SetState atomically updates in-memory state only
// Persistence is handled separately via MessagePersistence interface
func (s *SessionStore) SetState(update func(*AppState) *AppState) error {
	return s.InMemoryStore.SetState(update)
}

// messageToTranscript converts an AgentMessage to a TranscriptMessage for persistence
func (s *SessionStore) messageToTranscript(msg *message.AgentMessage) *sessions.TranscriptMessage {
	if msg == nil {
		return nil
	}
	transcriptMsg := &sessions.TranscriptMessage{
		ID:                   msg.ID,
		Type:                 msg.Type,
		Role:                 msg.Role,
		Subtype:              msg.Subtype,
		Content:              msg.Content,
		OriginalInput:        msg.OriginalInput,
		OriginalMessageID:    msg.OriginalMessageID,
		Timestamp:            msg.Timestamp.UnixMilli(),
		ToolUseID:            msg.ToolUseID,
		ToolName:             msg.ToolName,
		ProcessingDurationMs: msg.ProcessingDurationMs,
		Usage:                usageToTranscript(msg.Usage),
		CompactMarker:        compactMarkerToTranscript(msg.CompactMarker),
		IsMeta:               msg.IsMeta,
		ContentBlocks:        convertContentBlocksToSessions(msg.ContentBlocks),
	}

	// Set role if not already set
	if transcriptMsg.Role == "" {
		switch msg.Type {
		case string(types.MessageTypeUser):
			transcriptMsg.Role = string(types.MessageTypeUser)
		case string(types.MessageTypeAssistant):
			transcriptMsg.Role = string(types.MessageTypeAssistant)
		case string(types.MessageTypeSystem):
			transcriptMsg.Role = string(types.MessageTypeSystem)
		case string(types.MessageTypeToolResult):
			transcriptMsg.Role = string(types.MessageTypeToolResult)
		}
	}

	return transcriptMsg
}

// convertContentBlocksToSessions converts message.ContentBlocks to sessions.ContentBlocks
func convertContentBlocksToSessions(blocks []message.ContentBlock) []sessions.ContentBlock {
	if len(blocks) == 0 {
		return nil
	}
	result := make([]sessions.ContentBlock, 0, len(blocks))
	for _, b := range blocks {
		sessionBlock := sessions.ContentBlock{Type: b.Type, Text: b.Text, Thinking: b.Thinking}
		if b.ToolCall != nil {
			sessionBlock.ToolCall = &sessions.ToolCallBlock{
				ID:    b.ToolCall.ID,
				Name:  b.ToolCall.Name,
				Input: b.ToolCall.Input,
			}
		}
		if b.ToolResult != nil {
			sessionBlock.ToolResult = &sessions.ToolResultBlock{
				ToolUseID: b.ToolResult.ToolUseID,
				Content:   b.ToolResult.Content,
				IsError:   b.ToolResult.IsError,
				Metadata:  b.ToolResult.Metadata,
			}
		}
		if b.Image != nil {
			sessionBlock.Image = &sessions.ImageBlock{
				AttachmentID: b.Image.AttachmentID,
				Name:         b.Image.Name,
				MimeType:     b.Image.MimeType,
				SizeBytes:    b.Image.SizeBytes,
				AssetRelPath: b.Image.AssetRelPath,
				Summary:      b.Image.Summary,
			}
		}
		if b.File != nil {
			sessionBlock.File = &sessions.FileBlock{
				AttachmentID: b.File.AttachmentID,
				Name:         b.File.Name,
				MimeType:     b.File.MimeType,
				SizeBytes:    b.File.SizeBytes,
				AssetRelPath: b.File.AssetRelPath,
			}
		}
		// Interactive block fields
		sessionBlock.PlanFilePath = b.PlanFilePath
		sessionBlock.PlanApprovalID = b.PlanApprovalID
		sessionBlock.PlanContent = b.PlanContent
		sessionBlock.PlanApproved = b.PlanApproved
		sessionBlock.QuestionID = b.QuestionID
		if len(b.Questions) > 0 {
			qs := make([]sessions.ContentBlockQuestion, 0, len(b.Questions))
			for _, q := range b.Questions {
				qOpts := make([]sessions.ContentBlockQuestionOption, 0, len(q.Options))
				for _, o := range q.Options {
					qOpts = append(qOpts, sessions.ContentBlockQuestionOption{
						Label:       o.Label,
						Description: o.Description,
						Preview:     o.Preview,
					})
				}
				qs = append(qs, sessions.ContentBlockQuestion{
					Question:    q.Question,
					Header:      q.Header,
					Options:     qOpts,
					MultiSelect: q.MultiSelect,
				})
			}
			sessionBlock.Questions = qs
		}
		if len(b.Answers) > 0 {
			sessionBlock.Answers = b.Answers
		}
		result = append(result, sessionBlock)
	}
	return result
}

// convertContentBlocksFromSessions converts sessions.ContentBlocks to message.ContentBlocks
func convertContentBlocksFromSessions(blocks []sessions.ContentBlock) []message.ContentBlock {
	if len(blocks) == 0 {
		return nil
	}
	result := make([]message.ContentBlock, 0, len(blocks))
	for _, b := range blocks {
		msgBlock := message.ContentBlock{Type: b.Type, Text: b.Text, Thinking: b.Thinking}
		if b.ToolCall != nil {
			msgBlock.ToolCall = &message.ToolCallBlockData{
				ID:    b.ToolCall.ID,
				Name:  b.ToolCall.Name,
				Input: b.ToolCall.Input,
			}
		}
		if b.ToolResult != nil {
			msgBlock.ToolResult = &message.ToolResultBlockData{
				ToolUseID: b.ToolResult.ToolUseID,
				Content:   b.ToolResult.Content,
				IsError:   b.ToolResult.IsError,
				Metadata:  b.ToolResult.Metadata,
			}
		}
		if b.Image != nil {
			msgBlock.Image = &message.ImageBlockData{
				AttachmentID: b.Image.AttachmentID,
				Name:         b.Image.Name,
				MimeType:     b.Image.MimeType,
				SizeBytes:    b.Image.SizeBytes,
				AssetRelPath: b.Image.AssetRelPath,
				Summary:      b.Image.Summary,
			}
		}
		if b.File != nil {
			msgBlock.File = &message.FileBlockData{
				AttachmentID: b.File.AttachmentID,
				Name:         b.File.Name,
				MimeType:     b.File.MimeType,
				SizeBytes:    b.File.SizeBytes,
				AssetRelPath: b.File.AssetRelPath,
			}
		}
		// Interactive block fields
		msgBlock.PlanFilePath = b.PlanFilePath
		msgBlock.PlanApprovalID = b.PlanApprovalID
		msgBlock.PlanContent = b.PlanContent
		msgBlock.PlanApproved = b.PlanApproved
		msgBlock.QuestionID = b.QuestionID
		if len(b.Questions) > 0 {
			opts := make([]message.ContentBlockQuestion, 0, len(b.Questions))
			for _, q := range b.Questions {
				qOpts := make([]message.ContentBlockQuestionOption, 0, len(q.Options))
				for _, o := range q.Options {
					qOpts = append(qOpts, message.ContentBlockQuestionOption{
						Label:       o.Label,
						Description: o.Description,
						Preview:     o.Preview,
					})
				}
				opts = append(opts, message.ContentBlockQuestion{
					Question:    q.Question,
					Header:      q.Header,
					Options:     qOpts,
					MultiSelect: q.MultiSelect,
				})
			}
			msgBlock.Questions = opts
		}
		if len(b.Answers) > 0 {
			msgBlock.Answers = b.Answers
		}
		result = append(result, msgBlock)
	}
	return result
}

// GetChatLock implements StateStore GetChatLock
func (s *SessionStore) GetChatLock(chatID string) *sync.Mutex {
	return s.InMemoryStore.GetChatLock(chatID)
}

// Close closes the session manager
func (s *SessionStore) Close() error {
	return s.sessions.Close()
}

// AppendMessages implements MessagePersistence.AppendMessages
func (s *SessionStore) AppendMessages(chatID string, messages []*message.AgentMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Try to get existing session
	entry, err := s.sessions.GetSession(chatID)
	if err != nil {
		// Session doesn't exist, create it with fields from in-memory Chat
		state, _ := s.GetState()
		var title, sessionType, projectID, projectPath, sandboxPath string
		if chat := state.Chats[chatID]; chat != nil {
			title = chat.Title
			sessionType = chat.SessionType
			projectID = chat.ProjectID
			projectPath = chat.ProjectPath
			sandboxPath = chat.SandboxPath
		}
		entry, err = s.sessions.CreateSession(chatID, title, "", sessionType, projectID, projectPath, sandboxPath)
		if err != nil {
			return fmt.Errorf("failed to create session: %w", err)
		}
	}

	for _, msg := range messages {
		transcriptMsg := s.messageToTranscript(msg)
		if transcriptMsg == nil {
			continue
		}
		if _, err := s.sessions.AppendMessage(chatID, transcriptMsg); err != nil {
			return fmt.Errorf("failed to append message: %w", err)
		}
	}

	entry.UpdatedAt = time.Now().UnixMilli()
	return s.sessions.UpdateSession(chatID, func(e *sessions.SessionEntry) {
		e.UpdatedAt = entry.UpdatedAt
	})
}

// ReplaceMessages implements MessagePersistence.ReplaceMessages
func (s *SessionStore) ReplaceMessages(chatID string, messages []*message.AgentMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.sessions.GetSession(chatID); err != nil {
		state, _ := s.GetState()
		var title, sessionType, projectID, projectPath, sandboxPath string
		if chat := state.Chats[chatID]; chat != nil {
			title = chat.Title
			sessionType = chat.SessionType
			projectID = chat.ProjectID
			projectPath = chat.ProjectPath
			sandboxPath = chat.SandboxPath
		}
		if _, createErr := s.sessions.CreateSession(chatID, title, "", sessionType, projectID, projectPath, sandboxPath); createErr != nil {
			return fmt.Errorf("failed to create session: %w", createErr)
		}
	}

	transcriptMsgs := make([]*sessions.TranscriptMessage, 0, len(messages))
	for _, msg := range messages {
		transcriptMsg := s.messageToTranscript(msg)
		if transcriptMsg == nil {
			continue
		}
		transcriptMsgs = append(transcriptMsgs, transcriptMsg)
		if snapshot := s.fileHistorySnapshotForMessageLocked(chatID, transcriptMsg.ID); snapshot != nil {
			transcriptMsgs = append(transcriptMsgs, snapshot)
		}
	}

	return s.sessions.ReplaceMessages(chatID, transcriptMsgs)
}

func (s *SessionStore) RecordFileHistorySnapshot(chatID string, snapshot *filehistory.Snapshot) error {
	if snapshot == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	isSnapshotUpdate := s.fileHistorySnapshotForMessageLocked(chatID, snapshot.MessageID) != nil
	entry := &sessions.TranscriptMessage{
		ID:                  snapshot.MessageID + ":file-history",
		Type:                filehistory.TranscriptEntryType,
		Role:                "system",
		Timestamp:           snapshot.Timestamp.UnixMilli(),
		IsMeta:              true,
		FileHistorySnapshot: snapshot,
		IsSnapshotUpdate:    isSnapshotUpdate,
	}
	_, err := s.sessions.AppendMessage(chatID, entry)
	return err
}

func (s *SessionStore) RemoveFileHistorySnapshots(chatID string, messageIDs []string) error {
	if len(messageIDs) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	remove := make(map[string]struct{}, len(messageIDs))
	for _, id := range messageIDs {
		if id != "" {
			remove[id] = struct{}{}
		}
	}
	if len(remove) == 0 {
		return nil
	}

	msgs, err := s.sessions.GetMessages(chatID)
	if err != nil {
		return fmt.Errorf("failed to get messages for file history removal: %w", err)
	}
	filtered := msgs[:0]
	for _, msg := range msgs {
		if msg.Type == filehistory.TranscriptEntryType && msg.FileHistorySnapshot != nil {
			if _, ok := remove[msg.FileHistorySnapshot.MessageID]; ok {
				continue
			}
		}
		filtered = append(filtered, msg)
	}
	return s.sessions.ReplaceMessages(chatID, filtered)
}

func (s *SessionStore) fileHistorySnapshotForMessageLocked(chatID, messageID string) *sessions.TranscriptMessage {
	msgs, err := s.sessions.GetMessages(chatID)
	if err != nil {
		return nil
	}
	var found *sessions.TranscriptMessage
	for _, msg := range msgs {
		if msg.Type == filehistory.TranscriptEntryType && msg.FileHistorySnapshot != nil && msg.FileHistorySnapshot.MessageID == messageID {
			cp := *msg
			snap := *msg.FileHistorySnapshot
			cp.FileHistorySnapshot = &snap
			found = &cp
		}
	}
	return found
}

// SaveSessionRules saves session rules to disk and updates in-memory state
func (s *SessionStore) SaveSessionRules(chatID string, rules *sessions.SessionRules) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rules.ChatID = chatID
	if err := sessions.SaveSessionRules(s.dataDir, rules); err != nil {
		return err
	}

	// Update in-memory state via SetState so the original state is modified
	s.InMemoryStore.SetState(func(state *AppState) *AppState {
		if state.Chats[chatID] != nil {
			state.Chats[chatID].SessionRules = rules
		}
		return state
	})
	return nil
}

// GetSessionRules returns session rules for a chat
func (s *SessionStore) GetSessionRules(chatID string) *sessions.SessionRules {
	state, _ := s.GetState()
	if state.Chats[chatID] != nil {
		return state.Chats[chatID].SessionRules
	}
	return nil
}

// GetMessages implements MessagePersistence.GetMessages
func (s *SessionStore) GetMessages(chatID string) ([]*message.AgentMessage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	msgs, err := s.sessions.GetMessages(chatID)
	if err != nil {
		return nil, fmt.Errorf("failed to get messages: %w", err)
	}

	result := make([]*message.AgentMessage, 0, len(msgs))
	for _, msg := range msgs {
		if msg.Type == filehistory.TranscriptEntryType {
			continue
		}
		agentMsg := &message.AgentMessage{
			ID:                   msg.ID,
			Type:                 msg.Type,
			Role:                 msg.Role,
			Subtype:              msg.Subtype,
			Content:              msg.Content,
			OriginalInput:        msg.OriginalInput,
			OriginalMessageID:    msg.OriginalMessageID,
			Timestamp:            time.UnixMilli(msg.Timestamp),
			IsMeta:               msg.IsMeta,
			ToolUseID:            msg.ToolUseID,
			ToolName:             msg.ToolName,
			ProcessingDurationMs: msg.ProcessingDurationMs,
			Usage:                usageFromTranscript(msg.Usage),
			CompactMarker:        compactMarkerFromTranscript(msg.CompactMarker),
			ContentBlocks:        convertContentBlocksFromSessions(msg.ContentBlocks),
		}
		result = append(result, agentMsg)
	}

	return result, nil
}

// UpdateMessage updates a single message in persistent storage by ID.
func (s *SessionStore) UpdateMessage(chatID string, messageID string, msg *message.AgentMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	msgs, err := s.sessions.GetMessages(chatID)
	if err != nil {
		return fmt.Errorf("failed to get messages for update: %w", err)
	}

	found := false
	for i, m := range msgs {
		if m.ID == messageID {
			msgs[i] = s.messageToTranscript(msg)
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("message %s not found in chat %s", messageID, chatID)
	}

	return s.sessions.ReplaceMessages(chatID, interleaveFileHistorySnapshots(msgs))
}

func usageToTranscript(usage *message.TokenUsage) *sessions.TokenUsage {
	if usage == nil {
		return nil
	}
	return &sessions.TokenUsage{
		InputTokens:       usage.InputTokens,
		OutputTokens:      usage.OutputTokens,
		CacheReadTokens:   usage.CacheReadTokens,
		CacheCreateTokens: usage.CacheCreateTokens,
	}
}

func usageFromTranscript(usage *sessions.TokenUsage) *message.TokenUsage {
	if usage == nil {
		return nil
	}
	return &message.TokenUsage{
		InputTokens:       usage.InputTokens,
		OutputTokens:      usage.OutputTokens,
		CacheReadTokens:   usage.CacheReadTokens,
		CacheCreateTokens: usage.CacheCreateTokens,
	}
}

func compactMarkerToTranscript(marker *message.CompactMarker) *sessions.CompactMarker {
	if marker == nil {
		return nil
	}
	var compactedAt int64
	if !marker.CompactedAt.IsZero() {
		compactedAt = marker.CompactedAt.UnixMilli()
	}
	return &sessions.CompactMarker{
		CompactedAt:                compactedAt,
		SummarizedThroughMessageID: marker.SummarizedThroughMessageID,
		RetainedFromMessageID:      marker.RetainedFromMessageID,
		OriginalTokens:             marker.OriginalTokens,
		CompactedTokens:            marker.CompactedTokens,
	}
}

func compactMarkerFromTranscript(marker *sessions.CompactMarker) *message.CompactMarker {
	if marker == nil {
		return nil
	}
	result := &message.CompactMarker{
		SummarizedThroughMessageID: marker.SummarizedThroughMessageID,
		RetainedFromMessageID:      marker.RetainedFromMessageID,
		OriginalTokens:             marker.OriginalTokens,
		CompactedTokens:            marker.CompactedTokens,
	}
	if marker.CompactedAt > 0 {
		result.CompactedAt = time.UnixMilli(marker.CompactedAt)
	}
	return result
}

func interleaveFileHistorySnapshots(msgs []*sessions.TranscriptMessage) []*sessions.TranscriptMessage {
	snapshots := make(map[string]*sessions.TranscriptMessage)
	ordered := make([]*sessions.TranscriptMessage, 0, len(msgs))
	for _, msg := range msgs {
		if msg.Type == filehistory.TranscriptEntryType && msg.FileHistorySnapshot != nil {
			snapshots[msg.FileHistorySnapshot.MessageID] = msg
			continue
		}
		ordered = append(ordered, msg)
	}
	out := make([]*sessions.TranscriptMessage, 0, len(msgs))
	for _, msg := range ordered {
		out = append(out, msg)
		if snap := snapshots[msg.ID]; snap != nil {
			out = append(out, snap)
		}
	}
	return out
}

func applyFileHistoryTranscriptEntry(fhState *filehistory.State, msg *sessions.TranscriptMessage) {
	if fhState == nil || msg == nil || msg.FileHistorySnapshot == nil {
		return
	}
	if !msg.IsSnapshotUpdate {
		fhState.AddSnapshot(*msg.FileHistorySnapshot)
		return
	}
	for i := len(fhState.Snapshots) - 1; i >= 0; i-- {
		if fhState.Snapshots[i].MessageID == msg.FileHistorySnapshot.MessageID {
			fhState.Snapshots[i] = *msg.FileHistorySnapshot
			return
		}
	}
	fhState.AddSnapshot(*msg.FileHistorySnapshot)
}

// DeleteChat deletes a chat session and its transcript from disk
func (s *SessionStore) DeleteChat(chatID string) error {
	if err := s.sessions.DeleteSession(chatID); err != nil {
		return err
	}
	return nil
}

// DeleteProjectWithSessions deletes a project and all sessions belonging to it.
// It removes the project from the projects index and cascades the deletion
// to every session whose ProjectID matches, cleaning up transcript dirs and
// session rules on disk.
func (s *SessionStore) DeleteProjectWithSessions(projectID string) ([]string, error) {
	// Collect all session IDs that belong to this project
	sessionEntries := s.sessions.ListSessionsWithKeys()
	var deletedSessionIDs []string
	for chatID, entry := range sessionEntries {
		if entry.ProjectID == projectID {
			deletedSessionIDs = append(deletedSessionIDs, chatID)
		}
	}

	// Delete each session (index entry + transcript dir + rules)
	for _, chatID := range deletedSessionIDs {
		if err := s.sessions.DeleteSession(chatID); err != nil {
			slog.Warn("failed to delete session during project cascade", "chatID", chatID, "err", err)
		}
	}

	// Delete the project from the projects index
	if err := s.projectsMgr.DeleteProject(projectID); err != nil {
		return deletedSessionIDs, fmt.Errorf("failed to delete project: %w", err)
	}

	return deletedSessionIDs, nil
}

// ProjectsManager returns the underlying projects manager
func (s *SessionStore) ProjectsManager() *projects.Manager {
	return s.projectsMgr
}

// SessionsManager returns the underlying sessions manager
func (s *SessionStore) SessionsManager() *sessions.Manager {
	return s.sessions
}

// DataDir returns the root data directory for session storage.
func (s *SessionStore) DataDir() string {
	return s.dataDir
}

// DataDirProvider is implemented by stores that expose their data directory.
type DataDirProvider interface {
	DataDir() string
}
