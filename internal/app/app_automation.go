package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/automation"
	"github.com/jaylen/karsa/internal/types"
)

func (a *App) RunAutomation(req automation.RunRequest, onFinish func(string, error)) (automation.RunResult, error) {
	if strings.TrimSpace(req.AutomationID) == "" {
		return automation.RunResult{}, fmt.Errorf("automation id is required")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return automation.RunResult{}, fmt.Errorf("automation prompt is required")
	}
	runID := strings.TrimSpace(req.RunID)
	if runID == "" {
		runID = uuid.NewString()
	}
	text := fmt.Sprintf("Automation: %s\n\n%s", strings.TrimSpace(req.Title), req.Prompt)
	if strings.TrimSpace(req.Title) == "" {
		text = req.Prompt
	}
	userMessageID := uuid.NewString()
	chatID := a.startChatStream(api.ChatStreamRequest{
		Text:              text,
		ChatID:            req.ChatID,
		RunID:             runID,
		Model:             req.Model,
		PermissionProfile: string(types.PermissionProfileAutoReview),
		ProjectID:         req.ProjectID,
		ProjectPath:       req.ProjectPath,
		UserMessageID:     userMessageID,
	}, &chatStreamCallbacks{
		OnStarted: func(started chatStreamStarted) {
			a.emitEvent("automation:chat_started", map[string]interface{}{
				"automationId":  req.AutomationID,
				"chatId":        started.ChatID,
				"runId":         started.RunID,
				"title":         strings.TrimSpace(req.Title),
				"text":          text,
				"userMessageId": userMessageID,
				"projectId":     req.ProjectID,
				"projectPath":   req.ProjectPath,
				"isNewChat":     started.IsNewChat,
			})
		},
		OnFinish: func(finish chatStreamFinish) {
			status := automation.StatusCompleted
			switch finish.Status {
			case "aborted":
				status = automation.StatusAborted
			case "failed":
				status = automation.StatusFailed
			}
			if onFinish != nil {
				onFinish(status, finish.Err)
			}
		},
	})
	if chatID == "" {
		return automation.RunResult{}, fmt.Errorf("failed to start automation chat")
	}
	return automation.RunResult{ChatID: chatID, RunID: runID}, nil
}

func (a *App) ListAutomations() api.AutomationsResponse {
	if a.automationSvc == nil {
		errMsg := a.automationErr
		if errMsg == "" {
			errMsg = "automation service unavailable"
		}
		return api.AutomationsResponse{Automations: []api.AutomationJSON{}, Error: errMsg}
	}
	items := a.automationSvc.List()
	return api.AutomationsResponse{Automations: automationJSONList(items)}
}

func (a *App) CreateAutomation(req api.CreateAutomationRequest) map[string]interface{} {
	if a.automationSvc == nil {
		return map[string]interface{}{"success": false, "error": a.automationUnavailableError()}
	}
	item, err := a.automationSvc.Create(automation.CreateRequest{
		Title:       req.Title,
		Description: req.Description,
		Prompt:      req.Prompt,
		Cron:        req.Cron,
		Timezone:    req.Timezone,
		Enabled:     req.Enabled,
		ProjectID:   req.ProjectID,
		ProjectPath: req.ProjectPath,
		Model:       req.Model,
		Template:    req.Template,
	})
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true, "automation": automationJSON(item)}
}

func (a *App) UpdateAutomation(id string, req api.UpdateAutomationRequest) map[string]interface{} {
	if a.automationSvc == nil {
		return map[string]interface{}{"success": false, "error": a.automationUnavailableError()}
	}
	item, err := a.automationSvc.Update(id, automation.UpdateRequest{
		Title:       req.Title,
		Description: req.Description,
		Prompt:      req.Prompt,
		Cron:        req.Cron,
		Timezone:    req.Timezone,
		Enabled:     req.Enabled,
		ProjectID:   req.ProjectID,
		ProjectPath: req.ProjectPath,
		Model:       req.Model,
		Template:    req.Template,
	})
	if err != nil {
		return map[string]interface{}{"success": false, "error": automationError(err)}
	}
	return map[string]interface{}{"success": true, "automation": automationJSON(item)}
}

func (a *App) DeleteAutomation(id string) map[string]interface{} {
	if a.automationSvc == nil {
		return map[string]interface{}{"success": false, "error": a.automationUnavailableError()}
	}
	if err := a.automationSvc.Delete(id); err != nil {
		return map[string]interface{}{"success": false, "error": automationError(err)}
	}
	return map[string]interface{}{"success": true}
}

func (a *App) RunAutomationNow(id string) map[string]interface{} {
	if a.automationSvc == nil {
		return map[string]interface{}{"success": false, "error": a.automationUnavailableError()}
	}
	run, err := a.automationSvc.RunNow(id)
	if err != nil {
		return map[string]interface{}{"success": false, "error": automationError(err)}
	}
	return map[string]interface{}{"success": true, "run": automationRunJSON(run)}
}

func (a *App) SetAutomationEnabled(id string, enabled bool) map[string]interface{} {
	if a.automationSvc == nil {
		return map[string]interface{}{"success": false, "error": a.automationUnavailableError()}
	}
	item, err := a.automationSvc.SetEnabled(id, enabled)
	if err != nil {
		return map[string]interface{}{"success": false, "error": automationError(err)}
	}
	return map[string]interface{}{"success": true, "automation": automationJSON(item)}
}

func (a *App) emitAutomationChange() {
	if a.ctx != nil {
		a.emitEvent("automations:changed", a.ListAutomations())
	}
}

func (a *App) automationUnavailableError() string {
	if a.automationErr != "" {
		return a.automationErr
	}
	return "automation service unavailable"
}

func automationError(err error) string {
	if errors.Is(err, automation.ErrNotFound) {
		return "automation not found"
	}
	return err.Error()
}

func automationJSONList(items []automation.Automation) []api.AutomationJSON {
	out := make([]api.AutomationJSON, 0, len(items))
	for _, item := range items {
		out = append(out, automationJSON(item))
	}
	return out
}

func automationJSON(item automation.Automation) api.AutomationJSON {
	return api.AutomationJSON{
		ID:                  item.ID,
		Title:               item.Title,
		Description:         item.Description,
		Prompt:              item.Prompt,
		Cron:                item.Cron,
		Timezone:            item.Timezone,
		Enabled:             item.Enabled,
		ChatID:              item.ChatID,
		ProjectID:           item.ProjectID,
		ProjectPath:         item.ProjectPath,
		Model:               item.Model,
		PermissionProfile:   item.PermissionProfile,
		Template:            item.Template,
		CreatedAt:           formatAPITime(item.CreatedAt),
		UpdatedAt:           formatAPITime(item.UpdatedAt),
		NextRunAt:           formatAPITimePtr(item.NextRunAt),
		LastRunAt:           formatAPITimePtr(item.LastRunAt),
		LastStatus:          item.LastStatus,
		LastError:           item.LastError,
		LastChatID:          item.LastChatID,
		RunningRunID:        item.RunningRunID,
		RunCount:            item.RunCount,
		FailureCount:        item.FailureCount,
		MissedCount:         item.MissedCount,
		SkippedOverlapCount: item.SkippedOverlapCount,
		History:             automationRunJSONList(item.History),
	}
}

func automationRunJSONList(items []automation.AutomationRun) []api.AutomationRunJSON {
	out := make([]api.AutomationRunJSON, 0, len(items))
	for _, item := range items {
		out = append(out, automationRunJSON(item))
	}
	return out
}

func automationRunJSON(item automation.AutomationRun) api.AutomationRunJSON {
	return api.AutomationRunJSON{
		ID:           item.ID,
		AutomationID: item.AutomationID,
		ChatID:       item.ChatID,
		Status:       item.Status,
		StartedAt:    formatAPITime(item.StartedAt),
		FinishedAt:   formatAPITimePtr(item.FinishedAt),
		Error:        item.Error,
		SkipReason:   item.SkipReason,
	}
}

func formatAPITime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func formatAPITimePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return formatAPITime(*t)
}
