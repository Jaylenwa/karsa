package subagent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jaylen/karsa/internal/types"
)

// writeAgentDir creates <root>/<name>/AGENT.md (and optionally output_schema.json)
// for use in loader tests.
func writeAgentDir(t *testing.T, root, name, agentMD, schema string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, agentDefFilename), []byte(agentMD), 0o644); err != nil {
		t.Fatalf("write AGENT.md: %v", err)
	}
	if schema != "" {
		if err := os.WriteFile(filepath.Join(dir, agentSchemaFilename), []byte(schema), 0o644); err != nil {
			t.Fatalf("write output_schema.json: %v", err)
		}
	}
	return dir
}

func TestParseAgentDirMapsAllFields(t *testing.T) {
	base := t.TempDir()
	const md = `---
name: code-reviewer
when-to-use: Reviews code for bugs and style.
tools: Read, Grep, Glob
disallowed-tools: Edit, Write
model: inherit
max-turns: 12
permission-profile: default
read-only: true
omit-project-instructions: true
background: true
memory-scope: project
---
You are a meticulous code reviewer.`
	writeAgentDir(t, base, "any-dir-name", md, "")

	def, err := parseAgentDir("any-dir-name", filepath.Join(base, "any-dir-name"), SourceUserSettings)
	if err != nil {
		t.Fatalf("parseAgentDir: %v", err)
	}

	if def.AgentType != "code-reviewer" {
		t.Errorf("AgentType = %q, want code-reviewer (frontmatter name wins over dir)", def.AgentType)
	}
	if def.WhenToUse != "Reviews code for bugs and style." {
		t.Errorf("WhenToUse = %q", def.WhenToUse)
	}
	if want := []string{"Read", "Grep", "Glob"}; !equalStrings(def.Tools, want) {
		t.Errorf("Tools = %#v, want %#v", def.Tools, want)
	}
	if want := []string{"Edit", "Write"}; !equalStrings(def.DisallowedTools, want) {
		t.Errorf("DisallowedTools = %#v, want %#v", def.DisallowedTools, want)
	}
	if def.Model != "inherit" {
		t.Errorf("Model = %q, want inherit", def.Model)
	}
	if def.MaxTurns != 12 {
		t.Errorf("MaxTurns = %d, want 12", def.MaxTurns)
	}
	if def.PermissionProfile != types.PermissionProfileDefault {
		t.Errorf("PermissionProfile = %q, want default", def.PermissionProfile)
	}
	if !def.ReadOnlyPersona {
		t.Error("ReadOnlyPersona = false, want true")
	}
	if !def.OmitProjectInstructions {
		t.Error("OmitProjectInstructions = false, want true")
	}
	if !def.Background {
		t.Error("Background = false, want true")
	}
	if def.MemoryScope != "project" {
		t.Errorf("MemoryScope = %q, want project", def.MemoryScope)
	}
	if def.Source != SourceUserSettings {
		t.Errorf("Source = %q, want userSettings", def.Source)
	}
	prompt, err := def.SystemPromptFunc(context.Background(), nil)
	if err != nil {
		t.Fatalf("SystemPromptFunc: %v", err)
	}
	if prompt != "You are a meticulous code reviewer." {
		t.Errorf("system prompt = %q", prompt)
	}
}

func TestParseAgentDirDefaultsAndDirNameFallback(t *testing.T) {
	base := t.TempDir()
	const md = `---
description: Fallback description used as when-to-use.
---
Body prompt.`
	writeAgentDir(t, base, "my-agent", md, "")

	def, err := parseAgentDir("my-agent", filepath.Join(base, "my-agent"), SourceProject)
	if err != nil {
		t.Fatalf("parseAgentDir: %v", err)
	}
	if def.AgentType != "my-agent" {
		t.Errorf("AgentType = %q, want my-agent (dir name fallback)", def.AgentType)
	}
	if def.WhenToUse != "Fallback description used as when-to-use." {
		t.Errorf("WhenToUse = %q, want description fallback", def.WhenToUse)
	}
	if want := []string{"*"}; !equalStrings(def.Tools, want) {
		t.Errorf("Tools = %#v, want default [*]", def.Tools)
	}
}

func TestParseAgentDirValidOutputSchema(t *testing.T) {
	base := t.TempDir()
	const md = `---
name: structured
---
Return structured output.`
	const schema = `{
  "type": "object",
  "properties": { "answer": { "type": "string" } },
  "required": ["answer"],
  "additionalProperties": false
}`
	writeAgentDir(t, base, "structured", md, schema)

	def, err := parseAgentDir("structured", filepath.Join(base, "structured"), SourceUserSettings)
	if err != nil {
		t.Fatalf("parseAgentDir: %v", err)
	}
	if len(def.OutputSchema) == 0 {
		t.Fatal("OutputSchema is empty, want the schema to be loaded")
	}
	if _, err := NewSubmitResultTool(def.OutputSchema); err != nil {
		t.Fatalf("loaded OutputSchema does not compile: %v", err)
	}
}

func TestParseAgentDirInvalidOutputSchemaDegrades(t *testing.T) {
	base := t.TempDir()
	const md = `---
name: broken-schema
---
Body.`
	// Not valid JSON schema input — should fail to compile and degrade.
	writeAgentDir(t, base, "broken-schema", md, "{ this is not valid json")

	def, err := parseAgentDir("broken-schema", filepath.Join(base, "broken-schema"), SourceUserSettings)
	if err != nil {
		t.Fatalf("parseAgentDir should not fail on bad schema, got: %v", err)
	}
	if def.OutputSchema != nil {
		t.Errorf("OutputSchema = %s, want nil (free-text degrade)", def.OutputSchema)
	}
}

func TestLoadAgentsFromDirMissingDirReturnsNil(t *testing.T) {
	defs := LoadAgentsFromDir(filepath.Join(t.TempDir(), "does-not-exist"), SourceUserSettings)
	if defs != nil {
		t.Errorf("LoadAgentsFromDir(missing) = %#v, want nil", defs)
	}
}

func TestLoadAllAgentsBackwardCompatNoFiles(t *testing.T) {
	// Point user agents dir at an empty temp dir; use a cwd with no .karsa/agents.
	t.Setenv("KARSA_CONFIG_DIR", t.TempDir())
	cwd := t.TempDir()

	defs := LoadAllAgents(cwd)
	if len(defs) != len(BuiltinAgents()) {
		t.Fatalf("LoadAllAgents = %d agents, want %d built-ins only", len(defs), len(BuiltinAgents()))
	}
	for _, d := range defs {
		if d.Source != SourceBuiltin {
			t.Errorf("agent %q source = %q, want built-in", d.AgentType, d.Source)
		}
	}
}

func TestLoadAllAgentsPrecedence(t *testing.T) {
	// User dir overrides built-in; project dir overrides user.
	userDir := t.TempDir()
	t.Setenv("KARSA_CONFIG_DIR", userDir)
	userAgents := filepath.Join(userDir, "agents")
	writeAgentDir(t, userAgents, "Plan", "---\nname: Plan\nwhen-to-use: USER PLAN\n---\nuser plan prompt", "")

	// Project root: needs a .git dir so findGitRoot stops here.
	projectRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectRoot, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	projectAgents := filepath.Join(projectRoot, ".karsa", "agents")
	writeAgentDir(t, projectAgents, "Plan", "---\nname: Plan\nwhen-to-use: PROJECT PLAN\n---\nproject plan prompt", "")

	defs := LoadAllAgents(projectRoot)

	// Still exactly the number of built-ins (Plan overridden, not duplicated).
	if len(defs) != len(BuiltinAgents()) {
		t.Fatalf("LoadAllAgents = %d agents, want %d (override, no dup)", len(defs), len(BuiltinAgents()))
	}

	var plan *AgentDefinition
	for _, d := range defs {
		if d.AgentType == "Plan" {
			plan = d
		}
	}
	if plan == nil {
		t.Fatal("Plan agent not found")
	}
	if plan.WhenToUse != "PROJECT PLAN" {
		t.Errorf("Plan WhenToUse = %q, want PROJECT PLAN (project wins)", plan.WhenToUse)
	}
	if plan.Source != SourceProject {
		t.Errorf("Plan Source = %q, want projectSettings", plan.Source)
	}
}

func TestLoadAllAgentsUserOverridesBuiltin(t *testing.T) {
	userDir := t.TempDir()
	t.Setenv("KARSA_CONFIG_DIR", userDir)
	userAgents := filepath.Join(userDir, "agents")
	writeAgentDir(t, userAgents, "Plan", "---\nname: Plan\nwhen-to-use: USER PLAN\n---\nuser plan prompt", "")

	// cwd with no project agents.
	defs := LoadAllAgents(t.TempDir())

	var plan *AgentDefinition
	for _, d := range defs {
		if d.AgentType == "Plan" {
			plan = d
		}
	}
	if plan == nil {
		t.Fatal("Plan agent not found")
	}
	if plan.WhenToUse != "USER PLAN" {
		t.Errorf("Plan WhenToUse = %q, want USER PLAN (user overrides built-in)", plan.WhenToUse)
	}
	if plan.Source != SourceUserSettings {
		t.Errorf("Plan Source = %q, want userSettings", plan.Source)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
