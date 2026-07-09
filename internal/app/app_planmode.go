package app

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/audit"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// GetPendingApprovals returns pending tool approval requests for a chat.
func (a *App) GetPendingApprovals(chatID string) []agent.PendingApprovalInfo {
	return agent.GlobalApprovalManager.GetPendingApprovals(chatID)
}

// ResolveApproval resolves a pending tool approval request.
func (a *App) ResolveApproval(chatID string, toolUseID string, decision string, sessionScope bool) map[string]interface{} {
	if chatID == "" || toolUseID == "" {
		return map[string]interface{}{"success": false, "error": "chatID and toolUseID are required"}
	}

	var d agent.ApprovalDecision
	switch decision {
	case "allow":
		d = agent.ApprovalAllow
	case "allow_session":
		d = agent.ApprovalAllowSession
	case "deny":
		d = agent.ApprovalDeny
	default:
		return map[string]interface{}{"success": false, "error": "invalid decision: must be allow, allow_session, or deny"}
	}

	toolName, toolArgs, rulePattern, source, err := agent.GlobalApprovalManager.ResolveDetailed(toolUseID, d)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	if err := audit.Record(audit.Event{
		Type:        "tool_permission_user_decision",
		ChatID:      chatID,
		ToolUseID:   toolUseID,
		ToolName:    toolName,
		Source:      source,
		Decision:    string(d),
		RulePattern: rulePattern,
		ArgsPreview: audit.ArgsPreview(toolArgs),
	}); err != nil {
		slog.Warn("failed to write approval audit event", "error", err, "chatID", chatID, "toolUseID", toolUseID)
	}

	// Add session-scoped allow rule if requested
	if d == agent.ApprovalAllowSession && toolName != "" {
		// Use the pattern that was shown to the user, not re-generate
		if engine, err := a.getEngine(); err == nil {
			engine.AddAndPersistSessionAllowRule(chatID, toolName, rulePattern)
		}
	}

	return map[string]interface{}{"success": true}
}

func (a *App) activatePlanModeForChat(engine *agent.Engine, chatID string) (*agent.PlanState, error) {
	if chatID == "" {
		return nil, fmt.Errorf("chatID is required")
	}
	// Activate plan mode via PlanManager
	planState := agent.GlobalPlanManager.PlanStart(chatID)

	// Save current context config so we can restore later
	engine.SaveContextConfig(chatID)

	// Activate plan mode state on the session permission context.
	engine.UpdateSessionPlanFilePath(chatID, planState.PlanFilePath)

	// Apply plan mode context modifier (system prompt + allowed tools)
	planPrompt := agent.BuildPlanModeFullPrompt(planState.PlanFilePath, false)
	contextMod := &agent.AgentContextModifier{
		AllowedTools: []string{
			"Read", "Grep", "Glob",
			"WebSearch", "WebFetch",
			"Write", "Edit",
			"PlanStart", "PlanSubmit",
			"AskUser", "TodoWrite", "Skill",
		},
		SystemPrompt: planPrompt,
	}
	engine.ApplyContextModifier(chatID, contextMod)

	// Emit plan_start stream content to frontend using the existing plan_enter event type.
	wailsRuntime.EventsEmit(a.ctx, "stream:"+chatID, api.StreamEvent{
		Type:         api.StreamEventPlanEnter,
		Content:      "PlanStart",
		PlanFilePath: planState.PlanFilePath,
	})

	return planState, nil
}

// PlanStart activates plan mode for a chat session.
// This is called when the user chooses Plan from the chat input actions.
func (a *App) PlanStart(chatID string) map[string]interface{} {
	if chatID == "" {
		return map[string]interface{}{"success": false, "error": "chatID is required"}
	}

	engine, err := a.getEngine()
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	planState, err := a.activatePlanModeForChat(engine, chatID)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	return map[string]interface{}{
		"success":        true,
		"plan_file_path": planState.PlanFilePath,
	}
}

// PlanSubmit ends the current plan mode session from the chat input.
// This is called when the user clicks the Plan status chip in the chat input.
func (a *App) PlanSubmit(chatID string) map[string]interface{} {
	if chatID == "" {
		return map[string]interface{}{"success": false, "error": "chatID is required"}
	}

	engine, err := a.getEngine()
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	// Deactivate plan state without reading the plan file. Manual cancellation
	// must work even before the agent has written the plan file.
	planFilePath := agent.GlobalPlanManager.GetPlanFilePath(chatID)
	agent.GlobalPlanManager.CancelPlanMode(chatID)
	cancelledPlanApprovals := agent.GlobalPlanApprovalManager.CancelAllForChatWithDecisionDetailed(chatID, agent.ApprovalCancel)
	if len(cancelledPlanApprovals) == 0 {
		if err := audit.Record(audit.Event{
			Type:         "plan_approval_cancelled",
			ChatID:       chatID,
			ToolName:     "PlanSubmit",
			Decision:     string(agent.ApprovalCancel),
			Reason:       "manual_exit_plan_mode",
			PlanFilePath: planFilePath,
		}); err != nil {
			slog.Warn("failed to write plan cancel audit event", "error", err, "chatID", chatID)
		}
	} else {
		for _, req := range cancelledPlanApprovals {
			reqPlanFilePath, _ := req.ToolArgs["plan_file_path"].(string)
			if reqPlanFilePath == "" {
				reqPlanFilePath = planFilePath
			}
			if err := a.persistPlanApprovalDecision(chatID, req.ToolUseID, false); err != nil {
				slog.Warn("failed to persist plan cancellation decision", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
			}
			if err := audit.Record(audit.Event{
				Type:         "plan_approval_cancelled",
				ChatID:       chatID,
				ToolUseID:    req.ToolUseID,
				ToolName:     req.ToolName,
				Decision:     string(agent.ApprovalCancel),
				Reason:       "manual_exit_plan_mode",
				PlanFilePath: reqPlanFilePath,
				ArgsPreview:  audit.ArgsPreview(req.ToolArgs),
			}); err != nil {
				slog.Warn("failed to write plan cancel audit event", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
			}
		}
	}

	// Restore pre-plan context config
	engine.RestoreContextConfig(chatID)

	// Clear session-level AllowedTools restriction (restore all tools)
	sessionCtx := engine.GetOrCreateSessionCtx(chatID)
	sessionCtx.SetAllowedTools(nil)

	// Clear plan mode state without changing the selected permission mode.
	engine.UpdateSessionPlanFilePath(chatID, "")

	// Emit plan_submit stream content to frontend using the existing plan_exit event type.
	wailsRuntime.EventsEmit(a.ctx, "stream:"+chatID, api.StreamEvent{
		Type:    api.StreamEventPlanExit,
		Content: "PlanSubmit",
	})

	return map[string]interface{}{"success": true}
}

// GetPlanContent returns the plan mode state and content for a chat session.
func (a *App) GetPlanContent(chatID string) map[string]interface{} {
	if chatID == "" {
		return map[string]interface{}{"active": false, "error": "chatID is required"}
	}

	planState := agent.GlobalPlanManager.GetPlanState(chatID)
	if planState == nil || !planState.IsActive {
		return map[string]interface{}{"active": false}
	}

	content, err := agent.GlobalPlanManager.ReadPlanContent(chatID)
	if err != nil {
		return map[string]interface{}{
			"active":         true,
			"plan_file_path": planState.PlanFilePath,
			"error":          err.Error(),
		}
	}

	return map[string]interface{}{
		"active":         true,
		"plan_file_path": planState.PlanFilePath,
		"plan_content":   content,
	}
}

// ResolvePlanApproval resolves a plan mode approval request.
func (a *App) ResolvePlanApproval(chatID string, toolUseID string, decision string) map[string]interface{} {
	if chatID == "" || toolUseID == "" {
		return map[string]interface{}{"success": false, "error": "chatID and toolUseID are required"}
	}

	var d agent.ApprovalDecision
	switch decision {
	case "allow", "approve":
		d = agent.ApprovalAllow
	case "deny", "reject":
		d = agent.ApprovalDeny
	default:
		return map[string]interface{}{"success": false, "error": "invalid decision: must be approve or reject"}
	}

	_, toolArgs, _, _, err := agent.GlobalPlanApprovalManager.ResolveDetailed(toolUseID, d)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	planFilePath, _ := toolArgs["plan_file_path"].(string)
	if err := audit.Record(audit.Event{
		Type:         "plan_approval_user_decision",
		ChatID:       chatID,
		ToolUseID:    toolUseID,
		ToolName:     "PlanSubmit",
		Decision:     string(d),
		PlanFilePath: planFilePath,
		ArgsPreview:  audit.ArgsPreview(toolArgs),
	}); err != nil {
		slog.Warn("failed to write plan approval audit event", "error", err, "chatID", chatID, "toolUseID", toolUseID)
	}
	if err := a.persistPlanApprovalDecision(chatID, toolUseID, d == agent.ApprovalAllow); err != nil {
		slog.Warn("failed to persist plan approval decision", "error", err, "chatID", chatID, "toolUseID", toolUseID)
	}

	// If approved, restore pre-plan config and clear plan mode state
	if d == agent.ApprovalAllow {
		if engine, err := a.getEngine(); err == nil {
			engine.RestoreContextConfig(chatID)
			// Clear session-level AllowedTools restriction (restore all tools)
			sessionCtx := engine.GetOrCreateSessionCtx(chatID)
			sessionCtx.SetAllowedTools(nil)
			engine.UpdateSessionPlanFilePath(chatID, "")
			if planFilePath != "" {
				engine.ApproveSessionPlan(chatID, planFilePath)
			}
		}
	}

	return map[string]interface{}{"success": true, "approved": d == agent.ApprovalAllow}
}

func (a *App) persistPlanApprovalDecision(chatID string, toolUseID string, approved bool) error {
	appState, err := a.store.GetState()
	if err != nil {
		return err
	}
	chat, ok := appState.Chats[chatID]
	if !ok {
		return fmt.Errorf("chat not found")
	}

	var targetMsg *message.AgentMessage
	for _, msg := range chat.Messages {
		if msg.Type != "assistant" {
			continue
		}
		for _, block := range msg.ContentBlocks {
			if block.Type == string(message.ContentBlockTypePlanApproval) && block.PlanApprovalID == toolUseID {
				targetMsg = msg
				break
			}
		}
		if targetMsg != nil {
			break
		}
	}
	if targetMsg == nil {
		if persister, ok := a.store.(state.MessagePersistence); ok {
			if msgs, err := persister.GetMessages(chatID); err == nil {
				for _, msg := range msgs {
					if msg.Type != "assistant" {
						continue
					}
					for _, block := range msg.ContentBlocks {
						if block.Type == string(message.ContentBlockTypePlanApproval) && block.PlanApprovalID == toolUseID {
							targetMsg = msg
							break
						}
					}
					if targetMsg != nil {
						break
					}
				}
			}
		}
	}
	if targetMsg == nil {
		return nil
	}

	updatedMsg := &message.AgentMessage{}
	*updatedMsg = *targetMsg
	updatedMsg.ContentBlocks = make([]message.ContentBlock, len(targetMsg.ContentBlocks))
	for i, block := range targetMsg.ContentBlocks {
		updatedMsg.ContentBlocks[i] = block
		if block.Type == string(message.ContentBlockTypePlanApproval) && block.PlanApprovalID == toolUseID {
			updatedMsg.ContentBlocks[i].PlanApproved = &approved
		}
	}

	if err := a.store.SetState(func(s *state.AppState) *state.AppState {
		updated := s.Copy()
		if updated.Chats[chatID] == nil {
			return updated
		}
		for i, msg := range updated.Chats[chatID].Messages {
			if msg.ID == updatedMsg.ID {
				updated.Chats[chatID].Messages[i] = updatedMsg
				break
			}
		}
		updated.Chats[chatID].UpdatedAt = time.Now()
		updated.LastModified = time.Now()
		return updated
	}); err != nil {
		return err
	}

	if persister, ok := a.store.(state.MessagePersistence); ok {
		if err := persister.UpdateMessage(chatID, updatedMsg.ID, updatedMsg); err != nil {
			return err
		}
	}
	return nil
}

// ResolveAskUser resolves an AskUser request with user answers.
func (a *App) ResolveAskUser(chatID string, toolUseID string, answersJSON string) map[string]interface{} {
	if chatID == "" || toolUseID == "" {
		return map[string]interface{}{"success": false, "error": "chatID and toolUseID are required"}
	}

	var userInput map[string]interface{}
	if answersJSON != "" {
		if err := json.Unmarshal([]byte(answersJSON), &userInput); err != nil {
			return map[string]interface{}{"success": false, "error": fmt.Sprintf("invalid answers JSON: %v", err)}
		}
	} else {
		userInput = make(map[string]interface{})
	}

	// Extract answers and annotations from user input
	answers := make(map[string]string)
	annotations := make(map[string]map[string]any)
	if a, ok := userInput["answers"].(map[string]interface{}); ok {
		for k, v := range a {
			if s, ok := v.(string); ok {
				answers[k] = s
			}
		}
	}
	if an, ok := userInput["annotations"].(map[string]interface{}); ok {
		for k, v := range an {
			if m, ok := v.(map[string]interface{}); ok {
				annotations[k] = m
			}
		}
	}

	if err := agent.GlobalQuestionManager.Resolve(toolUseID, answers, annotations); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	if err := audit.Record(audit.Event{
		Type:          "ask_user_answered",
		ChatID:        chatID,
		ToolUseID:     toolUseID,
		ToolName:      "AskUser",
		Decision:      "answered",
		QuestionCount: len(answers),
		ArgsPreview:   audit.ArgsPreview(map[string]interface{}{"answers": answers, "annotations": annotations}),
	}); err != nil {
		slog.Warn("failed to write ask_user audit event", "error", err, "chatID", chatID, "toolUseID", toolUseID)
	}

	// Persist answers to the assistant message's ContentBlock so they survive chat reload
	if err := a.persistAskUserAnswers(chatID, toolUseID, answers); err != nil {
		// Non-critical: the question manager already resolved, just persistence failed
		slog.Warn("failed to persist ask_user answers", "error", err, "chatID", chatID, "toolUseID", toolUseID)
	}

	return map[string]interface{}{"success": true}
}

// persistAskUserAnswers updates the ask_user ContentBlock in the assistant message
// with the user's answers, so they survive chat reload.
func (a *App) persistAskUserAnswers(chatID string, toolUseID string, answers map[string]string) error {
	appState, err := a.store.GetState()
	if err != nil {
		return err
	}
	chat, ok := appState.Chats[chatID]
	if !ok {
		return fmt.Errorf("chat not found")
	}

	// Find the assistant message containing the ask_user block
	var targetMsg *message.AgentMessage
	for _, msg := range chat.Messages {
		if msg.Type == "assistant" {
			for _, block := range msg.ContentBlocks {
				if block.Type == string(message.ContentBlockTypeAskUser) && block.QuestionID == toolUseID {
					targetMsg = msg
					break
				}
			}
			if targetMsg != nil {
				break
			}
		}
	}

	if targetMsg == nil {
		return nil // No block found, nothing to update
	}

	// Update the ContentBlock's Answers field
	updatedMsg := &message.AgentMessage{}
	*updatedMsg = *targetMsg
	updatedMsg.ContentBlocks = make([]message.ContentBlock, len(targetMsg.ContentBlocks))
	for i, block := range targetMsg.ContentBlocks {
		updatedMsg.ContentBlocks[i] = block
		if block.Type == string(message.ContentBlockTypeAskUser) && block.QuestionID == toolUseID {
			updatedMsg.ContentBlocks[i].Answers = answers
		}
	}

	// Update in-memory state
	if err := a.store.SetState(func(s *state.AppState) *state.AppState {
		updated := s.Copy()
		for i, msg := range updated.Chats[chatID].Messages {
			if msg.ID == updatedMsg.ID {
				updated.Chats[chatID].Messages[i] = updatedMsg
				break
			}
		}
		updated.Chats[chatID].UpdatedAt = time.Now()
		updated.LastModified = time.Now()
		return updated
	}); err != nil {
		return err
	}

	// Persist to disk
	if persister, ok := a.store.(state.MessagePersistence); ok {
		if err := persister.UpdateMessage(chatID, updatedMsg.ID, updatedMsg); err != nil {
			return err
		}
	}

	return nil
}
