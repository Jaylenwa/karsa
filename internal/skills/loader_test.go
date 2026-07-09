package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGetAgentsSkillsDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	want := filepath.Join(home, ".agents", "skills")
	if got := GetAgentsSkillsDir(); got != want {
		t.Fatalf("GetAgentsSkillsDir() = %q, want %q", got, want)
	}
}

func TestLoadAllSkillsIncludesAgentsSkillsDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KARSA_CONFIG_DIR", filepath.Join(home, ".karsa"))

	registry := GetGlobalRegistry()
	registry.Clear()
	ResetSkillsLoaded()
	ClearConditionalSkills()
	t.Cleanup(func() {
		registry.Clear()
		ResetSkillsLoaded()
		ClearConditionalSkills()
	})

	skillDir := filepath.Join(home, ".agents", "skills", "agent-helper")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatalf("create agents skill dir: %v", err)
	}

	content := "---\ndescription: Shared agent helper\n---\nUse the shared helper."
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0644); err != nil {
		t.Fatalf("write agents skill: %v", err)
	}

	if err := LoadAllSkills(t.TempDir(), nil); err != nil {
		t.Fatalf("LoadAllSkills() error = %v", err)
	}

	cmd, ok := registry.Get("agent-helper")
	if !ok {
		t.Fatal("agent-helper skill was not registered")
	}
	if cmd.Prompt == nil {
		t.Fatal("agent-helper registered without prompt")
	}
	if cmd.Prompt.SkillRoot != skillDir {
		t.Fatalf("SkillRoot = %q, want %q", cmd.Prompt.SkillRoot, skillDir)
	}
	if cmd.Prompt.LoadedFrom != LoadedFromAgents {
		t.Fatalf("LoadedFrom = %q, want %q", cmd.Prompt.LoadedFrom, LoadedFromAgents)
	}
	if cmd.Prompt.Description != "Shared agent helper" {
		t.Fatalf("Description = %q", cmd.Prompt.Description)
	}
	if cmd.Prompt.RawContent != "Use the shared helper." {
		t.Fatalf("RawContent = %q", cmd.Prompt.RawContent)
	}
}
