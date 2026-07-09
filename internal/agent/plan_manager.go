package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/state/sessions"
)

// PlanState tracks the plan mode state for a chat session.
type PlanState struct {
	ChatID       string
	PlanFilePath string
	PlanIndex    int // which plan iteration (1, 2, 3...)
	IsActive     bool
	EnteredAt    time.Time
	TurnCount    int // number of LLM turns since entering plan mode
}

// PlanStateWithContent extends PlanState with the plan file content read from disk.
type PlanStateWithContent struct {
	*PlanState
	PlanContent string
}

// PlanManager manages plan mode state across chat sessions.
type PlanManager struct {
	mu      sync.RWMutex
	plans   map[string]*PlanState // key = chatID
	dataDir string
}

// GlobalPlanManager is the shared plan manager instance.
var GlobalPlanManager = NewPlanManager(config.GetDataDir())

// NewPlanManager creates a new PlanManager.
func NewPlanManager(dataDir string) *PlanManager {
	return &PlanManager{
		plans:   make(map[string]*PlanState),
		dataDir: dataDir,
	}
}

// PlanStart activates plan mode for a chat session.
// If plan mode is already active, it returns the existing state.
// Each invocation creates a new timestamped plan file so previous plans are preserved.
func (pm *PlanManager) PlanStart(chatID string) *PlanState {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	if existing, ok := pm.plans[chatID]; ok && existing.IsActive {
		return existing
	}

	plansDir := filepath.Join(sessions.ResolveSessionDir(pm.dataDir, chatID), "plans")
	os.MkdirAll(plansDir, 0o755)

	entries, _ := os.ReadDir(plansDir)
	planIndex := len(entries) + 1

	timestamp := time.Now().Format("20060102-150405")
	planFilePath := filepath.Join(plansDir, timestamp+".md")

	state := &PlanState{
		ChatID:       chatID,
		PlanFilePath: planFilePath,
		PlanIndex:    planIndex,
		IsActive:     true,
		EnteredAt:    time.Now(),
	}
	pm.plans[chatID] = state
	return state
}

// PlanSubmit deactivates plan mode and reads the plan content from disk.
func (pm *PlanManager) PlanSubmit(chatID string) (*PlanStateWithContent, error) {
	pm.mu.Lock()
	state, exists := pm.plans[chatID]
	if !exists {
		pm.mu.Unlock()
		return nil, fmt.Errorf("no active plan for chat %s", chatID)
	}

	content, err := os.ReadFile(state.PlanFilePath)
	if err != nil {
		pm.mu.Unlock()
		return nil, fmt.Errorf("failed to read plan file: %w", err)
	}
	state.IsActive = false
	pm.mu.Unlock()

	return &PlanStateWithContent{
		PlanState:   state,
		PlanContent: string(content),
	}, nil
}

// CancelPlanMode deactivates plan mode without reading the plan file.
// This is used for explicit user cancellation, where the plan file may not
// have been written yet.
func (pm *PlanManager) CancelPlanMode(chatID string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	if state, ok := pm.plans[chatID]; ok {
		state.IsActive = false
	}
}

// GetPlanState returns the plan state for a chat session.
func (pm *PlanManager) GetPlanState(chatID string) *PlanState {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.plans[chatID]
}

// GetPlanFilePath returns the plan file path for a chat session.
func (pm *PlanManager) GetPlanFilePath(chatID string) string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if state, ok := pm.plans[chatID]; ok {
		return state.PlanFilePath
	}
	return ""
}

// IsPlanMode returns whether a chat session is in plan mode.
func (pm *PlanManager) IsPlanMode(chatID string) bool {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if state, ok := pm.plans[chatID]; ok {
		return state.IsActive
	}
	return false
}

// ReadPlanContent reads the plan file content from disk for a chat session.
func (pm *PlanManager) ReadPlanContent(chatID string) (string, error) {
	pm.mu.RLock()
	state, ok := pm.plans[chatID]
	pm.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("no plan state for chat %s", chatID)
	}
	content, err := os.ReadFile(state.PlanFilePath)
	if err != nil {
		return "", fmt.Errorf("failed to read plan file: %w", err)
	}
	return string(content), nil
}

// IncrementTurnCount increments the turn count for a plan session and returns the new count.
func (pm *PlanManager) IncrementTurnCount(chatID string) int {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if state, ok := pm.plans[chatID]; ok {
		state.TurnCount++
		return state.TurnCount
	}
	return 0
}

// GetTurnCount returns the current turn count for a plan session.
func (pm *PlanManager) GetTurnCount(chatID string) int {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	if state, ok := pm.plans[chatID]; ok {
		return state.TurnCount
	}
	return 0
}
