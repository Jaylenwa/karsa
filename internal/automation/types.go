package automation

import "time"

const (
	StatusIdle           = "idle"
	StatusRunning        = "running"
	StatusCompleted      = "completed"
	StatusFailed         = "failed"
	StatusAborted        = "aborted"
	StatusMissed         = "missed"
	StatusSkippedOverlap = "skipped_overlap"
)

type Automation struct {
	ID                  string          `json:"id"`
	Title               string          `json:"title"`
	Description         string          `json:"description,omitempty"`
	Prompt              string          `json:"prompt"`
	Cron                string          `json:"cron"`
	Timezone            string          `json:"timezone"`
	Enabled             bool            `json:"enabled"`
	ChatID              string          `json:"chatId,omitempty"`
	ProjectID           string          `json:"projectId,omitempty"`
	ProjectPath         string          `json:"projectPath,omitempty"`
	Model               string          `json:"model,omitempty"`
	PermissionProfile   string          `json:"permissionProfile,omitempty"`
	Template            string          `json:"template,omitempty"`
	CreatedAt           time.Time       `json:"createdAt"`
	UpdatedAt           time.Time       `json:"updatedAt"`
	NextRunAt           *time.Time      `json:"nextRunAt,omitempty"`
	LastRunAt           *time.Time      `json:"lastRunAt,omitempty"`
	LastStatus          string          `json:"lastStatus,omitempty"`
	LastError           string          `json:"lastError,omitempty"`
	LastChatID          string          `json:"lastChatId,omitempty"`
	RunningRunID        string          `json:"runningRunId,omitempty"`
	RunCount            int             `json:"runCount"`
	FailureCount        int             `json:"failureCount"`
	MissedCount         int             `json:"missedCount"`
	SkippedOverlapCount int             `json:"skippedOverlapCount"`
	History             []AutomationRun `json:"history,omitempty"`
}

type AutomationRun struct {
	ID           string     `json:"id"`
	AutomationID string     `json:"automationId"`
	ChatID       string     `json:"chatId,omitempty"`
	Status       string     `json:"status"`
	StartedAt    time.Time  `json:"startedAt"`
	FinishedAt   *time.Time `json:"finishedAt,omitempty"`
	Error        string     `json:"error,omitempty"`
	SkipReason   string     `json:"skipReason,omitempty"`
}

type CreateRequest struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Prompt      string `json:"prompt"`
	Cron        string `json:"cron"`
	Timezone    string `json:"timezone,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	ProjectPath string `json:"projectPath,omitempty"`
	Model       string `json:"model,omitempty"`
	Template    string `json:"template,omitempty"`
}

type UpdateRequest struct {
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Prompt      *string `json:"prompt,omitempty"`
	Cron        *string `json:"cron,omitempty"`
	Timezone    *string `json:"timezone,omitempty"`
	Enabled     *bool   `json:"enabled,omitempty"`
	ProjectID   *string `json:"projectId,omitempty"`
	ProjectPath *string `json:"projectPath,omitempty"`
	Model       *string `json:"model,omitempty"`
	Template    *string `json:"template,omitempty"`
}

type RunRequest struct {
	AutomationID string
	RunID        string
	ChatID       string
	Prompt       string
	Title        string
	ProjectID    string
	ProjectPath  string
	Model        string
}

type RunResult struct {
	ChatID string
	RunID  string
}

type Runner interface {
	RunAutomation(req RunRequest, onFinish func(status string, err error)) (RunResult, error)
}
