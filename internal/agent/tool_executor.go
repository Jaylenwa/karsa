package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/audit"
	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/tools/filestate"
	"github.com/jaylen/karsa/internal/types"
)

// toolExecutor handles tool execution orchestration with permission interception.
type toolExecutor struct {
	mu       sync.RWMutex
	registry tools.Registry
	dynamic  tools.DynamicProvider
	store    state.StateStore
	approval *ApprovalManager
	reviewer toolApprovalReviewer
	files    sync.Map
}

type fileHistoryTrackingTool struct {
	tools.Tool
	beforeCall func(tools.Tool, map[string]interface{})
}

func (t *fileHistoryTrackingTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.beforeCall != nil {
		t.beforeCall(t.Tool, input)
	}
	return t.Tool.Call(ctx, input, opts)
}

// newToolExecutor creates a new ToolExecutor.
func newToolExecutor(registry tools.Registry, store state.StateStore, approval *ApprovalManager, dynamicProviders ...tools.DynamicProvider) *toolExecutor {
	var dynamic tools.DynamicProvider
	if len(dynamicProviders) > 0 {
		dynamic = dynamicProviders[0]
	}
	return &toolExecutor{
		registry: registry,
		dynamic:  dynamic,
		store:    store,
		approval: approval,
	}
}

func (te *toolExecutor) setApprovalReviewer(reviewer toolApprovalReviewer) {
	te.mu.Lock()
	defer te.mu.Unlock()
	te.reviewer = reviewer
}

func (te *toolExecutor) approvalReviewer() toolApprovalReviewer {
	te.mu.RLock()
	defer te.mu.RUnlock()
	return te.reviewer
}

// ExecuteTools executes tool calls and returns results.
func (te *toolExecutor) ExecuteTools(ctx context.Context, blocks []*llm.ToolUseBlock, chatID string, cfg *ToolExecutorConfig, callback func(*StreamOutput)) (*ToolExecutionResult, error) {
	if len(blocks) == 0 {
		return &ToolExecutionResult{}, nil
	}
	if cfg == nil {
		cfg = &ToolExecutorConfig{}
	}

	// Convert blocks to orchestrator ToolCalls
	orchCalls := make([]tools.ToolCall, 0, len(blocks))
	blockMap := make(map[string]*llm.ToolUseBlock)

	for _, block := range blocks {
		tool, err := te.resolveTool(ctx, block.ToolName, tools.DynamicScope{
			ChatID:        chatID,
			WorkingDir:    cfg.WorkingDir,
			DataDir:       cfg.DataDir,
			ExposedTools:  cfg.ExposedTools,
			PermissionCtx: cfg.PermCtx,
			OriginIM:      cfg.OriginIM,
		})
		if err != nil {
			return nil, fmt.Errorf("tool %s not found: %w", block.ToolName, err)
		}
		orchCalls = append(orchCalls, tools.ToolCall{
			Tool:      tool,
			Input:     block.Input,
			ToolUseID: block.ID,
			StartTime: time.Now(),
		})
		blockMap[block.ID] = block
	}

	orchCalls, err := newToolPermissionGate(te).Apply(ctx, toolPermissionGateRequest{
		Calls:    orchCalls,
		ChatID:   chatID,
		Config:   cfg,
		Callback: callback,
	})
	if err != nil {
		return nil, err
	}

	if len(orchCalls) == 0 {
		return &ToolExecutionResult{}, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Execute using BatchExecutor
	executor := tools.NewBatchExecutor(te.registry)
	// Collect interactive stream content blocks for persistence
	var streamContentBlocks []message.ContentBlock
	var streamContentBlocksMu sync.Mutex

	persistStreamContentBlock := func(block message.ContentBlock) {
		streamContentBlocksMu.Lock()
		streamContentBlocks = append(streamContentBlocks, block)
		streamContentBlocksMu.Unlock()

		if cfg.IsSubAgent || cfg.AssistantMessageID == "" {
			return
		}
		if err := te.store.SetState(func(s *state.AppState) *state.AppState {
			updated := s.Copy()
			chat := updated.Chats[chatID]
			if chat == nil {
				return updated
			}
			for i := len(chat.Messages) - 1; i >= 0; i-- {
				msg := chat.Messages[i]
				if msg != nil && msg.ID == cfg.AssistantMessageID {
					copied := *msg
					copied.ContentBlocks = append(append([]message.ContentBlock{}, msg.ContentBlocks...), block)
					chat.Messages[i] = &copied
					chat.UpdatedAt = time.Now()
					updated.LastModified = time.Now()
					break
				}
			}
			return updated
		}); err != nil {
			slog.Warn("tool_executor: failed to persist stream content block in memory", "error", err, "chatID", chatID)
		}
		if persister, ok := te.store.(state.MessagePersistence); ok {
			msgs, err := persister.GetMessages(chatID)
			if err != nil {
				slog.Warn("tool_executor: failed to load message for stream content block persistence", "error", err, "chatID", chatID)
				return
			}
			for i := len(msgs) - 1; i >= 0; i-- {
				msg := msgs[i]
				if msg == nil || msg.ID != cfg.AssistantMessageID {
					continue
				}
				copied := *msg
				copied.ContentBlocks = append(append([]message.ContentBlock{}, msg.ContentBlocks...), block)
				if err := persister.UpdateMessage(chatID, msg.ID, &copied); err != nil {
					slog.Warn("tool_executor: failed to persist stream content block", "error", err, "chatID", chatID, "messageID", msg.ID)
				}
				return
			}
		}
	}

	streamCallback := func(event map[string]interface{}) {
		eventType := ""
		if v, ok := event["type"].(string); ok {
			eventType = v
		}
		id, _ := event["id"].(string)
		content, _ := event["content"].(string)
		toolName, _ := event["tool_name"].(string)
		toolUseID, _ := event["tool_use_id"].(string)
		planFilePath, _ := event["plan_file_path"].(string)
		var metadata map[string]interface{}
		if raw, ok := event["metadata"].(map[string]interface{}); ok {
			metadata = raw
		}
		so := &StreamOutput{
			Type:         StreamOutputType(eventType),
			ID:           id,
			Content:      content,
			ToolName:     toolName,
			ToolUseID:    toolUseID,
			Metadata:     metadata,
			PlanFilePath: planFilePath,
		}
		// Forward questions data for ask_user events
		if eventType == "ask_user" {
			if questionsRaw, ok := event["questions"]; ok {
				if questionsBytes, err := json.Marshal(questionsRaw); err == nil {
					var questions []QuestionData
					if json.Unmarshal(questionsBytes, &questions) == nil {
						so.Questions = questions
					}
				}
			}
			// Collect ask_user for persistence
			var cbQuestions []message.ContentBlockQuestion
			for _, q := range so.Questions {
				var cbOpts []message.ContentBlockQuestionOption
				for _, o := range q.Options {
					cbOpts = append(cbOpts, message.ContentBlockQuestionOption{
						Label:       o.Label,
						Description: o.Description,
						Preview:     o.Preview,
					})
				}
				cbQuestions = append(cbQuestions, message.ContentBlockQuestion{
					Question:    q.Question,
					Header:      q.Header,
					Options:     cbOpts,
					MultiSelect: q.MultiSelect,
				})
			}
			persistStreamContentBlock(message.ContentBlock{
				Type:       string(message.ContentBlockTypeAskUser),
				QuestionID: id,
				Questions:  cbQuestions,
			})
		}
		if eventType == "todo_updated" {
			if todosRaw, ok := event["todos"]; ok {
				if todosBytes, err := json.Marshal(todosRaw); err == nil {
					var todos []TodoData
					if json.Unmarshal(todosBytes, &todos) == nil {
						so.Todos = todos
					}
				}
			}
		}
		// Collect plan_enter for persistence
		if eventType == "plan_enter" {
			pfPath, _ := event["plan_file_path"].(string)
			persistStreamContentBlock(message.ContentBlock{
				Type:         string(message.ContentBlockTypePlanEnter),
				PlanFilePath: pfPath,
			})
		}
		// Collect plan_approval_request for persistence
		if eventType == "plan_approval_request" {
			pfPath, _ := event["plan_file_path"].(string)
			persistStreamContentBlock(message.ContentBlock{
				Type:           string(message.ContentBlockTypePlanApproval),
				PlanFilePath:   pfPath,
				PlanApprovalID: id,
				PlanContent:    content,
			})
		}
		if callback != nil {
			callback(so)
		}
	}
	callOpts := &tools.CallOptions{
		WorkingDir:     cfg.WorkingDir,
		Timeout:        tools.ResolveToolTimeout(cfg.Timeout),
		StreamCallback: streamCallback,
		Context: map[string]interface{}{
			"chatID":             chatID,
			"dataDir":            config.GetDataDir(),
			"permission_context": cfg.PermCtx,
			"originIM":           cfg.OriginIM,
			filestate.ContextKey: te.fileState(chatID),
		},
	}
	if cfg.RootChatID != "" {
		callOpts.Context["rootChatID"] = cfg.RootChatID
	}
	if cfg.SessionModelRef != "" {
		callOpts.Context["model"] = cfg.SessionModelRef
	}
	if !cfg.IsSubAgent {
		for i := range orchCalls {
			originalTool := orchCalls[i].Tool
			toolUseID := orchCalls[i].ToolUseID
			orchCalls[i].Tool = &fileHistoryTrackingTool{
				Tool: originalTool,
				beforeCall: func(tool tools.Tool, input map[string]interface{}) {
					te.trackFileHistoryForToolCall(chatID, cfg, &tools.ToolCall{
						Tool:      tool,
						Input:     input,
						ToolUseID: toolUseID,
					})
				},
			}
		}
	}
	results, err := executor.ExecuteBatch(ctx, orchCalls, callOpts)
	if err != nil {
		return nil, err
	}

	// Convert results back to agent types
	agentToolCalls := make([]*ToolCall, 0, len(results))
	toolMsgs := make([]*message.AgentMessage, 0, len(results))
	var allInjectedMessages []*message.AgentMessage
	var contextMod tools.ContextModifier
	var planModeChange *PlanModeChangeInfo

	for _, result := range results {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		block := blockMap[result.ToolUseID]

		// Build ToolCall
		tc := &ToolCall{
			ID:       result.ToolUseID,
			ToolName: result.ToolName,
			Input:    block.Input,
			Result:   result.Result,
			Duration: result.Duration,
			Error:    result.Error,
		}
		agentToolCalls = append(agentToolCalls, tc)

		// Build tool result message
		toolResultText := ""
		isError := false
		if result.Error != nil {
			toolResultText = result.Error.Error()
			isError = true
		} else if result.Result != nil && result.Result.IsError {
			toolResultText = result.Result.ErrorMessage
			isError = true
		} else if result.Result != nil {
			toolResultText = formatToolResultOutput(result.Result.Output)
		}
		var resultMetadata map[string]interface{}
		if result.Result != nil && len(result.Result.Metadata) > 0 {
			resultMetadata = result.Result.Metadata
		}

		toolMsg := &message.AgentMessage{
			ID:          uuid.New().String(),
			Type:        string(MessageTypeToolResult),
			Role:        string(MessageTypeUser),
			Timestamp:   time.Now(),
			ToolUseID:   result.ToolUseID,
			ToolName:    result.ToolName,
			ToolInput:   block.Input,
			IsToolError: isError,
			ContentBlocks: []message.ContentBlock{
				{
					Type: string(message.ContentBlockTypeToolResult),
					ToolResult: &message.ToolResultBlockData{
						ToolUseID: result.ToolUseID,
						Content:   toolResultText,
						IsError:   isError,
						Metadata:  resultMetadata,
					},
				},
			},
		}
		toolMsgs = append(toolMsgs, toolMsg)

		// Stream tool result if callback provided
		if callback != nil {
			callback(&StreamOutput{
				Type:      "tool_result",
				ID:        result.ToolUseID,
				ToolName:  result.ToolName,
				ToolUseID: result.ToolUseID,
				Content:   toolResultText,
				IsError:   isError,
				Metadata:  resultMetadata,
			})
		}

		if result.ToolName == "PlanSubmit" && result.Result != nil && !result.Result.IsError {
			if output, ok := result.Result.Output.(map[string]interface{}); ok {
				switch output["status"] {
				case "plan_approved":
					filePath, _ := output["plan_file_path"].(string)
					planModeChange = &PlanModeChangeInfo{Action: "exit", ChatID: chatID, FilePath: filePath}
				case "plan_cancelled":
					planModeChange = &PlanModeChangeInfo{Action: "exit", ChatID: chatID}
				case "plan_rejected":
					if filePath, ok := output["plan_file_path"].(string); ok && filePath != "" {
						planModeChange = &PlanModeChangeInfo{Action: "enter", ChatID: chatID, FilePath: filePath}
					}
				}
			}
		}

		// Persist tool result message
		if cfg.IsSubAgent && cfg.SidechainRecorder != nil {
			cfg.SidechainRecorder.Record(toolMsg)
		} else {
			if err := te.store.SetState(func(s *state.AppState) *state.AppState {
				updated := s.Copy()
				ensureStateChat(updated, chatID)
				updated.Chats[chatID].Messages = append(updated.Chats[chatID].Messages, toolMsg)
				updated.Chats[chatID].UpdatedAt = time.Now()
				updated.LastModified = time.Now()
				return updated
			}); err != nil {
				return nil, fmt.Errorf("failed to update in-memory state: %w", err)
			}

			if persister, ok := te.store.(state.MessagePersistence); ok {
				if err := persister.AppendMessages(chatID, []*message.AgentMessage{toolMsg}); err != nil {
					return nil, fmt.Errorf("failed to persist tool result: %w", err)
				}
			}
		}

		// Collect injected messages
		if result.Result != nil && len(result.Result.InjectedMessages) > 0 {
			for _, inj := range result.Result.InjectedMessages {
				var msgType MessageType
				switch inj.Type {
				case string(MessageTypeAssistant):
					msgType = MessageTypeAssistant
				case string(MessageTypeSystem):
					msgType = MessageTypeSystem
				default:
					msgType = MessageTypeUser
				}
				agentMsg := &message.AgentMessage{
					ID:        uuid.New().String(),
					Type:      string(msgType),
					Role:      string(msgType),
					Content:   inj.Content,
					Timestamp: time.Now(),
					IsMeta:    inj.IsMeta,
				}
				if len(inj.ContentBlocks) > 0 {
					agentMsg.ContentBlocks = inj.ContentBlocks
				}
				allInjectedMessages = append(allInjectedMessages, agentMsg)
			}
		}

		// Collect context modifier
		if result.Result != nil && result.Result.ContextModifier != nil && contextMod == nil {
			contextMod = result.Result.ContextModifier
		}
		te.updateVerificationState(chatID, result)
	}

	return &ToolExecutionResult{
		ToolCalls:        agentToolCalls,
		ToolMessages:     toolMsgs,
		InjectedMessages: allInjectedMessages,
		ContextModifier:  contextMod,
		PlanModeChange:   planModeChange,
		StreamContentBlocks: func() []message.ContentBlock {
			streamContentBlocksMu.Lock()
			defer streamContentBlocksMu.Unlock()
			return append([]message.ContentBlock{}, streamContentBlocks...)
		}(),
	}, nil
}

func (te *toolExecutor) resolveTool(ctx context.Context, name string, scope tools.DynamicScope) (tools.Tool, error) {
	if te.registry != nil {
		tool, err := te.registry.Get(ctx, name)
		if err == nil {
			return tool, nil
		}
		if !errors.Is(err, tools.ErrToolNotFound) {
			return nil, err
		}
	}
	if te.dynamic != nil {
		return te.dynamic.GetTool(ctx, scope, name)
	}
	return nil, tools.ErrToolNotFound
}

func (te *toolExecutor) fileState(chatID string) *filestate.State {
	if chatID == "" {
		return filestate.New()
	}
	actual, _ := te.files.LoadOrStore(chatID, filestate.New())
	return actual.(*filestate.State)
}

// batchAcknowledgesBackground reports whether this batch of tool calls performs a
// monitoring action (BashOutput/KillBash) on any pending background command. A
// batch that acknowledges the background work is allowed to also run other,
// non-read-only tools — the supervisor only requires that the model not lose
// track of a running command, not that it do nothing else while it runs.
func batchAcknowledgesBackground(calls []tools.ToolCall, pendingIDs []string) bool {
	for i := range calls {
		if isBackgroundMonitorTool(calls[i].Tool.Name(), calls[i].Input, pendingIDs) {
			return true
		}
	}
	return false
}

// backgroundGateAllows decides whether a single tool call may run while one or
// more background commands are still pending:
//   - BashOutput/KillBash targeting a pending id: always allowed (monitoring).
//   - Read-only tools: always allowed (safe to run in parallel while waiting,
//     e.g. Read/Grep/Glob/BashList).
//   - Web tools are network reads that don't touch local state, so they are
//     safe to run in parallel while waiting.
//   - Any other (mutating) tool: allowed only when this batch already
//     acknowledged a pending command, so the model cannot silently wander off.
func backgroundGateAllows(tool tools.Tool, input map[string]interface{}, pendingIDs []string, acknowledged bool) bool {
	if isBackgroundMonitorTool(tool.Name(), input, pendingIDs) {
		return true
	}
	spec := tool.PermissionSpec(input, "").Normalized()
	if spec.Class == tools.PermissionClassReadOnly || spec.Class == tools.PermissionClassAlwaysSafe {
		return true
	}
	if tool.Category() == tools.CategoryWeb {
		return true
	}
	return acknowledged
}

func isBackgroundMonitorTool(toolName string, input map[string]interface{}, pendingIDs []string) bool {
	if toolName != "BashOutput" && toolName != "KillBash" {
		return false
	}
	bashID, _ := input["bash_id"].(string)
	if bashID == "" {
		return false
	}
	for _, pendingID := range pendingIDs {
		if bashID == pendingID {
			return true
		}
	}
	return false
}

func backgroundMonitorRequiredReason(pendingIDs []string) string {
	if len(pendingIDs) == 1 {
		return fmt.Sprintf("background command %s is still running; read-only tools may run directly, but to run other tools while it is pending, include BashOutput with this bash_id and a short wait_ms in the same step to check its status, or KillBash if you intend to stop it", pendingIDs[0])
	}
	return fmt.Sprintf("background commands are still running (%s); read-only tools may run directly, but to run other tools while they are pending, include BashOutput with a relevant bash_id and a short wait_ms in the same step to check status, or KillBash if you intend to stop one", strings.Join(pendingIDs, ", "))
}

func ensureStateChat(s *state.AppState, chatID string) {
	if s == nil || chatID == "" {
		return
	}
	if s.Chats == nil {
		s.Chats = make(map[string]*state.Chat)
	}
	if s.Chats[chatID] == nil {
		s.Chats[chatID] = &state.Chat{
			ID:        chatID,
			Messages:  make([]*message.AgentMessage, 0, 1),
			CreatedAt: time.Now(),
		}
	}
}

func (te *toolExecutor) updateVerificationState(chatID string, result *tools.ExecutionResult) {
	if result == nil || result.ToolName != "Bash" || result.Result == nil || result.Result.IsError || result.Error != nil {
		return
	}
	state := te.fileState(chatID)
	command := ""
	if output, ok := result.Result.Metadata["command"].(string); ok {
		command = output
	}
	state.RecordVerificationCommand(command, true)
}

func formatToolResultOutput(output interface{}) string {
	if output == nil {
		return ""
	}

	if text, ok := output.(string); ok {
		return text
	}

	if text, ok := resultPrimaryText(output); ok {
		return text
	}

	if outputBytes, err := json.Marshal(output); err == nil {
		return string(outputBytes)
	}

	return fmt.Sprintf("%v", output)
}

func resultPrimaryText(value interface{}) (string, bool) {
	switch v := value.(type) {
	case map[string]interface{}:
		return mapPrimaryText(v)
	case map[string]string:
		m := make(map[string]interface{}, len(v))
		for key, value := range v {
			m[key] = value
		}
		return mapPrimaryText(m)
	default:
		return "", false
	}
}

func mapPrimaryText(output map[string]interface{}) (string, bool) {
	// Prefer the first non-blank candidate. A present-but-empty key (e.g. a
	// timed-out AgentResult carries output:"") must NOT short-circuit and
	// hide a later, meaningful field like "message" — otherwise the caller (the
	// model) receives an empty tool result and cannot tell the task is running.
	var (
		fallback      string
		fallbackFound bool
	)
	for _, key := range []string{"content", "output", "result", "message"} {
		value, ok := output[key]
		if !ok {
			continue
		}
		text, ok := stringifyPrimaryValue(value)
		if !ok {
			continue
		}
		if strings.TrimSpace(text) != "" {
			return text, true
		}
		if !fallbackFound {
			fallback, fallbackFound = text, true
		}
	}
	if fallbackFound {
		return fallback, true
	}

	if filenames, ok := output["filenames"]; ok {
		text, ok := stringifyPrimaryValue(filenames)
		if ok {
			return text, true
		}
	}

	if count, ok := output["count"]; ok {
		return fmt.Sprintf("%v", count), true
	}

	return "", false
}

func stringifyPrimaryValue(value interface{}) (string, bool) {
	switch v := value.(type) {
	case nil:
		return "", true
	case string:
		return v, true
	case []string:
		return strings.Join(v, "\n"), true
	case []interface{}:
		lines := make([]string, 0, len(v))
		for _, item := range v {
			if text, ok := item.(string); ok {
				lines = append(lines, text)
			} else {
				return marshalPrimaryValue(value)
			}
		}
		return strings.Join(lines, "\n"), true
	default:
		return marshalPrimaryValue(value)
	}
}

func marshalPrimaryValue(value interface{}) (string, bool) {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value), true
	}
	return string(data), true
}

// emitDeniedResult creates and persists a denied tool result.
func (te *toolExecutor) emitDeniedResult(ctx context.Context, call *tools.ToolCall, chatID, reason string, cfg *ToolExecutorConfig, callback func(*StreamOutput)) {
	if ctx.Err() != nil {
		return
	}
	toolResultText := fmt.Sprintf("Tool call denied: %s", reason)

	// Stream the denied tool result
	if callback != nil {
		callback(&StreamOutput{
			Type:      StreamOutputToolResult,
			ID:        call.ToolUseID,
			ToolName:  call.Tool.Name(),
			ToolUseID: call.ToolUseID,
			Content:   toolResultText,
			IsError:   true,
		})
	}

	// Create tool result message and persist
	toolMsg := &message.AgentMessage{
		ID:          uuid.New().String(),
		Type:        string(MessageTypeToolResult),
		Role:        string(MessageTypeUser),
		Timestamp:   time.Now(),
		ToolUseID:   call.ToolUseID,
		ToolName:    call.Tool.Name(),
		ToolInput:   call.Input,
		IsToolError: true,
		ContentBlocks: []message.ContentBlock{
			{
				Type: string(message.ContentBlockTypeToolResult),
				ToolResult: &message.ToolResultBlockData{
					ToolUseID: call.ToolUseID,
					Content:   toolResultText,
					IsError:   true,
				},
			},
		},
	}

	if cfg != nil && cfg.IsSubAgent && cfg.SidechainRecorder != nil {
		cfg.SidechainRecorder.Record(toolMsg)
	} else {
		if err := te.store.SetState(func(s *state.AppState) *state.AppState {
			updated := s.Copy()
			ensureStateChat(updated, chatID)
			updated.Chats[chatID].Messages = append(updated.Chats[chatID].Messages, toolMsg)
			updated.Chats[chatID].UpdatedAt = time.Now()
			updated.LastModified = time.Now()
			return updated
		}); err != nil {
			slog.Warn("tool_executor: failed to persist denied tool result", "error", err)
		}

		if persister, ok := te.store.(state.MessagePersistence); ok {
			if err := persister.AppendMessages(chatID, []*message.AgentMessage{toolMsg}); err != nil {
				slog.Warn("tool_executor: failed to persist denied tool result to disk", "error", err)
			}
		}
	}
}

func (te *toolExecutor) trackFileHistoryForToolCall(chatID string, cfg *ToolExecutorConfig, call *tools.ToolCall) {
	if cfg == nil || call == nil || cfg.MessageID == "" {
		return
	}
	paths := fileHistoryPathsForToolCall(call.Tool.Name(), call.Input, cfg.WorkingDir)
	if len(paths) == 0 {
		return
	}
	for _, path := range paths {
		if err := te.trackFileHistoryPath(chatID, cfg, path); err != nil {
			slog.Warn("filehistory: failed to track tool path", "chatID", chatID, "tool", call.Tool.Name(), "path", path, "error", err)
		}
	}
}

func (te *toolExecutor) trackFileHistoryPath(chatID string, cfg *ToolExecutorConfig, path string) error {
	te.mu.Lock()
	defer te.mu.Unlock()

	rootPath, fhState, err := te.fileHistoryTrackingContext(chatID, cfg)
	if err != nil {
		return err
	}
	mgr := filehistory.NewManager(fhState, config.GetDataDir(), chatID)
	if cfgMgr, err := config.NewManager(config.GetConfigDir()); err == nil {
		mgr.SetIgnorePatterns(cfgMgr.GetStringSlice("workspace_journal_ignore_patterns"))
	}
	snapshot, changed, err := mgr.TrackPath(cfg.MessageID, rootPath, path)
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}
	if err := te.persistFileHistoryState(chatID, mgr.State()); err != nil {
		return err
	}
	return te.recordFileHistorySnapshot(chatID, snapshot)
}

func (te *toolExecutor) fileHistoryTrackingContext(chatID string, cfg *ToolExecutorConfig) (string, *filehistory.State, error) {
	if cfg == nil {
		return "", nil, fmt.Errorf("missing tool executor config")
	}
	s, err := te.store.GetState()
	if err != nil {
		return "", nil, err
	}
	chat := s.Chats[chatID]
	rootPath := ""
	if chat != nil {
		rootPath = chat.ProjectPath
		if rootPath == "" {
			rootPath = chat.SandboxPath
		}
	}
	if rootPath == "" {
		rootPath = cfg.WorkingDir
	}
	if rootPath == "" {
		return "", nil, fmt.Errorf("missing workspace root")
	}
	fhState := s.FileHistory[chatID]
	if fhState == nil {
		fhState = filehistory.NewState()
	}
	return rootPath, fhState, nil
}

func (te *toolExecutor) persistFileHistoryState(chatID string, fhState *filehistory.State) error {
	return te.store.SetState(func(cur *state.AppState) *state.AppState {
		if cur.FileHistory == nil {
			cur.FileHistory = make(map[string]*filehistory.State)
		}
		cur.FileHistory[chatID] = fhState
		return cur
	})
}

func (te *toolExecutor) recordFileHistorySnapshot(chatID string, snapshot *filehistory.Snapshot) error {
	if recorder, ok := te.store.(interface {
		RecordFileHistorySnapshot(string, *filehistory.Snapshot) error
	}); ok {
		return recorder.RecordFileHistorySnapshot(chatID, snapshot)
	}
	return nil
}

func fileHistoryPathsForToolCall(toolName string, input map[string]interface{}, workingDir string) []string {
	switch toolName {
	case "Write", "Edit", "Delete":
		if path, _ := input["file_path"].(string); path != "" {
			return []string{expandToolPath(path, workingDir)}
		}
	case "NotebookEdit":
		if path, _ := input["file_path"].(string); path != "" {
			return []string{expandToolPath(path, workingDir)}
		}
		if path, _ := input["notebook_path"].(string); path != "" {
			return []string{expandToolPath(path, workingDir)}
		}
	case "Bash":
		command, _ := input["command"].(string)
		return bashTrackedTargetPaths(command, input, workingDir)
	}
	return nil
}

const maxBashHintDirectoryFiles = 1000

var (
	redirectionFdRE                    = regexp.MustCompile(`^[0-9]+>>?$`)
	shellRedirectionDescriptorTargetRE = regexp.MustCompile(`^&[0-9]+$`)
	shellRedirectionFDTokenRE          = regexp.MustCompile(`^[0-9]+$`)
)

func bashTrackedTargetPaths(command string, input map[string]interface{}, workingDir string) []string {
	var paths []string
	paths = append(paths, sedEditTargetPaths(command, workingDir)...)
	for _, segment := range shellCommandSegments(command) {
		tokens := shellTokensWithOperators(segment)
		paths = append(paths, shellRedirectionTargetPaths(tokens, workingDir)...)
		paths = append(paths, shellCommandTargetPaths(tokens, workingDir)...)
	}
	paths = append(paths, bashExpectedFileChangePaths(input, workingDir)...)
	return uniqueSortedPaths(paths)
}

func shellRedirectionTargetPaths(tokens []string, workingDir string) []string {
	var paths []string
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if !isShellOutputRedirectionToken(token) {
			continue
		}
		if shellRedirectionTokenTakesNextArg(token) {
			if i+1 >= len(tokens) {
				continue
			}
			target := tokens[i+1]
			if shouldTrackShellPathToken(target) {
				paths = append(paths, expandToolPathPattern(target, workingDir)...)
			}
			i++
			continue
		}
		if target := shellRedirectionInlineTarget(token); shouldTrackShellPathToken(target) {
			paths = append(paths, expandToolPathPattern(target, workingDir)...)
		}
	}
	return paths
}

func isShellOutputRedirectionToken(token string) bool {
	return shellRedirectionTokenTakesNextArg(token) || shellRedirectionInlineTarget(token) != ""
}

func shellRedirectionTokenTakesNextArg(token string) bool {
	if token == ">" || token == ">>" || token == "&>" || token == "&>>" {
		return true
	}
	return redirectionFdRE.MatchString(token)
}

func shellRedirectionInlineTarget(token string) string {
	for _, prefix := range []string{"&>>", "&>", ">>", ">"} {
		if strings.HasPrefix(token, prefix) && len(token) > len(prefix) {
			return token[len(prefix):]
		}
	}
	for i, r := range token {
		if r != '>' {
			continue
		}
		if i+1 < len(token) && token[i+1] == '(' {
			return ""
		}
		start := i + 1
		if i > 0 && token[i-1] == '>' {
			start = i + 1
		}
		if start < len(token) {
			return token[start:]
		}
		return ""
	}
	return ""
}

func shellCommandTargetPaths(tokens []string, workingDir string) []string {
	tokens = stripShellPrefixTokens(tokens)
	if len(tokens) == 0 {
		return nil
	}
	base := filepath.Base(tokens[0])
	args := stripShellRedirections(tokens[1:])
	switch base {
	case "tee":
		return shellTeeTargetPaths(args, workingDir)
	case "touch", "rm":
		return shellPlainFileArgs(args, workingDir)
	case "chmod", "chown":
		return shellModeOwnerTargetPaths(args, workingDir)
	case "cp", "install":
		return shellCopyTargetPaths(args, workingDir)
	case "mv":
		return shellMoveTargetPaths(args, workingDir)
	case "gofmt":
		return shellGofmtTargetPaths(args, workingDir)
	case "go":
		return shellGoTargetPaths(args, workingDir)
	case "npm", "yarn", "pnpm", "bun":
		return shellPackageManagerTargetPaths(base, args, workingDir)
	case "prettier", "eslint", "ruff", "black", "isort", "shfmt", "rustfmt":
		return shellFormatterTargetPaths(base, args, workingDir)
	case "cargo":
		return shellCargoTargetPaths(args, workingDir)
	case "perl":
		return shellPerlTargetPaths(args, workingDir)
	case "git":
		return shellGitTargetPaths(args, workingDir)
	case "patch":
		return shellPatchTargetPaths(args, workingDir)
	default:
		return nil
	}
}

func shellTeeTargetPaths(args []string, workingDir string) []string {
	var paths []string
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			return append(paths, expandShellPathTokens(args[i+1:], workingDir)...)
		}
		if token == "-a" || token == "--append" || token == "-i" || token == "--ignore-interrupts" {
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		if shouldTrackShellPathToken(token) {
			paths = append(paths, expandToolPathPattern(token, workingDir)...)
		}
	}
	return paths
}

func shellPlainFileArgs(args []string, workingDir string) []string {
	var paths []string
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			return append(paths, expandShellPathTokens(args[i+1:], workingDir)...)
		}
		if shellFlagTakesValue(token) {
			i++
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		if shouldTrackShellPathToken(token) {
			paths = append(paths, expandToolPathPattern(token, workingDir)...)
		}
	}
	return paths
}

func shellModeOwnerTargetPaths(args []string, workingDir string) []string {
	args = shellNonFlagArgs(args)
	if len(args) <= 1 {
		return nil
	}
	return expandShellPathTokens(args[1:], workingDir)
}

func shellCopyTargetPaths(args []string, workingDir string) []string {
	args = shellNonFlagArgs(args)
	if len(args) < 2 {
		return nil
	}
	sources := args[:len(args)-1]
	dest := args[len(args)-1]
	return shellDestinationPaths(sources, dest, workingDir, false)
}

func shellMoveTargetPaths(args []string, workingDir string) []string {
	args = shellNonFlagArgs(args)
	if len(args) < 2 {
		return expandShellPathTokens(args, workingDir)
	}
	sources := args[:len(args)-1]
	dest := args[len(args)-1]
	paths := expandShellPathTokens(sources, workingDir)
	paths = append(paths, shellDestinationPaths(sources, dest, workingDir, true)...)
	return paths
}

func shellGofmtTargetPaths(args []string, workingDir string) []string {
	write := false
	var files []string
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "-w" {
			write = true
			continue
		}
		if token == "--" {
			files = append(files, args[i+1:]...)
			break
		}
		if shellFlagTakesValue(token) {
			i++
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		files = append(files, token)
	}
	if !write {
		return nil
	}
	return expandShellPathTokens(files, workingDir)
}

func shellGoTargetPaths(args []string, workingDir string) []string {
	args = shellNonFlagArgs(args)
	if len(args) == 0 {
		return nil
	}
	switch args[0] {
	case "mod":
		if len(args) > 1 && args[1] == "tidy" {
			return goModulePaths(workingDir)
		}
	case "get":
		return goModulePaths(workingDir)
	}
	return nil
}

func goModulePaths(workingDir string) []string {
	if workingDir == "" {
		return nil
	}
	return []string{filepath.Join(workingDir, "go.mod"), filepath.Join(workingDir, "go.sum")}
}

func shellPackageManagerTargetPaths(base string, args []string, workingDir string) []string {
	args = shellNonFlagArgs(args)
	if len(args) == 0 {
		return nil
	}
	subcmd := args[0]
	writes := map[string]bool{
		"install": true, "i": true, "add": true, "remove": true, "rm": true, "update": true, "upgrade": true,
	}
	if !writes[subcmd] {
		return nil
	}
	paths := []string{filepath.Join(workingDir, "package.json")}
	for _, name := range packageManagerLockfiles(base) {
		paths = append(paths, filepath.Join(workingDir, name))
	}
	return paths
}

func packageManagerLockfiles(base string) []string {
	switch base {
	case "npm":
		return []string{"package-lock.json", "npm-shrinkwrap.json"}
	case "yarn":
		return []string{"yarn.lock"}
	case "pnpm":
		return []string{"pnpm-lock.yaml"}
	case "bun":
		return []string{"bun.lock", "bun.lockb"}
	default:
		return nil
	}
}

func shellFormatterTargetPaths(base string, args []string, workingDir string) []string {
	switch base {
	case "prettier":
		if !shellArgsContain(args, "--write") && !shellArgsContain(args, "-w") {
			return nil
		}
		return expandShellExistingFileTokens(shellFormatterFileArgs(args), workingDir)
	case "eslint":
		if !shellArgsContain(args, "--fix") {
			return nil
		}
		return expandShellExistingFileTokens(shellFormatterFileArgs(args), workingDir)
	case "ruff":
		if !shellArgsContain(args, "--fix") {
			return nil
		}
		return expandShellExistingFileTokens(shellFormatterFileArgs(args), workingDir)
	case "black", "isort":
		return expandShellExistingFileTokens(shellFormatterFileArgs(args), workingDir)
	case "shfmt":
		if !shellArgsContain(args, "-w") {
			return nil
		}
		return expandShellExistingFileTokens(shellFormatterFileArgs(args), workingDir)
	case "rustfmt":
		return expandShellExistingFileTokens(shellFormatterFileArgs(args), workingDir)
	default:
		return nil
	}
}

func shellArgsContain(args []string, needle string) bool {
	for _, arg := range args {
		if arg == needle {
			return true
		}
	}
	return false
}

func shellCargoTargetPaths(args []string, workingDir string) []string {
	args = shellNonFlagArgs(args)
	if len(args) == 0 || args[0] != "fmt" {
		return nil
	}
	return expandExistingDirectoryFiles(workingDir, workingDir)
}

func shellFormatterFileArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			out = append(out, args[i+1:]...)
			break
		}
		if shellFlagTakesValue(token) || formatterFlagTakesValue(token) {
			i++
			continue
		}
		if strings.Contains(token, "=") && strings.HasPrefix(token, "-") {
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		out = append(out, token)
	}
	return out
}

func formatterFlagTakesValue(token string) bool {
	switch token {
	case "--config", "--parser", "--plugin", "--ignore-path", "--cache-location", "--stdin-filepath",
		"--ext", "--format", "--output-file", "--line-length", "--target-version", "--profile",
		"--edition", "--emit", "--backup", "--suffix":
		return true
	default:
		return false
	}
}

func shellPerlTargetPaths(args []string, workingDir string) []string {
	if !perlEditsInPlace(args) {
		return nil
	}
	return expandShellPathTokens(perlFileArgs(args), workingDir)
}

func perlEditsInPlace(args []string) bool {
	for _, token := range args {
		if token == "-i" || strings.HasPrefix(token, "-i") || strings.Contains(token, "i") && strings.HasPrefix(token, "-") && !strings.HasPrefix(token, "--") {
			return true
		}
	}
	return false
}

func perlFileArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			out = append(out, args[i+1:]...)
			break
		}
		if token == "-e" || token == "--expression" || token == "-M" || strings.HasPrefix(token, "-M") {
			if token == "-e" || token == "--expression" || token == "-M" {
				i++
			}
			continue
		}
		if token == "-i" || strings.HasPrefix(token, "-i") {
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		out = append(out, token)
	}
	return out
}

func shellGitTargetPaths(args []string, workingDir string) []string {
	args = stripLeadingShellFlags(args)
	if len(args) == 0 {
		return nil
	}
	switch args[0] {
	case "apply":
		return shellGitApplyTargetPaths(args[1:], workingDir)
	case "rm":
		return expandShellPathTokens(args[1:], workingDir)
	case "mv":
		return shellMoveTargetPaths(args[1:], workingDir)
	case "restore":
		return expandShellPathTokens(gitPathspecArgs(args[1:]), workingDir)
	case "checkout":
		return expandShellPathTokens(gitCheckoutPathArgs(args[1:]), workingDir)
	default:
		return nil
	}
}

func stripLeadingShellFlags(args []string) []string {
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			return args[i+1:]
		}
		if shellFlagTakesValue(token) {
			i++
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		return args[i:]
	}
	return nil
}

func shellGitApplyTargetPaths(args []string, workingDir string) []string {
	var paths []string
	for _, patchPath := range gitPatchFileArgs(args) {
		paths = append(paths, patchAffectedPaths(expandToolPath(patchPath, workingDir), workingDir)...)
	}
	return paths
}

func gitPatchFileArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			out = append(out, args[i+1:]...)
			break
		}
		if shellFlagTakesValue(token) || gitApplyFlagTakesValue(token) {
			i++
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		out = append(out, token)
	}
	return out
}

func gitApplyFlagTakesValue(token string) bool {
	switch token {
	case "--directory", "--exclude", "--include", "--build-fake-ancestor", "--reject", "-p", "-C":
		return true
	default:
		return false
	}
}

func gitPathspecArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			return append(out, args[i+1:]...)
		}
		if shellFlagTakesValue(token) || gitRestoreFlagTakesValue(token) {
			i++
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		out = append(out, token)
	}
	return out
}

func gitRestoreFlagTakesValue(token string) bool {
	switch token {
	case "--source", "-s", "--pathspec-from-file":
		return true
	default:
		return false
	}
}

func gitCheckoutPathArgs(args []string) []string {
	for i, token := range args {
		if token == "--" {
			return args[i+1:]
		}
	}
	return nil
}

func shellPatchTargetPaths(args []string, workingDir string) []string {
	var patchFiles []string
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "-i" || token == "--input" {
			if i+1 < len(args) {
				patchFiles = append(patchFiles, args[i+1])
				i++
			}
			continue
		}
		if strings.HasPrefix(token, "-i") && len(token) > 2 {
			patchFiles = append(patchFiles, token[2:])
		}
	}
	var paths []string
	for _, patchFile := range patchFiles {
		paths = append(paths, patchAffectedPaths(expandToolPath(patchFile, workingDir), workingDir)...)
	}
	return paths
}

func patchAffectedPaths(patchPath, workingDir string) []string {
	data, err := os.ReadFile(patchPath)
	if err != nil {
		return nil
	}
	var paths []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "+++ ") {
			path := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
			if path == "/dev/null" {
				continue
			}
			paths = append(paths, expandToolPath(normalizePatchPath(path), workingDir))
			continue
		}
		if strings.HasPrefix(line, "rename to ") {
			path := strings.TrimSpace(strings.TrimPrefix(line, "rename to "))
			paths = append(paths, expandToolPath(normalizePatchPath(path), workingDir))
			continue
		}
		if strings.HasPrefix(line, "deleted file mode ") {
			continue
		}
		if strings.HasPrefix(line, "--- ") {
			path := strings.TrimSpace(strings.TrimPrefix(line, "--- "))
			if path == "/dev/null" {
				continue
			}
			paths = append(paths, expandToolPath(normalizePatchPath(path), workingDir))
		}
	}
	return paths
}

func normalizePatchPath(path string) string {
	path = strings.Trim(path, "\"")
	if idx := strings.IndexAny(path, "\t "); idx >= 0 {
		path = path[:idx]
	}
	path = strings.TrimPrefix(path, "a/")
	path = strings.TrimPrefix(path, "b/")
	return path
}

func bashExpectedFileChangePaths(input map[string]interface{}, workingDir string) []string {
	if input == nil {
		return nil
	}
	raw, ok := input["expected_file_changes"]
	if !ok {
		return nil
	}
	items, ok := raw.([]interface{})
	if !ok {
		slog.Warn("filehistory: ignoring malformed expected_file_changes")
		return nil
	}
	var paths []string
	for _, item := range items {
		obj, ok := item.(map[string]interface{})
		if !ok {
			slog.Warn("filehistory: ignoring malformed expected_file_changes item")
			continue
		}
		path, _ := obj["path"].(string)
		path = strings.TrimSpace(path)
		if !shouldTrackShellPathToken(path) {
			continue
		}
		kind, _ := obj["kind"].(string)
		switch kind {
		case "", "file":
			paths = append(paths, expandToolPath(path, workingDir))
		case "glob":
			paths = append(paths, expandToolPathPattern(path, workingDir)...)
		case "directory":
			paths = append(paths, expandExistingDirectoryFiles(expandToolPath(path, workingDir), workingDir)...)
		default:
			slog.Warn("filehistory: ignoring expected_file_changes item with unknown kind", "kind", kind, "path", path)
		}
	}
	return paths
}

func expandExistingDirectoryFiles(path, workingDir string) []string {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return nil
	}
	var paths []string
	err = filepath.WalkDir(path, func(current string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if current != path && entry.IsDir() && shouldSkipWorkspaceJournalDir(current, workingDir) {
			return filepath.SkipDir
		}
		if entry.IsDir() {
			return nil
		}
		if len(paths) >= maxBashHintDirectoryFiles {
			return filepath.SkipAll
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if shouldSkipWorkspaceJournalPath(current, workingDir) {
			return nil
		}
		paths = append(paths, current)
		return nil
	})
	if err != nil {
		slog.Warn("filehistory: failed to expand expected directory change", "path", path, "error", err)
	}
	return paths
}

func shouldSkipWorkspaceJournalDir(path, workingDir string) bool {
	name := filepath.Base(path)
	switch name {
	case ".git", "node_modules", "vendor", "dist", "build", ".next", "coverage", ".cache", "tmp", "temp":
		return true
	default:
		return shouldSkipWorkspaceJournalPath(path, workingDir)
	}
}

func shouldSkipWorkspaceJournalPath(path, workingDir string) bool {
	name := filepath.Base(path)
	switch name {
	case ".DS_Store", "Thumbs.db":
		return true
	}
	rel, ok := relativeToWorkingDir(path, workingDir)
	if !ok {
		return false
	}
	for _, pattern := range workspaceJournalIgnorePatterns(workingDir) {
		if matchWorkspaceJournalPattern(pattern, rel) {
			return true
		}
	}
	return false
}

func workspaceJournalIgnorePatterns(workingDir string) []string {
	patterns := []string{".git", "node_modules", "vendor", "dist", "build", ".next", "coverage", ".cache", "tmp", "temp", ".DS_Store", "Thumbs.db"}
	if data, err := os.ReadFile(filepath.Join(workingDir, ".gitignore")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
				continue
			}
			patterns = append(patterns, strings.Trim(line, "/"))
		}
	}
	if cfgMgr, err := config.NewManager(config.GetConfigDir()); err == nil {
		for _, pattern := range cfgMgr.GetStringSlice("workspace_journal_ignore_patterns") {
			pattern = strings.TrimSpace(pattern)
			if pattern != "" && !strings.HasPrefix(pattern, "!") {
				patterns = append(patterns, strings.Trim(pattern, "/"))
			}
		}
	}
	return patterns
}

func matchWorkspaceJournalPattern(pattern, rel string) bool {
	pattern = filepath.ToSlash(strings.Trim(pattern, "/"))
	rel = filepath.ToSlash(rel)
	if pattern == "" {
		return false
	}
	if pattern == rel || strings.HasPrefix(rel, pattern+"/") {
		return true
	}
	if !strings.Contains(pattern, "/") {
		for _, part := range strings.Split(rel, "/") {
			if part == pattern {
				return true
			}
			if ok, _ := filepath.Match(pattern, part); ok {
				return true
			}
		}
		return false
	}
	ok, _ := filepath.Match(pattern, rel)
	return ok
}

func relativeToWorkingDir(path, workingDir string) (string, bool) {
	rel, err := filepath.Rel(workingDir, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func shellDestinationPaths(sources []string, dest string, workingDir string, forceDirectory bool) []string {
	if !shouldTrackShellPathToken(dest) {
		return nil
	}
	destPath := expandToolPath(dest, workingDir)
	destIsDir := forceDirectory && len(sources) > 1
	if info, err := os.Stat(destPath); err == nil && info.IsDir() {
		destIsDir = true
	}
	if strings.HasSuffix(dest, "/") || strings.HasSuffix(dest, string(filepath.Separator)) {
		destIsDir = true
	}
	if !destIsDir {
		return expandToolPathPattern(dest, workingDir)
	}
	var paths []string
	for _, source := range sources {
		for _, expandedSource := range expandToolPathPattern(source, workingDir) {
			if expandedSource == "" {
				continue
			}
			paths = append(paths, filepath.Join(destPath, filepath.Base(expandedSource)))
		}
	}
	return paths
}

func shellNonFlagArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			out = append(out, args[i+1:]...)
			break
		}
		if shellFlagTakesValue(token) {
			i++
			continue
		}
		if strings.HasPrefix(token, "-") {
			continue
		}
		out = append(out, token)
	}
	return out
}

func shellFlagTakesValue(token string) bool {
	if token == "" || !strings.HasPrefix(token, "-") {
		return false
	}
	valueFlags := map[string]bool{
		"-g": true, "-m": true, "-o": true, "-S": true, "-t": true,
		"--backup": true, "--context": true, "--directory": true, "--group": true, "--mode": true, "--owner": true,
		"--preserve": true, "--reference": true, "--suffix": true, "--target-directory": true,
	}
	return valueFlags[token]
}

func expandShellPathTokens(tokens []string, workingDir string) []string {
	var paths []string
	for _, token := range tokens {
		if shouldTrackShellPathToken(token) {
			paths = append(paths, expandToolPathPattern(token, workingDir)...)
		}
	}
	return paths
}

func expandShellExistingFileTokens(tokens []string, workingDir string) []string {
	var paths []string
	for _, token := range tokens {
		if !shouldTrackShellPathToken(token) {
			continue
		}
		for _, path := range expandToolPathPattern(token, workingDir) {
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				paths = append(paths, expandExistingDirectoryFiles(path, workingDir)...)
				continue
			}
			paths = append(paths, path)
		}
	}
	return paths
}

func shouldTrackShellPathToken(token string) bool {
	if token == "" || token == "-" || strings.HasPrefix(token, "$") {
		return false
	}
	if shellRedirectionDescriptorTargetRE.MatchString(token) {
		return false
	}
	if strings.HasPrefix(token, "/dev/") {
		return false
	}
	if strings.HasPrefix(token, ">(") || strings.HasPrefix(token, "<(") {
		return false
	}
	if strings.ContainsAny(token, "\n\r") {
		return false
	}
	return true
}

func uniqueSortedPaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(paths))
	unique := make([]string, 0, len(paths))
	for _, path := range paths {
		if path == "" {
			continue
		}
		cleaned := filepath.Clean(path)
		if _, ok := seen[cleaned]; ok {
			continue
		}
		seen[cleaned] = struct{}{}
		unique = append(unique, cleaned)
	}
	sort.Strings(unique)
	return unique
}

func stripShellRedirections(tokens []string) []string {
	var out []string
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if !isShellOutputRedirectionToken(token) {
			out = append(out, token)
			continue
		}
		if shellRedirectionTokenTakesNextArg(token) {
			i++
		}
	}
	return out
}

func shellCommandSegments(command string) []string {
	var segments []string
	var current strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	runes := []rune(command)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\' && !inSingle:
			current.WriteRune(r)
			escaped = true
		case r == '\'' && !inDouble:
			current.WriteRune(r)
			inSingle = !inSingle
		case r == '"' && !inSingle:
			current.WriteRune(r)
			inDouble = !inDouble
		case !inSingle && !inDouble && isShellSegmentSeparator(runes, i):
			if part := strings.TrimSpace(current.String()); part != "" {
				segments = append(segments, part)
			}
			current.Reset()
			if i+1 < len(runes) && (r == '&' || r == '|') && runes[i+1] == r {
				i++
			}
		default:
			current.WriteRune(r)
		}
	}
	if part := strings.TrimSpace(current.String()); part != "" {
		segments = append(segments, part)
	}
	return segments
}

func isShellSegmentSeparator(runes []rune, i int) bool {
	switch runes[i] {
	case ';', '\n', '|':
		return true
	case '&':
		return i+1 < len(runes) && runes[i+1] == '&'
	default:
		return false
	}
}

func stripShellPrefixTokens(tokens []string) []string {
	for len(tokens) > 0 {
		if isShellAssignmentToken(tokens[0]) {
			tokens = tokens[1:]
			continue
		}
		switch filepath.Base(tokens[0]) {
		case "sudo", "time", "env", "nohup", "stdbuf":
			tokens = stripGenericPrefixTokens(tokens[1:])
		case "nice":
			tokens = stripNicePrefixTokens(tokens[1:])
		default:
			return tokens
		}
	}
	return tokens
}

func stripGenericPrefixTokens(tokens []string) []string {
	for len(tokens) > 0 {
		token := tokens[0]
		if isShellAssignmentToken(token) {
			tokens = tokens[1:]
			continue
		}
		if !strings.HasPrefix(token, "-") || token == "--" {
			if token == "--" {
				return tokens[1:]
			}
			return tokens
		}
		tokens = tokens[1:]
		if shellPrefixFlagTakesValue(token) && len(tokens) > 0 {
			tokens = tokens[1:]
		}
	}
	return tokens
}

func stripNicePrefixTokens(tokens []string) []string {
	for len(tokens) > 0 {
		token := tokens[0]
		if token == "-n" || token == "--adjustment" {
			tokens = tokens[1:]
			if len(tokens) > 0 {
				tokens = tokens[1:]
			}
			continue
		}
		if strings.HasPrefix(token, "-n") && len(token) > 2 {
			tokens = tokens[1:]
			continue
		}
		return tokens
	}
	return tokens
}

func isShellAssignmentToken(token string) bool {
	if strings.HasPrefix(token, "$") {
		return true
	}
	idx := strings.Index(token, "=")
	return idx > 0 && !strings.Contains(token[:idx], "/")
}

func shellPrefixFlagTakesValue(token string) bool {
	return token == "-u" || token == "--user" ||
		token == "-g" || token == "--group" ||
		token == "-C" || token == "--close-from" ||
		token == "-n" || token == "--name" ||
		token == "-o" || token == "--output" ||
		token == "-e" || token == "--error" ||
		token == "--argv0"
}

func shellTokensWithOperators(s string) []string {
	var tokens []string
	var current strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	hadQuotedEmpty := false
	flush := func() {
		if current.Len() > 0 || hadQuotedEmpty {
			tokens = append(tokens, current.String())
			current.Reset()
			hadQuotedEmpty = false
		}
	}
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\' && !inSingle:
			escaped = true
		case r == '\'' && !inDouble:
			inSingle = !inSingle
			if !inSingle && current.Len() == 0 {
				hadQuotedEmpty = true
			}
		case r == '"' && !inSingle:
			inDouble = !inDouble
			if !inDouble && current.Len() == 0 {
				hadQuotedEmpty = true
			}
		case !inSingle && !inDouble && (r == ' ' || r == '\t' || r == '\n'):
			flush()
		case !inSingle && !inDouble && r == '>':
			flush()
			token := ">"
			if i+1 < len(runes) && runes[i+1] == '>' {
				token = ">>"
				i++
			}
			if len(tokens) > 0 && shellRedirectionFDTokenRE.MatchString(tokens[len(tokens)-1]) {
				token = tokens[len(tokens)-1] + token
				tokens = tokens[:len(tokens)-1]
			} else if len(tokens) > 0 && tokens[len(tokens)-1] == "&" {
				token = "&" + token
				tokens = tokens[:len(tokens)-1]
			}
			tokens = append(tokens, token)
		default:
			current.WriteRune(r)
		}
	}
	if escaped {
		current.WriteRune('\\')
	}
	flush()
	return tokens
}

func expandToolPath(path, workingDir string) string {
	if path == "" || filepath.IsAbs(path) || workingDir == "" {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(workingDir, path))
}

var sedEditCommandRE = regexp.MustCompile(`(?:^|[;&|]\s*)(?:[A-Za-z_][A-Za-z0-9_]*=\S+\s+)*(?:sudo\s+|time\s+|nice\s+|env\s+|nohup\s+|stdbuf\s+)*sed\s+((?:[^;&|'"\\]|\\.|'[^']*'|"[^"]*")*)`)

func sedEditTargetPaths(command, workingDir string) []string {
	var paths []string
	for _, match := range sedEditCommandRE.FindAllStringSubmatch(command, -1) {
		if len(match) < 2 {
			continue
		}
		tokens := shellTokens(match[1])
		if len(tokens) == 0 || !sedTokensEditInPlace(tokens) {
			continue
		}
		for _, token := range sedFileArgs(tokens) {
			paths = append(paths, expandToolPathPattern(token, workingDir)...)
		}
	}
	return paths
}

func expandToolPathPattern(path, workingDir string) []string {
	expanded := expandToolPath(path, workingDir)
	if !strings.ContainsAny(expanded, "*?[") {
		return []string{expanded}
	}
	matches, err := filepath.Glob(expanded)
	if err != nil || len(matches) == 0 {
		return []string{expanded}
	}
	sort.Strings(matches)
	return matches
}

func sedTokensEditInPlace(tokens []string) bool {
	for _, token := range tokens {
		if token == "-i" || token == "--in-place" || strings.HasPrefix(token, "-i") || strings.HasPrefix(token, "--in-place=") {
			return true
		}
	}
	return false
}

func sedFileArgs(tokens []string) []string {
	var files []string
	sawScript := false
	expectScript := false
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if token == "" {
			continue
		}
		if expectScript {
			sawScript = true
			expectScript = false
			continue
		}
		switch {
		case token == "-i" || token == "--in-place":
			if i+1 < len(tokens) && strings.HasPrefix(tokens[i+1], ".") {
				i++
			}
			continue
		case strings.HasPrefix(token, "-i") || strings.HasPrefix(token, "--in-place="):
			continue
		case token == "-e" || token == "--expression":
			expectScript = true
			continue
		case strings.HasPrefix(token, "-"):
			continue
		case !sawScript:
			sawScript = true
			continue
		default:
			files = append(files, token)
		}
	}
	return files
}

func shellTokens(s string) []string {
	var tokens []string
	var current strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	hadQuotedEmpty := false
	for _, r := range s {
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\' && !inSingle:
			escaped = true
		case r == '\'' && !inDouble:
			inSingle = !inSingle
			if !inSingle && current.Len() == 0 {
				hadQuotedEmpty = true
			}
		case r == '"' && !inSingle:
			inDouble = !inDouble
			if !inDouble && current.Len() == 0 {
				hadQuotedEmpty = true
			}
		case (r == ' ' || r == '\t' || r == '\n') && !inSingle && !inDouble:
			if current.Len() > 0 || hadQuotedEmpty {
				tokens = append(tokens, current.String())
				current.Reset()
				hadQuotedEmpty = false
			}
		default:
			current.WriteRune(r)
		}
	}
	if escaped {
		current.WriteRune('\\')
	}
	if current.Len() > 0 || hadQuotedEmpty {
		tokens = append(tokens, current.String())
	}
	return tokens
}

func recordToolAudit(eventType string, chatID string, call *tools.ToolCall, cfg *ToolExecutorConfig, permResult *types.PermissionCheckResult, decision string, rulePattern string, details interface{}) {
	if call == nil {
		return
	}
	event := audit.Event{
		Type:        eventType,
		ChatID:      chatID,
		ToolUseID:   call.ToolUseID,
		ToolName:    call.Tool.Name(),
		Decision:    decision,
		RulePattern: rulePattern,
		ArgsPreview: audit.ArgsPreview(call.Input),
	}
	if cfg != nil {
		event.WorkingDir = cfg.WorkingDir
		if cfg.PermCtx != nil {
			profile := types.NormalizePermissionProfile(cfg.PermCtx.Profile)
			event.PermissionProfile = string(profile)
		}
	}
	if permResult != nil {
		event.Source = permResult.Source
		event.Reason = permResult.Reason
		event.PermissionOutcome = auditPermissionOutcome(permResult)
		event.ApprovalRoute = auditApprovalRoute(permResult)
	}
	switch v := details.(type) {
	case string:
		if v != "" {
			event.AdditionalFields = map[string]interface{}{"details": v}
		}
	case nil:
	default:
		event.AdditionalFields = map[string]interface{}{"details": v}
	}
	if err := audit.Record(event); err != nil {
		slog.Warn("tool_executor: failed to write audit event", "type", eventType, "error", err)
	}
}

func auditPermissionOutcome(result *types.PermissionCheckResult) string {
	if result == nil {
		return ""
	}
	if result.Outcome != "" {
		return result.Outcome
	}
	switch {
	case result.Allowed:
		return string(types.OutcomeAllow)
	case result.RequiresApproval:
		return string(types.OutcomeAsk)
	default:
		return string(types.OutcomeDeny)
	}
}

func auditApprovalRoute(result *types.PermissionCheckResult) string {
	if result == nil {
		return ""
	}
	if result.ApprovalRoute != "" {
		return result.ApprovalRoute
	}
	if result.RequiresApproval {
		return string(types.RouteManual)
	}
	return string(types.RouteNone)
}
