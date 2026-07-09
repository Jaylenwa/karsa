package sessions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type WorkingState struct {
	ChatID    string            `json:"chatId"`
	Plan      *PlanWorkingState `json:"plan,omitempty"`
	Todos     []TodoItem        `json:"todos,omitempty"`
	Anchor    *PromptAnchor     `json:"promptAnchor,omitempty"`
	UpdatedAt int64             `json:"updatedAt"`
}

// PromptAnchor persists the most recent real prompt token count for a session
// so the budget estimator can keep anchoring to ground truth across restarts,
// instead of re-deriving the whole history from character counts on the first
// call after reload. The watermark (SentCount + SentLastID) is validated against
// the reloaded message set before use, so a rewound or rewritten history simply
// falls back to a full estimate. See contextManager.anchoredEstimate.
type PromptAnchor struct {
	ActualTokens int    `json:"actualTokens"`
	SentCount    int    `json:"sentCount"`
	SentLastID   string `json:"sentLastId"`
}

type PlanWorkingState struct {
	PlanFilePath string `json:"planFilePath,omitempty"`
	Active       bool   `json:"active,omitempty"`
	Approved     bool   `json:"approved,omitempty"`
	EnteredAt    int64  `json:"enteredAt,omitempty"`
	ApprovedAt   int64  `json:"approvedAt,omitempty"`
}

type TodoItem struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
}

func resolveSessionWorkingStatePath(dataDir, chatID string) string {
	return filepath.Join(resolveSessionDir(dataDir, lookupEntry(dataDir, chatID), chatID), "working_state.json")
}

func LoadWorkingState(dataDir, chatID string) (*WorkingState, error) {
	path := resolveSessionWorkingStatePath(dataDir, chatID)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &WorkingState{ChatID: chatID}, nil
		}
		return nil, fmt.Errorf("failed to read working state: %w", err)
	}
	var state WorkingState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("failed to parse working state: %w", err)
	}
	if state.ChatID == "" {
		state.ChatID = chatID
	}
	return &state, nil
}

func SaveWorkingState(dataDir string, state *WorkingState) error {
	if state == nil || state.ChatID == "" {
		return nil
	}
	sessionDir := resolveSessionDir(dataDir, lookupEntry(dataDir, state.ChatID), state.ChatID)
	if err := os.MkdirAll(sessionDir, 0755); err != nil {
		return fmt.Errorf("failed to create session dir: %w", err)
	}
	state.UpdatedAt = time.Now().UnixMilli()
	path := resolveSessionWorkingStatePath(dataDir, state.ChatID)
	tmpPath := path + ".tmp"
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal working state: %w", err)
	}
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write working state temp: %w", err)
	}
	return os.Rename(tmpPath, path)
}

func UpdateWorkingState(dataDir, chatID string, update func(*WorkingState)) error {
	state, err := LoadWorkingState(dataDir, chatID)
	if err != nil {
		return err
	}
	if state.ChatID == "" {
		state.ChatID = chatID
	}
	update(state)
	return SaveWorkingState(dataDir, state)
}

func LoadSessionTodos(dataDir, chatID string) ([]TodoItem, error) {
	state, err := LoadWorkingState(dataDir, chatID)
	if err != nil {
		return nil, err
	}
	if len(state.Todos) == 0 {
		return nil, nil
	}
	todos := make([]TodoItem, len(state.Todos))
	copy(todos, state.Todos)
	return todos, nil
}

func SaveSessionTodos(dataDir, chatID string, todos []TodoItem) error {
	copied := make([]TodoItem, len(todos))
	copy(copied, todos)
	return UpdateWorkingState(dataDir, chatID, func(state *WorkingState) {
		state.Todos = copied
	})
}

func LoadSessionAnchor(dataDir, chatID string) (*PromptAnchor, error) {
	state, err := LoadWorkingState(dataDir, chatID)
	if err != nil {
		return nil, err
	}
	if state.Anchor == nil {
		return nil, nil
	}
	anchor := *state.Anchor
	return &anchor, nil
}

// SaveSessionAnchor persists (or, when anchor is nil, clears) the prompt anchor
// for a session, preserving the rest of the working state.
func SaveSessionAnchor(dataDir, chatID string, anchor *PromptAnchor) error {
	return UpdateWorkingState(dataDir, chatID, func(state *WorkingState) {
		if anchor == nil {
			state.Anchor = nil
			return
		}
		copied := *anchor
		state.Anchor = &copied
	})
}

func LoadSessionPlan(dataDir, chatID string) (*PlanWorkingState, error) {
	state, err := LoadWorkingState(dataDir, chatID)
	if err != nil {
		return nil, err
	}
	if state.Plan == nil {
		return nil, nil
	}
	plan := *state.Plan
	return &plan, nil
}

func SaveSessionPlan(dataDir, chatID string, plan *PlanWorkingState) error {
	return UpdateWorkingState(dataDir, chatID, func(state *WorkingState) {
		if plan == nil {
			state.Plan = nil
			return
		}
		copied := *plan
		state.Plan = &copied
	})
}
