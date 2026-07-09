package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Manager manages sessions for a data directory
type Manager struct {
	dataDir     string
	indexPath   string
	index       *IndexRW
	transcripts map[string]*TranscriptWriter // chatID → writer
	transMu     sync.Mutex
	closed      bool
}

// NewManager creates a new session manager
func NewManager(dataDir string) (*Manager, error) {
	// Ensure sessions directory exists
	sessionsDir := resolveSessionsDir(dataDir)
	if err := os.MkdirAll(sessionsDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create sessions dir: %w", err)
	}

	indexPath := resolveSessionsIndexPath(dataDir)
	index, err := NewIndexRW(indexPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create index: %w", err)
	}

	// Migrate old-format sessions (flat .jsonl files) to new directory structure
	if err := migrateOldSessions(sessionsDir, index); err != nil {
		fmt.Printf("warning: failed to migrate old sessions: %v\n", err)
	}

	return &Manager{
		dataDir:     dataDir,
		indexPath:   indexPath,
		index:       index,
		transcripts: make(map[string]*TranscriptWriter),
	}, nil
}

// migrateOldSessions migrates old-format session files (sessions/<id>.jsonl)
// to the new directory structure (sessions/<id>/session.jsonl).
func migrateOldSessions(sessionsDir string, index *IndexRW) error {
	entries, err := os.ReadDir(sessionsDir)
	if err != nil {
		return fmt.Errorf("read sessions dir: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}

		// Extract chatID from filename: "<chatID>.jsonl"
		chatID := strings.TrimSuffix(entry.Name(), ".jsonl")

		oldPath := filepath.Join(sessionsDir, entry.Name())
		sessionDir := filepath.Join(sessionsDir, chatID)
		newPath := filepath.Join(sessionDir, "session.jsonl")

		// Skip if new-format directory already exists
		if _, err := os.Stat(newPath); err == nil {
			continue
		}

		if err := os.MkdirAll(sessionDir, 0755); err != nil {
			fmt.Printf("warning: failed to create session dir %s: %v\n", sessionDir, err)
			continue
		}

		if err := os.Rename(oldPath, newPath); err != nil {
			fmt.Printf("warning: failed to migrate %s: %v\n", oldPath, err)
			continue
		}

		// Update TranscriptPath in index for this session
		idxEntry := index.Get(chatID)
		if idxEntry != nil {
			idxEntry.TranscriptPath = filepath.Join(chatID, "session.jsonl")
			if err := index.Set(chatID, idxEntry); err != nil {
				fmt.Printf("warning: failed to update index for %s: %v\n", chatID, err)
			}
		}
	}

	return nil
}

// getTranscriptWriter gets or creates a transcript writer for a session. The
// entry determines whether the transcript lives in the global or a project
// directory.
func (m *Manager) getTranscriptWriter(chatID string, entry *SessionEntry) (*TranscriptWriter, error) {
	m.transMu.Lock()
	defer m.transMu.Unlock()

	if writer, ok := m.transcripts[chatID]; ok {
		return writer, nil
	}

	transcriptPath := resolveSessionTranscriptPath(m.dataDir, entry, chatID)
	writer, err := OpenTranscript(transcriptPath)
	if err != nil {
		return nil, err
	}

	m.transcripts[chatID] = writer
	return writer, nil
}

// CreateSession creates a new session using chatID as both the index key
// and the directory name.
func (m *Manager) CreateSession(chatID, title, model, sessionType, projectID, projectPath, sandboxPath string) (*SessionEntry, error) {
	now := nowMs()

	// TranscriptPath is a non-empty marker; the real path is recomputed from the
	// entry (project-aware) on read.
	relativePath := filepath.Join(chatID, "session.jsonl")
	entry := &SessionEntry{
		UpdatedAt:      now,
		CreatedAt:      now,
		Title:          title,
		TranscriptPath: relativePath,
		Model:          model,
		TotalTokens:    0,
		TurnCount:      0,
		SessionType:    sessionType,
		ProjectID:      projectID,
		ProjectPath:    projectPath,
		SandboxPath:    sandboxPath,
	}

	// Create the session directory in its project-aware location.
	sessionDir := resolveSessionDir(m.dataDir, entry, chatID)
	if err := os.MkdirAll(sessionDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create session dir: %w", err)
	}

	if err := m.index.Set(chatID, entry); err != nil {
		return nil, fmt.Errorf("failed to save index: %w", err)
	}

	return entry, nil
}

// GetSession returns a session entry by key
func (m *Manager) GetSession(chatID string) (*SessionEntry, error) {
	entry := m.index.Get(chatID)
	if entry == nil {
		return nil, fmt.Errorf("session not found: %s", chatID)
	}
	return entry, nil
}

// AppendMessage appends a message to a session's transcript
func (m *Manager) AppendMessage(chatID string, msg *TranscriptMessage) (string, error) {
	entry := m.index.Get(chatID)
	if entry == nil {
		return "", fmt.Errorf("session not found: %s", chatID)
	}

	writer, err := m.getTranscriptWriter(chatID, entry)
	if err != nil {
		return "", fmt.Errorf("failed to open transcript: %w", err)
	}

	id, err := writer.Append(msg)
	if err != nil {
		return "", fmt.Errorf("failed to append message: %w", err)
	}

	// Update session metadata
	entry.UpdatedAt = nowMs()
	if err := m.index.Set(chatID, entry); err != nil {
		// Log but don't fail - message was already written
		fmt.Printf("warning: failed to update session timestamp: %v\n", err)
	}

	return id, nil
}

// GetMessages returns all messages for a session (reconstructed from .jsonl)
func (m *Manager) GetMessages(chatID string) ([]*TranscriptMessage, error) {
	entry := m.index.Get(chatID)
	if entry == nil {
		return nil, fmt.Errorf("session not found: %s", chatID)
	}

	if entry.TranscriptPath == "" {
		return []*TranscriptMessage{}, nil
	}

	transcriptPath := resolveSessionTranscriptPath(m.dataDir, entry, chatID)
	return ReadTranscript(transcriptPath)
}

// ReplaceMessages replaces all messages for a session, overwriting the transcript
func (m *Manager) ReplaceMessages(chatID string, msgs []*TranscriptMessage) error {
	entry := m.index.Get(chatID)
	if entry == nil {
		return fmt.Errorf("session not found: %s", chatID)
	}

	m.transMu.Lock()
	if writer, ok := m.transcripts[chatID]; ok {
		writer.Close()
		delete(m.transcripts, chatID)
	}
	m.transMu.Unlock()

	transcriptPath := resolveSessionTranscriptPath(m.dataDir, entry, chatID)
	if err := WriteTranscript(transcriptPath, msgs); err != nil {
		return fmt.Errorf("failed to write transcript: %w", err)
	}

	entry.UpdatedAt = nowMs()
	return m.index.Set(chatID, entry)
}

// UpdateSession updates session metadata
func (m *Manager) UpdateSession(chatID string, update func(*SessionEntry)) error {
	entry := m.index.Get(chatID)
	if entry == nil {
		return fmt.Errorf("session not found: %s", chatID)
	}

	update(entry)
	entry.UpdatedAt = nowMs()
	return m.index.Set(chatID, entry)
}

// ListSessions returns all session entries
func (m *Manager) ListSessions() []*SessionEntry {
	return m.index.List()
}

// ListSessionsWithKeys returns all session entries with their keys
func (m *Manager) ListSessionsWithKeys() map[string]*SessionEntry {
	return m.index.ListWithKeys()
}

// Close closes all transcript writers
func (m *Manager) Close() error {
	m.transMu.Lock()
	defer m.transMu.Unlock()

	for _, writer := range m.transcripts {
		writer.Close()
	}
	m.transcripts = make(map[string]*TranscriptWriter)
	m.closed = true
	return nil
}

// DeleteSession deletes a session and its directory
func (m *Manager) DeleteSession(chatID string) error {
	entry := m.index.Get(chatID)
	if entry == nil {
		return fmt.Errorf("session not found: %s", chatID)
	}

	// Remove from index
	if err := m.index.Delete(chatID); err != nil {
		return fmt.Errorf("failed to delete from index: %w", err)
	}

	// Close transcript writer if open
	m.transMu.Lock()
	if writer, ok := m.transcripts[chatID]; ok {
		writer.Close()
		delete(m.transcripts, chatID)
	}
	m.transMu.Unlock()

	// Delete the session directory in its project-aware location.
	sessionDir := resolveSessionDir(m.dataDir, entry, chatID)
	if err := os.RemoveAll(sessionDir); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to delete session dir: %w", err)
	}

	return nil
}

// nowMs returns current time in Unix milliseconds
func nowMs() int64 {
	return time.Now().UnixMilli()
}
