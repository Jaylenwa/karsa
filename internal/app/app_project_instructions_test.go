package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/types"
)

func TestProjectInstructionsReadWriteAgentsFile(t *testing.T) {
	dataDir := t.TempDir()
	projectDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	project, err := store.ProjectsManager().CreateProject("Project", projectDir)
	if err != nil {
		t.Fatal(err)
	}

	app := &App{store: store}
	missing := app.GetProjectInstructions(project.ID)
	if !missing.Success {
		t.Fatalf("GetProjectInstructions missing success=false: %s", missing.Error)
	}
	if missing.Exists {
		t.Fatal("new project should not report an existing .karsa/AGENTS.md")
	}
	instructionsPath := filepath.Join(projectDir, ".karsa", "AGENTS.md")
	if missing.Path != instructionsPath {
		t.Fatalf("instructions path = %q", missing.Path)
	}
	if missing.Content != projectInstructionsTemplate {
		t.Fatalf("default content = %q", missing.Content)
	}

	const content = "# Project Instructions\n\n- Prefer pnpm.\n"
	saved := app.SaveProjectInstructions(project.ID, content)
	if !saved.Success {
		t.Fatalf("SaveProjectInstructions success=false: %s", saved.Error)
	}
	data, err := os.ReadFile(instructionsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != content {
		t.Fatalf(".karsa/AGENTS.md content = %q", string(data))
	}

	loaded := app.GetProjectInstructions(project.ID)
	if !loaded.Success || !loaded.Exists || loaded.Content != content {
		t.Fatalf("loaded instructions = %+v", loaded)
	}
}

func TestGlobalInstructionsReadWriteAgentsFile(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("KARSA_CONFIG_DIR", configDir)

	app := &App{}
	missing := app.GetGlobalInstructions()
	if !missing.Success {
		t.Fatalf("GetGlobalInstructions missing success=false: %s", missing.Error)
	}
	if missing.Exists {
		t.Fatal("new config dir should not report an existing global AGENTS.md")
	}
	instructionsPath := filepath.Join(configDir, "AGENTS.md")
	if missing.Path != instructionsPath {
		t.Fatalf("global instructions path = %q", missing.Path)
	}
	if missing.Content != globalInstructionsTemplate {
		t.Fatalf("default global content = %q", missing.Content)
	}

	const content = "# Global Instructions\n\n- Always answer in Japanese.\n"
	saved := app.SaveGlobalInstructions(content)
	if !saved.Success {
		t.Fatalf("SaveGlobalInstructions success=false: %s", saved.Error)
	}
	data, err := os.ReadFile(instructionsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != content {
		t.Fatalf("global AGENTS.md content = %q", string(data))
	}

	loaded := app.GetGlobalInstructions()
	if !loaded.Success || !loaded.Exists || loaded.Content != content {
		t.Fatalf("loaded global instructions = %+v", loaded)
	}
}

func TestSessionContextInstructionScopes(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("KARSA_CONFIG_DIR", configDir)
	dataDir := t.TempDir()
	projectDir := t.TempDir()
	sandboxDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(configDir, "AGENTS.md"), []byte("# Global Rules\n\n- Always answer in Japanese.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, ".karsa"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".karsa", "AGENTS.md"), []byte("# Rules\n\n- Prefer pnpm.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	const projectChatID = "project-chat"
	const regularChatID = "regular-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		now := time.Now()
		s.Chats[projectChatID] = &state.Chat{
			ID:          projectChatID,
			Messages:    []*message.AgentMessage{},
			CreatedAt:   now,
			UpdatedAt:   now,
			SessionType: string(types.SessionTypeProject),
			ProjectPath: projectDir,
		}
		s.Chats[regularChatID] = &state.Chat{
			ID:          regularChatID,
			Messages:    []*message.AgentMessage{},
			CreatedAt:   now,
			UpdatedAt:   now,
			SessionType: string(types.SessionTypeChat),
			SandboxPath: sandboxDir,
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	app := &App{store: store, dataDir: dataDir}

	projectPrompt := app.buildSessionContextText(projectChatID)
	if !strings.Contains(projectPrompt, "## Global Custom Instructions") || !strings.Contains(projectPrompt, "Always answer in Japanese") {
		t.Fatalf("project prompt missing global instructions:\n%s", projectPrompt)
	}
	if !strings.Contains(projectPrompt, "## Project Custom Instructions") {
		t.Fatalf("project prompt missing project instructions section:\n%s", projectPrompt)
	}
	if !strings.Contains(projectPrompt, "Prefer pnpm") {
		t.Fatalf("project prompt missing .karsa/AGENTS.md content:\n%s", projectPrompt)
	}
	if strings.Index(projectPrompt, "## Global Custom Instructions") > strings.Index(projectPrompt, "## Project Custom Instructions") {
		t.Fatalf("project prompt should list global instructions before project instructions:\n%s", projectPrompt)
	}

	regularPrompt := app.buildSessionContextText(regularChatID)
	if !strings.Contains(regularPrompt, "## Global Custom Instructions") || !strings.Contains(regularPrompt, "Always answer in Japanese") {
		t.Fatalf("regular chat prompt missing global instructions:\n%s", regularPrompt)
	}
	if strings.Contains(regularPrompt, "## Project Custom Instructions") || strings.Contains(regularPrompt, "Prefer pnpm") {
		t.Fatalf("regular chat prompt should not include project instructions:\n%s", regularPrompt)
	}
}
