package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/skills"
	"github.com/jaylen/karsa/internal/tools/builtins"
)

// ListTools returns all available tools.
func (a *App) ListTools() ([]api.ToolDefinition, error) {
	ctx := context.Background()
	storedTools, err := a.registry.List(ctx)
	if err != nil {
		return nil, err
	}

	tools := make([]api.ToolDefinition, 0, len(storedTools))
	for _, tool := range storedTools {
		schema, _ := tool.Schema(ctx)
		desc, _ := tool.Description(ctx)
		tools = append(tools, api.ToolDefinition{
			Name:        tool.Name(),
			Description: desc,
			InputSchema: schema,
		})
	}

	return tools, nil
}

// ExecuteTool executes a tool by name with the given input.
func (a *App) ExecuteTool(req api.ExecuteToolRequest) (api.ExecuteToolResponse, error) {
	ctx := context.Background()

	tool, err := a.registry.Get(ctx, req.ToolName)
	if err != nil {
		return api.ExecuteToolResponse{}, fmt.Errorf("tool not found: %s", req.ToolName)
	}

	var input map[string]interface{}
	if len(req.Input) > 0 {
		if err := json.Unmarshal(req.Input, &input); err != nil {
			return api.ExecuteToolResponse{}, fmt.Errorf("invalid tool input")
		}
	}

	result, err := tool.Call(ctx, input, nil)
	if err != nil {
		return api.ExecuteToolResponse{ToolName: req.ToolName, Error: err.Error()}, nil
	}

	resultJSON, _ := json.Marshal(result)
	return api.ExecuteToolResponse{ToolName: req.ToolName, Result: resultJSON}, nil
}

// ReadBackgroundCommandOutput returns a non-consuming output snapshot and status
// for a background shell command started by Bash/PowerShell.
func (a *App) ReadBackgroundCommandOutput(bashID string, waitMs int) (api.BackgroundCommandUpdate, error) {
	if bashID == "" {
		return api.BackgroundCommandUpdate{}, fmt.Errorf("bash_id is required")
	}
	if waitMs < 0 {
		waitMs = 0
	}
	if waitMs > 5000 {
		waitMs = 5000
	}

	output, status, exited, exitErr, found := builtins.ReadBackgroundCommandOutput(context.Background(), bashID, time.Duration(waitMs)*time.Millisecond)
	update := api.BackgroundCommandUpdate{
		BashID: bashID,
		Output: output,
		Status: status,
		Exited: exited,
		Found:  found,
		Metadata: map[string]interface{}{
			"bash_id": bashID,
			"status":  status,
			"exited":  exited,
		},
	}
	if exitErr != nil {
		update.Error = exitErr.Error()
		update.Metadata["exit_error"] = exitErr.Error()
	}
	return update, nil
}

// ListSkills returns all user-invocable skills.
func (a *App) ListSkills() []api.SkillDefinition {
	registry := skills.GetGlobalRegistry()
	commands := registry.GetAll()

	skillList := make([]api.SkillDefinition, 0, len(commands))
	for _, cmd := range commands {
		if cmd.Prompt != nil && !cmd.Prompt.CommandBase.IsHidden {
			skillList = append(skillList, api.SkillDefinition{
				Name:         cmd.Prompt.CommandBase.Name,
				Description:  cmd.Prompt.CommandBase.Description,
				WhenToUse:    cmd.Prompt.CommandBase.WhenToUse,
				ArgumentHint: cmd.Prompt.CommandBase.ArgumentHint,
				LoadedFrom:   string(cmd.Prompt.CommandBase.LoadedFrom),
				Content:      cmd.Prompt.RawContent,
				Enabled:      !registry.IsDisabled(cmd.Prompt.CommandBase.Name),
			})
		}
	}

	sort.Slice(skillList, func(i, j int) bool {
		return strings.ToLower(skillList[i].Name) < strings.ToLower(skillList[j].Name)
	})

	return skillList
}

// SetSkillEnabled turns a skill on or off. Disabled skills stay loaded and
// visible in the UI, but are hidden from the model and cannot be invoked. The
// change is persisted to config and applied to the live registry immediately.
func (a *App) SetSkillEnabled(name string, enabled bool) error {
	if name == "" {
		return fmt.Errorf("skill name is required")
	}
	if a.configMgr == nil {
		return fmt.Errorf("config not available")
	}
	if err := a.configMgr.SetSkillEnabled(name, enabled); err != nil {
		return err
	}
	skills.GetGlobalRegistry().SetDisabledSkills(a.configMgr.GetStringSlice("disabled_skills"))
	return nil
}

// DeleteSkill deletes a user skill.
func (a *App) DeleteSkill(name string) (map[string]bool, error) {
	registry := skills.GetGlobalRegistry()
	cmd, exists := registry.Get(name)
	if !exists {
		return nil, fmt.Errorf("skill not found")
	}

	if cmd.Prompt.CommandBase.LoadedFrom != skills.LoadedFromSkills {
		return nil, fmt.Errorf("cannot delete built-in skills")
	}

	skillRoot := cmd.Prompt.SkillRoot
	if skillRoot == "" {
		return nil, fmt.Errorf("skill path not found")
	}

	userSkillsDir := skills.GetUserSkillsDir()
	if !strings.HasPrefix(skillRoot, userSkillsDir) {
		return nil, fmt.Errorf("can only delete skills from user skills directory")
	}

	registry.Unregister(name)

	if err := os.RemoveAll(skillRoot); err != nil {
		return nil, err
	}

	return map[string]bool{"success": true}, nil
}

// UploadSkill uploads a skill from directory or compressed data.
func (a *App) UploadSkill(uploadType string, name string, fileTreeJSON string, fileDataBase64 string) (api.SkillUploadResponse, error) {
	switch uploadType {
	case "directory":
		return a.uploadDirectorySkill(name, fileTreeJSON)
	case "compressed":
		return a.uploadCompressedSkill(name, fileDataBase64)
	default:
		return api.SkillUploadResponse{}, fmt.Errorf("invalid upload type")
	}
}

func (a *App) uploadDirectorySkill(skillName string, fileTreeJSON string) (api.SkillUploadResponse, error) {
	if skillName == "" || fileTreeJSON == "" {
		return api.SkillUploadResponse{}, fmt.Errorf("missing name or file_tree")
	}

	if err := skills.ValidateSkillName(skillName); err != nil {
		return api.SkillUploadResponse{}, err
	}

	var files map[string]string
	if err := json.Unmarshal([]byte(fileTreeJSON), &files); err != nil {
		return api.SkillUploadResponse{}, fmt.Errorf("invalid file_tree format")
	}

	userSkillsDir := skills.GetUserSkillsDir()
	skillDir := filepath.Join(userSkillsDir, skillName)

	if err := os.MkdirAll(skillDir, 0755); err != nil {
		return api.SkillUploadResponse{}, fmt.Errorf("create skill dir: %v", err)
	}

	for filePath, content := range files {
		cleanPath := filepath.Clean(filePath)
		if strings.HasPrefix(cleanPath, "..") {
			continue
		}

		fullPath := filepath.Join(skillDir, cleanPath)
		if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
			continue
		}

		if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
			return api.SkillUploadResponse{}, fmt.Errorf("write file: %v", err)
		}
	}

	skillMdPath := filepath.Join(skillDir, "SKILL.md")
	if _, err := os.Stat(skillMdPath); os.IsNotExist(err) {
		os.RemoveAll(skillDir)
		return api.SkillUploadResponse{}, fmt.Errorf("SKILL.md not found in skill folder")
	}

	skills.ResetSkillsLoaded()
	skills.EnsureSkillsLoaded(a.workingDir, nil)

	return api.SkillUploadResponse{Success: true, SkillName: skillName}, nil
}

func (a *App) uploadCompressedSkill(skillName string, fileDataBase64 string) (api.SkillUploadResponse, error) {
	if skillName == "" || fileDataBase64 == "" {
		return api.SkillUploadResponse{}, fmt.Errorf("missing name or file data")
	}

	if err := skills.ValidateSkillName(skillName); err != nil {
		return api.SkillUploadResponse{}, err
	}

	content, err := base64.StdEncoding.DecodeString(fileDataBase64)
	if err != nil {
		return api.SkillUploadResponse{}, fmt.Errorf("invalid base64 data")
	}

	if err := skills.DecompressSkill(content, skillName); err != nil {
		return api.SkillUploadResponse{}, fmt.Errorf("decompress: %v", err)
	}

	skills.ResetSkillsLoaded()
	skills.EnsureSkillsLoaded(a.workingDir, nil)

	return api.SkillUploadResponse{Success: true, SkillName: skillName}, nil
}
