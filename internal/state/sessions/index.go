package sessions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Index represents the sessions.json file content
// key = chatID
type Index map[string]*SessionEntry

// LoadIndex loads sessions.json
func LoadIndex(path string) (Index, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return make(Index), nil
		}
		return nil, fmt.Errorf("failed to read index: %w", err)
	}

	var index Index
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf("failed to parse index: %w", err)
	}

	if index == nil {
		index = make(Index)
	}
	return index, nil
}

// SaveIndex atomically writes sessions.json
func SaveIndex(path string, index Index) error {
	if index == nil {
		index = make(Index)
	}

	// Ensure directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	// Write to temp file first for atomicity
	tmpPath := path + ".tmp"
	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal index: %w", err)
	}

	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write temp file: %w", err)
	}

	// Atomic rename
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("failed to rename temp file: %w", err)
	}

	return nil
}

// normalizeChatID normalizes a chat ID for lookup
func normalizeChatID(key string) string {
	return strings.ToLower(strings.TrimSpace(key))
}

// IndexRW provides thread-safe read/write access to an index
type IndexRW struct {
	path  string
	index Index
	mu    sync.RWMutex
}

// NewIndexRW creates a new thread-safe index reader/writer
func NewIndexRW(path string) (*IndexRW, error) {
	index, err := LoadIndex(path)
	if err != nil {
		return nil, err
	}
	return &IndexRW{
		path:  path,
		index: index,
	}, nil
}

// Get returns a session entry by key
func (irw *IndexRW) Get(key string) *SessionEntry {
	irw.mu.RLock()
	defer irw.mu.RUnlock()
	return irw.index[normalizeChatID(key)]
}

// Set sets a session entry
func (irw *IndexRW) Set(key string, entry *SessionEntry) error {
	irw.mu.Lock()
	defer irw.mu.Unlock()
	irw.index[normalizeChatID(key)] = entry
	return SaveIndex(irw.path, irw.index)
}

// Delete removes a session entry
func (irw *IndexRW) Delete(key string) error {
	irw.mu.Lock()
	defer irw.mu.Unlock()
	delete(irw.index, normalizeChatID(key))
	return SaveIndex(irw.path, irw.index)
}

// List returns all session entries
func (irw *IndexRW) List() []*SessionEntry {
	irw.mu.RLock()
	defer irw.mu.RUnlock()
	result := make([]*SessionEntry, 0, len(irw.index))
	for _, entry := range irw.index {
		result = append(result, entry)
	}
	return result
}

// ListWithKeys returns all session entries with their keys
func (irw *IndexRW) ListWithKeys() map[string]*SessionEntry {
	irw.mu.RLock()
	defer irw.mu.RUnlock()
	result := make(map[string]*SessionEntry, len(irw.index))
	for key, entry := range irw.index {
		result[normalizeChatID(key)] = entry
	}
	return result
}
