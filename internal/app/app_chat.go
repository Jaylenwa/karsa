package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/agent/subagent"
	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/attachments"
	"github.com/jaylen/karsa/internal/audit"
	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/memory"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/pathguard"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/types"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// ListChats returns all chats sorted by creation time (newest first).
func (a *App) ListChats() api.ChatsResponse {
	appState, err := a.store.GetState()
	if err != nil {
		return api.ChatsResponse{}
	}

	chats := make([]api.ChatInfo, 0, len(appState.Chats))
	for _, chat := range appState.Chats {
		chats = append(chats, api.ChatInfo{
			ID:          chat.ID,
			Title:       chat.Title,
			CreatedAt:   chat.CreatedAt.Format(time.RFC3339),
			UpdatedAt:   chat.UpdatedAt.Format(time.RFC3339),
			SessionType: chat.SessionType,
			ProjectID:   chat.ProjectID,
			ProjectPath: chat.ProjectPath,
			PinnedAt:    formatOptionalTime(chat.PinnedAt),
			ArchivedAt:  formatOptionalTime(chat.ArchivedAt),
		})
	}

	sort.Slice(chats, func(i, j int) bool {
		iTime, _ := time.Parse(time.RFC3339, chats[i].CreatedAt)
		jTime, _ := time.Parse(time.RFC3339, chats[j].CreatedAt)
		return iTime.After(jTime)
	})

	return api.ChatsResponse{Chats: chats}
}

// CreateChat creates a new chat session (sandboxed, no project folder).
func (a *App) CreateChat(title string) api.CreateChatResponse {
	chatID := uuid.New().String()
	now := time.Now()

	// Create sandbox directory for this chat session — hard fail if sandbox cannot be created.
	// A chat session without a sandbox has no write boundary, which is a security risk.
	sandboxPath, err := pathguard.CreateSandbox(a.dataDir, chatID)
	if err != nil {
		slog.Error("failed to create sandbox for chat session", "chatID", chatID, "err", err)
		return api.CreateChatResponse{}
	}

	chat := &state.Chat{
		ID:          chatID,
		Title:       title,
		Messages:    make([]*message.AgentMessage, 0),
		CreatedAt:   now,
		UpdatedAt:   now,
		SessionType: string(types.SessionTypeChat),
		SandboxPath: sandboxPath,
	}

	a.store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = chat
		s.ActiveChatID = chatID
		s.LastModified = time.Now()
		return s
	})

	// Persist session type and sandbox path to session_rules.json
	if ss, ok := a.store.(*state.SessionStore); ok {
		rules := &sessions.SessionRules{
			ChatID:      chatID,
			SessionType: string(types.SessionTypeChat),
			SandboxPath: sandboxPath,
		}
		ss.SaveSessionRules(chatID, rules)
	}

	return api.CreateChatResponse{
		Chat: api.ChatInfo{
			ID:          chatID,
			Title:       chat.Title,
			CreatedAt:   now.Format(time.RFC3339),
			UpdatedAt:   now.Format(time.RFC3339),
			SessionType: string(types.SessionTypeChat),
		},
	}
}

func formatOptionalTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

// GetChat returns a single chat with full message history.
func (a *App) GetChat(chatID string) (api.GetChatResponse, error) {
	if chatID == "" {
		return api.GetChatResponse{}, fmt.Errorf("chat ID is required")
	}

	appState, err := a.store.GetState()
	if err != nil {
		return api.GetChatResponse{}, err
	}

	chat, ok := appState.Chats[chatID]
	if !ok {
		return api.GetChatResponse{}, fmt.Errorf("chat not found")
	}

	var allMessages []*message.AgentMessage
	if persister, ok := a.store.(state.MessagePersistence); ok {
		diskMessages, err := persister.GetMessages(chatID)
		if err != nil {
			slog.Warn("failed to read messages from disk, falling back to memory", "error", err, "chatID", chatID)
			allMessages = chat.Messages
		} else {
			allMessages = diskMessages
		}
	} else {
		allMessages = chat.Messages
	}

	visibleMessages := compact.GetVisibleMessagesForFrontend(allMessages)
	compactMarker := compactMarkerForAPI(allMessages, visibleMessages)
	messages := a.messagesForAPI(chatID, allMessages, visibleMessages, agent.GlobalRunRegistry.HasActiveRun(chatID))

	return api.GetChatResponse{
		Chat: &api.ChatDetail{
			ID:            chat.ID,
			Title:         chat.Title,
			Messages:      messages,
			CompactMarker: compactMarker,
			CreatedAt:     chat.CreatedAt.Format(time.RFC3339),
			UpdatedAt:     chat.UpdatedAt.Format(time.RFC3339),
		},
	}, nil
}

func (a *App) messagesForAPI(assetChatID string, allMessages, visibleMessages []*message.AgentMessage, hasActiveRun bool) []api.Message {
	toolResultMap := make(map[string]*message.ContentBlock)
	askAnswersFallback := make(map[string]map[string]string)
	planApprovalFallback := make(map[string]string)
	for _, msg := range allMessages {
		if msg == nil || msg.Type != "tool_result" {
			continue
		}
		for _, block := range msg.ContentBlocks {
			if block.Type == string(message.ContentBlockTypeToolResult) && block.ToolResult != nil {
				toolResultMap[block.ToolResult.ToolUseID] = &block
			}
		}
		if msg.ToolName == "AskUser" {
			for _, block := range msg.ContentBlocks {
				if block.Type == string(message.ContentBlockTypeToolResult) && block.ToolResult != nil {
					var result struct {
						Answers map[string]string `json:"answers"`
					}
					if json.Unmarshal([]byte(block.ToolResult.Content), &result) == nil && len(result.Answers) > 0 {
						askAnswersFallback[msg.ToolUseID] = result.Answers
					}
				}
			}
		}
		if msg.ToolName == "PlanSubmit" {
			for _, block := range msg.ContentBlocks {
				if block.Type == string(message.ContentBlockTypeToolResult) && block.ToolResult != nil {
					var result struct {
						PlanFilePath string `json:"plan_file_path"`
						Status       string `json:"status"`
					}
					if json.Unmarshal([]byte(block.ToolResult.Content), &result) == nil && result.PlanFilePath != "" {
						switch result.Status {
						case "plan_approved":
							planApprovalFallback[result.PlanFilePath] = "approved"
						case "plan_rejected":
							planApprovalFallback[result.PlanFilePath] = "rejected"
						case "plan_cancelled":
							planApprovalFallback[result.PlanFilePath] = "cancelled"
						}
					}
				}
			}
		}
	}

	messages := make([]api.Message, 0, len(visibleMessages))
	for _, msg := range visibleMessages {
		if msg == nil {
			continue
		}
		apiMsg := api.Message{
			ID:                   msg.ID,
			Type:                 msg.Type,
			Content:              msg.Content,
			Timestamp:            msg.Timestamp,
			ToolUseID:            msg.ToolUseID,
			ToolName:             msg.ToolName,
			ProcessingDurationMs: msg.ProcessingDurationMs,
			Usage:                usageForAPI(msg.Usage),
			OriginalInput:        msg.OriginalInput,
		}

		if msg.OriginalInput != "" {
			apiMsg.Content = msg.OriginalInput
		}
		if assetChatID != "" && msg.Type == "user" && len(msg.ContentBlocks) > 0 {
			apiMsg.Attachments = a.messageAttachmentsForAPI(assetChatID, msg.ContentBlocks)
		}

		if msg.Type == "assistant" {
			apiMsg.Thinking = message.ExtractThinking(msg)
			for i, block := range msg.ContentBlocks {
				switch block.Type {
				case string(message.ContentBlockTypeThinking):
					apiMsg.StreamBlocks = append(apiMsg.StreamBlocks, api.StreamBlock{
						ID:      fmt.Sprintf("thinking-%d", i),
						Type:    "thinking",
						Content: block.Thinking,
					})
				case string(message.ContentBlockTypeToolCall):
					if block.ToolCall != nil {
						apiMsg.StreamBlocks = append(apiMsg.StreamBlocks, api.StreamBlock{
							ID:     block.ToolCall.ID,
							Type:   "tool_call",
							Name:   block.ToolCall.Name,
							Args:   block.ToolCall.Input,
							Status: "pending",
						})
					}
				case string(message.ContentBlockTypeText):
					if block.Text != "" {
						apiMsg.StreamBlocks = append(apiMsg.StreamBlocks, api.StreamBlock{
							ID:      fmt.Sprintf("text-%d", i),
							Type:    "text",
							Content: block.Text,
						})
					}
				case string(message.ContentBlockTypePlanEnter):
					apiMsg.StreamBlocks = append(apiMsg.StreamBlocks, api.StreamBlock{
						ID:           fmt.Sprintf("plan-%s", block.PlanFilePath),
						Type:         "plan_enter",
						PlanFilePath: block.PlanFilePath,
						Status:       "approved",
					})
				case string(message.ContentBlockTypePlanApproval):
					status := "pending"
					if block.PlanApproved != nil {
						if *block.PlanApproved {
							status = "approved"
						} else {
							status = "rejected"
						}
					} else if fb, ok := planApprovalFallback[block.PlanFilePath]; ok {
						status = fb
					}
					id := block.PlanApprovalID
					if id == "" {
						id = fmt.Sprintf("plan-approval-%s", block.PlanFilePath)
					}
					apiMsg.StreamBlocks = append(apiMsg.StreamBlocks, api.StreamBlock{
						ID:           id,
						Type:         "plan_approval_request",
						PlanFilePath: block.PlanFilePath,
						Content:      block.PlanContent,
						Status:       status,
					})
				case string(message.ContentBlockTypeAskUser):
					questions := make([]api.QuestionJSON, 0, len(block.Questions))
					for _, q := range block.Questions {
						opts := make([]api.QuestionOptionJSON, 0, len(q.Options))
						for _, o := range q.Options {
							opts = append(opts, api.QuestionOptionJSON{
								Label:       o.Label,
								Description: o.Description,
								Preview:     o.Preview,
							})
						}
						questions = append(questions, api.QuestionJSON{
							Question:    q.Question,
							Header:      q.Header,
							Options:     opts,
							MultiSelect: q.MultiSelect,
						})
					}
					status := "answered"
					answers := block.Answers
					if len(block.Answers) == 0 {
						for _, fallbackAnswers := range askAnswersFallback {
							matched := false
							for _, q := range block.Questions {
								if _, exists := fallbackAnswers[q.Question]; exists {
									matched = true
									break
								}
							}
							if matched {
								answers = fallbackAnswers
								break
							}
						}
						if len(answers) == 0 {
							status = "pending"
						}
					}
					apiMsg.StreamBlocks = append(apiMsg.StreamBlocks, api.StreamBlock{
						ID:        block.QuestionID,
						Type:      "ask_user",
						Questions: questions,
						Status:    status,
						Answers:   answers,
					})
				}
			}

			for i := range apiMsg.StreamBlocks {
				if apiMsg.StreamBlocks[i].Type != "tool_call" {
					continue
				}
				if resultBlock, ok := toolResultMap[apiMsg.StreamBlocks[i].ID]; ok && resultBlock.ToolResult != nil {
					apiMsg.StreamBlocks[i].Status = "completed"
					apiMsg.StreamBlocks[i].Result = resultBlock.ToolResult.Content
					apiMsg.StreamBlocks[i].IsError = resultBlock.ToolResult.IsError
					apiMsg.StreamBlocks[i].Metadata = resultBlock.ToolResult.Metadata
				} else if apiMsg.StreamBlocks[i].Status == "pending" && !hasActiveRun {
					apiMsg.StreamBlocks[i].Status = "cancelled"
					apiMsg.StreamBlocks[i].IsError = true
					apiMsg.StreamBlocks[i].Result = "Tool execution was interrupted before it completed."
				}
			}
		}

		messages = append(messages, apiMsg)
	}
	return messages
}

// GetSubAgentTranscript returns a read-only view of a sub-agent sidechain
// transcript. Sub-agents remain attached to their parent chat and are never
// inserted into the ordinary Chats map.
func (a *App) GetSubAgentTranscript(parentChatID, agentID string) (api.SubAgentTranscriptResponse, error) {
	parentChatID = strings.TrimSpace(parentChatID)
	agentID = strings.TrimSpace(agentID)
	if parentChatID == "" {
		return api.SubAgentTranscriptResponse{}, fmt.Errorf("parent chat ID is required")
	}
	if agentID == "" {
		return api.SubAgentTranscriptResponse{}, fmt.Errorf("agent ID is required")
	}

	if snapshot, ok := subagent.GlobalSubAgentRegistry.Snapshot(agentID); ok {
		if snapshot.ParentID != parentChatID {
			return api.SubAgentTranscriptResponse{}, fmt.Errorf("sub-agent %s does not belong to chat %s", agentID, parentChatID)
		}
		visibleMessages := compact.GetVisibleMessagesForFrontend(snapshot.Messages)
		return api.SubAgentTranscriptResponse{
			AgentID:         snapshot.ID,
			ParentChatID:    snapshot.ParentID,
			ParentAgentID:   snapshot.ParentAgentID,
			ParentToolUseID: snapshot.ParentToolUseID,
			AgentType:       snapshot.AgentType,
			Description:     snapshot.Description,
			Status:          string(snapshot.Status),
			StartedAt:       formatOptionalTime(snapshot.StartedAt),
			CompletedAt:     formatOptionalTime(snapshot.CompletedAt),
			Messages:        a.messagesForAPI(parentChatID, snapshot.Messages, visibleMessages, snapshot.Status == subagent.StatusRunning),
		}, nil
	}

	metadata, err := subagent.ReadAgentMetadata(a.dataDir, parentChatID, agentID)
	if err != nil {
		return api.SubAgentTranscriptResponse{}, fmt.Errorf("read sub-agent metadata: %w", err)
	}

	transcriptExists := subagent.AgentTranscriptExists(a.dataDir, parentChatID, agentID)
	transcriptMessages, err := subagent.ReadAgentTranscript(a.dataDir, parentChatID, agentID)
	if err != nil {
		if os.IsNotExist(err) {
			return api.SubAgentTranscriptResponse{}, fmt.Errorf("sub-agent transcript not found")
		}
		return api.SubAgentTranscriptResponse{}, fmt.Errorf("read sub-agent transcript: %w", err)
	}
	if !transcriptExists && (metadata == nil || (metadata.AgentType == "" && metadata.Description == "")) {
		return api.SubAgentTranscriptResponse{}, fmt.Errorf("sub-agent transcript not found")
	}

	messages := agentMessagesFromTranscriptMessages(transcriptMessages)
	visibleMessages := compact.GetVisibleMessagesForFrontend(messages)
	return api.SubAgentTranscriptResponse{
		AgentID:         agentID,
		ParentChatID:    parentChatID,
		ParentAgentID:   metadataString(metadata, func(m *subagent.AgentMetadata) string { return m.ParentAgentID }),
		ParentToolUseID: metadataString(metadata, func(m *subagent.AgentMetadata) string { return m.ParentToolUseID }),
		AgentType:       metadataString(metadata, func(m *subagent.AgentMetadata) string { return m.AgentType }),
		Description:     metadataString(metadata, func(m *subagent.AgentMetadata) string { return m.Description }),
		Status:          metadataStringDefault(metadata, func(m *subagent.AgentMetadata) string { return m.Status }, "completed"),
		StartedAt:       metadataString(metadata, func(m *subagent.AgentMetadata) string { return m.StartedAt }),
		CompletedAt:     metadataString(metadata, func(m *subagent.AgentMetadata) string { return m.CompletedAt }),
		Messages:        a.messagesForAPI(parentChatID, messages, visibleMessages, false),
	}, nil
}

func metadataString(metadata *subagent.AgentMetadata, pick func(*subagent.AgentMetadata) string) string {
	if metadata == nil {
		return ""
	}
	return pick(metadata)
}

func metadataStringDefault(metadata *subagent.AgentMetadata, pick func(*subagent.AgentMetadata) string, fallback string) string {
	value := metadataString(metadata, pick)
	if value == "" {
		return fallback
	}
	return value
}

func agentMessagesFromTranscriptMessages(transcriptMessages []*sessions.TranscriptMessage) []*message.AgentMessage {
	messages := make([]*message.AgentMessage, 0, len(transcriptMessages))
	for _, msg := range transcriptMessages {
		if msg == nil {
			continue
		}
		messages = append(messages, &message.AgentMessage{
			ID:                   msg.ID,
			Type:                 msg.Type,
			Role:                 msg.Role,
			Subtype:              msg.Subtype,
			Content:              msg.Content,
			OriginalInput:        msg.OriginalInput,
			OriginalMessageID:    msg.OriginalMessageID,
			Timestamp:            time.UnixMilli(msg.Timestamp),
			IsMeta:               msg.IsMeta,
			ToolUseID:            msg.ToolUseID,
			ToolName:             msg.ToolName,
			ProcessingDurationMs: msg.ProcessingDurationMs,
			Usage:                tokenUsageFromTranscript(msg.Usage),
			CompactMarker:        compactMarkerMessageFromTranscript(msg.CompactMarker),
			ContentBlocks:        contentBlocksFromTranscript(msg.ContentBlocks),
		})
	}
	return messages
}

func tokenUsageFromTranscript(usage *sessions.TokenUsage) *message.TokenUsage {
	if usage == nil {
		return nil
	}
	return &message.TokenUsage{
		InputTokens:       usage.InputTokens,
		OutputTokens:      usage.OutputTokens,
		CacheReadTokens:   usage.CacheReadTokens,
		CacheCreateTokens: usage.CacheCreateTokens,
	}
}

func compactMarkerMessageFromTranscript(marker *sessions.CompactMarker) *message.CompactMarker {
	if marker == nil {
		return nil
	}
	result := &message.CompactMarker{
		SummarizedThroughMessageID: marker.SummarizedThroughMessageID,
		RetainedFromMessageID:      marker.RetainedFromMessageID,
		OriginalTokens:             marker.OriginalTokens,
		CompactedTokens:            marker.CompactedTokens,
	}
	if marker.CompactedAt > 0 {
		result.CompactedAt = time.UnixMilli(marker.CompactedAt)
	}
	return result
}

func contentBlocksFromTranscript(blocks []sessions.ContentBlock) []message.ContentBlock {
	if len(blocks) == 0 {
		return nil
	}
	result := make([]message.ContentBlock, 0, len(blocks))
	for _, block := range blocks {
		msgBlock := message.ContentBlock{
			Type:           block.Type,
			Text:           block.Text,
			Thinking:       block.Thinking,
			PlanFilePath:   block.PlanFilePath,
			PlanApprovalID: block.PlanApprovalID,
			PlanContent:    block.PlanContent,
			PlanApproved:   block.PlanApproved,
			QuestionID:     block.QuestionID,
			Answers:        block.Answers,
		}
		if block.ToolCall != nil {
			msgBlock.ToolCall = &message.ToolCallBlockData{
				ID:    block.ToolCall.ID,
				Name:  block.ToolCall.Name,
				Input: block.ToolCall.Input,
			}
		}
		if block.ToolResult != nil {
			msgBlock.ToolResult = &message.ToolResultBlockData{
				ToolUseID: block.ToolResult.ToolUseID,
				Content:   block.ToolResult.Content,
				IsError:   block.ToolResult.IsError,
				Metadata:  block.ToolResult.Metadata,
			}
		}
		if block.Image != nil {
			msgBlock.Image = &message.ImageBlockData{
				AttachmentID: block.Image.AttachmentID,
				Name:         block.Image.Name,
				MimeType:     block.Image.MimeType,
				SizeBytes:    block.Image.SizeBytes,
				AssetRelPath: block.Image.AssetRelPath,
				Summary:      block.Image.Summary,
			}
		}
		if block.File != nil {
			msgBlock.File = &message.FileBlockData{
				AttachmentID: block.File.AttachmentID,
				Name:         block.File.Name,
				MimeType:     block.File.MimeType,
				SizeBytes:    block.File.SizeBytes,
				AssetRelPath: block.File.AssetRelPath,
			}
		}
		if len(block.Questions) > 0 {
			msgBlock.Questions = make([]message.ContentBlockQuestion, 0, len(block.Questions))
			for _, question := range block.Questions {
				options := make([]message.ContentBlockQuestionOption, 0, len(question.Options))
				for _, option := range question.Options {
					options = append(options, message.ContentBlockQuestionOption{
						Label:       option.Label,
						Description: option.Description,
						Preview:     option.Preview,
					})
				}
				msgBlock.Questions = append(msgBlock.Questions, message.ContentBlockQuestion{
					Question:    question.Question,
					Header:      question.Header,
					Options:     options,
					MultiSelect: question.MultiSelect,
				})
			}
		}
		result = append(result, msgBlock)
	}
	return result
}

func (a *App) GetSessionTodos(chatID string) ([]api.TodoItemJSON, error) {
	if chatID == "" {
		return []api.TodoItemJSON{}, nil
	}
	todos, err := sessions.LoadSessionTodos(a.dataDir, chatID)
	if err != nil {
		return nil, err
	}
	return todoItemsForAPI(todos), nil
}

func usageForAPI(usage *message.TokenUsage) *api.Usage {
	if usage == nil {
		return nil
	}
	return &api.Usage{
		InputTokens:       usage.InputTokens,
		OutputTokens:      usage.OutputTokens,
		CacheReadTokens:   usage.CacheReadTokens,
		CacheCreateTokens: usage.CacheCreateTokens,
	}
}

func todoItemsForAPI(items []sessions.TodoItem) []api.TodoItemJSON {
	if len(items) == 0 {
		return []api.TodoItemJSON{}
	}
	todos := make([]api.TodoItemJSON, 0, len(items))
	for _, item := range items {
		todos = append(todos, api.TodoItemJSON{
			Content:  item.Content,
			Status:   item.Status,
			Priority: item.Priority,
		})
	}
	return todos
}

func compactMarkerForAPI(allMessages, visibleMessages []*message.AgentMessage) *api.CompactMarker {
	var latest *message.CompactMarker
	for _, msg := range allMessages {
		if msg == nil || !msg.IsMeta || msg.Subtype != compact.CompactSummarySubtype || msg.CompactMarker == nil {
			continue
		}
		latest = msg.CompactMarker
	}
	if latest == nil || latest.RetainedFromMessageID == "" {
		return nil
	}
	for _, msg := range visibleMessages {
		if msg != nil && msg.ID == latest.RetainedFromMessageID {
			return &api.CompactMarker{
				CompactedAt:                latest.CompactedAt,
				SummarizedThroughMessageID: latest.SummarizedThroughMessageID,
				RetainedFromMessageID:      latest.RetainedFromMessageID,
				OriginalTokens:             latest.OriginalTokens,
				CompactedTokens:            latest.CompactedTokens,
			}
		}
	}
	return nil
}

// DeleteChat deletes a chat.
func (a *App) DeleteChat(chatID string) (api.DeleteChatResponse, error) {
	if chatID == "" {
		return api.DeleteChatResponse{}, fmt.Errorf("chat ID is required")
	}

	// Check if this is a chat session so we can clean up the sandbox
	appState, _ := a.store.GetState()
	var sandboxPath string
	if appState != nil && appState.Chats[chatID] != nil {
		sandboxPath = appState.Chats[chatID].SandboxPath
	}

	a.store.SetState(func(s *state.AppState) *state.AppState {
		delete(s.Chats, chatID)
		delete(s.FileHistory, chatID)
		if s.ActiveChatID == chatID {
			s.ActiveChatID = ""
		}
		s.LastModified = time.Now()
		return s
	})

	if store, ok := a.store.(*state.SessionStore); ok {
		if err := store.DeleteChat(chatID); err != nil {
			return api.DeleteChatResponse{}, err
		}
	}

	// Remove session permission context from engine
	if engine, err := a.getEngine(); err == nil {
		engine.RemoveSessionPermCtx(chatID)
		engine.RemoveSessionCtx(chatID)
	}

	// Clean up sandbox directory for chat sessions
	if sandboxPath != "" {
		if err := pathguard.DeleteSandbox(a.dataDir, chatID); err != nil {
			slog.Warn("failed to delete sandbox on chat deletion", "chatID", chatID, "err", err)
		}
	}

	return api.DeleteChatResponse{Success: true}, nil
}

// RenameChat renames a chat.
func (a *App) RenameChat(chatID string, title string) (map[string]bool, error) {
	if chatID == "" {
		return nil, fmt.Errorf("chat ID is required")
	}
	if strings.TrimSpace(title) == "" {
		return nil, fmt.Errorf("title cannot be empty")
	}

	err := a.store.SetState(func(s *state.AppState) *state.AppState {
		if chat, ok := s.Chats[chatID]; ok {
			chat.Title = title
			chat.UpdatedAt = time.Now()
		}
		s.LastModified = time.Now()
		return s
	})
	if err != nil {
		return nil, err
	}

	// Persist title to disk so it survives restarts
	if ss, ok := a.store.(*state.SessionStore); ok {
		if err := ss.SessionsManager().UpdateSession(chatID, func(e *sessions.SessionEntry) {
			e.Title = title
		}); err != nil {
			slog.Error("failed to persist renamed session title", "chatID", chatID, "err", err)
		}
	}

	return map[string]bool{"success": true}, nil
}

// SetChatPinned pins or unpins a chat.
func (a *App) SetChatPinned(chatID string, pinned bool) (map[string]interface{}, error) {
	if chatID == "" {
		return nil, fmt.Errorf("chat ID is required")
	}

	var pinnedAt time.Time
	if pinned {
		pinnedAt = time.Now()
	}

	err := a.store.SetState(func(s *state.AppState) *state.AppState {
		if chat, ok := s.Chats[chatID]; ok {
			chat.PinnedAt = pinnedAt
		}
		s.LastModified = time.Now()
		return s
	})
	if err != nil {
		return nil, err
	}

	if store, ok := a.store.(*state.SessionStore); ok {
		err = store.SessionsManager().UpdateSession(chatID, func(entry *sessions.SessionEntry) {
			if pinned {
				entry.PinnedAt = pinnedAt.UnixMilli()
			} else {
				entry.PinnedAt = 0
			}
		})
		if err != nil {
			return nil, err
		}
	}

	return map[string]interface{}{
		"success":  true,
		"pinnedAt": formatOptionalTime(pinnedAt),
	}, nil
}

// SetChatArchived archives or unarchives a chat without deleting its data.
func (a *App) SetChatArchived(chatID string, archived bool) (map[string]interface{}, error) {
	if chatID == "" {
		return nil, fmt.Errorf("chat ID is required")
	}

	var archivedAt time.Time
	if archived {
		archivedAt = time.Now()
	}

	err := a.store.SetState(func(s *state.AppState) *state.AppState {
		if chat, ok := s.Chats[chatID]; ok {
			chat.ArchivedAt = archivedAt
		}
		if archived && s.ActiveChatID == chatID {
			s.ActiveChatID = ""
		}
		s.LastModified = time.Now()
		return s
	})
	if err != nil {
		return nil, err
	}

	if store, ok := a.store.(*state.SessionStore); ok {
		err = store.SessionsManager().UpdateSession(chatID, func(entry *sessions.SessionEntry) {
			if archived {
				entry.ArchivedAt = archivedAt.UnixMilli()
			} else {
				entry.ArchivedAt = 0
			}
		})
		if err != nil {
			return nil, err
		}
	}

	return map[string]interface{}{
		"success":    true,
		"archivedAt": formatOptionalTime(archivedAt),
	}, nil
}

// ChatStream starts a streaming chat. It returns the chatID immediately
// and emits stream events via Wails Events.
func (a *App) ChatStream(req api.ChatStreamRequest) string {
	return a.startChatStream(req, nil)
}

type chatStreamFinish struct {
	ChatID string
	RunID  string
	Status string
	Err    error
}

type chatStreamStarted struct {
	ChatID    string
	RunID     string
	IsNewChat bool
}

type chatStreamCallbacks struct {
	OnStarted func(chatStreamStarted)
	OnFinish  func(chatStreamFinish)
	// OnStreamEvent, when set, receives every stream event emitted during the
	// run (in addition to the frontend EventsEmit). Used to fan output out to
	// non-frontend sinks such as IM channels. Nil for the regular chat path.
	OnStreamEvent func(api.StreamEvent)
}

func (a *App) startChatStream(req api.ChatStreamRequest, callbacks *chatStreamCallbacks) string {
	msg := req.Text
	chatID := req.ChatID
	runID := strings.TrimSpace(req.RunID)
	if runID == "" {
		runID = fmt.Sprintf("run-%d", time.Now().UnixNano())
	}
	requestedModel := strings.TrimSpace(req.Model)
	hasRequestedModel := requestedModel != ""
	requestedPermissionProfile, ok := normalizeRequestedPermissionProfile(req.PermissionProfile)
	if !ok {
		slog.Warn("rejecting chat stream with invalid requested permission profile", "permissionProfile", req.PermissionProfile)
		return ""
	}
	if req.OriginIM && (requestedPermissionProfile == "" || requestedPermissionProfile == string(types.PermissionProfileDefault)) {
		requestedPermissionProfile = string(types.PermissionProfileAutoReview)
	}
	projectID := req.ProjectID
	projectPath := req.ProjectPath
	startInPlanMode := req.StartInPlanMode
	if req.OriginIM {
		startInPlanMode = false
	}
	isNewChat := chatID == ""
	if isNewChat {
		chatID = uuid.New().String()
	}
	if !isNewChat {
		appState, err := a.store.GetState()
		if err != nil || appState == nil || appState.Chats[chatID] == nil {
			isNewChat = true
		}
	}

	if resolvedModel, ok := resolveRequestedModelRef(a.catalog, requestedModel, isNewChat); ok {
		requestedModel = resolvedModel
	} else if hasRequestedModel {
		slog.Warn("rejecting chat stream with invalid requested model", "model", requestedModel)
		return ""
	}

	// Backfill projectPath from the authoritative project entry when the
	// caller only supplied a projectID. Persisting an empty ProjectPath here
	// would later resolve to an empty working directory, breaking relative
	// file tool paths.
	if projectPath == "" && projectID != "" {
		if appState, err := a.store.GetState(); err == nil && appState != nil {
			if project, ok := appState.Projects[projectID]; ok {
				projectPath = project.Path
			}
		}
	}

	// Normalize projectPath to absolute path
	if projectPath != "" {
		if absPath, err := filepath.Abs(projectPath); err == nil {
			projectPath = absPath
		}
	}

	if isNewChat {
		if projectID != "" {
			// Project session: bound to a project directory
			now := time.Now()
			chat := &state.Chat{
				ID:          chatID,
				Title:       "",
				Messages:    make([]*message.AgentMessage, 0),
				CreatedAt:   now,
				UpdatedAt:   now,
				SessionType: string(types.SessionTypeProject),
				ProjectID:   projectID,
				ProjectPath: projectPath,
			}
			a.store.SetState(func(s *state.AppState) *state.AppState {
				s.Chats[chatID] = chat
				s.LastModified = now
				return s
			})
			if ss, ok := a.store.(*state.SessionStore); ok {
				if _, err := ss.SessionsManager().CreateSession(
					chatID, "", "",
					string(types.SessionTypeProject),
					projectID, projectPath, "",
				); err != nil {
					slog.Error("failed to persist project session", "err", err)
				}
				rules := newSessionRules(chatID, string(types.SessionTypeProject), projectPath, "", requestedModel, requestedPermissionProfile)
				if err := ss.SaveSessionRules(chatID, rules); err != nil {
					slog.Warn("failed to persist project session rules", "chatID", chatID, "err", err)
				}
			}
		} else {
			// Chat session: create with sandbox for write isolation
			sandboxPath, err := pathguard.CreateSandbox(a.dataDir, chatID)
			if err != nil {
				slog.Error("failed to create sandbox for chat session", "chatID", chatID, "err", err)
			}
			now := time.Now()
			chat := &state.Chat{
				ID:          chatID,
				Title:       "",
				Messages:    make([]*message.AgentMessage, 0),
				CreatedAt:   now,
				UpdatedAt:   now,
				SessionType: string(types.SessionTypeChat),
				SandboxPath: sandboxPath,
			}
			a.store.SetState(func(s *state.AppState) *state.AppState {
				s.Chats[chatID] = chat
				s.LastModified = now
				return s
			})
			if ss, ok := a.store.(*state.SessionStore); ok {
				if _, err := ss.SessionsManager().CreateSession(
					chatID, "", "",
					string(types.SessionTypeChat),
					"", "", sandboxPath,
				); err != nil {
					slog.Error("failed to persist chat session", "err", err)
				}
				rules := newSessionRules(chatID, string(types.SessionTypeChat), "", sandboxPath, requestedModel, requestedPermissionProfile)
				if err := ss.SaveSessionRules(chatID, rules); err != nil {
					slog.Warn("failed to persist chat session rules", "chatID", chatID, "err", err)
				}
			}
		}

		a.setChatTitleFromFirstMessage(chatID, msg)
		wailsRuntime.EventsEmit(a.ctx, "stream:"+chatID, api.StreamEvent{
			Type:   api.StreamEventChatCreated,
			ChatID: chatID,
			RunID:  runID,
		})
	} else {
		if err := persistSessionRequestOverrides(a.store, chatID, requestedModel, requestedPermissionProfile); err != nil {
			slog.Warn("failed to persist session request overrides", "chatID", chatID, "err", err)
		}
	}

	if req.OriginIM {
		a.prepareChatForIMRun(chatID)
	}

	abortCtrl := agent.NewAbortController(chatID)
	agent.GlobalRunRegistry.Register(&agent.ActiveRun{
		RunID:      runID,
		ChatID:     chatID,
		StartedAt:  time.Now(),
		Controller: abortCtrl,
		Guidance:   agent.NewGuidanceInbox(),
	})
	if callbacks != nil && callbacks.OnStarted != nil {
		callbacks.OnStarted(chatStreamStarted{
			ChatID:    chatID,
			RunID:     runID,
			IsNewChat: isNewChat,
		})
	}
	go func() {
		finished := false
		finish := func(status string, err error) {
			if finished {
				return
			}
			finished = true
			if callbacks != nil && callbacks.OnFinish != nil {
				callbacks.OnFinish(chatStreamFinish{
					ChatID: chatID,
					RunID:  runID,
					Status: status,
					Err:    err,
				})
			}
		}
		defer agent.GlobalRunRegistry.Unregister(runID)

		// emitStream is the single output point for the run: it emits to the
		// frontend exactly as before, then fans the same event out to an
		// optional non-frontend sink (e.g. an IM channel). Frontend behavior is
		// unchanged when callbacks/OnStreamEvent are nil.
		emitStream := func(event api.StreamEvent) {
			wailsRuntime.EventsEmit(a.ctx, "stream:"+chatID, event)
			if callbacks != nil && callbacks.OnStreamEvent != nil {
				callbacks.OnStreamEvent(event)
			}
		}

		lock := a.store.GetChatLock(chatID)
		lock.Lock()
		defer lock.Unlock()

		engine, err := a.getEngine()
		if err != nil {
			emitStream(api.StreamEvent{
				Type:   api.StreamEventError,
				Error:  err.Error(),
				ChatID: chatID,
				RunID:  runID,
			})
			finish("failed", err)
			return
		}
		if startInPlanMode {
			if _, err := a.activatePlanModeForChat(engine, chatID); err != nil {
				emitStream(api.StreamEvent{
					Type:   api.StreamEventError,
					Error:  err.Error(),
					ChatID: chatID,
					RunID:  runID,
				})
				finish("failed", err)
				return
			}
		}

		// Apply the request model immediately, falling back to any session-level model.
		modelName := requestedModel
		if modelName == "" {
			if ss, ok := a.store.(*state.SessionStore); ok {
				if rules := ss.GetSessionRules(chatID); rules != nil {
					modelName = rules.ModelName
				}
			}
		}
		if modelName != "" {
			newClient, spec, err := llm.NewClientFromCatalog(a.catalog, modelName)
			if err != nil {
				emitStream(api.StreamEvent{
					Type:   api.StreamEventError,
					Error:  err.Error(),
					ChatID: chatID,
					RunID:  runID,
				})
				finish("failed", err)
				return
			}
			engine.SetSessionModel(chatID, newClient, spec)
		}
		if requestedPermissionProfile != "" {
			engine.UpdateSessionPermissionProfile(chatID, requestedPermissionProfile)
		}

		workingDir := a.resolveSessionWorkingDir(chatID)

		sessionPrompt := a.buildSessionContextText(chatID)
		if req.OriginIM {
			sessionPrompt = appendIMGuidance(sessionPrompt)
		}
		engine.SetSessionPrompt(chatID, sessionPrompt)

		supportsVision := false
		activeModelName := a.GetSessionModel(chatID)
		if activeModelName != "" {
			if spec, err := a.catalog.ResolveModel(activeModelName); err == nil {
				supportsVision = spec.Compat.SupportsVision
			}
		}
		preparedAttachments, err := attachments.PrepareAttachments(a.ctx, a.dataDir, chatID, req.Attachments, supportsVision)
		if err != nil {
			emitStream(api.StreamEvent{
				Type:   api.StreamEventError,
				Error:  err.Error(),
				ChatID: chatID,
				RunID:  runID,
			})
			finish("failed", err)
			return
		}
		reusedAttachmentBlocks, err := a.reusableAttachmentBlocks(chatID, req.ReuseAttachmentsFromMessageID, supportsVision)
		if err != nil {
			emitStream(api.StreamEvent{
				Type:   api.StreamEventError,
				Error:  err.Error(),
				ChatID: chatID,
				RunID:  runID,
			})
			finish("failed", err)
			return
		}
		if req.RewindBeforeMessageID != "" {
			if err := a.rewindConversationOnly(chatID, req.RewindBeforeMessageID); err != nil {
				emitStream(api.StreamEvent{
					Type:   api.StreamEventError,
					Error:  err.Error(),
					ChatID: chatID,
					RunID:  runID,
				})
				finish("failed", err)
				return
			}
		}
		inputAttachments := make([]agent.InputAttachment, 0, len(reusedAttachmentBlocks)+len(preparedAttachments))
		for _, block := range reusedAttachmentBlocks {
			inputAttachments = append(inputAttachments, agent.InputAttachment{Block: block})
		}
		for _, item := range preparedAttachments {
			inputAttachments = append(inputAttachments, agent.InputAttachment{Block: item.Block})
		}
		if a.imageSummaryAutoGenerateEnabled() && supportsVision && activeModelName != "" && hasPreparedImageAttachments(preparedAttachments) {
			if req.UserMessageID == "" {
				req.UserMessageID = uuid.New().String()
			}
			a.scheduleImageSummaryBackfill(a.ctx, chatID, req.UserMessageID, activeModelName, preparedAttachments)
		}

		response, err := engine.SubmitInput(a.ctx, &agent.UserInput{
			Text:        msg,
			Attachments: inputAttachments,
		}, &agent.SubmitOptions{
			ChatID:          chatID,
			WorkingDir:      workingDir,
			DataDir:         a.dataDir,
			UserMessageID:   req.UserMessageID,
			RunID:           runID,
			AbortController: abortCtrl,
			OriginIM:        req.OriginIM,
			PreTurnHook:     a.makeGuidanceDrainHook(chatID, runID),
			OutputCallback: func(output *agent.StreamOutput) {
				event := a.streamOutputToEvent(output)
				event.ChatID = chatID
				event.RunID = runID
				if abortCtrl.IsAborted() {
					return
				}
				emitStream(event)
			},
		})

		if err != nil {
			if abortCtrl.IsAborted() {
				abortReason := abortCtrl.Reason()
				if abortReason == "" {
					abortReason = "user_request"
				}
				a.finalizeAbortedToolCalls(chatID)
				emitStream(api.StreamEvent{
					Type:   api.StreamEventAborted,
					ChatID: chatID,
					RunID:  runID,
					Reason: abortReason,
				})
				finish("aborted", nil)
				return
			}
			a.addErrorAssistantMessage(chatID, err.Error())
			if isNewChat {
				a.setChatTitleFromFirstMessage(chatID, msg)
			}
			emitStream(api.StreamEvent{
				Type:   api.StreamEventError,
				Error:  err.Error(),
				ChatID: chatID,
				RunID:  runID,
			})
			finish("failed", err)
			return
		}

		if response != nil && response.StopReason == "aborted" {
			abortReason := "user_request"
			if run, ok := agent.GlobalRunRegistry.Get(runID); ok {
				if reason := run.Controller.Reason(); reason != "" {
					abortReason = reason
				}
			}
			a.finalizeAbortedToolCalls(chatID)
			emitStream(api.StreamEvent{
				Type:   api.StreamEventAborted,
				ChatID: chatID,
				RunID:  runID,
				Reason: abortReason,
			})
			finish("aborted", nil)
			return
		}

		// Best-effort background pass to distill durable long-term memories
		// from the finished turn. Fire-and-forget; never blocks the response.
		a.triggerMemoryExtraction(chatID, workingDir)

		doneEvent := api.StreamEvent{
			Type:   api.StreamEventDone,
			ChatID: chatID,
			RunID:  runID,
		}
		emitStream(doneEvent)
		finish("completed", nil)
	}()

	return chatID
}

// resolveSessionWorkingDir returns the working directory for a given chat session.
// For project sessions: returns the project path.
// For chat sessions: returns the sandbox path.
func (a *App) resolveSessionWorkingDir(chatID string) string {
	appState, err := a.store.GetState()
	if err != nil || appState == nil {
		return a.workingDir
	}

	chat, ok := appState.Chats[chatID]
	if !ok {
		return a.workingDir
	}

	switch chat.SessionType {
	case string(types.SessionTypeProject):
		if chat.ProjectPath != "" {
			return chat.ProjectPath
		}
		// Recover from the authoritative project entry when the session's
		// ProjectPath was not persisted. Returning an empty working directory
		// here would leave relative tool paths unresolved (e.g. ExpandPath
		// leaves "internal/llm/catalog.go" untouched), causing file tools to
		// fail against the process cwd.
		if project, ok := appState.Projects[chat.ProjectID]; ok && project.Path != "" {
			return project.Path
		}
	case string(types.SessionTypeChat):
		if chat.SandboxPath != "" {
			return chat.SandboxPath
		}
	}

	return a.workingDir
}

// buildSessionContext returns a system prompt section that tells the AI about
// its working directory and write boundaries for the current session.
func (a *App) buildSessionContextText(chatID string) string {
	appState, err := a.store.GetState()
	if err != nil || appState == nil {
		return ""
	}

	chat, ok := appState.Chats[chatID]
	if !ok {
		return ""
	}

	var sb strings.Builder

	memoryWorkingDir := ""

	switch chat.SessionType {
	case string(types.SessionTypeProject):
		sb.WriteString("## Session: Project\n")
		sb.WriteString("You are working in a project session. Your working directory is: ")
		sb.WriteString(chat.ProjectPath)
		sb.WriteString("\n\n")
		sb.WriteString("### Permission Scope\n")
		sb.WriteString("- The project directory is the primary persistent workspace: ")
		sb.WriteString(chat.ProjectPath)
		sb.WriteString("\n")
		sb.WriteString("- Use built-in file tools for project file creation, edits, and deletion.\n")
		sb.WriteString("- Use scratch or system temp directories for temporary artifacts and intermediate outputs.\n")
		sb.WriteString("- Session attachment assets are readable, but do not modify them unless explicitly requested.\n")
		sb.WriteString("- Writing outside the project or scratch scope requires permission approval.\n")
		memoryWorkingDir = chat.ProjectPath

	case string(types.SessionTypeChat):
		sb.WriteString("## Session: Chat\n")
		sb.WriteString("You are working in a chat session. Your working directory (sandbox) is: ")
		sb.WriteString(chat.SandboxPath)
		sb.WriteString("\n\n")
		sb.WriteString("### Permission Scope\n")
		sb.WriteString("- The chat sandbox is the primary persistent workspace for this conversation: ")
		sb.WriteString(chat.SandboxPath)
		sb.WriteString("\n")
		sb.WriteString("- Use built-in file tools for sandbox file creation, edits, and deletion.\n")
		sb.WriteString("- Use scratch or system temp directories for temporary artifacts and intermediate outputs.\n")
		sb.WriteString("- Session attachment assets are readable, but do not modify them unless explicitly requested.\n")
		sb.WriteString("- Writing outside the sandbox or scratch scope requires permission approval.\n")
		memoryWorkingDir = chat.SandboxPath
	}

	if instructions := readGlobalInstructionsForPrompt(); instructions != "" {
		sb.WriteString("\n")
		sb.WriteString(instructions)
		sb.WriteString("\n")
	}

	if chat.SessionType == string(types.SessionTypeProject) {
		if instructions := readProjectInstructionsForPrompt(chat.ProjectPath); instructions != "" {
			sb.WriteString("\n")
			sb.WriteString(instructions)
			sb.WriteString("\n")
		}
	}

	if memSection := memory.PromptSection(a.dataDir, memoryWorkingDir); memSection != "" {
		sb.WriteString("\n")
		sb.WriteString(memSection)
	}

	return sb.String()
}

// AbortChat aborts all running agent loops for a chat.
func (a *App) AbortChat(chatID string) map[string]interface{} {
	if chatID == "" {
		return map[string]interface{}{"aborted": false, "error": "chat ID is required"}
	}
	abortedRuns := agent.GlobalRunRegistry.AbortAllForChatDetailed(chatID, "user_request")
	runIDs := make([]string, 0, len(abortedRuns))
	alreadyAborted := make([]string, 0)
	newlyAborted := make([]string, 0)
	for _, run := range abortedRuns {
		runIDs = append(runIDs, run.RunID)
		if run.AlreadyAborted {
			alreadyAborted = append(alreadyAborted, run.RunID)
			continue
		}
		newlyAborted = append(newlyAborted, run.RunID)
	}
	for _, req := range agent.GlobalApprovalManager.CancelAllForChatWithDecisionDetailed(chatID, agent.ApprovalDeny) {
		if err := audit.Record(audit.Event{
			Type:        "tool_permission_cancelled",
			ChatID:      chatID,
			ToolUseID:   req.ToolUseID,
			ToolName:    req.ToolName,
			Source:      req.Source,
			Decision:    string(agent.ApprovalDeny),
			Reason:      "abort_chat",
			RulePattern: req.RulePattern,
			ArgsPreview: audit.ArgsPreview(req.ToolArgs),
		}); err != nil {
			slog.Warn("failed to write approval cancel audit event", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
	}
	for _, req := range agent.GlobalPlanApprovalManager.CancelAllForChatWithDecisionDetailed(chatID, agent.ApprovalDeny) {
		planFilePath, _ := req.ToolArgs["plan_file_path"].(string)
		if err := a.persistPlanApprovalDecision(chatID, req.ToolUseID, false); err != nil {
			slog.Warn("failed to persist plan abort decision", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
		if err := audit.Record(audit.Event{
			Type:         "plan_approval_cancelled",
			ChatID:       chatID,
			ToolUseID:    req.ToolUseID,
			ToolName:     req.ToolName,
			Decision:     string(agent.ApprovalDeny),
			Reason:       "abort_chat",
			PlanFilePath: planFilePath,
			ArgsPreview:  audit.ArgsPreview(req.ToolArgs),
		}); err != nil {
			slog.Warn("failed to write plan cancel audit event", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
	}
	for _, req := range agent.GlobalQuestionManager.CancelAllForChatDetailed(chatID) {
		if err := audit.Record(audit.Event{
			Type:          "ask_user_cancelled",
			ChatID:        chatID,
			ToolUseID:     req.ToolUseID,
			ToolName:      "AskUser",
			Decision:      "cancelled",
			Reason:        "abort_chat",
			QuestionCount: len(req.Questions),
		}); err != nil {
			slog.Warn("failed to write ask_user cancel audit event", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
	}
	return map[string]interface{}{
		"aborted":             len(abortedRuns) > 0,
		"run_ids":             runIDs,
		"newly_aborted_ids":   newlyAborted,
		"already_aborted_ids": alreadyAborted,
	}
}

func (a *App) prepareChatForIMRun(chatID string) {
	if chatID == "" {
		return
	}
	for _, req := range agent.GlobalApprovalManager.CancelAllForChatWithDecisionDetailed(chatID, agent.ApprovalDeny) {
		if err := audit.Record(audit.Event{
			Type:        "tool_permission_cancelled",
			ChatID:      chatID,
			ToolUseID:   req.ToolUseID,
			ToolName:    req.ToolName,
			Source:      req.Source,
			Decision:    string(agent.ApprovalDeny),
			Reason:      "im_unattended_run",
			RulePattern: req.RulePattern,
			ArgsPreview: audit.ArgsPreview(req.ToolArgs),
		}); err != nil {
			slog.Warn("failed to write IM approval cancel audit event", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
	}
	for _, req := range agent.GlobalPlanApprovalManager.CancelAllForChatWithDecisionDetailed(chatID, agent.ApprovalCancel) {
		planFilePath, _ := req.ToolArgs["plan_file_path"].(string)
		if err := a.persistPlanApprovalDecision(chatID, req.ToolUseID, false); err != nil {
			slog.Warn("failed to persist IM plan cancellation decision", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
		if err := audit.Record(audit.Event{
			Type:         "plan_approval_cancelled",
			ChatID:       chatID,
			ToolUseID:    req.ToolUseID,
			ToolName:     req.ToolName,
			Decision:     string(agent.ApprovalCancel),
			Reason:       "im_unattended_run",
			PlanFilePath: planFilePath,
			ArgsPreview:  audit.ArgsPreview(req.ToolArgs),
		}); err != nil {
			slog.Warn("failed to write IM plan cancel audit event", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
	}
	for _, req := range agent.GlobalQuestionManager.CancelAllForChatDetailed(chatID) {
		if err := audit.Record(audit.Event{
			Type:          "ask_user_cancelled",
			ChatID:        chatID,
			ToolUseID:     req.ToolUseID,
			ToolName:      "AskUser",
			Decision:      "cancelled",
			Reason:        "im_unattended_run",
			QuestionCount: len(req.Questions),
		}); err != nil {
			slog.Warn("failed to write IM ask_user cancel audit event", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
	}
	if !agent.GlobalPlanManager.IsPlanMode(chatID) {
		return
	}
	planFilePath := agent.GlobalPlanManager.GetPlanFilePath(chatID)
	agent.GlobalPlanManager.CancelPlanMode(chatID)
	if engine, err := a.getEngine(); err == nil {
		engine.RestoreContextConfig(chatID)
		engine.GetOrCreateSessionCtx(chatID).SetAllowedTools(nil)
		engine.UpdateSessionPlanFilePath(chatID, "")
	}
	if err := audit.Record(audit.Event{
		Type:         "plan_approval_cancelled",
		ChatID:       chatID,
		ToolName:     "PlanSubmit",
		Decision:     string(agent.ApprovalCancel),
		Reason:       "im_unattended_run",
		PlanFilePath: planFilePath,
	}); err != nil {
		slog.Warn("failed to write IM plan mode cancel audit event", "error", err, "chatID", chatID)
	}
}

// GuideChat delivers a pure-text user instruction to the currently running
// agent turn without aborting the active run. The engine injects it at the next
// turn checkpoint.
func (a *App) GuideChat(chatID string, runID string, text string) map[string]interface{} {
	chatID = strings.TrimSpace(chatID)
	runID = strings.TrimSpace(runID)
	text = strings.TrimSpace(text)
	if chatID == "" || text == "" {
		return map[string]interface{}{"success": false, "error": "chatID and text are required"}
	}

	msg, err := agent.GlobalRunRegistry.SendGuidance(chatID, runID, text)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	return map[string]interface{}{
		"success":   true,
		"messageId": msg.ID,
		"chatId":    msg.ChatID,
		"runId":     msg.RunID,
	}
}

func (a *App) makeGuidanceDrainHook(chatID string, runID string) func(ctx context.Context) []*message.AgentMessage {
	return func(ctx context.Context) []*message.AgentMessage {
		inbox, ok := agent.GlobalRunRegistry.GuidanceInbox(runID)
		if !ok || inbox == nil {
			return nil
		}
		msgs := inbox.Drain()
		if len(msgs) == 0 {
			return nil
		}
		out := make([]*message.AgentMessage, 0, len(msgs))
		for _, guidance := range msgs {
			if guidance == nil || strings.TrimSpace(guidance.Text) == "" {
				continue
			}
			if guidance.ChatID != chatID || guidance.RunID != runID {
				continue
			}
			content := fmt.Sprintf("[guidance from user during the current run]\nThe user added this instruction while you were already working. Apply it to the current task if still relevant. If it conflicts with older instructions, follow this newer guidance.\n\n%s", guidance.Text)
			out = append(out, &message.AgentMessage{
				ID:        guidance.ID,
				Type:      string(agent.MessageTypeUser),
				Role:      string(agent.MessageTypeUser),
				IsMeta:    true,
				Content:   content,
				Timestamp: guidance.CreatedAt,
				ContentBlocks: []message.ContentBlock{
					{Type: string(message.ContentBlockTypeText), Text: content},
				},
			})
			wailsRuntime.EventsEmit(a.ctx, "stream:"+chatID, api.StreamEvent{
				Type:    api.StreamEventGuidanceApplied,
				ID:      guidance.ID,
				Content: guidance.Text,
				ChatID:  chatID,
				RunID:   runID,
			})
		}
		return out
	}
}

// UpdateLastAssistantProcessingDuration persists the elapsed time for the most
// recent assistant turn so processed summaries survive chat reloads.
func (a *App) UpdateLastAssistantProcessingDuration(chatID string, durationMs int64) map[string]interface{} {
	if chatID == "" {
		return map[string]interface{}{"success": false, "error": "chat ID is required"}
	}
	if durationMs <= 0 {
		return map[string]interface{}{"success": false, "error": "duration must be positive"}
	}

	var targetID string
	var targetMsg *message.AgentMessage

	if persister, ok := a.store.(state.MessagePersistence); ok {
		msgs, err := persister.GetMessages(chatID)
		if err != nil {
			slog.Warn("failed to read messages for processing duration update", "chatID", chatID, "err", err)
		} else {
			for i := len(msgs) - 1; i >= 0; i-- {
				if msgs[i].Type == string(agent.MessageTypeAssistant) && !msgs[i].IsMeta {
					updated := *msgs[i]
					updated.ProcessingDurationMs = durationMs
					targetID = updated.ID
					targetMsg = &updated
					if err := persister.UpdateMessage(chatID, updated.ID, &updated); err != nil {
						return map[string]interface{}{"success": false, "error": err.Error()}
					}
					break
				}
			}
		}
	}

	if err := a.store.SetState(func(s *state.AppState) *state.AppState {
		updated := s.Copy()
		chat := updated.Chats[chatID]
		if chat == nil {
			return updated
		}
		for i := len(chat.Messages) - 1; i >= 0; i-- {
			msg := chat.Messages[i]
			if msg.Type != string(agent.MessageTypeAssistant) || msg.IsMeta {
				continue
			}
			if targetID == "" || msg.ID == targetID {
				msg.ProcessingDurationMs = durationMs
				if targetID == "" {
					targetID = msg.ID
					copied := *msg
					targetMsg = &copied
				}
				chat.UpdatedAt = time.Now()
				updated.LastModified = time.Now()
				break
			}
		}
		return updated
	}); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	if targetID == "" || targetMsg == nil {
		return map[string]interface{}{"success": false, "error": "assistant message not found"}
	}

	return map[string]interface{}{"success": true, "messageId": targetID}
}

// CompactChat compacts the chat history for a given chat.
func (a *App) CompactChat(chatID string) (map[string]interface{}, error) {
	if chatID == "" {
		return nil, fmt.Errorf("chat ID is required")
	}

	engine, err := a.getEngine()
	if err != nil {
		return nil, err
	}

	result, err := engine.CompactForChat(a.ctx, chatID)
	if err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"success":        true,
		"strategy":       result.Strategy,
		"originalCount":  len(result.OriginalMessages),
		"compactedCount": len(result.CompactedMessages),
		"tokensSaved":    result.OriginalTokens - result.CompactedTokens,
	}, nil
}

// clearChatRunStopTimeout bounds how long ClearChat waits for an aborted run's
// goroutine to exit before giving up. Aborts are cooperative, so a wedged run
// must not block the clear indefinitely.
const clearChatRunStopTimeout = 5 * time.Second

// waitForChatRunsToStop polls the run registry until the chat has no active
// runs or the timeout elapses, returning true if all runs stopped. A run is
// unregistered only after its goroutine (which owns all message persistence)
// exits, so a true result guarantees no further writes can race a subsequent
// clear.
func (a *App) waitForChatRunsToStop(chatID string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !agent.GlobalRunRegistry.HasActiveRun(chatID) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ClearChat clears the conversation context for a given chat, effectively
// resetting it to a blank state while preserving the chat session identity,
// project binding, sandbox, and session rules (model, permissions). The
// model/permission overrides live in the persisted session rules and are
// re-applied on the next send, so dropping the in-memory session context below
// does not lose them.
func (a *App) ClearChat(chatID string) (map[string]interface{}, error) {
	if chatID == "" {
		return nil, fmt.Errorf("chat ID is required")
	}

	// 1. Abort any active runs, then wait for their goroutines to fully exit.
	//    Persistence happens before a run unregisters (engine Register +
	//    deferred Unregister), so once no active run remains nothing can write
	//    messages/todos/anchors back and race the clears below. We do not use
	//    AbortChat here: it would cancel the approvals/questions itself with an
	//    "abort_chat" reason, pre-empting the "clear_chat" audit trail in step 2.
	agent.GlobalRunRegistry.AbortAllForChat(chatID, "clear_chat")
	if !a.waitForChatRunsToStop(chatID, clearChatRunStopTimeout) {
		return map[string]interface{}{
			"success": false,
			"error":   "a run is still in progress; please try clearing again in a moment",
		}, nil
	}

	// 2. Cancel all pending tool approvals and ask_user questions.
	for _, req := range agent.GlobalApprovalManager.CancelAllForChatWithDecisionDetailed(chatID, agent.ApprovalDeny) {
		if err := audit.Record(audit.Event{
			Type:        "approval_cancelled",
			ChatID:      chatID,
			ToolUseID:   req.ToolUseID,
			ToolName:    req.ToolName,
			Decision:    string(agent.ApprovalDeny),
			Reason:      "clear_chat",
			RulePattern: req.RulePattern,
			ArgsPreview: audit.ArgsPreview(req.ToolArgs),
		}); err != nil {
			slog.Warn("failed to write approval cancel audit event on clear", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
	}
	for _, req := range agent.GlobalPlanApprovalManager.CancelAllForChatWithDecisionDetailed(chatID, agent.ApprovalDeny) {
		planFilePath, _ := req.ToolArgs["plan_file_path"].(string)
		if err := audit.Record(audit.Event{
			Type:         "plan_approval_cancelled",
			ChatID:       chatID,
			ToolUseID:    req.ToolUseID,
			ToolName:     req.ToolName,
			Decision:     string(agent.ApprovalDeny),
			Reason:       "clear_chat",
			PlanFilePath: planFilePath,
			ArgsPreview:  audit.ArgsPreview(req.ToolArgs),
		}); err != nil {
			slog.Warn("failed to write plan cancel audit event on clear", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
	}
	for _, req := range agent.GlobalQuestionManager.CancelAllForChatDetailed(chatID) {
		if err := audit.Record(audit.Event{
			Type:          "ask_user_cancelled",
			ChatID:        chatID,
			ToolUseID:     req.ToolUseID,
			ToolName:      "AskUser",
			Decision:      "cancelled",
			Reason:        "clear_chat",
			QuestionCount: len(req.Questions),
		}); err != nil {
			slog.Warn("failed to write ask_user cancel audit event on clear", "error", err, "chatID", chatID, "toolUseID", req.ToolUseID)
		}
	}

	// 3. Exit plan mode if active.
	if agent.GlobalPlanManager.IsPlanMode(chatID) {
		planFilePath := agent.GlobalPlanManager.GetPlanFilePath(chatID)
		agent.GlobalPlanManager.CancelPlanMode(chatID)
		if planFilePath != "" {
			if err := audit.Record(audit.Event{
				Type:         "plan_approval_cancelled",
				ChatID:       chatID,
				ToolName:     "PlanSubmit",
				Decision:     string(agent.ApprovalCancel),
				Reason:       "clear_chat",
				PlanFilePath: planFilePath,
			}); err != nil {
				slog.Warn("failed to write plan cancel audit event on clear", "error", err, "chatID", chatID)
			}
		}
		if engine, err := a.getEngine(); err == nil {
			engine.RestoreContextConfig(chatID)
			sessionCtx := engine.GetOrCreateSessionCtx(chatID)
			sessionCtx.SetAllowedTools(nil)
		}
	}

	// 4. Clear the persisted transcript first. It is the durable source of
	//    truth, so a failure here must abort the whole operation: otherwise a
	//    reload would resurrect the "cleared" messages while in-memory state
	//    claims they are gone.
	if ss, ok := a.store.(*state.SessionStore); ok {
		if err := ss.SessionsManager().ReplaceMessages(chatID, nil); err != nil {
			slog.Warn("failed to clear transcript on ClearChat", "chatID", chatID, "err", err)
			return map[string]interface{}{
				"success": false,
				"error":   "failed to clear transcript: " + err.Error(),
			}, nil
		}
	}

	// 5. Clear in-memory messages.
	a.store.SetState(func(s *state.AppState) *state.AppState {
		if chat, ok := s.Chats[chatID]; ok {
			chat.Messages = make([]*message.AgentMessage, 0)
			chat.UpdatedAt = time.Now()
		}
		s.LastModified = time.Now()
		return s
	})

	// 6. Clear persisted prompt anchor (best-effort).
	if err := sessions.SaveSessionAnchor(a.dataDir, chatID, nil); err != nil {
		slog.Warn("failed to clear session anchor on ClearChat", "chatID", chatID, "err", err)
	}

	// 7. Clear persisted todos (best-effort).
	if err := sessions.SaveSessionTodos(a.dataDir, chatID, nil); err != nil {
		slog.Warn("failed to clear session todos on ClearChat", "chatID", chatID, "err", err)
	}

	// 8. Clear engine context anchors and session context.
	if engine, err := a.getEngine(); err == nil {
		engine.ClearChatAnchors(chatID)
		engine.RemoveSessionCtx(chatID)
	}

	return map[string]interface{}{
		"success": true,
	}, nil
}

func (a *App) streamOutputToEvent(output *agent.StreamOutput) api.StreamEvent {
	event := api.StreamEvent{Type: api.StreamEventType(output.Type)}
	switch output.Type {
	case agent.StreamOutputTextDelta:
		event.Type = api.StreamEventTextDelta
		event.Content = output.Content
	case agent.StreamOutputThought:
		event.Type = api.StreamEventThought
		event.Content = output.Content
	case agent.StreamOutputToolCall:
		event.Type = api.StreamEventToolCall
		event.ID = output.ID
		event.ToolName = output.ToolName
		event.ToolArgs = output.ToolArgs
	case agent.StreamOutputToolUpdate:
		event.Type = api.StreamEventToolUpdate
		event.ID = output.ID
		event.ToolName = output.ToolName
		event.ToolUseID = output.ToolUseID
		event.Content = output.Content
		event.Metadata = output.Metadata
	case agent.StreamOutputToolResult:
		event.Type = api.StreamEventToolResult
		event.ID = output.ID
		event.ToolName = output.ToolName
		event.ToolUseID = output.ToolUseID
		event.Content = output.Content
		event.IsError = output.IsError
		event.Metadata = output.Metadata
	case agent.StreamOutputContextCompaction:
		event.Type = api.StreamEventContextCompaction
		event.ID = output.ID
		event.Content = output.Content
	case agent.StreamOutputApprovalRequest:
		event.Type = api.StreamEventApprovalRequest
		event.ID = output.ID
		event.ToolName = output.ToolName
		event.ToolArgs = output.ToolArgs
		event.Content = output.Content
		event.RulePattern = output.RulePattern
		event.PermissionSource = output.PermissionSource
	case agent.StreamOutputAutoReviewUpdate:
		event.Type = api.StreamEventAutoReviewUpdate
		event.ID = output.ID
		event.ToolName = output.ToolName
		event.ToolArgs = output.ToolArgs
		event.Content = output.Content
		event.PermissionSource = output.PermissionSource
		event.AutoReviewStatus = output.AutoReviewStatus
	case agent.StreamOutputPlanEnter:
		event.Type = api.StreamEventPlanEnter
		event.Content = output.Content
		event.PlanFilePath = output.PlanFilePath
	case agent.StreamOutputPlanExit:
		event.Type = api.StreamEventPlanExit
		event.Content = output.Content
	case agent.StreamOutputPlanContentUpdate:
		event.Type = api.StreamEventPlanContentUpdate
		event.Content = output.Content
	case agent.StreamOutputPlanApprovalRequest:
		event.Type = api.StreamEventPlanApprovalRequest
		event.ID = output.ID
		event.Content = output.Content
		event.PlanFilePath = output.PlanFilePath
	case agent.StreamOutputAskUser:
		event.Type = api.StreamEventAskUser
		event.ID = output.ID
		questions := make([]api.QuestionJSON, len(output.Questions))
		for i, q := range output.Questions {
			options := make([]api.QuestionOptionJSON, len(q.Options))
			for j, o := range q.Options {
				options[j] = api.QuestionOptionJSON{
					Label:       o.Label,
					Description: o.Description,
					Preview:     o.Preview,
				}
			}
			questions[i] = api.QuestionJSON{
				Question:    q.Question,
				Header:      q.Header,
				Options:     options,
				MultiSelect: q.MultiSelect,
			}
		}
		event.Questions = questions
	case agent.StreamOutputTodoUpdated:
		event.Type = api.StreamEventTodoUpdated
		event.Todos = todoDataForAPI(output.Todos)
	case agent.StreamOutputGuidanceApplied:
		event.Type = api.StreamEventGuidanceApplied
		event.ID = output.ID
		event.Content = output.Content
	case agent.StreamOutputLLMRetry:
		event.Type = api.StreamEventLLMRetry
		event.RetryAttempt = output.RetryAttempt
		event.RetryMax = output.RetryMax
		event.RetryError = output.RetryError
		event.RetryStatus = output.RetryStatus
		event.RetryDelayMs = output.RetryDelayMs
	}
	return event
}

func todoDataForAPI(items []agent.TodoData) []api.TodoItemJSON {
	if len(items) == 0 {
		return []api.TodoItemJSON{}
	}
	todos := make([]api.TodoItemJSON, 0, len(items))
	for _, item := range items {
		todos = append(todos, api.TodoItemJSON{
			Content:  item.Content,
			Status:   item.Status,
			Priority: item.Priority,
		})
	}
	return todos
}

func (a *App) setChatTitleFromFirstMessage(chatID, firstMessage string) {
	title := firstMessage
	if strings.TrimSpace(title) == "" {
		if persister, ok := a.store.(state.MessagePersistence); ok {
			if msgs, err := persister.GetMessages(chatID); err == nil {
				for _, msg := range msgs {
					if msg.Type != string(agent.MessageTypeUser) {
						continue
					}
					for _, block := range msg.ContentBlocks {
						if block.Image != nil {
							title = block.Image.Name
							break
						}
						if block.File != nil {
							title = block.File.Name
							break
						}
					}
					if title != "" {
						break
					}
				}
			}
		}
	}
	if strings.TrimSpace(title) == "" {
		title = "Image attachment"
	}
	if utf8.RuneCountInString(title) > 50 {
		title = string([]rune(title)[:50]) + "..."
	}

	a.store.SetState(func(appState *state.AppState) *state.AppState {
		if chat, ok := appState.Chats[chatID]; ok {
			if chat.Title == "" {
				chat.Title = title
			}
		} else {
			now := time.Now()
			appState.Chats[chatID] = &state.Chat{
				ID:        chatID,
				Title:     title,
				Messages:  make([]*message.AgentMessage, 0),
				CreatedAt: now,
				UpdatedAt: now,
			}
		}
		return appState
	})

	// Persist title to disk so it survives restarts
	if ss, ok := a.store.(*state.SessionStore); ok {
		if err := ss.SessionsManager().UpdateSession(chatID, func(e *sessions.SessionEntry) {
			if e.Title == "" {
				e.Title = title
			}
		}); err != nil {
			slog.Error("failed to persist session title", "chatID", chatID, "err", err)
		}
	}
}

func (a *App) messageAttachmentsForAPI(chatID string, blocks []message.ContentBlock) []api.MessageAttachment {
	attachmentsList := make([]api.MessageAttachment, 0, len(blocks))
	for _, block := range blocks {
		if block.Image != nil {
			item := api.MessageAttachment{
				ID:        block.Image.AttachmentID,
				Kind:      "image",
				Name:      block.Image.Name,
				MimeType:  block.Image.MimeType,
				SizeBytes: block.Image.SizeBytes,
				Summary:   block.Image.Summary,
			}
			if dataURL, err := attachments.BuildHistoryDataURL(a.dataDir, chatID, block.Image.AssetRelPath, block.Image.MimeType); err == nil {
				item.DataURL = dataURL
			} else {
				slog.Warn("failed to build image attachment preview", "chatID", chatID, "asset", block.Image.AssetRelPath, "err", err)
			}
			attachmentsList = append(attachmentsList, item)
			continue
		}
		if block.File != nil {
			attachmentsList = append(attachmentsList, api.MessageAttachment{
				ID:        block.File.AttachmentID,
				Kind:      "file",
				Name:      block.File.Name,
				MimeType:  block.File.MimeType,
				SizeBytes: block.File.SizeBytes,
			})
		}
	}
	return attachmentsList
}

func (a *App) reusableAttachmentBlocks(chatID, messageID string, supportsVision bool) ([]message.ContentBlock, error) {
	if strings.TrimSpace(messageID) == "" {
		return nil, nil
	}

	var sourceMessages []*message.AgentMessage
	if persister, ok := a.store.(state.MessagePersistence); ok {
		msgs, err := persister.GetMessages(chatID)
		if err != nil {
			return nil, err
		}
		sourceMessages = msgs
	} else {
		s, err := a.store.GetState()
		if err != nil {
			return nil, err
		}
		chat, ok := s.Chats[chatID]
		if !ok {
			return nil, fmt.Errorf("chat not found")
		}
		sourceMessages = chat.Messages
	}

	for _, msg := range sourceMessages {
		if msg == nil || msg.ID != messageID {
			continue
		}
		blocks := make([]message.ContentBlock, 0, len(msg.ContentBlocks))
		for _, block := range msg.ContentBlocks {
			if block.Image != nil {
				blocks = append(blocks, block)
				continue
			}
			if block.File != nil {
				blocks = append(blocks, block)
			}
		}
		return blocks, nil
	}

	return nil, fmt.Errorf("message not found: %s", messageID)
}

// finalizeAbortedToolCalls makes a chat's conversation self-consistent after an
// abort: for every tool_call the assistant emitted that never produced a matching
// tool_result (the user aborted while the tool was still running), it appends a
// synthetic "interrupted" tool_result and persists it. Without this, the orphaned
// tool_call has no paired result and the UI renders it as a perpetual spinner.
func (a *App) finalizeAbortedToolCalls(chatID string) {
	var existing []*message.AgentMessage
	persister, hasPersister := a.store.(state.MessagePersistence)
	if hasPersister {
		if msgs, err := persister.GetMessages(chatID); err == nil {
			existing = msgs
		}
	}
	if existing == nil {
		if appState, err := a.store.GetState(); err == nil && appState != nil {
			if chat, ok := appState.Chats[chatID]; ok {
				existing = chat.Messages
			}
		}
	}

	synthetic := message.SynthesizeAbortedToolResults(existing)
	if len(synthetic) == 0 {
		return
	}

	a.store.SetState(func(s *state.AppState) *state.AppState {
		if chat, ok := s.Chats[chatID]; ok {
			chat.Messages = append(chat.Messages, synthetic...)
			chat.UpdatedAt = time.Now()
		}
		s.LastModified = time.Now()
		return s
	})

	if hasPersister {
		if err := persister.AppendMessages(chatID, synthetic); err != nil {
			slog.Warn("failed to persist synthetic aborted tool results", "error", err, "chatID", chatID)
		}
	}
}

func (a *App) addErrorAssistantMessage(chatID, errMsg string) {
	errMsgObj := &message.AgentMessage{
		ID:        fmt.Sprintf("error-%d", time.Now().UnixNano()),
		Type:      string(agent.MessageTypeAssistant),
		Content:   fmt.Sprintf("Error: %s", errMsg),
		Timestamp: time.Now(),
	}
	a.store.SetState(func(state *state.AppState) *state.AppState {
		if chat, ok := state.Chats[chatID]; ok {
			chat.Messages = append(chat.Messages, errMsgObj)
			chat.UpdatedAt = time.Now()
		}
		state.LastModified = time.Now()
		return state
	})
}

// ListRunningSubAgents returns the currently running sub-agents so the UI can
// offer them as messaging targets.
func (a *App) ListRunningSubAgents() []subagent.SubAgentInfo {
	return subagent.GlobalSubAgentRegistry.ListRunning()
}

// SendMessageToSubAgent delivers a human-authored message to a running
// sub-agent's mailbox. The message is injected into the agent's next turn, the
// same path used for agent-to-agent mail. Mirrors ResolveAskUser: it is
// a thin, frontend-facing binding over the in-memory mailbox.
func (a *App) SendMessageToSubAgent(agentID string, text string) map[string]interface{} {
	if agentID == "" || text == "" {
		return map[string]interface{}{"success": false, "error": "agentID and text are required"}
	}

	mb := subagent.GlobalSubAgentRegistry.Mailbox(agentID)
	if mb == nil {
		return map[string]interface{}{"success": false, "error": "no running sub-agent with that id"}
	}

	msg := &subagent.Message{
		ID:        uuid.NewString(),
		FromID:    "user",
		FromName:  "user",
		ToID:      agentID,
		Kind:      subagent.MessageKindText,
		Text:      text,
		Timestamp: time.Now(),
	}
	if err := mb.Send(msg); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	// The recipient's PreTurnHook records the message_received event when it
	// drains the inbox next turn, so we don't record it here (doing so would
	// double-count).

	return map[string]interface{}{"success": true, "messageId": msg.ID}
}

// RequestSubAgentShutdown delivers a structured shutdown request to a running
// sub-agent. The agent gets one final turn to wrap up and return its result,
// then its run is aborted at the next turn checkpoint (see the mailbox drain
// hook). Mirrors SendMessageToSubAgent: a thin, frontend-facing binding over the
// in-memory mailbox.
func (a *App) RequestSubAgentShutdown(agentID string, reason string) map[string]interface{} {
	if agentID == "" {
		return map[string]interface{}{"success": false, "error": "agentID is required"}
	}

	mb := subagent.GlobalSubAgentRegistry.Mailbox(agentID)
	if mb == nil {
		return map[string]interface{}{"success": false, "error": "no running sub-agent with that id"}
	}

	payload, err := json.Marshal(subagent.StructuredEnvelope{
		Type:   subagent.StructuredTypeShutdown,
		Reason: reason,
	})
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	msg := &subagent.Message{
		ID:         uuid.NewString(),
		FromID:     "user",
		FromName:   "user",
		ToID:       agentID,
		Kind:       subagent.MessageKindStructured,
		Structured: payload,
		Timestamp:  time.Now(),
	}
	if err := mb.Send(msg); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	return map[string]interface{}{"success": true, "messageId": msg.ID}
}
