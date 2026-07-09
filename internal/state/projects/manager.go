package projects

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Manager struct {
	dataDir string
	index   *IndexRW
}

func NewManager(dataDir string) (*Manager, error) {
	projectsDir := resolveProjectsDir(dataDir)
	if err := os.MkdirAll(projectsDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create projects dir: %w", err)
	}

	indexPath := resolveProjectsIndexPath(dataDir)
	index, err := NewIndexRW(indexPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create index: %w", err)
	}

	return &Manager{
		dataDir: dataDir,
		index:   index,
	}, nil
}

func (m *Manager) CreateProject(name, projectPath string) (*ProjectEntry, error) {
	absPath, err := filepath.Abs(projectPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve path: %w", err)
	}

	if info, err := os.Stat(absPath); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("project path is not a valid directory: %s", absPath)
	}

	existing := m.index.GetByPath(absPath)
	if existing != nil {
		return existing, nil
	}

	now := time.Now().UnixMilli()
	projectID := uuid.New().String()

	gitInfo := DetectGitInfo(absPath)

	entry := &ProjectEntry{
		ID:        projectID,
		Name:      name,
		Path:      absPath,
		CreatedAt: now,
		UpdatedAt: now,
	}

	if gitInfo != nil {
		entry.DefaultBranch = gitInfo.DefaultBranch
		entry.GitURL = gitInfo.URL
	}

	if err := m.index.Set(projectID, entry); err != nil {
		return nil, fmt.Errorf("failed to save index: %w", err)
	}

	return entry, nil
}

func (m *Manager) GetProject(projectID string) *ProjectEntry {
	return m.index.Get(projectID)
}

func (m *Manager) GetProjectByPath(projectPath string) *ProjectEntry {
	return m.index.GetByPath(projectPath)
}

func (m *Manager) ListProjects() []*ProjectEntry {
	return m.index.List()
}

func (m *Manager) ListProjectsWithKeys() map[string]*ProjectEntry {
	return m.index.ListWithKeys()
}

func (m *Manager) UpdateProject(projectID string, update func(*ProjectEntry)) error {
	entry := m.index.Get(projectID)
	if entry == nil {
		return fmt.Errorf("project not found: %s", projectID)
	}

	update(entry)
	entry.UpdatedAt = time.Now().UnixMilli()

	return m.index.Set(projectID, entry)
}

func (m *Manager) DeleteProject(projectID string) error {
	entry := m.index.Get(projectID)
	if entry == nil {
		return fmt.Errorf("project not found: %s", projectID)
	}

	return m.index.Delete(projectID)
}

func DetectGitInfo(projectPath string) *GitRepoInfo {
	info := &GitRepoInfo{}

	if out, err := exec.Command("git", "-C", projectPath, "remote", "get-url", "origin").Output(); err == nil {
		info.URL = strings.TrimSpace(string(out))
	}

	if out, err := exec.Command("git", "-C", projectPath, "symbolic-ref", "--short", "HEAD").Output(); err == nil {
		info.DefaultBranch = strings.TrimSpace(string(out))
	}

	if info.URL == "" && info.DefaultBranch == "" {
		return nil
	}

	return info
}
