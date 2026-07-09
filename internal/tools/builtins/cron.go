package builtins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/automation"
	"github.com/jaylen/karsa/internal/tools"
)

type AutomationStore interface {
	Create(req automation.CreateRequest) (automation.Automation, error)
	Delete(id string) error
	List() []automation.Automation
}

// CronCreateTool creates a scheduled automation.
type CronCreateTool struct {
	tools.ToolDefaults
	store AutomationStore
}

var _ tools.Tool = (*CronCreateTool)(nil)

func NewCronCreateTool(store AutomationStore) *CronCreateTool {
	return &CronCreateTool{store: store}
}

func (t *CronCreateTool) Name() string {
	return "CronCreate"
}

func (t *CronCreateTool) Description(ctx context.Context) (string, error) {
	return "Create a real persisted automation that runs a prompt on a 5-field local-time cron schedule while Karsa is open. The automation is saved to ~/.karsa/automations.json, continues in one dedicated chat thread for that automation, and uses autoReview permissions.", nil
}

func (t *CronCreateTool) Prompt(ctx context.Context) (string, error) {
	return `Create a persisted automation. Use standard 5-field cron in local time: minute hour day-of-month month day-of-week.

Every run continues in one dedicated chat thread with autoReview permissions. Automations only run while Karsa is open; missed runs are skipped and recorded.

Required: cron, prompt. Optional: title, description, projectId, projectPath, model, template, enabled. The recurring and durable fields are accepted for compatibility; persisted recurring automation is always used.`, nil
}

func (t *CronCreateTool) Category() tools.ToolCategory {
	return tools.CategoryTasks
}

func (t *CronCreateTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"title": map[string]interface{}{
				"type":        "string",
				"description": "Human-readable automation title. Defaults to a short title derived from prompt.",
			},
			"description": map[string]interface{}{
				"type":        "string",
				"description": "Optional note shown in the automation list.",
			},
			"cron": map[string]interface{}{
				"type":        "string",
				"description": "Standard 5-field cron expression in local time: M H DoM Mon DoW.",
			},
			"prompt": map[string]interface{}{
				"type":        "string",
				"description": "Prompt to execute in the automation's dedicated chat whenever it fires.",
			},
			"enabled": map[string]interface{}{
				"type":        "boolean",
				"description": "Whether the automation should start enabled. Defaults to true.",
			},
			"projectId": map[string]interface{}{
				"type":        "string",
				"description": "Optional project ID to bind created chats to.",
			},
			"projectPath": map[string]interface{}{
				"type":        "string",
				"description": "Optional project path to bind created chats to.",
			},
			"model": map[string]interface{}{
				"type":        "string",
				"description": "Optional model override for automation-created chats.",
			},
			"template": map[string]interface{}{
				"type":        "string",
				"description": "Optional template identifier for UI provenance.",
			},
			"recurring": map[string]interface{}{
				"type":        "boolean",
				"description": "Accepted for compatibility; persisted automations are recurring.",
			},
			"durable": map[string]interface{}{
				"type":        "boolean",
				"description": "Accepted for compatibility; automations are always durable.",
			},
		},
		"required": []string{"cron", "prompt"},
	}
	return json.Marshal(schema)
}

func (t *CronCreateTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *CronCreateTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.StateMutationPermissionSpec()
}

func (t *CronCreateTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.store == nil {
		return tools.NewToolError("automation service unavailable"), nil
	}
	prompt := trimmedString(input["prompt"])
	title := trimmedString(input["title"])
	if title == "" {
		title = titleFromPrompt(prompt)
	}
	var enabled *bool
	if raw, ok := input["enabled"].(bool); ok {
		enabled = &raw
	}
	item, err := t.store.Create(automation.CreateRequest{
		Title:       title,
		Description: trimmedString(input["description"]),
		Prompt:      prompt,
		Cron:        trimmedString(input["cron"]),
		Enabled:     enabled,
		ProjectID:   trimmedString(input["projectId"]),
		ProjectPath: trimmedString(input["projectPath"]),
		Model:       trimmedString(input["model"]),
		Template:    trimmedString(input["template"]),
	})
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}
	return tools.NewToolResult(map[string]interface{}{
		"jobId":             item.ID,
		"id":                item.ID,
		"title":             item.Title,
		"cron":              item.Cron,
		"prompt":            item.Prompt,
		"enabled":           item.Enabled,
		"nextRunAt":         formatTimePtr(item.NextRunAt),
		"permissionProfile": item.PermissionProfile,
		"message":           fmt.Sprintf("Created automation %s with cron: %s", item.ID, item.Cron),
	}), nil
}

type CronDeleteTool struct {
	tools.ToolDefaults
	store AutomationStore
}

var _ tools.Tool = (*CronDeleteTool)(nil)

func NewCronDeleteTool(store AutomationStore) *CronDeleteTool {
	return &CronDeleteTool{store: store}
}

func (t *CronDeleteTool) Name() string {
	return "CronDelete"
}

func (t *CronDeleteTool) Description(ctx context.Context) (string, error) {
	return "Delete a persisted automation previously created with CronCreate. Existing chats already started by the automation continue naturally; future scheduled runs stop.", nil
}

func (t *CronDeleteTool) Prompt(ctx context.Context) (string, error) {
	return "Delete a persisted automation by jobId.", nil
}

func (t *CronDeleteTool) Category() tools.ToolCategory {
	return tools.CategoryTasks
}

func (t *CronDeleteTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"jobId": map[string]interface{}{
				"type":        "string",
				"description": "Automation ID returned by CronCreate.",
			},
			"id": map[string]interface{}{
				"type":        "string",
				"description": "Alias for jobId.",
			},
		},
	}
	return json.Marshal(schema)
}

func (t *CronDeleteTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *CronDeleteTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.StateMutationPermissionSpec()
}

func (t *CronDeleteTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.store == nil {
		return tools.NewToolError("automation service unavailable"), nil
	}
	jobID := trimmedString(input["jobId"])
	if jobID == "" {
		jobID = trimmedString(input["id"])
	}
	if jobID == "" {
		return tools.NewToolError("jobId is required"), nil
	}
	if err := t.store.Delete(jobID); err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			return tools.NewToolError(fmt.Sprintf("automation %s not found", jobID)), nil
		}
		return tools.NewToolError(err.Error()), nil
	}
	return tools.NewToolResult(map[string]interface{}{
		"jobId":   jobID,
		"id":      jobID,
		"deleted": true,
		"message": fmt.Sprintf("Deleted automation %s", jobID),
	}), nil
}

type CronListTool struct {
	tools.ToolDefaults
	store AutomationStore
}

var _ tools.Tool = (*CronListTool)(nil)

func NewCronListTool(store AutomationStore) *CronListTool {
	return &CronListTool{store: store}
}

func (t *CronListTool) Name() string {
	return "CronList"
}

func (t *CronListTool) Description(ctx context.Context) (string, error) {
	return "List persisted automations created via CronCreate, including enabled state, next run, last run status, counters, and recent history.", nil
}

func (t *CronListTool) Prompt(ctx context.Context) (string, error) {
	return "List all persisted automations.", nil
}

func (t *CronListTool) Category() tools.ToolCategory {
	return tools.CategoryTasks
}

func (t *CronListTool) Schema(ctx context.Context) (json.RawMessage, error) {
	return json.Marshal(map[string]interface{}{
		"type":       "object",
		"properties": map[string]interface{}{},
	})
}

func (t *CronListTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *CronListTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

func (t *CronListTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.store == nil {
		return tools.NewToolError("automation service unavailable"), nil
	}
	items := t.store.List()
	jobs := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		jobs = append(jobs, automationOutput(item))
	}
	message := "No scheduled automations"
	if len(jobs) == 1 {
		message = "1 scheduled automation"
	} else if len(jobs) > 1 {
		message = fmt.Sprintf("%d scheduled automations", len(jobs))
	}
	return tools.NewToolResult(map[string]interface{}{
		"jobs":    jobs,
		"count":   len(jobs),
		"message": message,
	}), nil
}

func automationOutput(item automation.Automation) map[string]interface{} {
	return map[string]interface{}{
		"jobId":               item.ID,
		"id":                  item.ID,
		"title":               item.Title,
		"description":         item.Description,
		"cron":                item.Cron,
		"timezone":            item.Timezone,
		"prompt":              item.Prompt,
		"enabled":             item.Enabled,
		"chatId":              item.ChatID,
		"projectId":           item.ProjectID,
		"projectPath":         item.ProjectPath,
		"model":               item.Model,
		"permissionProfile":   item.PermissionProfile,
		"createdAt":           item.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		"updatedAt":           item.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
		"nextRunAt":           formatTimePtr(item.NextRunAt),
		"lastRunAt":           formatTimePtr(item.LastRunAt),
		"lastStatus":          item.LastStatus,
		"lastError":           item.LastError,
		"lastChatId":          item.LastChatID,
		"runningRunId":        item.RunningRunID,
		"runCount":            item.RunCount,
		"failureCount":        item.FailureCount,
		"missedCount":         item.MissedCount,
		"skippedOverlapCount": item.SkippedOverlapCount,
		"history":             automationHistoryOutput(item.History),
	}
}

func automationHistoryOutput(history []automation.AutomationRun) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(history))
	for _, run := range history {
		out = append(out, map[string]interface{}{
			"id":           run.ID,
			"automationId": run.AutomationID,
			"chatId":       run.ChatID,
			"status":       run.Status,
			"startedAt":    run.StartedAt.Format(time.RFC3339),
			"finishedAt":   formatTimePtr(run.FinishedAt),
			"error":        run.Error,
			"skipReason":   run.SkipReason,
		})
	}
	return out
}

func trimmedString(value interface{}) string {
	if s, ok := value.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func titleFromPrompt(prompt string) string {
	prompt = strings.Join(strings.Fields(prompt), " ")
	if prompt == "" {
		return ""
	}
	runes := []rune(prompt)
	if len(runes) > 40 {
		return string(runes[:40])
	}
	return prompt
}

func formatTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
