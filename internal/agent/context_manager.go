package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"github.com/jaylen/karsa/internal/attachments"
	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/tools"
)

// contextManager handles LLM message preparation and context compaction
type contextManager struct {
	mu         sync.RWMutex
	config     *ContextManagerConfig
	spec       *llm.ModelSpec
	compactSvc *compact.LLMCompactService
	registry   tools.Registry
	dynamic    tools.DynamicProvider
	planner    *compact.ContextBudgetPlanner
	// anchors holds, per chat, the most recent real input_tokens together with
	// the message set that produced it. The next budget estimate is anchored to
	// this ground truth plus an estimate of only the messages appended since,
	// which is far more accurate than re-estimating the whole history from
	// character counts. See anchoredEstimate / RecordCallAnchor.
	anchors map[string]*callAnchor
	// anchorLoaded tracks chats whose persisted anchor we have already consulted
	// (at most once per process), so we don't re-read working_state.json on every
	// preprocess. An in-memory anchor always wins over the persisted one.
	anchorLoaded map[string]bool
}

// callAnchor records the real prompt size of the previous LLM call for a chat.
type callAnchor struct {
	actualTokens int    // real input_tokens (incl. cache) of the previous call
	sentCount    int    // number of (sanitized) messages included in that call
	sentLastID   string // ID of the last message, used to validate the prefix
}

// newContextManager creates a new ContextManager
func newContextManager(config *ContextManagerConfig, spec *llm.ModelSpec, compactSvc *compact.LLMCompactService, registry tools.Registry, dynamicProviders ...tools.DynamicProvider) *contextManager {
	var dynamic tools.DynamicProvider
	if len(dynamicProviders) > 0 {
		dynamic = dynamicProviders[0]
	}
	return &contextManager{
		config:       config,
		spec:         spec,
		compactSvc:   compactSvc,
		registry:     registry,
		dynamic:      dynamic,
		planner:      compact.NewContextBudgetPlanner(),
		anchors:      make(map[string]*callAnchor),
		anchorLoaded: make(map[string]bool),
	}
}

// BuildLLMMessages converts agent messages to LLM messages with sanitization
func (cm *contextManager) BuildLLMMessages(ctx context.Context, chatID string, messages []*message.AgentMessage, spec *llm.ModelSpec, dataDir string) []llm.Message {
	if cm == nil {
		return nil
	}

	sanitized := cm.sanitizeForLLM(messages)

	llmMessages := make([]llm.Message, 0, len(sanitized))
	for _, msg := range sanitized {
		switch MessageType(msg.Type) {
		case MessageTypeAssistant:
			if len(msg.ContentBlocks) > 0 {
				blocks := convertContentBlocksToLLM(chatID, dataDir, msg.ContentBlocks, spec)
				if len(blocks) > 0 {
					llmMessages = append(llmMessages, llm.NewRichMessage(msg.ID, llm.RoleAssistant, blocks))
				} else if msg.Content != "" {
					llmMessages = append(llmMessages, llm.NewSimpleMessage(msg.ID, llm.RoleAssistant, msg.Content))
				}
			} else if len(msg.ToolUseBlocks) > 0 {
				blocks := make([]llm.ContentBlock, 0, 1+len(msg.ToolUseBlocks))
				if msg.Content != "" {
					blocks = append(blocks, &llm.TextBlock{Text: msg.Content})
				}
				for _, tb := range msg.ToolUseBlocks {
					blocks = append(blocks, &llm.ToolUseBlock{
						ID:       tb.ID,
						ToolName: tb.Name,
						Input:    tb.Input,
					})
				}
				llmMessages = append(llmMessages, llm.NewRichMessage(msg.ID, llm.RoleAssistant, blocks))
			} else {
				llmMessages = append(llmMessages, llm.NewSimpleMessage(msg.ID, llm.RoleAssistant, msg.Content))
			}

		case MessageTypeToolResult:
			if len(msg.ContentBlocks) > 0 && msg.ContentBlocks[0].ToolResult != nil && llm.ModelSupportsTools(spec) {
				block := &llm.ToolResultBlock{
					ToolUseID: msg.ToolUseID,
					Content:   msg.ContentBlocks[0].ToolResult.Content,
					IsError:   msg.IsToolError,
				}
				llmMessages = append(llmMessages, llm.NewRichMessage(msg.ID, llm.RoleUser, []llm.ContentBlock{block}))
			} else if len(msg.ContentBlocks) > 0 && msg.ContentBlocks[0].ToolResult != nil {
				llmMessages = append(llmMessages, llm.NewSimpleMessage(msg.ID, llm.RoleUser, contentBlocksAsText(msg.ContentBlocks)))
			} else {
				llmMessages = append(llmMessages, llm.NewSimpleMessage(msg.ID, llm.RoleUser, msg.Content))
			}

		case MessageTypeSystem:
			llmMessages = append(llmMessages, llm.NewSimpleMessage(msg.ID, llm.RoleSystem, msg.Content))

		default:
			if len(msg.ContentBlocks) > 0 {
				blocks := convertContentBlocksToLLM(chatID, dataDir, msg.ContentBlocks, spec)
				if len(blocks) > 0 {
					llmMessages = append(llmMessages, llm.NewRichMessage(msg.ID, llm.RoleUser, blocks))
				} else {
					llmMessages = append(llmMessages, llm.NewSimpleMessage(msg.ID, llm.RoleUser, msg.Content))
				}
			} else {
				llmMessages = append(llmMessages, llm.NewSimpleMessage(msg.ID, llm.RoleUser, msg.Content))
			}
		}
	}
	return llmMessages
}

// BuildToolDefinitions returns tool definitions from the registry plus dynamic providers.
// If scope.AllowedTools is nil, all static tools and exposed dynamic tools are included.
func (cm *contextManager) BuildToolDefinitions(ctx context.Context, registry tools.Registry, scopeArg interface{}) []llm.ToolDefinition {
	scope := tools.DynamicScope{}
	switch v := scopeArg.(type) {
	case tools.DynamicScope:
		scope = v
	case *tools.DynamicScope:
		if v != nil {
			scope = *v
		}
	case []string:
		scope.AllowedTools = v
	case nil:
	default:
		slog.Warn("context_manager: unknown tool definition scope type", "type", fmt.Sprintf("%T", scopeArg))
	}
	storedTools, err := registry.List(ctx)
	if err != nil {
		return nil
	}
	if cm.dynamic != nil {
		if dynamicTools, err := cm.dynamic.ListTools(ctx, scope); err == nil {
			storedTools = append(storedTools, dynamicTools...)
		} else {
			slog.Warn("context_manager: list dynamic tools failed", "error", err)
		}
	}
	sort.SliceStable(storedTools, func(i, j int) bool {
		return storedTools[i].Name() < storedTools[j].Name()
	})

	allowedSet := make(map[string]bool, len(scope.AllowedTools))
	for _, t := range scope.AllowedTools {
		allowedSet[t] = true
	}

	definitions := make([]llm.ToolDefinition, 0, len(storedTools))
	for _, tool := range storedTools {
		if scope.OriginIM && isIMUnattendedBlockedTool(tool.Name()) {
			continue
		}
		if scope.AllowedTools != nil && !allowedSet[tool.Name()] {
			continue
		}
		schema, err := tool.Schema(ctx)
		if err != nil {
			schema = json.RawMessage(`{}`)
		}
		desc, _ := tool.Description(ctx)
		definitions = append(definitions, llm.ToolDefinition{
			Name:        tool.Name(),
			Description: desc,
			InputSchema: schema,
		})
	}
	return definitions
}

func isIMUnattendedBlockedTool(name string) bool {
	switch name {
	case "AskUser", "PlanStart", "PlanSubmit":
		return true
	default:
		return false
	}
}

// PreprocessMessages applies sanitization and budget planning before LLM call.
func (cm *contextManager) PreprocessMessages(ctx context.Context, input PreprocessInput) (*PreprocessedMessages, error) {
	if cm == nil || input.Messages == nil {
		return &PreprocessedMessages{Messages: input.Messages}, nil
	}

	spec := input.ModelSpec
	result := input.Messages

	result = dropPersistedPlanModeInstructions(result)
	result = cm.sanitizeForLLM(result)

	var decision *compact.BudgetDecision
	var compactionResult *compact.CompactionResult
	if cm.config.CompactConfig != nil && cm.config.CompactConfig.Enabled {
		cfg := cm.budgetConfig(spec, input.RequestOutputLimit)
		cm.ensureAnchorLoaded(input.ChatID, input.DataDir)
		llmMessages := cm.BuildLLMMessages(ctx, input.ChatID, result, spec, input.DataDir)
		llmMessages = append(llmMessages, input.WorkingMessages...)
		if len(input.ExtraMessages) > 0 {
			llmMessages = append(llmMessages, cm.BuildLLMMessages(ctx, input.ChatID, input.ExtraMessages, spec, input.DataDir)...)
		}
		fullEstimate := compact.EstimateLLMMessagesTokens(llmMessages, input.SystemPrompt, input.Tools)
		estimatedTokens, estimateSource, deltaTokens := cm.anchoredEstimate(input.ChatID, result, fullEstimate)
		truncatedMessages, truncatedCount := compact.TruncateOversizedToolResults(result, cfg.ContextWindow)
		truncatedEstimate := 0
		if truncatedCount > 0 {
			truncatedLLMMessages := cm.BuildLLMMessages(ctx, input.ChatID, truncatedMessages, spec, input.DataDir)
			truncatedLLMMessages = append(truncatedLLMMessages, input.WorkingMessages...)
			if len(input.ExtraMessages) > 0 {
				truncatedLLMMessages = append(truncatedLLMMessages, cm.BuildLLMMessages(ctx, input.ChatID, input.ExtraMessages, spec, input.DataDir)...)
			}
			truncatedEstimate = compact.EstimateLLMMessagesTokens(truncatedLLMMessages, input.SystemPrompt, input.Tools)
		}
		decision = cm.planner.Decide(compact.BudgetInput{
			EstimatedTokens:          estimatedTokens,
			TruncatedEstimatedTokens: truncatedEstimate,
			HasOversizedToolResults:  truncatedCount > 0,
			Model:                    modelName(spec, cm.config.Model),
			ForceCompact:             input.ForceCompact,
		}, cfg)

		switch decision.Route {
		case compact.RouteFits:
		case compact.RouteTruncateTools:
			result = truncatedMessages
			result = message.RepairToolUseResultPairingInPlace(result)
		case compact.RouteCompact, compact.RouteCompactThenTruncate:
			if cm.compactSvc == nil {
				return nil, fmt.Errorf("context compaction required but compact service is unavailable")
			}
			selection := compact.SelectCompactionTail(result, cfg)
			if input.OnCompactionStart != nil && len(selection.Head) > 0 {
				input.OnCompactionStart(&CompactionStartInfo{
					ChatID:           input.ChatID,
					Route:            decision.Route,
					EstimatedTokens:  decision.EstimatedTokens,
					CalibratedTokens: decision.CalibratedTokens,
					TriggerTokens:    decision.TriggerTokens,
					TargetTokens:     decision.TargetTokens,
					OverflowTokens:   decision.OverflowTokens,
					Reason:           decision.Reason,
					ForceCompact:     input.ForceCompact,
				})
			}
			var err error
			compactionResult, err = cm.compactSvc.CompactToBudget(ctx, result, cfg)
			if err != nil {
				if errors.Is(err, compact.ErrNoCompactableHistory) && !input.ForceCompact {
					compactionResult = nil
					break
				}
				return nil, err
			}
			if compactionResult == nil || !compactionResult.Applied() {
				compactionResult = nil
				break
			}
			result = compactionResult.CompactedMessages
			if decision.Route == compact.RouteCompactThenTruncate {
				result, _ = compact.TruncateOversizedToolResults(result, cfg.ContextWindow)
				compactionResult.CompactedMessages = result
				compactedLLMMessages := cm.BuildLLMMessages(ctx, input.ChatID, result, spec, input.DataDir)
				compactedLLMMessages = append(compactedLLMMessages, input.WorkingMessages...)
				if len(input.ExtraMessages) > 0 {
					compactedLLMMessages = append(compactedLLMMessages, cm.BuildLLMMessages(ctx, input.ChatID, input.ExtraMessages, spec, input.DataDir)...)
				}
				compactionResult.CompactedTokens = compact.EstimateLLMMessagesTokens(compactedLLMMessages, input.SystemPrompt, input.Tools)
				if compactionResult.SummaryMessage != nil && compactionResult.SummaryMessage.CompactMarker != nil {
					compactionResult.SummaryMessage.CompactMarker.CompactedTokens = compactionResult.CompactedTokens
				}
			}
			result = message.RepairToolUseResultPairingInPlace(result)
		}

		slog.Debug("context_manager: budget decision",
			"chatID", input.ChatID,
			"route", decision.Route,
			"estimatedTokens", decision.EstimatedTokens,
			"estimateSource", estimateSource,
			"deltaTokens", deltaTokens,
			"fullEstimate", fullEstimate,
			"calibratedTokens", decision.CalibratedTokens,
			"triggerTokens", decision.TriggerTokens,
			"targetTokens", decision.TargetTokens,
			"reason", decision.Reason)
	}

	return &PreprocessedMessages{
		Messages:         result,
		CompactionResult: compactionResult,
		Decision:         decision,
	}, nil
}

// PostprocessToolResult applies tool result guard to a new tool result
func (cm *contextManager) PostprocessToolResult(result *message.AgentMessage, spec *llm.ModelSpec) {
	if cm == nil || cm.config.CompactConfig == nil || !cm.config.CompactConfig.Enabled {
		return
	}

	cfg := cm.budgetConfig(spec, 0)
	maxSingleChars := compact.CalculateMaxToolResultChars(cfg.ContextWindow)
	for _, block := range result.ContentBlocks {
		if block.Type == string(message.ContentBlockTypeToolResult) && block.ToolResult != nil {
			if len(block.ToolResult.Content) > maxSingleChars {
				block.ToolResult.Content = compact.TruncateToolResultText(block.ToolResult.Content, maxSingleChars)
			}
		}
	}
}

func (cm *contextManager) RecordUsage(model string, estimatedTokens int, usage *llm.Usage) {
	if cm == nil || cm.planner == nil {
		return
	}
	cm.planner.RecordUsage(model, estimatedTokens, usage)
}

// RecordCallAnchor stores the real prompt size of a just-completed LLM call so
// the next budget estimate can be anchored to ground truth. sentMessages must be
// the (sanitized) message set that was actually sent — i.e. preproc.Messages.
func (cm *contextManager) RecordCallAnchor(chatID, dataDir string, sentMessages []*message.AgentMessage, usage *llm.Usage) {
	if cm == nil || usage == nil || chatID == "" {
		return
	}
	actual := usage.InputTokens + usage.CacheReadTokens + usage.CacheCreateTokens
	if actual <= 0 || len(sentMessages) == 0 {
		return
	}
	last := sentMessages[len(sentMessages)-1]
	if last == nil {
		return
	}
	anchor := &callAnchor{
		actualTokens: actual,
		sentCount:    len(sentMessages),
		sentLastID:   last.ID,
	}
	cm.mu.Lock()
	if cm.anchors == nil {
		cm.anchors = make(map[string]*callAnchor)
	}
	cm.anchors[chatID] = anchor
	if cm.anchorLoaded == nil {
		cm.anchorLoaded = make(map[string]bool)
	}
	cm.anchorLoaded[chatID] = true
	cm.mu.Unlock()

	// Persist (best-effort) so the anchor survives a restart. The watermark is
	// re-validated against the reloaded messages before use, so a stale anchor
	// from a since-rewound history just falls back to a full estimate.
	if dataDir != "" {
		if err := sessions.SaveSessionAnchor(dataDir, chatID, &sessions.PromptAnchor{
			ActualTokens: anchor.actualTokens,
			SentCount:    anchor.sentCount,
			SentLastID:   anchor.sentLastID,
		}); err != nil {
			slog.Warn("context_manager: persist prompt anchor failed", "chatID", chatID, "error", err)
		}
	}
}

// ensureAnchorLoaded seeds the in-memory anchor for a chat from its persisted
// working state at most once per process. An anchor already in memory (set by a
// call this process) always wins, so this only ever helps the first decision
// after a restart.
func (cm *contextManager) ensureAnchorLoaded(chatID, dataDir string) {
	if cm == nil || chatID == "" || dataDir == "" {
		return
	}
	cm.mu.Lock()
	if cm.anchorLoaded == nil {
		cm.anchorLoaded = make(map[string]bool)
	}
	if cm.anchorLoaded[chatID] {
		cm.mu.Unlock()
		return
	}
	cm.anchorLoaded[chatID] = true
	_, inMemory := cm.anchors[chatID]
	cm.mu.Unlock()
	if inMemory {
		return
	}

	pa, err := sessions.LoadSessionAnchor(dataDir, chatID)
	if err != nil {
		slog.Warn("context_manager: load persisted anchor failed", "chatID", chatID, "error", err)
		return
	}
	if pa == nil || pa.ActualTokens <= 0 || pa.SentCount <= 0 || pa.SentLastID == "" {
		return
	}
	cm.mu.Lock()
	if cm.anchors == nil {
		cm.anchors = make(map[string]*callAnchor)
	}
	if _, exists := cm.anchors[chatID]; !exists {
		cm.anchors[chatID] = &callAnchor{
			actualTokens: pa.ActualTokens,
			sentCount:    pa.SentCount,
			sentLastID:   pa.SentLastID,
		}
	}
	cm.mu.Unlock()
}

// anchoredEstimate returns the real input_tokens of the previous call plus an
// estimate of only the messages appended since, when the current message set is
// a clean prefix-extension of what that call sent. Otherwise (first call, or the
// history was rewritten by compaction/injection) it falls back to the supplied
// full character-based estimate.
//
// The second return value reports which path was taken ("anchored" or "full")
// and the third the estimated delta tokens (0 when falling back), for logging.
func (cm *contextManager) anchoredEstimate(chatID string, messages []*message.AgentMessage, fullEstimate int) (int, string, int) {
	if chatID == "" {
		return fullEstimate, "full", 0
	}
	cm.mu.RLock()
	anchor := cm.anchors[chatID]
	cm.mu.RUnlock()
	if anchor == nil || anchor.actualTokens <= 0 || anchor.sentCount <= 0 || anchor.sentCount > len(messages) {
		return fullEstimate, "full", 0
	}
	prev := messages[anchor.sentCount-1]
	if prev == nil || prev.ID != anchor.sentLastID {
		return fullEstimate, "full", 0
	}
	delta := compact.EstimateMessagesTokens(messages[anchor.sentCount:])
	return anchor.actualTokens + delta, "anchored", delta
}

// UpdateConfig updates the context manager configuration
func (cm *contextManager) UpdateConfig(cfg *ContextManagerConfig) {
	if cm == nil || cfg == nil {
		return
	}
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.config = cfg
}

// SavePrePlanConfig saves the current config before entering plan mode.
// GetConfig returns a copy of the current config
func (cm *contextManager) GetConfig() *ContextManagerConfig {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.config
}

// sanitizeForLLM drops thinking/empty blocks and repairs tool_use/tool_result pairing.
func (cm *contextManager) sanitizeForLLM(messages []*message.AgentMessage) []*message.AgentMessage {
	if len(messages) == 0 {
		return messages
	}

	result := messages

	// Thinking is persisted for UI/history only. Until native reasoning replay
	// can preserve provider signatures, it must not enter the LLM prompt.
	result = message.DropAllThinkingBlocks(result)
	result = dropEmptyAssistantMessages(result)

	// 2. Repair tool_use/tool_result pairing
	result = message.RepairToolUseResultPairingInPlace(result)

	return result
}

func dropPersistedPlanModeInstructions(messages []*message.AgentMessage) []*message.AgentMessage {
	if len(messages) == 0 {
		return messages
	}
	var result []*message.AgentMessage
	for _, msg := range messages {
		if isPersistedPlanModeInstruction(msg) {
			continue
		}
		result = append(result, msg)
	}
	return result
}

func isPersistedPlanModeInstruction(msg *message.AgentMessage) bool {
	if msg == nil || !msg.IsMeta || msg.Type != string(MessageTypeSystem) {
		return false
	}
	content := strings.TrimSpace(msg.Content)
	return strings.HasPrefix(content, "Plan mode is active.") ||
		strings.HasPrefix(content, "## Re-entering Plan Mode")
}

func dropEmptyAssistantMessages(messages []*message.AgentMessage) []*message.AgentMessage {
	if len(messages) == 0 {
		return messages
	}
	var result []*message.AgentMessage
	for _, msg := range messages {
		if isEmptyAssistantMessage(msg) {
			continue
		}
		result = append(result, msg)
	}
	return result
}

func isEmptyAssistantMessage(msg *message.AgentMessage) bool {
	if msg == nil || msg.Type != string(MessageTypeAssistant) {
		return false
	}
	if strings.TrimSpace(msg.Content) != "" || len(msg.ToolUseBlocks) > 0 {
		return false
	}
	for _, block := range msg.ContentBlocks {
		switch block.Type {
		case string(message.ContentBlockTypeText):
			if strings.TrimSpace(block.Text) != "" {
				return false
			}
		case string(message.ContentBlockTypeToolCall), string(message.ContentBlockTypePlanEnter), string(message.ContentBlockTypePlanApproval), string(message.ContentBlockTypeAskUser):
			return false
		}
	}
	return true
}

func (cm *contextManager) budgetConfig(spec *llm.ModelSpec, requestOutputLimit int) compact.BudgetConfig {
	cm.mu.RLock()
	cfg := cm.config.CompactConfig
	if spec == nil {
		spec = cm.spec
	}
	cm.mu.RUnlock()

	ctxWindow := compact.ResolveContextWindow(
		cfg.ContextWindow,
		modelContextWindow(spec),
		compact.DefaultContextWindowSize,
	)
	outputReservation := resolveOutputTokenReservation(cfg.OutputTokenReservation, cm.config.DefaultRequestOutputTokenLimit, spec)
	if requestOutputLimit > outputReservation {
		outputReservation = requestOutputLimit
	}
	return compact.NormalizeBudgetConfig(compact.BudgetConfig{
		ContextWindow:          ctxWindow.Tokens,
		OutputTokenReservation: outputReservation,
		TriggerRatio:           cfg.TriggerRatio,
		TargetRatio:            cfg.TargetRatio,
		PreserveRecentTurns:    cfg.PreserveRecentTurns,
		Auto:                   cfg.Auto,
	})
}

func modelName(spec *llm.ModelSpec, fallback string) string {
	if spec != nil && spec.Name != "" {
		return spec.Name
	}
	return fallback
}

func modelContextWindow(spec *llm.ModelSpec) int {
	if spec == nil {
		return 0
	}
	return spec.ContextWindow
}

// convertContentBlocksToLLM converts message.ContentBlocks to llm.ContentBlock
func convertContentBlocksToLLM(chatID string, dataDir string, blocks []message.ContentBlock, spec *llm.ModelSpec) []llm.ContentBlock {
	result := make([]llm.ContentBlock, 0, len(blocks))
	supportsVision := llm.ModelSupportsVision(spec)
	supportsTools := llm.ModelSupportsTools(spec)
	for _, b := range blocks {
		switch b.Type {
		case string(message.ContentBlockTypeText):
			if b.Text != "" {
				result = append(result, &llm.TextBlock{Text: b.Text})
			}
		case string(message.ContentBlockTypeImage):
			if b.Image == nil {
				continue
			}
			if !supportsVision {
				if summary := strings.TrimSpace(b.Image.Summary); summary != "" {
					result = append(result, &llm.TextBlock{Text: "[Attached image summary: " + summary + "]"})
					continue
				}
				result = append(result, &llm.TextBlock{Text: "[Attached image omitted because the current model does not support image input: " + b.Image.Name + " (" + b.Image.MimeType + ")]"})
				continue
			}
			if dataDir != "" {
				raw, err := attachments.ReadRelativeFile(dataDir, chatID, b.Image.AssetRelPath)
				if err == nil {
					result = append(result, &llm.ImageBlock{
						MimeType: b.Image.MimeType,
						Data:     raw,
						Name:     b.Image.Name,
					})
					if absPath := attachments.AbsolutePath(dataDir, chatID, b.Image.AssetRelPath); absPath != "" {
						result = append(result, &llm.TextBlock{Text: "[Image shown above is on disk at: " + absPath + ". This image is already in your context — only call ViewImage if you need to re-inspect it, and use exactly this path.]"})
					}
				}
			}
		case string(message.ContentBlockTypeFile):
			if b.File != nil {
				header := "[Attached file: " + b.File.Name + " (" + b.File.MimeType + ", " + fmt.Sprintf("%d", b.File.SizeBytes) + " bytes)]"
				text := header
				if dataDir != "" && b.File.AssetRelPath != "" {
					absPath := attachments.AbsolutePath(dataDir, chatID, b.File.AssetRelPath)
					if absPath != "" {
						text = header + "\nPath: " + absPath + "\nUse your tools to read or parse this file if needed."
					}
				}
				result = append(result, &llm.TextBlock{Text: text})
			}
		case string(message.ContentBlockTypeToolCall):
			if b.ToolCall != nil {
				if supportsTools {
					result = append(result, &llm.ToolUseBlock{
						ID:       b.ToolCall.ID,
						ToolName: b.ToolCall.Name,
						Input:    b.ToolCall.Input,
					})
				} else {
					result = append(result, &llm.TextBlock{Text: contentBlockAsText(b)})
				}
			}
		case string(message.ContentBlockTypeToolResult):
			if b.ToolResult != nil {
				if supportsTools {
					result = append(result, &llm.ToolResultBlock{
						ToolUseID: b.ToolResult.ToolUseID,
						Content:   b.ToolResult.Content,
						IsError:   b.ToolResult.IsError,
					})
				} else {
					result = append(result, &llm.TextBlock{Text: contentBlockAsText(b)})
				}
			}
		case string(message.ContentBlockTypeThinking):
			// Thinking blocks are stored for UI/history only. They are omitted
			// from prompt replay until native reasoning signatures are modeled.
		}
	}
	return result
}

func contentBlocksAsText(blocks []message.ContentBlock) string {
	var text string
	for _, block := range blocks {
		part := contentBlockAsText(block)
		if part == "" {
			continue
		}
		if text != "" {
			text += "\n\n"
		}
		text += part
	}
	return text
}

func contentBlockAsText(block message.ContentBlock) string {
	switch block.Type {
	case string(message.ContentBlockTypeText):
		return block.Text
	case string(message.ContentBlockTypeImage):
		if block.Image != nil {
			if summary := strings.TrimSpace(block.Image.Summary); summary != "" {
				return "[Attached image summary: " + summary + "]"
			}
			return "[Attached image: " + block.Image.Name + " (" + block.Image.MimeType + ")]"
		}
	case string(message.ContentBlockTypeFile):
		if block.File != nil {
			return "[Attached file: " + block.File.Name + " (" + block.File.MimeType + ")]"
		}
	case string(message.ContentBlockTypeToolCall):
		if block.ToolCall != nil {
			input, _ := json.Marshal(block.ToolCall.Input)
			return "[Tool call: " + block.ToolCall.Name + " " + string(input) + "]"
		}
	case string(message.ContentBlockTypeToolResult):
		if block.ToolResult != nil {
			return "[Tool result for " + block.ToolResult.ToolUseID + "]\n" + block.ToolResult.Content
		}
	case string(message.ContentBlockTypeThinking):
		return block.Thinking
	}
	return ""
}
