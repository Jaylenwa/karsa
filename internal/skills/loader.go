package skills

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// SkillFile represents a loaded skill file with its path
type SkillFile struct {
	Skill    *PromptCommand
	FilePath string
	Source   SkillSource
}

// SkillSource indicates where a skill was loaded from
type SkillSource string

const (
	SkillSourceManaged    SkillSource = "managed"
	SkillSourceUser       SkillSource = "user"
	SkillSourceAgents     SkillSource = "agents"
	SkillSourceProject    SkillSource = "project"
	SkillSourceAdditional SkillSource = "additional"
	SkillSourceBundled    SkillSource = "bundled"
)

// SkillDefinition represents a skill loaded from disk
type SkillDefinition struct {
	Name                   string
	Description            string
	AllowedTools           []string
	ArgumentHint           string
	ArgumentNames          []string
	WhenToUse              string
	Model                  string
	DisableModelInvocation bool
	UserInvocable          bool
	Hooks                  map[string]interface{}
	Context                string
	Agent                  string
	Effort                 string
	Paths                  []string
}

// Global state for conditional skills
var (
	conditionalSkills   = make(map[string]*PromptCommand)
	activatedSkills     = make(map[string]*PromptCommand)
	conditionalSkillsMu sync.RWMutex
)

// Init state
var (
	initOnce        sync.Once
	skillsInitError error
)

// ResetSkillsLoaded resets the skills loading state so the next call to
// EnsureSkillsLoaded will reload all skills from disk
func ResetSkillsLoaded() {
	initOnce = sync.Once{}
}

// LoadSkillsFromDir loads skills from a directory containing skill-name/SKILL.md entries.
// Only supports directory format: skill-name/SKILL.md
func LoadSkillsFromDir(basePath string, source SkillSource) ([]*PromptCommand, error) {
	loadedFrom := LoadedFromSkills
	if source == SkillSourceAgents {
		loadedFrom = LoadedFromAgents
	}

	entries, err := os.ReadDir(basePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read skills dir: %w", err)
	}

	var skills []*PromptCommand

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		skillName := entry.Name()
		skillDir := filepath.Join(basePath, skillName)
		skillFilePath := filepath.Join(skillDir, "SKILL.md")

		content, err := os.ReadFile(skillFilePath)
		if err != nil {
			if os.IsNotExist(err) {
				// SKILL.md doesn't exist, skip this entry
				continue
			}
			// Log non-ENOENT errors but continue
			continue
		}

		skill, err := parseSkillFile(skillName, skillDir, string(content), source, loadedFrom)
		if err != nil {
			continue
		}

		skills = append(skills, skill)
	}

	return skills, nil
}

// LoadBundledSkills loads skills from the embedded filesystem
func LoadBundledSkills() ([]*PromptCommand, error) {
	return loadSkillsFromFS(bundledSkillsFS, "bundled", SkillSourceBundled, LoadedFromBundled)
}

// loadSkillsFromFS loads skills from an fs.FS (supports both regular fs and embed.FS)
func loadSkillsFromFS(fsys fs.FS, basePath string, source SkillSource, loadedFrom LoadedFrom) ([]*PromptCommand, error) {
	entries, err := fs.ReadDir(fsys, basePath)
	if err != nil {
		return nil, nil
	}

	var skills []*PromptCommand
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		skillName := entry.Name()
		skillFilePath := filepath.Join(basePath, skillName, "SKILL.md")

		content, err := fs.ReadFile(fsys, skillFilePath)
		if err != nil {
			continue
		}

		skill, err := parseSkillFile(skillName, skillFilePath, string(content), source, loadedFrom)
		if err != nil {
			continue
		}

		skills = append(skills, skill)
	}

	return skills, nil
}

// parseSkillFile parses a SKILL.md file into a PromptCommand
func parseSkillFile(skillName, skillDir, content string, source SkillSource, loadedFrom LoadedFrom) (*PromptCommand, error) {
	frontmatter, markdownContent, err := ParseFrontmatter(content)
	if err != nil {
		return nil, fmt.Errorf("parse frontmatter: %w", err)
	}

	def := SkillDefinition{
		Name:                   skillName,
		Description:            frontmatter["description"],
		AllowedTools:           ParseAllowedTools(frontmatter["allowed-tools"]),
		ArgumentHint:           frontmatter["argument-hint"],
		ArgumentNames:          ParseArguments(frontmatter["arguments"]),
		WhenToUse:              frontmatter["when_to_use"],
		Model:                  frontmatter["model"],
		DisableModelInvocation: ParseBoolean(frontmatter["disable-model-invocation"]),
		UserInvocable:          parseUserInvocable(frontmatter["user-invocable"]),
		Context:                frontmatter["context"],
		Agent:                  frontmatter["agent"],
		Effort:                 frontmatter["effort"],
		Paths:                  ParsePaths(frontmatter["paths"]),
	}

	return CreatePromptCommand(def, skillName, skillDir, markdownContent, source, loadedFrom), nil
}

// parseUserInvocable handles the user-invocable field
func parseUserInvocable(value string) bool {
	if value == "" {
		return true // Default to true
	}
	return ParseBoolean(value)
}

// CreatePromptCommand constructs a PromptCommand from parsed data
func CreatePromptCommand(def SkillDefinition, skillName, skillDir, markdownContent string, source SkillSource, loadedFrom LoadedFrom) *PromptCommand {
	cmd := &PromptCommand{
		CommandBase: CommandBase{
			Name:                   skillName,
			Description:            def.Description,
			HasUserSpecifiedDesc:   def.Description != "",
			IsEnabled:              func() bool { return true },
			IsHidden:               !def.UserInvocable,
			Aliases:                nil,
			IsMCP:                  false,
			ArgumentHint:           def.ArgumentHint,
			WhenToUse:              def.WhenToUse,
			Version:                "",
			DisableModelInvocation: def.DisableModelInvocation,
			UserInvocable:          def.UserInvocable,
			LoadedFrom:             loadedFrom,
		},
		ProgressMessage: "running",
		ContentLength:   len(markdownContent),
		ArgNames:        def.ArgumentNames,
		AllowedTools:    def.AllowedTools,
		Model:           def.Model,
		Hooks:           def.Hooks,
		SkillRoot:       skillDir,
		Context:         def.Context,
		Agent:           def.Agent,
		Effort:          def.Effort,
		Paths:           def.Paths,
		RawContent:      markdownContent,
		GetPromptForCommand: func(args string, ctx *ToolUseContext) ([]ContentBlock, error) {
			// For file-based skills, the markdown content IS the prompt
			// args is passed as additional context if needed
			content := markdownContent
			if args != "" {
				content = markdownContent + "\n\n## User Input\n" + args
			}
			return []ContentBlock{
				{Type: "text", Text: content},
			}, nil
		},
	}

	// Wrap in Command for registry
	wrapper := &Command{Prompt: cmd}

	// Register with global registry
	if err := globalRegistry.RegisterCommand(wrapper); err != nil {
		// Silently skip duplicates
	}

	return cmd
}

// LoadAllSkills discovers and loads skills from all sources
func LoadAllSkills(cwd string, additionalDirs []string) error {
	// Load from all sources in order
	managedSkills, err := LoadSkillsFromDir(GetManagedSkillsDir(), SkillSourceManaged)
	if err != nil {
		// Log but continue
	}

	userSkills, err := LoadSkillsFromDir(GetUserSkillsDir(), SkillSourceUser)
	if err != nil {
		// Log but continue
	}

	projectSkillsDirs, err := GetProjectSkillsDirs(cwd)
	if err != nil {
		// Log but continue
	}

	var projectSkills []*PromptCommand
	for _, dir := range projectSkillsDirs {
		skills, err := LoadSkillsFromDir(dir, SkillSourceProject)
		if err != nil {
			continue
		}
		projectSkills = append(projectSkills, skills...)
	}

	var additionalSkills []*PromptCommand
	for _, addDir := range additionalDirs {
		skillsDir := filepath.Join(addDir, ".karsa", "skills")
		skills, err := LoadSkillsFromDir(skillsDir, SkillSourceAdditional)
		if err != nil {
			continue
		}
		additionalSkills = append(additionalSkills, skills...)
	}

	agentsSkills, err := LoadSkillsFromDir(GetAgentsSkillsDir(), SkillSourceAgents)
	if err != nil {
		// Log but continue
	}

	// Load bundled skills from embedded filesystem
	bundledSkills, err := LoadBundledSkills()
	if err != nil {
		// Log but continue
	}

	// Deduplicate by file identity (resolved symlinks)
	seen := make(map[string]bool)
	deduped := deduplicateSkills(bundledSkills, managedSkills, userSkills, projectSkills, additionalSkills, agentsSkills)
	_ = seen // suppress unused warning

	// Separate conditional skills
	for _, skill := range deduped {
		if len(skill.Paths) > 0 {
			conditionalSkillsMu.Lock()
			conditionalSkills[skill.Name] = skill
			conditionalSkillsMu.Unlock()
		}
	}

	return nil
}

// deduplicateSkills removes duplicate skills based on resolved file path
func deduplicateSkills(sources ...[]*PromptCommand) []*PromptCommand {
	seen := make(map[string]*PromptCommand)
	var result []*PromptCommand

	for _, skills := range sources {
		for _, skill := range skills {
			if skill == nil || skill.SkillRoot == "" {
				continue
			}
			identity, err := getFileIdentity(filepath.Join(skill.SkillRoot, "SKILL.md"))
			if err != nil {
				// Can't resolve, include anyway
				result = append(result, skill)
				continue
			}
			if _, exists := seen[identity]; !exists {
				seen[identity] = skill
				result = append(result, skill)
			}
		}
	}

	return result
}

// EnsureSkillsLoaded performs one-time skill loading
func EnsureSkillsLoaded(cwd string, additionalDirs []string) error {
	initOnce.Do(func() {
		skillsInitError = LoadAllSkills(cwd, additionalDirs)
	})
	return skillsInitError
}

// ClearConditionalSkills clears all conditional and activated skills (for testing)
func ClearConditionalSkills() {
	conditionalSkillsMu.Lock()
	defer conditionalSkillsMu.Unlock()
	conditionalSkills = make(map[string]*PromptCommand)
	activatedSkills = make(map[string]*PromptCommand)
}
