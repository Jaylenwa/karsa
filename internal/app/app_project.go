package app

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/filewatch"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/state/projects"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	globalInstructionsFilename = "AGENTS.md"
	globalInstructionsTemplate = "# Global Instructions\n\n"

	projectInstructionsDirname  = ".karsa"
	projectInstructionsFilename = "AGENTS.md"
	projectInstructionsTemplate = "# Project Instructions\n\n"

	customInstructionsMaxBytes = 512 * 1024
	customInstructionsMaxChars = 24_000
)

// CreateProject creates a new project entry bound to a local folder.
// No session is created — the user starts a session by clicking the project.
func (a *App) CreateProject(title string, projectPath string) api.CreateProjectResponse {
	if projectPath == "" {
		return api.CreateProjectResponse{}
	}

	absProjectPath, err := filepath.Abs(projectPath)
	if err != nil {
		slog.Error("failed to resolve project path", "path", projectPath, "err", err)
		return api.CreateProjectResponse{}
	}

	if info, err := os.Stat(absProjectPath); err != nil || !info.IsDir() {
		slog.Error("project path is not a valid directory", "path", absProjectPath, "err", err)
		return api.CreateProjectResponse{}
	}

	ss, ok := a.store.(*state.SessionStore)
	if !ok {
		slog.Error("store is not a SessionStore")
		return api.CreateProjectResponse{}
	}

	projectEntry, err := ss.ProjectsManager().CreateProject(title, absProjectPath)
	if err != nil {
		slog.Error("failed to create project", "err", err)
		return api.CreateProjectResponse{}
	}

	now := time.Now()

	a.store.SetState(func(s *state.AppState) *state.AppState {
		s.Projects[projectEntry.ID] = &state.Project{
			ID:                projectEntry.ID,
			Name:              projectEntry.Name,
			Path:              projectEntry.Path,
			DefaultModel:      projectEntry.DefaultModel,
			PermissionProfile: projectEntry.PermissionProfile,
			GitURL:            projectEntry.GitURL,
			DefaultBranch:     projectEntry.DefaultBranch,
			CreatedAt:         time.UnixMilli(projectEntry.CreatedAt),
			UpdatedAt:         time.UnixMilli(projectEntry.UpdatedAt),
		}
		s.LastModified = now
		return s
	})

	return api.CreateProjectResponse{
		Project: api.ProjectInfo{
			ID:                projectEntry.ID,
			Name:              projectEntry.Name,
			Path:              projectEntry.Path,
			DefaultModel:      projectEntry.DefaultModel,
			PermissionProfile: projectEntry.PermissionProfile,
			GitURL:            projectEntry.GitURL,
			DefaultBranch:     projectEntry.DefaultBranch,
			CreatedAt:         now.Format(time.RFC3339),
			UpdatedAt:         now.Format(time.RFC3339),
		},
	}
}

// SelectDirectory opens a native folder picker dialog and returns the selected path.
func (a *App) SelectDirectory() string {
	path, err := wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select Project Folder",
	})
	if err != nil {
		slog.Warn("folder picker dialog failed", "err", err)
		return ""
	}
	return path
}

// RenameProject renames a project.
func (a *App) RenameProject(projectID string, name string) (map[string]bool, error) {
	if projectID == "" {
		return nil, fmt.Errorf("project ID is required")
	}

	ss, ok := a.store.(*state.SessionStore)
	if !ok {
		return nil, fmt.Errorf("store is not a SessionStore")
	}

	if err := ss.ProjectsManager().UpdateProject(projectID, func(entry *projects.ProjectEntry) {
		entry.Name = name
	}); err != nil {
		return nil, err
	}

	a.store.SetState(func(s *state.AppState) *state.AppState {
		if p, ok := s.Projects[projectID]; ok {
			p.Name = name
			p.UpdatedAt = time.Now()
		}
		s.LastModified = time.Now()
		return s
	})

	return map[string]bool{"success": true}, nil
}

// DeleteProject deletes a project and all its sessions.
func (a *App) DeleteProject(projectID string) (api.DeleteChatResponse, error) {
	if projectID == "" {
		return api.DeleteChatResponse{}, fmt.Errorf("project ID is required")
	}

	ss, ok := a.store.(*state.SessionStore)
	if !ok {
		return api.DeleteChatResponse{}, fmt.Errorf("store is not a SessionStore")
	}

	// Cascade delete all sessions belonging to this project
	deletedSessionIDs, err := ss.DeleteProjectWithSessions(projectID)
	if err != nil {
		return api.DeleteChatResponse{}, err
	}

	// Remove sessions from in-memory state and clean up engine contexts
	a.store.SetState(func(s *state.AppState) *state.AppState {
		for _, chatID := range deletedSessionIDs {
			delete(s.Chats, chatID)
			delete(s.FileHistory, chatID)
			if s.ActiveChatID == chatID {
				s.ActiveChatID = ""
			}
		}
		delete(s.Projects, projectID)
		s.LastModified = time.Now()
		return s
	})

	if engine, err := a.getEngine(); err == nil {
		for _, chatID := range deletedSessionIDs {
			engine.RemoveSessionPermCtx(chatID)
			engine.RemoveSessionCtx(chatID)
		}
	}

	return api.DeleteChatResponse{Success: true}, nil
}

// ListProjects returns all known projects.
func (a *App) ListProjects() api.ListProjectsResponse {
	appState, err := a.store.GetState()
	if err != nil {
		return api.ListProjectsResponse{}
	}

	projects := make([]api.ProjectInfo, 0, len(appState.Projects))
	for _, p := range appState.Projects {
		projects = append(projects, api.ProjectInfo{
			ID:                p.ID,
			Name:              p.Name,
			Path:              p.Path,
			DefaultModel:      p.DefaultModel,
			PermissionProfile: p.PermissionProfile,
			GitURL:            p.GitURL,
			DefaultBranch:     p.DefaultBranch,
			CreatedAt:         p.CreatedAt.Format(time.RFC3339),
			UpdatedAt:         p.UpdatedAt.Format(time.RFC3339),
		})
	}

	return api.ListProjectsResponse{Projects: projects}
}

// GetGlobalInstructions reads Karsa's global AGENTS.md custom instructions file.
func (a *App) GetGlobalInstructions() api.GlobalInstructionsResponse {
	path, err := resolveGlobalInstructionsPath()
	if err != nil {
		return api.GlobalInstructionsResponse{Success: false, Error: err.Error()}
	}
	if err := rejectSymlink(filepath.Dir(path)); err != nil {
		return api.GlobalInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if err := rejectSymlink(path); err != nil {
		return api.GlobalInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return api.GlobalInstructionsResponse{
				Success: true,
				Path:    path,
				Exists:  false,
				Content: globalInstructionsTemplate,
			}
		}
		return api.GlobalInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if len(data) > customInstructionsMaxBytes {
		return api.GlobalInstructionsResponse{Success: false, Path: path, Exists: true, Error: "AGENTS.md is too large to edit in Karsa"}
	}

	return api.GlobalInstructionsResponse{
		Success: true,
		Path:    path,
		Exists:  true,
		Content: string(data),
	}
}

// SaveGlobalInstructions writes Karsa's global AGENTS.md custom instructions file.
func (a *App) SaveGlobalInstructions(content string) api.GlobalInstructionsResponse {
	path, err := resolveGlobalInstructionsPath()
	if err != nil {
		return api.GlobalInstructionsResponse{Success: false, Error: err.Error()}
	}
	dir := filepath.Dir(path)
	if err := rejectSymlink(dir); err != nil {
		return api.GlobalInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if err := rejectSymlink(path); err != nil {
		return api.GlobalInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if len([]byte(content)) > customInstructionsMaxBytes {
		return api.GlobalInstructionsResponse{Success: false, Path: path, Error: "AGENTS.md is too large to save in Karsa"}
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return api.GlobalInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if err := rejectSymlink(dir); err != nil {
		return api.GlobalInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return api.GlobalInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}

	return api.GlobalInstructionsResponse{
		Success: true,
		Path:    path,
		Exists:  true,
		Content: content,
	}
}

// GetProjectInstructions reads the project's .karsa/AGENTS.md custom instructions file.
func (a *App) GetProjectInstructions(projectID string) api.ProjectInstructionsResponse {
	path, err := a.resolveProjectInstructionsPath(projectID)
	if err != nil {
		return api.ProjectInstructionsResponse{Success: false, Error: err.Error()}
	}
	if err := rejectSymlink(filepath.Dir(path)); err != nil {
		return api.ProjectInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if err := rejectSymlink(path); err != nil {
		return api.ProjectInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return api.ProjectInstructionsResponse{
				Success: true,
				Path:    path,
				Exists:  false,
				Content: projectInstructionsTemplate,
			}
		}
		return api.ProjectInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if len(data) > customInstructionsMaxBytes {
		return api.ProjectInstructionsResponse{Success: false, Path: path, Exists: true, Error: ".karsa/AGENTS.md is too large to edit in Karsa"}
	}

	return api.ProjectInstructionsResponse{
		Success: true,
		Path:    path,
		Exists:  true,
		Content: string(data),
	}
}

// SaveProjectInstructions writes the project's .karsa/AGENTS.md custom instructions file.
func (a *App) SaveProjectInstructions(projectID string, content string) api.ProjectInstructionsResponse {
	path, err := a.resolveProjectInstructionsPath(projectID)
	if err != nil {
		return api.ProjectInstructionsResponse{Success: false, Error: err.Error()}
	}
	dir := filepath.Dir(path)
	if err := rejectSymlink(dir); err != nil {
		return api.ProjectInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if err := rejectSymlink(path); err != nil {
		return api.ProjectInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if len([]byte(content)) > customInstructionsMaxBytes {
		return api.ProjectInstructionsResponse{Success: false, Path: path, Error: ".karsa/AGENTS.md is too large to save in Karsa"}
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return api.ProjectInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if err := rejectSymlink(dir); err != nil {
		return api.ProjectInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return api.ProjectInstructionsResponse{Success: false, Path: path, Error: err.Error()}
	}

	return api.ProjectInstructionsResponse{
		Success: true,
		Path:    path,
		Exists:  true,
		Content: content,
	}
}

func (a *App) resolveProjectInstructionsPath(projectID string) (string, error) {
	if projectID == "" {
		return "", fmt.Errorf("project ID is required")
	}

	ss, ok := a.store.(*state.SessionStore)
	if !ok {
		return "", fmt.Errorf("store is not a SessionStore")
	}

	project := ss.ProjectsManager().GetProject(projectID)
	if project == nil {
		return "", fmt.Errorf("project not found: %s", projectID)
	}

	projectPath, err := filepath.Abs(project.Path)
	if err != nil {
		return "", fmt.Errorf("failed to resolve project path: %w", err)
	}
	if info, err := os.Stat(projectPath); err != nil || !info.IsDir() {
		return "", fmt.Errorf("project path is not a valid directory: %s", projectPath)
	}

	return filepath.Join(projectPath, projectInstructionsDirname, projectInstructionsFilename), nil
}

func resolveGlobalInstructionsPath() (string, error) {
	path := filepath.Join(config.GetConfigDir(), globalInstructionsFilename)
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("failed to resolve global instructions path: %w", err)
	}
	return absPath, nil
}

func rejectSymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s cannot be a symlink", filepath.Base(path))
	}
	return nil
}

func readGlobalInstructionsForPrompt() string {
	path, err := resolveGlobalInstructionsPath()
	if err != nil {
		return ""
	}
	if err := rejectSymlink(filepath.Dir(path)); err != nil {
		return ""
	}
	if err := rejectSymlink(path); err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return ""
	}

	runes := []rune(content)
	if len(runes) > customInstructionsMaxChars {
		content = string(runes[:customInstructionsMaxChars]) + "\n\n[AGENTS.md truncated for context]"
	}

	return "## Global Custom Instructions\n\nThese instructions come from Karsa's global AGENTS.md file. Follow them in every Karsa session.\n\n" + content
}

func readProjectInstructionsForPrompt(projectPath string) string {
	projectPath = strings.TrimSpace(projectPath)
	if projectPath == "" {
		return ""
	}
	absPath, err := filepath.Abs(projectPath)
	if err != nil {
		return ""
	}
	path := filepath.Join(absPath, projectInstructionsDirname, projectInstructionsFilename)
	if err := rejectSymlink(filepath.Dir(path)); err != nil {
		return ""
	}
	if err := rejectSymlink(path); err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return ""
	}

	runes := []rune(content)
	if len(runes) > customInstructionsMaxChars {
		content = string(runes[:customInstructionsMaxChars]) + "\n\n[.karsa/AGENTS.md truncated for context]"
	}

	return "## Project Custom Instructions\n\nThese instructions come from the project's .karsa/AGENTS.md file. Follow them when they apply to this project.\n\n" + content
}

func listFilesUnderRoot(root string, relativePath string) api.ListFilesResponse {
	target, err := filewatch.ResolveChildPath(root, relativePath)
	if err != nil {
		return api.ListFilesResponse{Success: false, Error: err.Error()}
	}

	info, err := os.Stat(target)
	if err != nil {
		return api.ListFilesResponse{Success: false, Error: err.Error()}
	}
	if !info.IsDir() {
		return api.ListFilesResponse{Success: false, Error: "path is not a directory"}
	}

	entries, err := os.ReadDir(target)
	if err != nil {
		return api.ListFilesResponse{Success: false, Error: err.Error()}
	}

	absRoot, _ := filepath.Abs(root)
	files := make([]api.FileTreeEntry, 0, len(entries))
	for _, entry := range entries {
		entryPath := filepath.Join(target, entry.Name())
		entryInfo, err := entry.Info()
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(absRoot, entryPath)
		if err != nil {
			continue
		}
		files = append(files, api.FileTreeEntry{
			Name:         entry.Name(),
			Path:         entryPath,
			RelativePath: filepath.ToSlash(rel),
			IsDir:        entry.IsDir(),
			Size:         entryInfo.Size(),
			ModTime:      entryInfo.ModTime().Format(time.RFC3339),
		})
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].IsDir != files[j].IsDir {
			return files[i].IsDir
		}
		return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
	})

	cleanRel := filepath.ToSlash(filepath.Clean(strings.TrimSpace(relativePath)))
	if cleanRel == "." {
		cleanRel = ""
	}

	return api.ListFilesResponse{
		Success: true,
		Root:    absRoot,
		Path:    cleanRel,
		Files:   files,
	}
}

// ListProjectFiles returns one directory level for a project root.
func (a *App) ListProjectFiles(projectID string, relativePath string) api.ListFilesResponse {
	root, err := a.resolveFileTreeRoot("project", projectID)
	if err != nil {
		return api.ListFilesResponse{Success: false, Error: err.Error()}
	}
	result := listFilesUnderRoot(root, relativePath)
	if result.Success {
		a.ensureFileTreeWatchDir("project", projectID, result.Path)
	}
	return result
}

// ListSessionFiles returns one directory level for a chat's project or sandbox root.
func (a *App) ListSessionFiles(chatID string, relativePath string) api.ListFilesResponse {
	root, err := a.resolveFileTreeRoot("session", chatID)
	if err != nil {
		return api.ListFilesResponse{Success: false, Error: err.Error()}
	}
	result := listFilesUnderRoot(root, relativePath)
	if result.Success {
		a.ensureFileTreeWatchDir("session", chatID, result.Path)
	}
	return result
}
