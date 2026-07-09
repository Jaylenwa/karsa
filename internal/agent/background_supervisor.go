package agent

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/message"
)

const (
	maxForcedContinuations = 2

	backgroundMetaBashID       = "bash_id"
	backgroundMetaCommand      = "command"
	backgroundMetaStatus       = "status"
	backgroundMetaExited       = "exited"
	backgroundMetaRequiresPoll = "requires_follow_up"
)

type backgroundCommandState struct {
	BashID       string
	Command      string
	Shell        string
	Status       string
	StartedAt    time.Time
	LastPromptAt time.Time
	LastOutputAt time.Time
}

type backgroundCommandSupervisor struct {
	mu       sync.Mutex
	commands map[string]map[string]*backgroundCommandState
	forced   map[string]int
}

func newBackgroundCommandSupervisor() *backgroundCommandSupervisor {
	return &backgroundCommandSupervisor{
		commands: make(map[string]map[string]*backgroundCommandState),
		forced:   make(map[string]int),
	}
}

func (s *backgroundCommandSupervisor) ObserveToolCall(chatID, toolName string, input map[string]interface{}) {
	if s == nil || chatID == "" {
		return
	}
	if toolName != "BashOutput" && toolName != "KillBash" {
		return
	}
	bashID, _ := input["bash_id"].(string)
	if bashID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	byID := s.commands[chatID]
	if byID == nil {
		return
	}
	cmd := byID[bashID]
	if cmd == nil {
		return
	}
	if toolName == "BashOutput" {
		cmd.LastOutputAt = time.Now()
	}
	if toolName == "KillBash" {
		cmd.Status = "stopped"
		delete(byID, bashID)
	}
	if len(byID) == 0 {
		delete(s.commands, chatID)
	}
}

func (s *backgroundCommandSupervisor) ObserveToolResult(chatID, toolName string, result *ToolCall) {
	if s == nil || chatID == "" || result == nil || result.Result == nil {
		return
	}
	meta := result.Result.Metadata
	if len(meta) == 0 {
		return
	}
	if uiOnly, _ := meta["ui_only"].(bool); uiOnly {
		return
	}
	bashID, _ := meta[backgroundMetaBashID].(string)
	if bashID == "" {
		return
	}
	status, _ := meta[backgroundMetaStatus].(string)
	exited, _ := meta[backgroundMetaExited].(bool)

	s.mu.Lock()
	defer s.mu.Unlock()

	byID := s.commands[chatID]
	if byID == nil {
		byID = make(map[string]*backgroundCommandState)
		s.commands[chatID] = byID
	}

	switch toolName {
	case "Bash", "PowerShell":
		if exited || status == "completed" || status == "failed" {
			delete(byID, bashID)
			break
		}
		command, _ := meta[backgroundMetaCommand].(string)
		shell, _ := meta["shell"].(string)
		if existing := byID[bashID]; existing != nil {
			existing.Command = command
			existing.Shell = shell
			existing.Status = status
			break
		}
		byID[bashID] = &backgroundCommandState{
			BashID:    bashID,
			Command:   command,
			Shell:     shell,
			Status:    firstNonBlank(status, "running"),
			StartedAt: time.Now(),
		}
	case "BashOutput":
		if cmd := byID[bashID]; cmd != nil {
			cmd.Status = firstNonBlank(status, cmd.Status)
			cmd.LastOutputAt = time.Now()
		}
		if exited || status == "completed" || status == "failed" {
			delete(byID, bashID)
		}
	case "KillBash":
		delete(byID, bashID)
	}

	if len(byID) == 0 {
		delete(s.commands, chatID)
	}
}

func (s *backgroundCommandSupervisor) Pending(chatID string) []*backgroundCommandState {
	if s == nil || chatID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	byID := s.commands[chatID]
	if len(byID) == 0 {
		return nil
	}
	out := make([]*backgroundCommandState, 0, len(byID))
	for _, cmd := range byID {
		if cmd == nil {
			continue
		}
		cp := *cmd
		out = append(out, &cp)
	}
	return out
}

func (s *backgroundCommandSupervisor) ResetForcedContinuations(chatID string) {
	if s == nil || chatID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.forced, chatID)
}

func (s *backgroundCommandSupervisor) ShouldForceContinue(chatID string) bool {
	if s == nil || chatID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.commands[chatID]) == 0 {
		return false
	}
	if s.forced[chatID] >= maxForcedContinuations {
		return false
	}
	s.forced[chatID]++
	return true
}

func (s *backgroundCommandSupervisor) BuildPromptMessage(chatID string) *message.AgentMessage {
	pending := s.Pending(chatID)
	if len(pending) == 0 {
		return nil
	}
	now := time.Now()

	s.mu.Lock()
	if byID := s.commands[chatID]; byID != nil {
		for _, cmd := range byID {
			cmd.LastPromptAt = now
		}
	}
	s.mu.Unlock()

	var b strings.Builder
	b.WriteString("Background command supervision is active.\n")
	b.WriteString("One or more shell commands are still running from earlier tool calls. Treat them as owned work, not as detached UI-only tasks.\n")
	b.WriteString("Before making progress that depends on their results, explain briefly to the user that you are waiting/checking, then call BashOutput with the relevant bash_id and a short wait_ms such as 3000-5000. If a command stays silent or appears stuck, decide whether to wait, use a non-dependent fallback, or call KillBash.\n")
	b.WriteString("Do not assume a background command succeeded until BashOutput reports completed.\n\n")
	b.WriteString("Pending commands:\n")
	for _, cmd := range pending {
		b.WriteString(fmt.Sprintf("- bash_id: %s\n", cmd.BashID))
		if cmd.Command != "" {
			b.WriteString(fmt.Sprintf("  command: %s\n", cmd.Command))
		}
		b.WriteString(fmt.Sprintf("  status: %s\n", firstNonBlank(cmd.Status, "running")))
		if !cmd.StartedAt.IsZero() {
			b.WriteString(fmt.Sprintf("  running_for_seconds: %.0f\n", now.Sub(cmd.StartedAt).Seconds()))
		}
	}

	return &message.AgentMessage{
		ID:        uuid.New().String(),
		Type:      string(MessageTypeSystem),
		Role:      string(MessageTypeSystem),
		Content:   b.String(),
		Timestamp: now,
		IsMeta:    true,
	}
}

func (s *backgroundCommandSupervisor) BuildContinuationMessage(chatID string) *message.AgentMessage {
	pending := s.Pending(chatID)
	if len(pending) == 0 {
		return nil
	}
	now := time.Now()

	var b strings.Builder
	b.WriteString("You were about to end this turn, but one or more background commands are still running and have not been confirmed this turn.\n")
	b.WriteString("Before treating the task as complete, call BashOutput for the relevant bash_id to check the final status, or call KillBash if you intend to stop it. If you intentionally leave it running, explicitly tell the user it will continue in the background and that you will report back later.\n")
	b.WriteString("Do not claim the task is complete until the background command status has been confirmed.\n\n")
	b.WriteString("Pending commands:\n")
	for _, cmd := range pending {
		b.WriteString(fmt.Sprintf("- bash_id: %s\n", cmd.BashID))
		if cmd.Command != "" {
			b.WriteString(fmt.Sprintf("  command: %s\n", cmd.Command))
		}
		b.WriteString(fmt.Sprintf("  status: %s\n", firstNonBlank(cmd.Status, "running")))
		if !cmd.StartedAt.IsZero() {
			b.WriteString(fmt.Sprintf("  running_for_seconds: %.0f\n", now.Sub(cmd.StartedAt).Seconds()))
		}
	}

	return &message.AgentMessage{
		ID:        uuid.New().String(),
		Type:      string(MessageTypeSystem),
		Role:      string(MessageTypeSystem),
		Content:   b.String(),
		Timestamp: now,
		IsMeta:    true,
	}
}

func firstNonBlank(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func singleAgentMessage(msg *message.AgentMessage) []*message.AgentMessage {
	if msg == nil {
		return nil
	}
	return []*message.AgentMessage{msg}
}

func pendingBackgroundCommandIDs(commands []*backgroundCommandState) []string {
	if len(commands) == 0 {
		return nil
	}
	ids := make([]string, 0, len(commands))
	for _, cmd := range commands {
		if cmd != nil && cmd.BashID != "" {
			ids = append(ids, cmd.BashID)
		}
	}
	return ids
}
