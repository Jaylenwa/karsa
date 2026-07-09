package agent

import (
	"fmt"
	"os"
	"strings"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/types"
)

const maxWorkingPlanContentChars = 12_000

type WorkingContextInput struct {
	ChatID  string
	DataDir string
	PermCtx *types.ToolPermissionContext
}

type WorkingContext struct {
	Messages                []llm.Message
	HasActivePlanModePrompt bool
}

type WorkingContextBuilder struct {
	store state.StateStore
}

func NewWorkingContextBuilder(store state.StateStore) *WorkingContextBuilder {
	return &WorkingContextBuilder{store: store}
}

func (b *WorkingContextBuilder) Build(input WorkingContextInput) WorkingContext {
	var parts []string
	hasPlanPrompt := false

	if planText, activePlanMode, ok := b.buildPlanContext(input); ok {
		parts = append(parts, planText)
		hasPlanPrompt = activePlanMode
	}
	if todoText, ok := b.buildTodoContext(input); ok {
		parts = append(parts, todoText)
	}

	if len(parts) == 0 {
		return WorkingContext{}
	}
	content := strings.Join(parts, "\n\n")
	return WorkingContext{
		Messages: []llm.Message{
			llm.NewSimpleMessage("working-context-"+input.ChatID, llm.RoleSystem, content),
		},
		HasActivePlanModePrompt: hasPlanPrompt,
	}
}

func (b *WorkingContextBuilder) buildPlanContext(input WorkingContextInput) (string, bool, bool) {
	planState := GlobalPlanManager.GetPlanState(input.ChatID)
	workingPlan := b.loadWorkingPlan(input)

	activePath := ""
	if input.PermCtx != nil && input.PermCtx.PlanModeActive {
		activePath = input.PermCtx.PlanFilePath
	}
	if activePath == "" && planState != nil && planState.IsActive {
		activePath = planState.PlanFilePath
	}

	if activePath != "" {
		turnCount := GlobalPlanManager.GetTurnCount(input.ChatID)
		planExists := fileExists(activePath)
		var prompt string
		if turnCount == 0 {
			prompt = BuildPlanModeFullPrompt(activePath, planExists)
		} else {
			prompt = BuildPlanModeSparsePrompt(activePath)
		}
		if content := readLimitedFile(activePath, maxWorkingPlanContentChars); content != "" {
			prompt += "\n\n" + BuildPlanFileReferencePrompt(activePath, content)
		}
		return prompt, true, true
	}

	if workingPlan != nil && workingPlan.Approved && workingPlan.PlanFilePath != "" {
		content := readLimitedFile(workingPlan.PlanFilePath, maxWorkingPlanContentChars)
		if content == "" {
			return fmt.Sprintf("Approved implementation plan: %s\nIf this plan is relevant to the current work and not already complete, continue working on it.", workingPlan.PlanFilePath), false, true
		}
		return BuildPlanFileReferencePrompt(workingPlan.PlanFilePath, content), false, true
	}

	return "", false, false
}

func (b *WorkingContextBuilder) buildTodoContext(input WorkingContextInput) (string, bool) {
	todos, err := loadTodosForWorkingContext(b.store, input)
	if err != nil || len(todos) == 0 {
		return "", false
	}

	var lines []string
	for _, todo := range todos {
		if todo.Status == "completed" || todo.Status == "cancelled" {
			continue
		}
		status := todo.Status
		if status == "" {
			status = "pending"
		}
		priority := todo.Priority
		if priority == "" {
			priority = "medium"
		}
		lines = append(lines, fmt.Sprintf("- [%s] (%s) %s", status, priority, todo.Content))
	}
	if len(lines) == 0 {
		return "", false
	}
	return "Current session todo list:\n" + strings.Join(lines, "\n") + "\n\nUse this as the canonical current task state. Update it with TodoWrite when it changes.", true
}

func (b *WorkingContextBuilder) loadWorkingPlan(input WorkingContextInput) *sessions.PlanWorkingState {
	dataDir := resolveWorkingDataDir(b.store, input.DataDir)
	if dataDir == "" || input.ChatID == "" {
		return nil
	}
	plan, err := sessions.LoadSessionPlan(dataDir, input.ChatID)
	if err != nil {
		return nil
	}
	return plan
}

func resolveWorkingDataDir(store state.StateStore, explicit string) string {
	if explicit != "" {
		return explicit
	}
	if provider, ok := store.(state.DataDirProvider); ok {
		return provider.DataDir()
	}
	return ""
}

func loadTodosForWorkingContext(store state.StateStore, input WorkingContextInput) ([]sessions.TodoItem, error) {
	dataDir := resolveWorkingDataDir(store, input.DataDir)
	if dataDir != "" && input.ChatID != "" {
		return sessions.LoadSessionTodos(dataDir, input.ChatID)
	}
	return nil, nil
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func readLimitedFile(path string, maxChars int) string {
	if path == "" || maxChars <= 0 {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := string(data)
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text
	}
	return string(runes[:maxChars]) + "\n\n[Plan file truncated for context]"
}
