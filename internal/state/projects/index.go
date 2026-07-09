package projects

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type Index map[string]*ProjectEntry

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

func SaveIndex(path string, index Index) error {
	if index == nil {
		index = make(Index)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	tmpPath := path + ".tmp"
	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal index: %w", err)
	}

	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write temp file: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("failed to rename temp file: %w", err)
	}

	return nil
}

type IndexRW struct {
	path  string
	index Index
	mu    sync.RWMutex
}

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

func (irw *IndexRW) Get(key string) *ProjectEntry {
	irw.mu.RLock()
	defer irw.mu.RUnlock()
	return irw.index[key]
}

func (irw *IndexRW) GetByPath(projectPath string) *ProjectEntry {
	irw.mu.RLock()
	defer irw.mu.RUnlock()
	for _, entry := range irw.index {
		if entry.Path == projectPath {
			return entry
		}
	}
	return nil
}

func (irw *IndexRW) Set(key string, entry *ProjectEntry) error {
	irw.mu.Lock()
	defer irw.mu.Unlock()
	irw.index[key] = entry
	return SaveIndex(irw.path, irw.index)
}

func (irw *IndexRW) Delete(key string) error {
	irw.mu.Lock()
	defer irw.mu.Unlock()
	delete(irw.index, key)
	return SaveIndex(irw.path, irw.index)
}

func (irw *IndexRW) List() []*ProjectEntry {
	irw.mu.RLock()
	defer irw.mu.RUnlock()
	result := make([]*ProjectEntry, 0, len(irw.index))
	for _, entry := range irw.index {
		result = append(result, entry)
	}
	return result
}

func (irw *IndexRW) ListWithKeys() map[string]*ProjectEntry {
	irw.mu.RLock()
	defer irw.mu.RUnlock()
	result := make(map[string]*ProjectEntry, len(irw.index))
	for key, entry := range irw.index {
		result[key] = entry
	}
	return result
}
