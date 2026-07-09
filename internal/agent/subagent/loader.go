package subagent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"log/slog"

	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/skills"
	"github.com/jaylen/karsa/internal/types"
)

// agentDefFilename is the per-agent definition file (frontmatter + body=prompt).
const agentDefFilename = "AGENT.md"

// agentSchemaFilename is the optional per-agent output schema. Its presence puts
// the agent in structured-output mode.
const agentSchemaFilename = "output_schema.json"

// GetUserAgentsDir returns the user-level agents directory (~/.karsa/agents,
// honoring KARSA_CONFIG_DIR).
func GetUserAgentsDir() string {
	return filepath.Join(config.GetConfigDir(), "agents")
}

// GetProjectAgentsDirs returns all .karsa/agents directories from cwd up to the
// git root (or home), nearest-first. Stops at the git root so a parent repo's
// agents don't leak into sub-projects.
func GetProjectAgentsDirs(cwd string) []string {
	if cwd == "" {
		return nil
	}

	gitRoot := findGitRoot(cwd)
	if gitRoot == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = ""
		}
		gitRoot = home
	}

	var dirs []string
	dir := cwd
	for {
		agentsDir := filepath.Join(dir, ".karsa", "agents")
		if info, err := os.Stat(agentsDir); err == nil && info.IsDir() {
			dirs = append(dirs, agentsDir)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		if filepath.Clean(parent) == filepath.Clean(gitRoot) {
			break
		}
		dir = parent
	}
	return dirs
}

// findGitRoot walks up from dir looking for a .git directory.
func findGitRoot(dir string) string {
	for {
		gitDir := filepath.Join(dir, ".git")
		if info, err := os.Stat(gitDir); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// LoadAgentsFromDir reads every immediate subdirectory of basePath as a
// declarative agent (each containing an AGENT.md). Subdirectories without an
// AGENT.md, or that fail to parse, are skipped with a warning.
func LoadAgentsFromDir(basePath string, source AgentSourceType) []*AgentDefinition {
	entries, err := os.ReadDir(basePath)
	if err != nil {
		// Missing directory is normal (user has no custom agents) — not an error.
		return nil
	}

	var defs []*AgentDefinition
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		agentDir := filepath.Join(basePath, name)
		def, err := parseAgentDir(name, agentDir, source)
		if err != nil {
			slog.Warn("subagent: skipping invalid agent definition", "dir", agentDir, "error", err)
			continue
		}
		defs = append(defs, def)
	}
	return defs
}

// parseAgentDir parses a single agent directory: AGENT.md (frontmatter + body)
// plus an optional output_schema.json.
func parseAgentDir(name, dir string, source AgentSourceType) (*AgentDefinition, error) {
	content, err := os.ReadFile(filepath.Join(dir, agentDefFilename))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", agentDefFilename, err)
	}

	fm, body, err := skills.ParseFrontmatter(string(content))
	if err != nil {
		return nil, fmt.Errorf("parse frontmatter: %w", err)
	}

	agentType := name
	if v := strings.TrimSpace(fm["name"]); v != "" {
		agentType = v
	}

	whenToUse := strings.TrimSpace(fm["when-to-use"])
	if whenToUse == "" {
		whenToUse = strings.TrimSpace(fm["description"])
	}

	tools := skills.ParseCommaList(fm["tools"])
	if len(tools) == 0 {
		tools = []string{"*"}
	}

	maxTurns := 0
	if v := strings.TrimSpace(fm["max-turns"]); v != "" {
		if n, convErr := strconv.Atoi(v); convErr == nil && n > 0 {
			maxTurns = n
		}
	}

	prompt := strings.TrimSpace(body)
	def := &AgentDefinition{
		AgentType:               agentType,
		WhenToUse:               whenToUse,
		Source:                  source,
		Tools:                   tools,
		DisallowedTools:         skills.ParseCommaList(fm["disallowed-tools"]),
		Model:                   strings.TrimSpace(fm["model"]),
		MaxTurns:                maxTurns,
		PermissionProfile:       types.PermissionProfile(strings.TrimSpace(fm["permission-profile"])),
		ReadOnlyPersona:         skills.ParseBoolean(fm["read-only"]),
		OmitProjectInstructions: skills.ParseBoolean(fm["omit-project-instructions"]),
		Background:              skills.ParseBoolean(fm["background"]),
		MemoryScope:             strings.TrimSpace(fm["memory-scope"]),
		SystemPromptFunc: func(_ context.Context, _ *SystemPromptOpts) (string, error) {
			return prompt, nil
		},
	}

	// Optional structured-output schema. A bad schema degrades to free-text mode
	// rather than dropping the whole agent.
	if raw, schemaErr := os.ReadFile(filepath.Join(dir, agentSchemaFilename)); schemaErr == nil {
		if _, compileErr := NewSubmitResultTool(json.RawMessage(raw)); compileErr != nil {
			slog.Warn("subagent: invalid output_schema.json, loading agent in free-text mode",
				"agent", agentType, "dir", dir, "error", compileErr)
		} else {
			def.OutputSchema = json.RawMessage(raw)
		}
	}

	return def, nil
}

// LoadAllAgents builds the full ordered agent list: built-ins first, then
// user-level, then project-level. Later sources override earlier ones by
// AgentType (project > user > built-in), while insertion order is preserved.
func LoadAllAgents(cwd string) []*AgentDefinition {
	var order []string
	byType := make(map[string]*AgentDefinition)

	add := func(defs []*AgentDefinition) {
		for _, d := range defs {
			if _, exists := byType[d.AgentType]; !exists {
				order = append(order, d.AgentType)
			}
			byType[d.AgentType] = d
		}
	}

	add(BuiltinAgents())
	add(LoadAgentsFromDir(GetUserAgentsDir(), SourceUserSettings))
	// Project dirs come back nearest-first; apply farthest-first so the most
	// specific (closest to cwd) project config wins on AgentType collisions.
	projectDirs := GetProjectAgentsDirs(cwd)
	for i := len(projectDirs) - 1; i >= 0; i-- {
		add(LoadAgentsFromDir(projectDirs[i], SourceProject))
	}

	result := make([]*AgentDefinition, 0, len(order))
	for _, t := range order {
		result = append(result, byType[t])
	}
	return result
}
