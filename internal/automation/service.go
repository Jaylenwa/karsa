package automation

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	cron "github.com/robfig/cron/v3"
)

const (
	defaultFilename    = "automations.json"
	defaultTickEvery   = 30 * time.Second
	maxRunHistoryItems = 50
)

var ErrNotFound = errors.New("automation not found")

type Clock func() time.Time

type Service struct {
	mu        sync.Mutex
	path      string
	items     map[string]*Automation
	parser    cron.Parser
	runner    Runner
	clock     Clock
	onChange  func()
	tickEvery time.Duration
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   bool
}

type Option func(*Service)

func WithRunner(runner Runner) Option {
	return func(s *Service) {
		s.runner = runner
	}
}

func WithClock(clock Clock) Option {
	return func(s *Service) {
		if clock != nil {
			s.clock = clock
		}
	}
}

func WithTickEvery(d time.Duration) Option {
	return func(s *Service) {
		if d > 0 {
			s.tickEvery = d
		}
	}
}

func WithOnChange(onChange func()) Option {
	return func(s *Service) {
		s.onChange = onChange
	}
}

func NewService(configDir string, opts ...Option) (*Service, error) {
	if strings.TrimSpace(configDir) == "" {
		return nil, fmt.Errorf("config directory is required")
	}
	s := &Service{
		path:      filepath.Join(configDir, defaultFilename),
		items:     make(map[string]*Automation),
		parser:    cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow),
		clock:     time.Now,
		tickEvery: defaultTickEvery,
	}
	for _, opt := range opts {
		opt(s)
	}
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return nil, fmt.Errorf("create automation config dir: %w", err)
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) SetRunner(runner Runner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runner = runner
}

func (s *Service) List() []Automation {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Automation, 0, len(s.items))
	for _, item := range s.items {
		out = append(out, cloneAutomation(item))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

func (s *Service) Get(id string) (Automation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[strings.TrimSpace(id)]
	if !ok {
		return Automation{}, ErrNotFound
	}
	return cloneAutomation(item), nil
}

func (s *Service) Create(req CreateRequest) (Automation, error) {
	now := s.now()
	item, err := s.automationFromCreate(req, now)
	if err != nil {
		return Automation{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[item.ID] = item
	if err := s.saveLocked(); err != nil {
		delete(s.items, item.ID)
		return Automation{}, err
	}
	out := cloneAutomation(item)
	go s.notifyChange()
	return out, nil
}

func (s *Service) Update(id string, req UpdateRequest) (Automation, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Automation{}, fmt.Errorf("automation id is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok {
		return Automation{}, ErrNotFound
	}
	previous := cloneAutomation(item)
	if err := s.applyUpdateLocked(item, req); err != nil {
		return Automation{}, err
	}
	if err := s.saveLocked(); err != nil {
		restored := previous
		s.items[id] = &restored
		return Automation{}, err
	}
	out := cloneAutomation(item)
	go s.notifyChange()
	return out, nil
}

func (s *Service) Delete(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("automation id is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[id]; !ok {
		return ErrNotFound
	}
	delete(s.items, id)
	if err := s.saveLocked(); err != nil {
		return err
	}
	go s.notifyChange()
	return nil
}

func (s *Service) SetEnabled(id string, enabled bool) (Automation, error) {
	return s.Update(id, UpdateRequest{Enabled: &enabled})
}

func (s *Service) RunNow(id string) (AutomationRun, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return AutomationRun{}, fmt.Errorf("automation id is required")
	}
	now := s.now()
	s.mu.Lock()
	item, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return AutomationRun{}, ErrNotFound
	}
	run, runner, err := s.startRunLocked(item, now)
	if err != nil {
		s.mu.Unlock()
		return AutomationRun{}, err
	}
	if err := s.saveLocked(); err != nil {
		s.mu.Unlock()
		return AutomationRun{}, err
	}
	go s.notifyChange()
	req := runRequestFor(item, run)
	s.mu.Unlock()

	result, err := runner.RunAutomation(req, func(status string, finishErr error) {
		s.FinishRun(id, run.ID, status, finishErr)
	})
	if err != nil {
		s.FinishRun(id, run.ID, StatusFailed, err)
		return AutomationRun{}, err
	}
	s.mu.Lock()
	if item := s.items[id]; item != nil {
		item.LastChatID = result.ChatID
		if len(item.History) > 0 && item.History[0].ID == run.ID {
			item.History[0].ChatID = result.ChatID
		}
		_ = s.saveLocked()
		run = item.History[0]
		go s.notifyChange()
	}
	s.mu.Unlock()
	return run, nil
}

func (s *Service) Start() {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.stopCh = make(chan struct{})
	s.doneCh = make(chan struct{})
	stopCh := s.stopCh
	doneCh := s.doneCh
	tickEvery := s.tickEvery
	s.reconcileStartupMissesLocked(s.now())
	_ = s.saveLocked()
	s.mu.Unlock()

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(tickEvery)
		defer ticker.Stop()
		s.tick()
		for {
			select {
			case <-ticker.C:
				s.tick()
			case <-stopCh:
				return
			}
		}
	}()
}

func (s *Service) Stop() {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	stopCh := s.stopCh
	doneCh := s.doneCh
	s.started = false
	s.stopCh = nil
	s.doneCh = nil
	close(stopCh)
	s.mu.Unlock()
	<-doneCh
}

func (s *Service) TickForTest(now time.Time) {
	s.tickAt(now)
}

func (s *Service) FinishRun(automationID, runID, status string, finishErr error) {
	automationID = strings.TrimSpace(automationID)
	runID = strings.TrimSpace(runID)
	if automationID == "" || runID == "" {
		return
	}
	now := s.now()
	if status == "" {
		status = StatusCompleted
	}
	if finishErr != nil {
		status = StatusFailed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[automationID]
	if !ok {
		return
	}
	if item.RunningRunID != runID {
		return
	}
	item.RunningRunID = ""
	item.LastStatus = status
	item.LastError = ""
	if finishErr != nil {
		item.LastError = finishErr.Error()
	}
	if status == StatusFailed {
		item.FailureCount++
	}
	for i := range item.History {
		if item.History[i].ID != runID {
			continue
		}
		item.History[i].Status = status
		item.History[i].FinishedAt = &now
		if finishErr != nil {
			item.History[i].Error = finishErr.Error()
		}
		break
	}
	item.UpdatedAt = now
	if err := s.saveLocked(); err != nil {
		slog.Warn("failed to save automation run completion", "automationID", automationID, "runID", runID, "err", err)
	}
	go s.notifyChange()
}

func (s *Service) ValidateCron(expr, timezone string) error {
	schedule, loc, err := s.parseSchedule(expr, timezone)
	if err != nil {
		return err
	}
	if schedule.Next(s.now().In(loc)).IsZero() {
		return fmt.Errorf("cron expression has no future run")
	}
	return nil
}

func (s *Service) NextRun(expr, timezone string, after time.Time) (*time.Time, error) {
	schedule, loc, err := s.parseSchedule(expr, timezone)
	if err != nil {
		return nil, err
	}
	next := schedule.Next(after.In(loc))
	if next.IsZero() {
		return nil, fmt.Errorf("cron expression has no future run")
	}
	next = next.UTC()
	return &next, nil
}

func (s *Service) now() time.Time {
	if s.clock == nil {
		return time.Now().UTC()
	}
	return s.clock().UTC()
}

func (s *Service) tick() {
	s.tickAt(s.now())
}

func (s *Service) tickAt(now time.Time) {
	var starts []scheduledStart

	s.mu.Lock()
	for _, item := range s.items {
		if !item.Enabled {
			continue
		}
		s.ensureNextRunLocked(item, now)
		for item.NextRunAt != nil && !item.NextRunAt.After(now) {
			dueAt := *item.NextRunAt
			if item.RunningRunID != "" {
				s.recordSkipLocked(item, StatusSkippedOverlap, "previous run still running", dueAt, now)
				s.advanceNextRunLocked(item, dueAt)
				continue
			}
			run, runner, err := s.startRunLocked(item, dueAt)
			if err != nil {
				s.recordFailureLocked(item, err, dueAt, now)
				s.advanceNextRunLocked(item, dueAt)
				continue
			}
			s.advanceNextRunLocked(item, dueAt)
			starts = append(starts, scheduledStart{
				automationID: item.ID,
				runID:        run.ID,
				request:      runRequestFor(item, run),
				runner:       runner,
			})
			break
		}
	}
	if err := s.saveLocked(); err != nil {
		slog.Warn("failed to save automation scheduler tick", "err", err)
	}
	s.mu.Unlock()
	if len(starts) > 0 {
		go s.notifyChange()
	}

	for _, start := range starts {
		start := start
		go func() {
			result, err := start.runner.RunAutomation(start.request, func(status string, finishErr error) {
				s.FinishRun(start.automationID, start.runID, status, finishErr)
			})
			if err != nil {
				s.FinishRun(start.automationID, start.runID, StatusFailed, err)
				return
			}
			s.mu.Lock()
			if item := s.items[start.automationID]; item != nil {
				item.LastChatID = result.ChatID
				for i := range item.History {
					if item.History[i].ID == start.runID {
						item.History[i].ChatID = result.ChatID
						break
					}
				}
				_ = s.saveLocked()
				go s.notifyChange()
			}
			s.mu.Unlock()
		}()
	}
}

type scheduledStart struct {
	automationID string
	runID        string
	request      RunRequest
	runner       Runner
}

func (s *Service) automationFromCreate(req CreateRequest, now time.Time) (*Automation, error) {
	title := strings.TrimSpace(req.Title)
	prompt := strings.TrimSpace(req.Prompt)
	cronExpr := normalizeCron(req.Cron)
	timezone := normalizeTimezone(req.Timezone)
	if title == "" {
		return nil, fmt.Errorf("title is required")
	}
	if prompt == "" {
		return nil, fmt.Errorf("prompt is required")
	}
	if _, _, err := s.parseSchedule(cronExpr, timezone); err != nil {
		return nil, err
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	next, err := s.NextRun(cronExpr, timezone, now)
	if err != nil {
		return nil, err
	}
	return &Automation{
		ID:                uuid.NewString(),
		Title:             title,
		Description:       strings.TrimSpace(req.Description),
		Prompt:            prompt,
		Cron:              cronExpr,
		Timezone:          timezone,
		Enabled:           enabled,
		ChatID:            uuid.NewString(),
		ProjectID:         strings.TrimSpace(req.ProjectID),
		ProjectPath:       strings.TrimSpace(req.ProjectPath),
		Model:             strings.TrimSpace(req.Model),
		PermissionProfile: "autoReview",
		Template:          strings.TrimSpace(req.Template),
		CreatedAt:         now,
		UpdatedAt:         now,
		NextRunAt:         next,
		LastStatus:        StatusIdle,
	}, nil
}

func (s *Service) applyUpdateLocked(item *Automation, req UpdateRequest) error {
	now := s.now()
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			return fmt.Errorf("title is required")
		}
		item.Title = title
	}
	if req.Description != nil {
		item.Description = strings.TrimSpace(*req.Description)
	}
	if req.Prompt != nil {
		prompt := strings.TrimSpace(*req.Prompt)
		if prompt == "" {
			return fmt.Errorf("prompt is required")
		}
		item.Prompt = prompt
	}
	cronChanged := false
	if req.Cron != nil {
		nextCron := normalizeCron(*req.Cron)
		if _, _, err := s.parseSchedule(nextCron, item.Timezone); err != nil {
			return err
		}
		item.Cron = nextCron
		cronChanged = true
	}
	if req.Timezone != nil {
		nextTZ := normalizeTimezone(*req.Timezone)
		if _, _, err := s.parseSchedule(item.Cron, nextTZ); err != nil {
			return err
		}
		item.Timezone = nextTZ
		cronChanged = true
	}
	if req.Enabled != nil {
		item.Enabled = *req.Enabled
		cronChanged = true
	}
	if req.ProjectID != nil {
		item.ProjectID = strings.TrimSpace(*req.ProjectID)
	}
	if req.ProjectPath != nil {
		item.ProjectPath = strings.TrimSpace(*req.ProjectPath)
	}
	if req.Model != nil {
		item.Model = strings.TrimSpace(*req.Model)
	}
	if req.Template != nil {
		item.Template = strings.TrimSpace(*req.Template)
	}
	if cronChanged || item.NextRunAt == nil {
		next, err := s.NextRun(item.Cron, item.Timezone, now)
		if err != nil {
			return err
		}
		item.NextRunAt = next
	}
	item.PermissionProfile = "autoReview"
	item.UpdatedAt = now
	return nil
}

func (s *Service) reconcileStartupMissesLocked(now time.Time) {
	for _, item := range s.items {
		item.PermissionProfile = "autoReview"
		if !item.Enabled {
			continue
		}
		s.ensureNextRunLocked(item, now)
		for item.NextRunAt != nil && item.NextRunAt.Before(now) {
			missedAt := *item.NextRunAt
			s.recordSkipLocked(item, StatusMissed, "app was not running", missedAt, now)
			s.advanceNextRunLocked(item, missedAt)
		}
	}
}

func (s *Service) ensureNextRunLocked(item *Automation, now time.Time) {
	if item.NextRunAt != nil {
		return
	}
	next, err := s.NextRun(item.Cron, item.Timezone, now)
	if err != nil {
		item.LastStatus = StatusFailed
		item.LastError = err.Error()
		item.FailureCount++
		item.UpdatedAt = now
		return
	}
	item.NextRunAt = next
}

func (s *Service) advanceNextRunLocked(item *Automation, from time.Time) {
	next, err := s.NextRun(item.Cron, item.Timezone, from.Add(time.Second))
	if err != nil {
		item.NextRunAt = nil
		item.LastStatus = StatusFailed
		item.LastError = err.Error()
		item.FailureCount++
		item.UpdatedAt = s.now()
		return
	}
	item.NextRunAt = next
}

func (s *Service) startRunLocked(item *Automation, startedAt time.Time) (AutomationRun, Runner, error) {
	if s.runner == nil {
		return AutomationRun{}, nil, fmt.Errorf("automation runner unavailable")
	}
	if item.RunningRunID != "" {
		return AutomationRun{}, nil, fmt.Errorf("automation already running")
	}
	run := AutomationRun{
		ID:           uuid.NewString(),
		AutomationID: item.ID,
		ChatID:       item.ChatID,
		Status:       StatusRunning,
		StartedAt:    startedAt,
	}
	item.RunningRunID = run.ID
	item.LastRunAt = &startedAt
	item.LastChatID = item.ChatID
	item.LastStatus = StatusRunning
	item.LastError = ""
	item.RunCount++
	item.UpdatedAt = s.now()
	item.History = append([]AutomationRun{run}, item.History...)
	trimHistory(item)
	return run, s.runner, nil
}

func (s *Service) recordSkipLocked(item *Automation, status, reason string, startedAt, finishedAt time.Time) {
	run := AutomationRun{
		ID:           uuid.NewString(),
		AutomationID: item.ID,
		Status:       status,
		StartedAt:    startedAt,
		FinishedAt:   &finishedAt,
		SkipReason:   reason,
	}
	switch status {
	case StatusMissed:
		item.MissedCount++
	case StatusSkippedOverlap:
		item.SkippedOverlapCount++
	}
	item.LastRunAt = &startedAt
	item.LastStatus = status
	item.LastError = reason
	item.UpdatedAt = finishedAt
	item.History = append([]AutomationRun{run}, item.History...)
	trimHistory(item)
}

func (s *Service) recordFailureLocked(item *Automation, err error, startedAt, finishedAt time.Time) {
	if err == nil {
		err = fmt.Errorf("automation failed")
	}
	run := AutomationRun{
		ID:           uuid.NewString(),
		AutomationID: item.ID,
		Status:       StatusFailed,
		StartedAt:    startedAt,
		FinishedAt:   &finishedAt,
		Error:        err.Error(),
	}
	item.LastRunAt = &startedAt
	item.LastStatus = StatusFailed
	item.LastError = err.Error()
	item.FailureCount++
	item.UpdatedAt = finishedAt
	item.History = append([]AutomationRun{run}, item.History...)
	trimHistory(item)
}

func (s *Service) parseSchedule(expr, timezone string) (cron.Schedule, *time.Location, error) {
	expr = normalizeCron(expr)
	if expr == "" {
		return nil, nil, fmt.Errorf("cron is required")
	}
	locName := normalizeTimezone(timezone)
	loc, err := time.LoadLocation(locName)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid timezone %q: %w", locName, err)
	}
	schedule, err := s.parser.Parse(expr)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid cron expression %q: %w", expr, err)
	}
	return schedule, loc, nil
}

func normalizeCron(expr string) string {
	return strings.Join(strings.Fields(expr), " ")
}

func normalizeTimezone(timezone string) string {
	timezone = strings.TrimSpace(timezone)
	if timezone == "" {
		return time.Local.String()
	}
	return timezone
}

func runRequestFor(item *Automation, run AutomationRun) RunRequest {
	return RunRequest{
		AutomationID: item.ID,
		RunID:        run.ID,
		ChatID:       item.ChatID,
		Prompt:       item.Prompt,
		Title:        item.Title,
		ProjectID:    item.ProjectID,
		ProjectPath:  item.ProjectPath,
		Model:        item.Model,
	}
}

func cloneAutomation(in *Automation) Automation {
	if in == nil {
		return Automation{}
	}
	out := *in
	if in.NextRunAt != nil {
		next := *in.NextRunAt
		out.NextRunAt = &next
	}
	if in.LastRunAt != nil {
		last := *in.LastRunAt
		out.LastRunAt = &last
	}
	out.History = append([]AutomationRun(nil), in.History...)
	for i := range out.History {
		if out.History[i].FinishedAt != nil {
			finished := *out.History[i].FinishedAt
			out.History[i].FinishedAt = &finished
		}
	}
	return out
}

func trimHistory(item *Automation) {
	if len(item.History) > maxRunHistoryItems {
		item.History = item.History[:maxRunHistoryItems]
	}
}

type diskState struct {
	Automations []Automation `json:"automations"`
}

func (s *Service) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			s.items = make(map[string]*Automation)
			return nil
		}
		return fmt.Errorf("read automations: %w", err)
	}
	var state diskState
	if err := json.Unmarshal(data, &state); err != nil {
		backupPath := fmt.Sprintf("%s.corrupt.%d", s.path, time.Now().Unix())
		_ = os.WriteFile(backupPath, data, 0644)
		return fmt.Errorf("parse automations: %w (backup written to %s)", err, backupPath)
	}
	nextItems := make(map[string]*Automation, len(state.Automations))
	now := s.now()
	for i := range state.Automations {
		item := state.Automations[i]
		if strings.TrimSpace(item.ID) == "" {
			item.ID = uuid.NewString()
		}
		item.Title = strings.TrimSpace(item.Title)
		item.Prompt = strings.TrimSpace(item.Prompt)
		item.Cron = normalizeCron(item.Cron)
		item.Timezone = normalizeTimezone(item.Timezone)
		item.PermissionProfile = "autoReview"
		item.ChatID = strings.TrimSpace(item.ChatID)
		if item.ChatID == "" {
			item.ChatID = strings.TrimSpace(item.LastChatID)
		}
		if item.ChatID == "" {
			item.ChatID = uuid.NewString()
		}
		if item.LastStatus == "" {
			item.LastStatus = StatusIdle
		}
		if item.CreatedAt.IsZero() {
			item.CreatedAt = now
		}
		if item.UpdatedAt.IsZero() {
			item.UpdatedAt = item.CreatedAt
		}
		if _, _, err := s.parseSchedule(item.Cron, item.Timezone); err != nil {
			item.Enabled = false
			item.LastStatus = StatusFailed
			item.LastError = err.Error()
		}
		if item.NextRunAt == nil && item.Enabled {
			if next, err := s.NextRun(item.Cron, item.Timezone, now); err == nil {
				item.NextRunAt = next
			}
		}
		trimHistory(&item)
		nextItems[item.ID] = &item
	}
	s.items = nextItems
	return nil
}

func (s *Service) saveLocked() error {
	list := make([]Automation, 0, len(s.items))
	for _, item := range s.items {
		list = append(list, cloneAutomation(item))
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.Before(list[j].CreatedAt)
	})
	data, err := json.MarshalIndent(diskState{Automations: list}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal automations: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
		return fmt.Errorf("create automations dir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".automations-*.tmp")
	if err != nil {
		return fmt.Errorf("create automation temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write automation temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close automation temp file: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace automations file: %w", err)
	}
	return nil
}

func (s *Service) notifyChange() {
	if s.onChange != nil {
		s.onChange()
	}
}
