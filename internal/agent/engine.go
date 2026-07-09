package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/pathguard"
	"github.com/jaylen/karsa/internal/retry"
	"github.com/jaylen/karsa/internal/skills"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

// Engine is the default implementation of AgentEngine.
type Engine struct {
	mu              sync.RWMutex
	config          *EngineConfig
	modelSwitch     *modelSwitcher
	ctxMgr          *contextManager
	toolExec        *toolExecutor
	store           state.StateStore
	workingContext  *WorkingContextBuilder
	bgSupervisor    *backgroundCommandSupervisor
	basePermCtx     *types.ToolPermissionContext
	sessionPermCtxs map[string]*types.ToolPermissionContext
	sessionPermMu   sync.RWMutex

	// Per-session context overrides (model, allowed tools, pre-plan config).
	sessionCtxs  map[string]*SessionContext
	sessionCtxMu sync.RWMutex
}

// NewEngine creates a new agent engine.
func NewEngine(config *EngineConfig, client llm.Client, registry tools.Registry, store state.StateStore, permCtx *types.ToolPermissionContext) *Engine {
	if config == nil {
		config = DefaultEngineConfig()
	}
	if config.DefaultRequestOutputTokenLimit <= 0 {
		config.DefaultRequestOutputTokenLimit = DefaultRequestOutputTokenLimit
	}
	config.OutputTokenPolicy = normalizeOutputTokenPolicy(config.OutputTokenPolicy)
	config.ToolExecutionTimeout = tools.ResolveToolTimeout(config.ToolExecutionTimeout)

	// Create model spec (initially nil, set via SetModelSpec)
	var spec *llm.ModelSpec

	// Create model switcher
	modelSwitch := newModelSwitcher(client, spec, config)

	// Create compact service for context manager
	var compactSvc *compact.LLMCompactService
	if config.CompactConfig != nil && config.CompactConfig.Enabled && client != nil {
		compactSvc = compact.NewLLMCompactService(client, config.Model)
	}

	// Create context manager config
	ctxCfg := &ContextManagerConfig{
		Model:                          config.Model,
		MaxContextTokens:               config.MaxContextTokens,
		DefaultRequestOutputTokenLimit: config.DefaultRequestOutputTokenLimit,
		Temperature:                    config.Temperature,
		SystemPrompt:                   config.SystemPrompt,
		AllowedTools:                   config.AllowedTools,
		CompactConfig:                  config.CompactConfig,
	}

	// Create context manager
	ctxMgr := newContextManager(ctxCfg, spec, compactSvc, registry, config.DynamicTools)

	// Create tool executor with approval manager
	toolExec := newToolExecutor(registry, store, GlobalApprovalManager, config.DynamicTools)
	toolExec.setApprovalReviewer(newLLMApprovalReviewer(client, config.Model))

	return &Engine{
		config:          config,
		modelSwitch:     modelSwitch,
		ctxMgr:          ctxMgr,
		toolExec:        toolExec,
		store:           store,
		workingContext:  NewWorkingContextBuilder(store),
		bgSupervisor:    newBackgroundCommandSupervisor(),
		basePermCtx:     permCtx,
		sessionPermCtxs: make(map[string]*types.ToolPermissionContext),
		sessionCtxs:     make(map[string]*SessionContext),
	}
}

// SubmitMessage executes the agent loop until completion or max turns is reached.
func (e *Engine) SubmitMessage(ctx context.Context, userMessage string, opts *SubmitOptions) (*AgentResponse, error) {
	if userMessage == "" {
		return nil, fmt.Errorf("user message cannot be empty")
	}
	return e.SubmitInput(ctx, &UserInput{Text: userMessage}, opts)
}

func (e *Engine) SubmitInput(ctx context.Context, input *UserInput, opts *SubmitOptions) (*AgentResponse, error) {
	if input == nil {
		return nil, fmt.Errorf("user input cannot be nil")
	}
	if strings.TrimSpace(input.Text) == "" && len(input.Attachments) == 0 {
		return nil, fmt.Errorf("user message cannot be empty")
	}
	if opts == nil {
		opts = &SubmitOptions{Metadata: make(map[string]interface{})}
	}

	chatID := opts.ChatID
	userMessage := input.Text

	// Check for stop command before processing
	if strings.TrimSpace(userMessage) != "" {
		if isStop, targetChatID := ExtractStopCommand(userMessage); isStop {
			slog.Info("engine: stop command detected", "chatID", chatID, "targetChatID", targetChatID)
			abortChatID := chatID
			if targetChatID != "" {
				abortChatID = targetChatID
			}
			GlobalRunRegistry.AbortAllForChat(abortChatID, "user_abort")
			return &AgentResponse{
				Messages:   []*message.AgentMessage{},
				Usage:      nil,
				ToolCalls:  []*ToolCall{},
				StopReason: "user_abort",
			}, nil
		}
	}

	if e.bgSupervisor != nil {
		e.bgSupervisor.ResetForcedContinuations(chatID)
	}

	slog.Debug("engine: starting submit", "chatID", chatID, "messageLen", len(userMessage))

	// Check for explicit skill mentions and expand if found.
	expansion := skills.ExpandSkillMentions(userMessage, opts.WorkingDir)
	var originalInput string
	if expansion != nil && expansion.WasExpanded {
		originalInput = expansion.Original
		userMessage = expansion.Expanded
	}
	if input.OriginalInput != "" {
		originalInput = input.OriginalInput
	}

	// Set up abort controller
	abortCtrl := opts.AbortController
	if abortCtrl == nil {
		abortCtrl = NewAbortController(chatID)
	}

	// Set up run ID
	runID := opts.RunID
	if runID == "" {
		runID = fmt.Sprintf("run-%d", time.Now().UnixNano())
	}

	// Register the run
	run := &ActiveRun{
		RunID:      runID,
		ChatID:     chatID,
		StartedAt:  time.Now(),
		Controller: abortCtrl,
	}
	GlobalRunRegistry.Register(run)
	defer GlobalRunRegistry.Unregister(runID)

	// Create merged context that respects both parent ctx and abort ctrl
	mergedCtx, mergedCancel := context.WithCancel(ctx)
	go func() {
		select {
		case <-abortCtrl.C().Done():
			mergedCancel()
		case <-ctx.Done():
		case <-mergedCtx.Done():
		}
	}()
	defer mergedCancel()

	userMsg := &message.AgentMessage{
		ID:            uuid.New().String(),
		Type:          string(MessageTypeUser),
		Role:          string(MessageTypeUser),
		Content:       userMessage,
		OriginalInput: originalInput,
		Timestamp:     time.Now(),
	}
	if opts != nil && opts.UserMessageID != "" {
		userMsg.ID = opts.UserMessageID
	}
	if len(input.Attachments) > 0 || userMessage != "" {
		userMsg.ContentBlocks = make([]message.ContentBlock, 0, len(input.Attachments)+1)
		for _, att := range input.Attachments {
			userMsg.ContentBlocks = append(userMsg.ContentBlocks, att.Block)
		}
		if userMessage != "" {
			userMsg.ContentBlocks = append(userMsg.ContentBlocks, message.ContentBlock{
				Type: string(message.ContentBlockTypeText),
				Text: userMessage,
			})
		}
	}

	// Add user message to conversation
	if err := e.appendMessage(chatID, userMsg); err != nil {
		return nil, fmt.Errorf("failed to add user message: %w", err)
	}

	// Create file history snapshot for this turn (skip for sub-agents)
	if !e.config.IsSubAgent {
		slog.Debug("filehistory: making snapshot", "chatID", chatID, "messageID", userMsg.ID)
		if e.makeFileHistorySnapshot(chatID, userMsg.ID, opts.WorkingDir) {
			defer e.finalizeFileHistorySnapshot(chatID, userMsg.ID)
		}
	}

	// Set abort cutoff
	abortCtrl.SetCutoff(userMsg.ID, userMsg.Timestamp)

	// Get current state for messages
	llmContextMessages, err := e.getConversationMsgs(chatID)
	if err != nil {
		return nil, fmt.Errorf("failed to read conversation messages: %w", err)
	}
	llmContextMessages = compact.BuildLLMContext(llmContextMessages)

	// Initialize turn tracking
	turnCount := 1
	allToolCalls := make([]*ToolCall, 0)
	var totalUsage *llm.Usage

	// Ensure session rules are merged before the first turn. Subsequent permission
	// checks use fresh snapshots so runtime mode changes can take effect.
	e.getOrCreatePermCtx(chatID)

	// Agent loop
	for {
		// Check abort before each turn
		if abortCtrl.IsAborted() {
			slog.Debug("engine: abort triggered before turn", "turn", turnCount, "chatID", chatID)
			return &AgentResponse{
				Messages:   []*message.AgentMessage{},
				Usage:      totalUsage,
				ToolCalls:  allToolCalls,
				StopReason: "aborted",
			}, nil
		}

		e.mu.RLock()
		cfg := e.config
		e.mu.RUnlock()

		// Drain any messages delivered to this agent (sub-agent mailbox or
		// root-run guidance) and inject them into this turn's context before
		// the LLM call. A nil hook or empty return is a no-op, so agents
		// without live guidance behave exactly as before.
		preTurnInjected := false
		if cfg.PreTurnHook != nil {
			if injected := cfg.PreTurnHook(ctx); len(injected) > 0 {
				if err := e.injectPreTurnMessages(chatID, injected, false); err != nil {
					return nil, err
				}
				preTurnInjected = true
			}
		}
		if opts.PreTurnHook != nil {
			if injected := opts.PreTurnHook(ctx); len(injected) > 0 {
				if err := e.injectPreTurnMessages(chatID, injected, true); err != nil {
					return nil, err
				}
				preTurnInjected = true
			}
		}
		if preTurnInjected {
			llmContextMessages, err = e.getConversationMsgs(chatID)
			if err != nil {
				return nil, fmt.Errorf("failed to read state after pre-turn injection: %w", err)
			}
			llmContextMessages = compact.BuildLLMContext(llmContextMessages)
		}

		// Resolve session-scoped model/client, falling back to global defaults
		sessionCtx := e.getOrCreateSessionCtx(chatID)
		spec, retryer, _ := e.resolveSessionLLM(sessionCtx)

		// Check max turns limit
		if cfg.MaxTurns > 0 && turnCount >= cfg.MaxTurns {
			slog.Debug("engine: max turns reached", "turn", turnCount, "maxTurns", cfg.MaxTurns, "chatID", chatID)
			return &AgentResponse{
				Messages:   []*message.AgentMessage{},
				Usage:      totalUsage,
				ToolCalls:  allToolCalls,
				StopReason: "max_turns",
			}, nil
		}

		// Build chat options
		ctxCfg := e.ctxMgr.GetConfig()

		// Resolve session-level AllowedTools and SessionPrompt
		e.sessionCtxMu.RLock()
		allowedTools := sessionCtx.AllowedTools
		exposedTools := append([]string(nil), sessionCtx.ExposedTools...)
		sessionPrompt := sessionCtx.SessionPrompt
		e.sessionCtxMu.RUnlock()
		if opts.OriginIM {
			allowedTools = filterIMUnattendedAllowedTools(allowedTools)
		}

		var toolDefs []llm.ToolDefinition
		if spec != nil && llm.ModelSupportsTools(spec) {
			toolDefs = e.ctxMgr.BuildToolDefinitions(mergedCtx, e.toolExec.registry, tools.DynamicScope{
				ChatID:       chatID,
				WorkingDir:   opts.WorkingDir,
				DataDir:      opts.DataDir,
				AllowedTools: allowedTools,
				ExposedTools: exposedTools,
				OriginIM:     opts.OriginIM,
			})
		}

		// Append the live skills listing (excludes user-disabled skills) so
		// toggling a skill takes effect without restarting the engine, then
		// merge the session prompt (working dir, write boundaries).
		systemPrompt := ctxCfg.SystemPrompt
		if skillsSection := buildSkillsSection(); skillsSection != "" {
			systemPrompt = systemPrompt + "\n\n" + skillsSection
		}
		if sessionPrompt != "" {
			systemPrompt = systemPrompt + "\n\n" + sessionPrompt
		}

		permCtxForWorkingContext := e.snapshotSessionPermCtx(chatID)
		workingContext := e.workingContext.Build(WorkingContextInput{
			ChatID:  chatID,
			DataDir: opts.DataDir,
			PermCtx: permCtxForWorkingContext,
		})
		var backgroundPromptMessage *message.AgentMessage
		if e.bgSupervisor != nil {
			backgroundPromptMessage = e.bgSupervisor.BuildPromptMessage(chatID)
		}
		budgetSystemPrompt := systemPrompt

		if workingContext.HasActivePlanModePrompt {
			GlobalPlanManager.IncrementTurnCount(chatID)
		}

		onCompactionStart := e.onCompactionStartCallback(opts, chatID)
		var toolUseBlocks []*llm.ToolUseBlock
		var contentBlocks []message.ContentBlock
		var streamUsage *llm.Usage
		var stopReason string
		var acceptedStreamOutputs []*StreamOutput
		outputRetryCount := 0
		outputRetryFloor := 0
		emptyResponseRetryCount := 0

		for {
			requestOutputForBudget := resolveDynamicRequestOutputTokenLimit(OutputBudgetInput{
				ConfiguredDefault:    ctxCfg.DefaultRequestOutputTokenLimit,
				Spec:                 spec,
				Policy:               cfg.OutputTokenPolicy,
				RetryFloor:           outputRetryFloor,
				Prompt:               userMessage,
				ToolsAvailable:       len(toolDefs) > 0,
				AllowTruncationRetry: true,
			})
			preproc, err := e.ctxMgr.PreprocessMessages(mergedCtx, PreprocessInput{
				ChatID:             chatID,
				Messages:           llmContextMessages,
				SystemPrompt:       budgetSystemPrompt,
				WorkingMessages:    workingContext.Messages,
				ExtraMessages:      singleAgentMessage(backgroundPromptMessage),
				Tools:              toolDefs,
				ModelSpec:          spec,
				DataDir:            opts.DataDir,
				RequestOutputLimit: requestOutputForBudget,
				OnCompactionStart:  onCompactionStart,
			})
			if err != nil {
				return nil, err
			}
			if preproc.CompactionResult != nil {
				slog.Info("engine: persisting compaction result",
					"originalTokens", preproc.CompactionResult.OriginalTokens,
					"compactedTokens", preproc.CompactionResult.CompactedTokens,
					"messagesRemoved", preproc.CompactionResult.MessagesRemoved,
					"strategy", preproc.CompactionResult.Strategy,
					"chatID", chatID)
				if err := e.persistCompactionResult(chatID, preproc.CompactionResult); err != nil {
					slog.Warn("engine: failed to persist compaction result", "error", err, "chatID", chatID)
				}
				llmContextMessages = preproc.Messages
			}

			// Build LLM messages
			llmMessages := e.ctxMgr.BuildLLMMessages(mergedCtx, chatID, preproc.Messages, spec, opts.DataDir)
			llmMessages = append(llmMessages, workingContext.Messages...)
			if backgroundPromptMessage != nil {
				llmMessages = append(llmMessages, e.ctxMgr.BuildLLMMessages(mergedCtx, chatID, []*message.AgentMessage{backgroundPromptMessage}, spec, opts.DataDir)...)
			}

			// Make LLM streaming call with retry
			slog.Debug("engine: making LLM call", "turn", turnCount, "chatID", chatID, "numMessages", len(llmMessages))
			estimatedPromptTokens := compact.EstimateLLMMessagesTokens(llmMessages, budgetSystemPrompt, toolDefs)
			requestOutputLimit := resolveDynamicRequestOutputTokenLimit(OutputBudgetInput{
				ConfiguredDefault:     ctxCfg.DefaultRequestOutputTokenLimit,
				Spec:                  spec,
				EstimatedPromptTokens: estimatedPromptTokens,
				Policy:                cfg.OutputTokenPolicy,
				RetryFloor:            outputRetryFloor,
				Prompt:                userMessage,
				ToolsAvailable:        len(toolDefs) > 0,
				AllowTruncationRetry:  true,
			})
			chatOpts := &llm.ChatOptions{
				Model:           spec.Name,
				MaxOutputTokens: requestOutputLimit,
				Temperature:     ctxCfg.Temperature,
				SystemPrompt:    systemPrompt,
				Tools:           toolDefs,
			}
			overflowRetryUsed := false
			forceCompactAfterOverflow := func(cause error) (llm.MessageStream, int, error) {
				if overflowRetryUsed || preproc.CompactionResult != nil {
					return nil, 0, fmt.Errorf("llm context overflow after compaction: %w", cause)
				}
				overflowRetryUsed = true

				forced, err := e.ctxMgr.PreprocessMessages(mergedCtx, PreprocessInput{
					ChatID:             chatID,
					Messages:           preproc.Messages,
					SystemPrompt:       budgetSystemPrompt,
					WorkingMessages:    workingContext.Messages,
					ExtraMessages:      singleAgentMessage(backgroundPromptMessage),
					Tools:              toolDefs,
					ModelSpec:          spec,
					DataDir:            opts.DataDir,
					RequestOutputLimit: requestOutputLimit,
					ForceCompact:       true,
					OnCompactionStart:  onCompactionStart,
				})
				if err != nil {
					return nil, 0, fmt.Errorf("force compact after context overflow: %w", err)
				}
				preproc = forced
				if preproc.CompactionResult != nil {
					if err := e.persistCompactionResult(chatID, preproc.CompactionResult); err != nil {
						return nil, 0, fmt.Errorf("persist overflow compaction: %w", err)
					}
					llmContextMessages = preproc.Messages
				}

				llmMessages = e.ctxMgr.BuildLLMMessages(mergedCtx, chatID, preproc.Messages, spec, opts.DataDir)
				llmMessages = append(llmMessages, workingContext.Messages...)
				if backgroundPromptMessage != nil {
					llmMessages = append(llmMessages, e.ctxMgr.BuildLLMMessages(mergedCtx, chatID, []*message.AgentMessage{backgroundPromptMessage}, spec, opts.DataDir)...)
				}
				nextEstimated := compact.EstimateLLMMessagesTokens(llmMessages, budgetSystemPrompt, toolDefs)
				nextStream, err := retryer.Chat(mergedCtx, llmMessages, chatOpts, nil)
				if err != nil {
					return nil, 0, fmt.Errorf("retry after context overflow compaction: %w", err)
				}
				return nextStream, nextEstimated, nil
			}

			// Build per-call retry options with an OnRetry callback that streams
			// retry status to the frontend, so the user sees live retry progress.
			retryOpts := retry.DefaultStreamRetryOptions()
			var hadRetry bool
			var lastRetryAttempt int
			var lastRetryError string
			retryOpts.OnRetry = func(attempt int, err error, delay time.Duration) bool {
				hadRetry = true
				lastRetryAttempt = attempt
				lastRetryError = err.Error()
				if opts.OutputCallback != nil {
					opts.OutputCallback(&StreamOutput{
						Type:         StreamOutputLLMRetry,
						RetryAttempt: attempt,
						RetryMax:     retryOpts.MaxRetries,
						RetryError:   err.Error(),
						RetryStatus:  "retrying",
						RetryDelayMs: int(delay.Milliseconds()),
					})
				}
				return true
			}
			stream, err := retryer.Chat(mergedCtx, llmMessages, chatOpts, &retryOpts)
			if err != nil {
				slog.Warn("engine: LLM call failed", "error", err, "turn", turnCount, "chatID", chatID)
				// If retries were exhausted during initial connection, notify frontend.
				var unretryable *retry.UnretryableError
				if errors.As(err, &unretryable) && hadRetry && opts.OutputCallback != nil {
					retryError := lastRetryError
					if retryError == "" {
						retryError = err.Error()
					}
					opts.OutputCallback(&StreamOutput{
						Type:         StreamOutputLLMRetry,
						RetryAttempt: lastRetryAttempt,
						RetryMax:     retryOpts.MaxRetries,
						RetryStatus:  "exhausted",
						RetryError:   retryError,
					})
				}
				if abortCtrl.IsAborted() {
					slog.Debug("engine: abort detected after LLM failure", "chatID", chatID)
					return &AgentResponse{
						Messages:   []*message.AgentMessage{},
						Usage:      totalUsage,
						ToolCalls:  allToolCalls,
						StopReason: "aborted",
					}, nil
				}
				if compact.IsContextOverflowError(err) {
					stream, estimatedPromptTokens, err = forceCompactAfterOverflow(err)
					if err != nil {
						return nil, err
					}
				} else {
					return nil, fmt.Errorf("llm chat failed: %w", err)
				}
			}

			// Collect content, thinking, and tool use blocks from streaming.
			// Buffer streamed output until we know this attempt was not cut off
			// mid tool-call; truncated attempts are retried and should not reach the UI.
			bufferAttemptOutput := len(toolDefs) > 0 && (looksLikeLargeGeneration(userMessage) || outputRetryFloor > 0)
			toolUseBlocks = make([]*llm.ToolUseBlock, 0)
			rawBlocks := make([]message.ContentBlock, 0)
			delayedStreamOutputs := make([]*StreamOutput, 0)
			delayRestOfAttempt := false
			emitOrDelay := func(output *StreamOutput) {
				if bufferAttemptOutput || delayRestOfAttempt || output.Type == StreamOutputToolCall {
					delayedStreamOutputs = append(delayedStreamOutputs, output)
					if output.Type == StreamOutputToolCall {
						delayRestOfAttempt = true
					}
					return
				}
				if opts.OutputCallback != nil {
					opts.OutputCallback(output)
				}
			}

			for {
				block, err := stream.Next(mergedCtx)
				if err != nil {
					if err == io.EOF {
						slog.Debug("engine: stream ended with EOF", "turn", turnCount, "chatID", chatID)
						// If a retried stream ended without content, still clear the
						// retry status since the stream reached a clean EOF.
						if hadRetry && opts.OutputCallback != nil {
							opts.OutputCallback(&StreamOutput{
								Type:        StreamOutputLLMRetry,
								RetryStatus: "recovered",
							})
							hadRetry = false
						}
						break
					}
					slog.Warn("engine: stream.Next error", "error", err, "turn", turnCount, "chatID", chatID)
					if abortCtrl.IsAborted() {
						slog.Debug("engine: abort detected during stream", "chatID", chatID)
						return &AgentResponse{
							Messages:   []*message.AgentMessage{},
							Usage:      totalUsage,
							ToolCalls:  allToolCalls,
							StopReason: "aborted",
						}, nil
					}
					if compact.IsContextOverflowError(err) && len(rawBlocks) == 0 && len(toolUseBlocks) == 0 {
						stream, estimatedPromptTokens, err = forceCompactAfterOverflow(err)
						if err != nil {
							return nil, err
						}
						continue
					}
					// If retries were exhausted, notify the frontend before failing.
					var unretryable *retry.UnretryableError
					if errors.As(err, &unretryable) && hadRetry && opts.OutputCallback != nil {
						retryError := lastRetryError
						if retryError == "" {
							retryError = err.Error()
						}
						opts.OutputCallback(&StreamOutput{
							Type:         StreamOutputLLMRetry,
							RetryAttempt: lastRetryAttempt,
							RetryMax:     retryOpts.MaxRetries,
							RetryStatus:  "exhausted",
							RetryError:   retryError,
						})
					}
					return nil, fmt.Errorf("llm stream failure: %w", err)
				}
				if abortCtrl.IsAborted() {
					slog.Debug("engine: abort detected after stream block", "chatID", chatID)
					return &AgentResponse{
						Messages:   []*message.AgentMessage{},
						Usage:      totalUsage,
						ToolCalls:  allToolCalls,
						StopReason: "aborted",
					}, nil
				}
				// A successful content block after a retry means the connection has
				// recovered. Clear the retry status before showing the new content.
				if hadRetry && opts.OutputCallback != nil {
					opts.OutputCallback(&StreamOutput{
						Type:        StreamOutputLLMRetry,
						RetryStatus: "recovered",
					})
					hadRetry = false
				}

				switch block := block.(type) {
				case *llm.TextBlock:
					output := &StreamOutput{Type: "text_delta", Content: block.Text}
					emitOrDelay(output)
					rawBlocks = append(rawBlocks, message.ContentBlock{
						Type: string(message.ContentBlockTypeText),
						Text: block.Text,
					})
				case *llm.ThinkingBlock:
					if block.Thinking != "" {
						output := &StreamOutput{Type: "thought", Content: block.Thinking}
						emitOrDelay(output)
						rawBlocks = append(rawBlocks, message.ContentBlock{
							Type:     string(message.ContentBlockTypeThinking),
							Thinking: block.Thinking,
						})
					}
				case *llm.ToolUseBlock:
					toolUseBlocks = append(toolUseBlocks, block)
					output := &StreamOutput{
						Type:     "tool_call",
						ID:       block.ID,
						ToolName: block.ToolName,
						ToolArgs: block.Input,
					}
					emitOrDelay(output)
					rawBlocks = append(rawBlocks, message.ContentBlock{
						Type: string(message.ContentBlockTypeToolCall),
						ToolCall: &message.ToolCallBlockData{
							ID:    block.ID,
							Name:  block.ToolName,
							Input: block.Input,
						},
					})
				}
			}
			if abortCtrl.IsAborted() {
				slog.Debug("engine: abort detected after stream", "chatID", chatID)
				return &AgentResponse{
					Messages:   []*message.AgentMessage{},
					Usage:      totalUsage,
					ToolCalls:  allToolCalls,
					StopReason: "aborted",
				}, nil
			}

			// Track usage
			streamUsage = cloneLLMUsage(stream.Usage())
			if streamUsage != nil {
				e.ctxMgr.RecordUsage(spec.Name, estimatedPromptTokens, streamUsage)
				// Anchor the next budget estimate to this call's real prompt size.
				// preproc.Messages is the set actually sent (post-compaction on the
				// overflow-retry path, since preproc is reassigned there).
				e.ctxMgr.RecordCallAnchor(chatID, opts.DataDir, preproc.Messages, streamUsage)
				if totalUsage == nil {
					totalUsage = &llm.Usage{}
				}
				totalUsage.InputTokens += streamUsage.InputTokens
				totalUsage.OutputTokens += streamUsage.OutputTokens
				totalUsage.CacheReadTokens += streamUsage.CacheReadTokens
				totalUsage.CacheCreateTokens += streamUsage.CacheCreateTokens
			}

			stopReason = string(stream.Stop())

			// Consolidate adjacent fragments
			contentBlocks = consolidateContentBlocks(rawBlocks)

			if !hasVisibleAssistantContent(contentBlocks) && len(toolUseBlocks) == 0 {
				if isTransientEmptyLLMResponse(stopReason, streamUsage) && emptyResponseRetryCount < MaxTransientEmptyResponseRetries {
					emptyResponseRetryCount++
					slog.Warn("engine: retrying transient empty LLM response",
						"chatID", chatID,
						"turn", turnCount,
						"retry", emptyResponseRetryCount,
						"stopReason", stopReason)
					continue
				}
				return nil, emptyLLMResponseError(stopReason, streamUsage, emptyResponseRetryCount)
			}

			toolCallTruncated := isToolCallOutputTruncated(stopReason, toolUseBlocks, chatOpts.MaxOutputTokens, streamUsage, toolDefs)
			nextBudget := nextTruncatedToolCallRetryBudget(toolCallTruncated, chatOpts.MaxOutputTokens, spec, estimatedPromptTokens, cfg.OutputTokenPolicy, outputRetryCount)
			if nextBudget > chatOpts.MaxOutputTokens {
				outputRetryCount++
				outputRetryFloor = nextBudget
				slog.Info("engine: retrying truncated tool call with larger output budget",
					"chatID", chatID,
					"turn", turnCount,
					"previousBudget", chatOpts.MaxOutputTokens,
					"nextBudget", nextBudget,
					"retry", outputRetryCount)
				continue
			}
			if toolCallTruncated {
				return nil, fmt.Errorf("model output was truncated while generating a tool call (output budget %d, model limit %d). Increase the output token policy or split the request into smaller chunks", chatOpts.MaxOutputTokens, modelOutputTokenLimit(spec))
			}
			acceptedStreamOutputs = delayedStreamOutputs
			break
		}

		if opts.OutputCallback != nil {
			for _, output := range acceptedStreamOutputs {
				if output != nil {
					opts.OutputCallback(output)
				}
			}
		}

		// Create assistant message
		assistantMsg := &message.AgentMessage{
			ID:            uuid.New().String(),
			Type:          string(MessageTypeAssistant),
			Role:          string(MessageTypeAssistant),
			Timestamp:     time.Now(),
			ContentBlocks: contentBlocks,
			Usage:         tokenUsageFromLLM(streamUsage),
		}

		if len(toolUseBlocks) > 0 {
			assistantMsg.ToolUseBlocks = make([]message.ToolUseBlockData, len(toolUseBlocks))
			for i, b := range toolUseBlocks {
				assistantMsg.ToolUseBlocks[i] = message.ToolUseBlockData{
					ID:    b.ID,
					Name:  b.ToolName,
					Input: b.Input,
				}
			}
		}

		// Add assistant message to conversation
		if err := e.appendMessage(chatID, assistantMsg); err != nil {
			return nil, fmt.Errorf("failed to add assistant message: %w", err)
		}

		// If no tool calls, we're done
		if len(toolUseBlocks) == 0 {
			if opts.PreTurnHook != nil {
				if injected := opts.PreTurnHook(ctx); len(injected) > 0 {
					if err := e.injectPreTurnMessages(chatID, injected, true); err != nil {
						return nil, err
					}
					llmContextMessages, err = e.getConversationMsgs(chatID)
					if err != nil {
						return nil, fmt.Errorf("failed to read state after final guidance injection: %w", err)
					}
					llmContextMessages = compact.BuildLLMContext(llmContextMessages)
					turnCount++
					continue
				}
			}
			if e.bgSupervisor != nil && !e.config.IsSubAgent && e.bgSupervisor.ShouldForceContinue(chatID) {
				if cont := e.bgSupervisor.BuildContinuationMessage(chatID); cont != nil {
					if err := e.appendMessage(chatID, cont); err != nil {
						return nil, fmt.Errorf("failed to append continuation message: %w", err)
					}
					slog.Debug("engine: forcing continuation, background commands pending", "turn", turnCount, "chatID", chatID)
					turnCount++
					llmContextMessages, err = e.getConversationMsgs(chatID)
					if err != nil {
						return nil, fmt.Errorf("failed to read state for forced continuation: %w", err)
					}
					llmContextMessages = compact.BuildLLMContext(llmContextMessages)
					continue
				}
			}
			slog.Debug("engine: no tool calls, returning response", "turn", turnCount, "chatID", chatID, "stopReason", stopReason)
			return &AgentResponse{
				Messages:   []*message.AgentMessage{assistantMsg},
				Usage:      totalUsage,
				ToolCalls:  allToolCalls,
				StopReason: stopReason,
			}, nil
		}

		// Execute tools
		slog.Debug("engine: executing tools", "count", len(toolUseBlocks), "chatID", chatID)
		permSnapshot := e.snapshotSessionPermCtx(chatID)
		var pendingBackgroundIDs []string
		if e.bgSupervisor != nil {
			pendingBackgroundIDs = pendingBackgroundCommandIDs(e.bgSupervisor.Pending(chatID))
		}
		execResult, err := e.toolExec.ExecuteTools(mergedCtx, toolUseBlocks, chatID, &ToolExecutorConfig{
			WorkingDir:                opts.WorkingDir,
			DataDir:                   opts.DataDir,
			ExposedTools:              exposedTools,
			MessageID:                 userMsg.ID,
			AssistantMessageID:        assistantMsg.ID,
			Timeout:                   e.config.ToolExecutionTimeout,
			PermCtx:                   permSnapshot,
			PendingBackgroundCommands: pendingBackgroundIDs,
			IsSubAgent:                e.config.IsSubAgent,
			OriginIM:                  opts.OriginIM,
			SidechainRecorder:         e.config.SidechainRecorder,
			RootChatID:                e.config.RootChatID,
			SessionModelRef:           sessionModelRef(spec),
			Reviewer:                  e.resolveSessionReviewer(sessionCtx, spec),
		}, opts.OutputCallback)
		if err != nil {
			if abortCtrl.IsAborted() || mergedCtx.Err() != nil {
				slog.Debug("engine: abort detected during tool execution", "chatID", chatID)
				return &AgentResponse{
					Messages:   []*message.AgentMessage{},
					Usage:      totalUsage,
					ToolCalls:  allToolCalls,
					StopReason: "aborted",
				}, nil
			}
			slog.Warn("engine: tool execution failed", "error", err, "chatID", chatID)
			return nil, fmt.Errorf("tool execution failed: %w", err)
		}
		if abortCtrl.IsAborted() {
			slog.Debug("engine: abort detected after tool execution", "chatID", chatID)
			return &AgentResponse{
				Messages:   []*message.AgentMessage{},
				Usage:      totalUsage,
				ToolCalls:  allToolCalls,
				StopReason: "aborted",
			}, nil
		}
		slog.Debug("engine: tools executed", "count", len(execResult.ToolCalls), "chatID", chatID)
		allToolCalls = append(allToolCalls, execResult.ToolCalls...)
		if e.bgSupervisor != nil {
			for _, block := range toolUseBlocks {
				e.bgSupervisor.ObserveToolCall(chatID, block.ToolName, block.Input)
			}
			for _, tc := range execResult.ToolCalls {
				e.bgSupervisor.ObserveToolResult(chatID, tc.ToolName, tc)
			}
		}

		// Detect a deterministic agent-final signal. A tool (e.g. the sub-agent
		// submit_result tool) can set ToolResult.Metadata[agent_final]=true to end
		// the loop after its result has been recorded, rather than relying on the
		// model to voluntarily stop emitting tool calls.
		finalReached := false
		for _, tc := range execResult.ToolCalls {
			if tc.Result != nil && tc.Result.Metadata[MetadataKeyAgentFinal] == true {
				finalReached = true
				break
			}
		}

		// Persist interactive stream content blocks (plan_enter, plan_approval_request, ask_user)
		// to the assistant message so they survive chat reload.
		if len(execResult.StreamContentBlocks) > 0 {
			assistantMsg.ContentBlocks = mergeContentBlocks(assistantMsg.ContentBlocks, execResult.StreamContentBlocks)
			if !e.isSidechain() {
				if err := e.store.SetState(func(s *state.AppState) *state.AppState {
					updated := s.Copy()
					msgs := updated.Chats[chatID].Messages
					for i := len(msgs) - 1; i >= 0; i-- {
						if msgs[i].ID == assistantMsg.ID {
							merged := *assistantMsg
							merged.ContentBlocks = mergeContentBlocks(msgs[i].ContentBlocks, execResult.StreamContentBlocks)
							msgs[i] = &merged
							break
						}
					}
					updated.Chats[chatID].UpdatedAt = time.Now()
					updated.LastModified = time.Now()
					return updated
				}); err != nil {
					slog.Warn("engine: failed to update assistant message with stream content blocks", "error", err)
				}
				if persister, ok := e.store.(state.MessagePersistence); ok && !e.config.IsSubAgent {
					persistedMsg := assistantMsg
					if msgs, err := persister.GetMessages(chatID); err == nil {
						for i := len(msgs) - 1; i >= 0; i-- {
							if msgs[i] == nil || msgs[i].ID != assistantMsg.ID {
								continue
							}
							copied := *assistantMsg
							copied.ContentBlocks = mergeContentBlocks(msgs[i].ContentBlocks, execResult.StreamContentBlocks)
							persistedMsg = &copied
							break
						}
					}
					if err := persister.UpdateMessage(chatID, assistantMsg.ID, persistedMsg); err != nil {
						slog.Warn("engine: failed to persist stream content blocks", "error", err)
					}
				}
			}
		}

		// Postprocess tool results (apply guards)
		for _, toolMsg := range execResult.ToolMessages {
			e.ctxMgr.PostprocessToolResult(toolMsg, spec)
		}

		// Apply context modifier if present
		if execResult.ContextModifier != nil {
			e.ApplyContextModifier(chatID, execResult.ContextModifier)
		}

		// Handle plan mode changes
		if execResult.PlanModeChange != nil {
			pmc := execResult.PlanModeChange
			switch pmc.Action {
			case "enter":
				slog.Info("engine: PlanStart", "chatID", chatID, "planFilePath", pmc.FilePath)
				e.SaveContextConfig(chatID)
				e.setSessionPlanModeState(chatID, pmc.FilePath)
				if opts.OutputCallback != nil {
					opts.OutputCallback(&StreamOutput{
						Type:         StreamOutputPlanEnter,
						PlanFilePath: pmc.FilePath,
						Content:      "PlanStart",
					})
				}
			case "exit":
				slog.Info("engine: PlanSubmit", "chatID", chatID)
				e.RestoreContextConfig(chatID)
				e.setSessionPlanModeState(chatID, "")
				if pmc.FilePath != "" {
					e.approveSessionPlanWorkingState(chatID, pmc.FilePath)
				}
				if opts.OutputCallback != nil {
					opts.OutputCallback(&StreamOutput{
						Type:    StreamOutputPlanExit,
						Content: "PlanSubmit",
					})
				}
			}
		}

		// Apply plan mode session state from PlanStart tool
		for _, tc := range execResult.ToolCalls {
			if tc.ToolName == "PlanStart" {
				planState := GlobalPlanManager.GetPlanState(chatID)
				if planState != nil && planState.IsActive {
					e.SaveContextConfig(chatID)
					e.setSessionPlanModeState(chatID, planState.PlanFilePath)
				}
			}
		}

		// Prepend injected messages
		if len(execResult.InjectedMessages) > 0 {
			if e.isSidechain() {
				e.config.SidechainRecorder.RecordBatch(execResult.InjectedMessages)
			} else {
				if err := e.store.SetState(func(s *state.AppState) *state.AppState {
					updated := s.Copy()
					updated.Chats[chatID].Messages = append(execResult.InjectedMessages, updated.Chats[chatID].Messages...)
					updated.Chats[chatID].UpdatedAt = time.Now()
					updated.LastModified = time.Now()
					return updated
				}); err != nil {
					return nil, fmt.Errorf("failed to update in-memory state: %w", err)
				}

				if persister, ok := e.store.(state.MessagePersistence); ok && !e.config.IsSubAgent {
					if err := persister.AppendMessages(chatID, execResult.InjectedMessages); err != nil {
						return nil, fmt.Errorf("failed to persist injected messages: %w", err)
					}
				}
			}
		}

		// If a tool signaled agent-final, stop now — the tool result and any
		// injected messages have already been persisted above.
		if finalReached {
			slog.Debug("engine: agent-final signal received, stopping loop", "turn", turnCount, "chatID", chatID)
			return &AgentResponse{
				Messages:   []*message.AgentMessage{assistantMsg},
				Usage:      totalUsage,
				ToolCalls:  allToolCalls,
				StopReason: "submit_result",
			}, nil
		}

		turnCount++

		// Refresh state for next iteration
		llmContextMessages, err = e.getConversationMsgs(chatID)
		if err != nil {
			return nil, fmt.Errorf("failed to read state for next turn: %w", err)
		}
		llmContextMessages = compact.BuildLLMContext(llmContextMessages)
	}
}

func (e *Engine) injectPreTurnMessages(chatID string, injected []*message.AgentMessage, appendToEnd bool) error {
	if len(injected) == 0 {
		return nil
	}
	if e.isSidechain() {
		e.config.SidechainRecorder.RecordBatch(injected)
		return nil
	}
	if err := e.store.SetState(func(s *state.AppState) *state.AppState {
		updated := s.Copy()
		chat := updated.Chats[chatID]
		if chat == nil {
			return updated
		}
		if appendToEnd {
			chat.Messages = append(chat.Messages, injected...)
		} else {
			chat.Messages = append(injected, chat.Messages...)
		}
		chat.UpdatedAt = time.Now()
		updated.LastModified = time.Now()
		return updated
	}); err != nil {
		return fmt.Errorf("failed to inject pre-turn messages: %w", err)
	}
	if persister, ok := e.store.(state.MessagePersistence); ok && !e.config.IsSubAgent {
		if err := persister.AppendMessages(chatID, injected); err != nil {
			return fmt.Errorf("failed to persist pre-turn messages: %w", err)
		}
	}
	return nil
}

// consolidateContentBlocks merges adjacent fragments of the same type
func consolidateContentBlocks(rawBlocks []message.ContentBlock) []message.ContentBlock {
	if len(rawBlocks) == 0 {
		return nil
	}

	contentBlocks := make([]message.ContentBlock, 0, len(rawBlocks))
	for i := 0; i < len(rawBlocks); i++ {
		blk := rawBlocks[i]
		if len(contentBlocks) > 0 {
			prev := &contentBlocks[len(contentBlocks)-1]
			if blk.Type == prev.Type {
				switch blk.Type {
				case string(message.ContentBlockTypeText):
					prev.Text += blk.Text
					continue
				case string(message.ContentBlockTypeThinking):
					prev.Thinking += blk.Thinking
					continue
				}
			}
		}
		contentBlocks = append(contentBlocks, blk)
	}
	return contentBlocks
}

func mergeContentBlocks(existing, incoming []message.ContentBlock) []message.ContentBlock {
	if len(incoming) == 0 {
		return existing
	}
	merged := append([]message.ContentBlock{}, existing...)
	seen := make(map[string]struct{}, len(existing))
	for _, block := range existing {
		if key := contentBlockDedupeKey(block); key != "" {
			seen[key] = struct{}{}
		}
	}
	for _, block := range incoming {
		if key := contentBlockDedupeKey(block); key != "" {
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
		}
		merged = append(merged, block)
	}
	return merged
}

func contentBlockDedupeKey(block message.ContentBlock) string {
	switch block.Type {
	case string(message.ContentBlockTypePlanEnter):
		if block.PlanFilePath != "" {
			return block.Type + ":" + block.PlanFilePath
		}
	case string(message.ContentBlockTypePlanApproval):
		if block.PlanApprovalID != "" {
			return block.Type + ":" + block.PlanApprovalID
		}
		if block.PlanFilePath != "" {
			return block.Type + ":" + block.PlanFilePath
		}
	case string(message.ContentBlockTypeAskUser):
		if block.QuestionID != "" {
			return block.Type + ":" + block.QuestionID
		}
	case string(message.ContentBlockTypeToolCall):
		if block.ToolCall != nil && block.ToolCall.ID != "" {
			return block.Type + ":" + block.ToolCall.ID
		}
	}
	return ""
}

func hasVisibleAssistantContent(blocks []message.ContentBlock) bool {
	for _, block := range blocks {
		switch block.Type {
		case string(message.ContentBlockTypeText):
			if strings.TrimSpace(block.Text) != "" {
				return true
			}
		case string(message.ContentBlockTypeToolCall), string(message.ContentBlockTypePlanEnter), string(message.ContentBlockTypePlanApproval), string(message.ContentBlockTypeAskUser):
			return true
		}
	}
	return false
}

func isTransientEmptyLLMResponse(stopReason string, usage *llm.Usage) bool {
	if usageInputTokens(usage) != 0 || usageOutputTokens(usage) != 0 {
		return false
	}
	return stopReason == "" || stopReason == "other"
}

func emptyLLMResponseError(stopReason string, usage *llm.Usage, retries int) error {
	return fmt.Errorf("模型服务返回了空响应，Karsa 无法继续本轮对话。请重试这条消息。(stop_reason=%s, input_tokens=%d, output_tokens=%d, retries=%d)",
		stopReason,
		usageInputTokens(usage),
		usageOutputTokens(usage),
		retries)
}

func (e *Engine) onCompactionStartCallback(opts *SubmitOptions, chatID string) func(*CompactionStartInfo) {
	if opts == nil || opts.OutputCallback == nil {
		return nil
	}
	return func(info *CompactionStartInfo) {
		if info == nil {
			return
		}
		opts.OutputCallback(&StreamOutput{
			Type: StreamOutputContextCompaction,
			ID:   uuid.New().String(),
		})
		slog.Debug("engine: context compaction started",
			"chatID", chatID,
			"route", info.Route,
			"estimatedTokens", info.EstimatedTokens,
			"calibratedTokens", info.CalibratedTokens,
			"triggerTokens", info.TriggerTokens,
			"targetTokens", info.TargetTokens,
			"reason", info.Reason,
			"forceCompact", info.ForceCompact)
	}
}

// getConversationMessages returns the messages for a given chat
func getConversationMessages(s *state.AppState, chatID string) []*message.AgentMessage {
	if chat, ok := s.Chats[chatID]; ok {
		return chat.Messages
	}
	return nil
}

// isSidechain returns true if this engine is a sub-agent using sidechain recording.
func (e *Engine) isSidechain() bool {
	return e.config.IsSubAgent && e.config.SidechainRecorder != nil
}

// appendMessage adds a message to the conversation. For sub-agents, it records
// to the sidechain recorder (zero pollution). For main sessions, it updates the
// state store and persists to disk.
func (e *Engine) appendMessage(chatID string, msg *message.AgentMessage) error {
	if e.isSidechain() {
		e.config.SidechainRecorder.Record(msg)
		return nil
	}
	if err := e.store.SetState(func(s *state.AppState) *state.AppState {
		updated := s.Copy()
		if updated.Chats[chatID] == nil {
			updated.Chats[chatID] = &state.Chat{
				ID:        chatID,
				Messages:  make([]*message.AgentMessage, 0),
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			}
		}
		updated.Chats[chatID].Messages = append(updated.Chats[chatID].Messages, msg)
		updated.Chats[chatID].UpdatedAt = time.Now()
		updated.LastModified = time.Now()
		return updated
	}); err != nil {
		return fmt.Errorf("failed to update in-memory state: %w", err)
	}
	if persister, ok := e.store.(state.MessagePersistence); ok {
		if err := persister.AppendMessages(chatID, []*message.AgentMessage{msg}); err != nil {
			return fmt.Errorf("failed to persist message: %w", err)
		}
	}
	return nil
}

// getConversationMsgs returns the current conversation messages for LLM context.
// For sub-agents, it reads from the sidechain recorder. For main sessions, it
// reads from the state store.
func (e *Engine) getConversationMsgs(chatID string) ([]*message.AgentMessage, error) {
	if e.isSidechain() {
		return e.config.SidechainRecorder.Messages(), nil
	}
	stateSnapshot, err := e.store.GetState()
	if err != nil {
		return nil, fmt.Errorf("failed to read state: %w", err)
	}
	return getConversationMessages(stateSnapshot, chatID), nil
}

// Compact triggers a manual compaction of the conversation history.
func (e *Engine) Compact(ctx context.Context) (*compact.CompactionResult, error) {
	return e.CompactForChat(ctx, "")
}

// CompactForChat triggers compaction for a specific chat.
func (e *Engine) CompactForChat(ctx context.Context, chatID string) (*compact.CompactionResult, error) {
	e.mu.RLock()
	cfg := e.config.CompactConfig
	e.mu.RUnlock()

	// Resolve session-scoped compact service, falling back to global default
	sessionCtx := e.getOrCreateSessionCtx(chatID)
	_, _, compactSvc := e.resolveSessionLLM(sessionCtx)

	if compactSvc == nil {
		return nil, fmt.Errorf("compaction is not enabled")
	}

	// Resolve session-scoped model spec for context window calculation
	spec := sessionCtx.ModelSpec
	if spec == nil {
		spec = e.modelSwitch.GetModelSpec()
	}

	appState, err := e.store.GetState()
	if err != nil {
		return nil, fmt.Errorf("failed to get state: %w", err)
	}

	var messages []*message.AgentMessage
	if e.isSidechain() {
		messages = e.config.SidechainRecorder.Messages()
	} else if chat, ok := appState.Chats[chatID]; ok && chatID != "" {
		messages = chat.Messages
	} else {
		messages = appState.Messages
	}

	if len(messages) == 0 {
		return nil, fmt.Errorf("no messages to compact")
	}
	messages = compact.BuildLLMContext(messages)

	ctxWindow := compact.ResolveContextWindow(
		cfg.ContextWindow,
		spec.ContextWindow,
		compact.DefaultContextWindowSize,
	)
	budgetCfg := compact.NormalizeBudgetConfig(compact.BudgetConfig{
		ContextWindow:          ctxWindow.Tokens,
		OutputTokenReservation: resolveOutputTokenReservation(cfg.OutputTokenReservation, e.config.DefaultRequestOutputTokenLimit, spec),
		TriggerRatio:           cfg.TriggerRatio,
		TargetRatio:            cfg.TargetRatio,
		PreserveRecentTurns:    cfg.PreserveRecentTurns,
		Auto:                   cfg.Auto,
	})
	result, err := compactSvc.CompactToBudget(ctx, messages, budgetCfg)
	if err != nil {
		return nil, err
	}

	if err := e.persistCompactionResult(chatID, result); err != nil {
		return nil, fmt.Errorf("failed to persist compaction: %w", err)
	}

	return result, nil
}

// persistCompactionResult persists the compaction result to the store.
func (e *Engine) persistCompactionResult(chatID string, result *compact.CompactionResult) error {
	if result == nil || !result.Applied() {
		return nil
	}

	if e.isSidechain() {
		merged := compact.MergeCompactionState(e.config.SidechainRecorder.Messages(), result.CompactedMessages)
		e.config.SidechainRecorder.ReplaceMessages(merged)
		return nil
	}

	var messagesToPersist []*message.AgentMessage
	if err := e.store.SetState(func(s *state.AppState) *state.AppState {
		updated := s.Copy()
		if chatID != "" && updated.Chats[chatID] != nil {
			messagesToPersist = compact.MergeCompactionState(updated.Chats[chatID].Messages, result.CompactedMessages)
			updated.Chats[chatID].Messages = messagesToPersist
			updated.Chats[chatID].UpdatedAt = time.Now()
		} else {
			messagesToPersist = compact.MergeCompactionState(updated.Messages, result.CompactedMessages)
			updated.Messages = messagesToPersist
		}
		updated.LastModified = time.Now()
		return updated
	}); err != nil {
		return fmt.Errorf("failed to update in-memory state: %w", err)
	}

	if persister, ok := e.store.(state.MessagePersistence); ok {
		if len(messagesToPersist) == 0 {
			messagesToPersist = result.CompactedMessages
		}
		if err := persister.ReplaceMessages(chatID, messagesToPersist); err != nil {
			return fmt.Errorf("failed to persist compaction result: %w", err)
		}
	}

	return nil
}

// GetModel returns the current model
func (e *Engine) GetModel() string {
	return e.modelSwitch.GetModel()
}

// SetModelSpec sets the model spec for capability lookups.
func (e *Engine) SetModelSpec(spec *llm.ModelSpec) {
	e.mu.Lock()
	defer e.mu.Unlock()

	// Update context manager spec
	e.ctxMgr.mu.Lock()
	e.ctxMgr.spec = spec
	e.ctxMgr.mu.Unlock()

	// Also update model switcher
	e.modelSwitch.mu.Lock()
	e.modelSwitch.spec = spec
	e.modelSwitch.mu.Unlock()
}

// SwitchModel switches the active model at runtime.
func (e *Engine) SwitchModel(modelID string, spec *llm.ModelSpec) {
	e.modelSwitch.SwitchModel(modelID, spec)
	e.mu.Lock()
	e.ctxMgr.UpdateConfig(&ContextManagerConfig{
		Model:                          modelID,
		MaxContextTokens:               e.config.MaxContextTokens,
		DefaultRequestOutputTokenLimit: e.config.DefaultRequestOutputTokenLimit,
		Temperature:                    e.config.Temperature,
		SystemPrompt:                   e.config.SystemPrompt,
		AllowedTools:                   e.config.AllowedTools,
		CompactConfig:                  e.config.CompactConfig,
	})
	e.mu.Unlock()
}

// SwitchClient replaces the LLM client and model spec at runtime.
func (e *Engine) SwitchClient(client llm.Client, spec *llm.ModelSpec) {
	e.modelSwitch.SwitchClient(client, spec)

	e.mu.Lock()
	e.config.Model = spec.Name
	if spec.ContextWindow > 0 {
		e.config.MaxContextTokens = spec.ContextWindow
	}
	e.ctxMgr.UpdateConfig(&ContextManagerConfig{
		Model:                          spec.Name,
		MaxContextTokens:               e.config.MaxContextTokens,
		DefaultRequestOutputTokenLimit: e.config.DefaultRequestOutputTokenLimit,
		Temperature:                    e.config.Temperature,
		SystemPrompt:                   e.config.SystemPrompt,
		AllowedTools:                   e.config.AllowedTools,
		CompactConfig:                  e.config.CompactConfig,
	})
	e.ctxMgr.mu.Lock()
	e.ctxMgr.spec = spec
	if e.config.CompactConfig != nil && e.config.CompactConfig.Enabled {
		e.ctxMgr.compactSvc = compact.NewLLMCompactService(client, spec.Name)
	}
	e.ctxMgr.mu.Unlock()
	e.mu.Unlock()

	e.syncApprovalReviewer()
}

// AddSessionAllowRule adds a session-scoped allow rule for a tool in the given session.
func (e *Engine) AddSessionAllowRule(chatID string, toolName string, ruleContent string) {
	e.sessionPermMu.Lock()
	defer e.sessionPermMu.Unlock()

	permCtx := e.getOrCreatePermCtxLocked(chatID)
	if permCtx == nil {
		return
	}
	if permCtx.AlwaysAllowRules == nil {
		permCtx.AlwaysAllowRules = make(map[string][]types.PermissionRule)
	}
	permCtx.AlwaysAllowRules[toolName] = append(permCtx.AlwaysAllowRules[toolName], types.PermissionRule{
		Source:       types.RuleSourceSession,
		RuleBehavior: types.PermissionBehaviorAllow,
		RuleValue: types.PermissionRuleValue{
			ToolName:    toolName,
			RuleContent: ruleContent,
		},
	})
}

// snapshotSessionPermCtx returns a cloned session permission context.
// Runtime permission profile changes are written under sessionPermMu; each tool
// execution batch takes a fresh clone so the next permission check observes the
// latest profile without sharing mutable state with the executor.
func (e *Engine) snapshotSessionPermCtx(chatID string) *types.ToolPermissionContext {
	e.sessionPermMu.RLock()
	permCtx := e.sessionPermCtxs[chatID]
	if permCtx != nil {
		cloned := permCtx.Clone()
		e.sessionPermMu.RUnlock()
		return cloned
	}
	e.sessionPermMu.RUnlock()

	e.sessionPermMu.Lock()
	defer e.sessionPermMu.Unlock()

	permCtx = e.getOrCreatePermCtxLocked(chatID)
	if permCtx == nil {
		return nil
	}
	return permCtx.Clone()
}

// SaveContextConfig saves the current context manager config for a specific session (for plan mode).
func (e *Engine) SaveContextConfig(chatID string) {
	ctx := e.getOrCreateSessionCtx(chatID)
	e.sessionCtxMu.Lock()
	ctx.SavePrePlanConfig(e.ctxMgr.GetConfig())
	e.sessionCtxMu.Unlock()
}

// RestoreContextConfig restores the context manager config from before plan mode for a specific session.
func (e *Engine) RestoreContextConfig(chatID string) {
	ctx := e.getOrCreateSessionCtx(chatID)
	e.sessionCtxMu.Lock()
	if cfg := ctx.RestorePrePlanConfig(); cfg != nil {
		e.ctxMgr.UpdateConfig(cfg)
	}
	e.sessionCtxMu.Unlock()
}

// UpdateSessionPermissionProfile updates the permission profile for a chat session.
func (e *Engine) UpdateSessionPermissionProfile(chatID string, profileValue string) {
	e.sessionPermMu.Lock()
	defer e.sessionPermMu.Unlock()
	permCtx := e.getOrCreatePermCtxLocked(chatID)
	if permCtx == nil {
		return
	}
	profile := types.PermissionProfile(profileValue)
	permCtx.Profile = profile
}

// UpdateSessionPlanFilePath sets the PlanFilePath on a session's permCtx and
// grants temporary workspace access to the plan file's parent directory.
func (e *Engine) UpdateSessionPlanFilePath(chatID string, planFilePath string) {
	e.setSessionPlanModeState(chatID, planFilePath)
}

func (e *Engine) setSessionPlanModeState(chatID string, planFilePath string) {
	e.sessionPermMu.Lock()
	defer e.sessionPermMu.Unlock()
	permCtx := e.getOrCreatePermCtxLocked(chatID)
	if permCtx == nil {
		return
	}

	// Remove previous plan write dir from workspace roots.
	if permCtx.PlanFilePath != "" {
		prevPlanDir := filepath.Dir(permCtx.PlanFilePath)
		filtered := make([]types.PermissionScopeRoot, 0, len(permCtx.Scope.WorkspaceRoots))
		for _, root := range permCtx.Scope.WorkspaceRoots {
			if root.Path != prevPlanDir {
				filtered = append(filtered, root)
			}
		}
		permCtx.Scope.WorkspaceRoots = filtered
	}

	permCtx.PlanFilePath = planFilePath
	permCtx.PlanModeActive = planFilePath != ""

	// Add the new plan file's parent directory to workspace roots.
	if planFilePath != "" {
		planDir := filepath.Dir(planFilePath)
		permCtx.Scope.WorkspaceRoots = appendScopeRoot(permCtx.Scope.WorkspaceRoots, planDir, types.PermissionScopeWorkspace, types.RuleSourceSession)
	}
	e.saveSessionPlanWorkingState(chatID, planFilePath, planFilePath != "", false)
}

func (e *Engine) saveSessionPlanWorkingState(chatID, planFilePath string, active, approved bool) {
	if chatID == "" || e.isSidechain() {
		return
	}
	dataDir := resolveWorkingDataDir(e.store, "")
	if dataDir == "" {
		return
	}
	now := time.Now().UnixMilli()
	plan := &sessions.PlanWorkingState{
		PlanFilePath: planFilePath,
		Active:       active,
		Approved:     approved,
	}
	if active {
		plan.EnteredAt = now
	}
	if approved {
		plan.ApprovedAt = now
	}
	if planFilePath == "" && !active && !approved {
		plan = nil
	}
	if err := sessions.SaveSessionPlan(dataDir, chatID, plan); err != nil {
		slog.Warn("engine: failed to save plan working state", "error", err, "chatID", chatID)
	}
}

func (e *Engine) approveSessionPlanWorkingState(chatID, planFilePath string) {
	if planFilePath == "" {
		return
	}
	e.saveSessionPlanWorkingState(chatID, planFilePath, false, true)
}

func (e *Engine) ApproveSessionPlan(chatID, planFilePath string) {
	e.approveSessionPlanWorkingState(chatID, planFilePath)
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// ApplyContextModifier applies a context modifier for a specific session.
// AllowedTools are stored on the session's SessionContext instead of the global config.
func (e *Engine) ApplyContextModifier(chatID string, mod tools.ContextModifier) {
	if mod == nil {
		return
	}
	// Model changes from tool results (skills) — apply to session context
	if model := mod.GetModel(); model != "" {
		ctx := e.getOrCreateSessionCtx(chatID)
		e.sessionCtxMu.Lock()
		ctx.ModelName = model
		e.sessionCtxMu.Unlock()
	}
	// AllowedTools changes from tool results (plan mode, skills) — store per-session
	if tools := mod.GetAllowedTools(); tools != nil {
		ctx := e.getOrCreateSessionCtx(chatID)
		e.sessionCtxMu.Lock()
		ctx.SetAllowedTools(tools)
		e.sessionCtxMu.Unlock()
	}
	if exposedTools := mod.GetExposedTools(); exposedTools != nil {
		ctx := e.getOrCreateSessionCtx(chatID)
		e.sessionCtxMu.Lock()
		ctx.AddExposedTools(exposedTools)
		e.sessionCtxMu.Unlock()
	}
	// SystemPrompt modifiers are runtime working context. Persisting them in
	// SessionPrompt makes plan instructions survive only by history; the
	// WorkingContextBuilder is now the canonical source for plan reminders.
}

// AddAndPersistSessionAllowRule adds a session-scoped allow rule in memory
// and persists it to disk.
func (e *Engine) AddAndPersistSessionAllowRule(chatID, toolName, ruleContent string) {
	e.AddSessionAllowRule(chatID, toolName, ruleContent)

	if e.store == nil {
		return
	}
	ss, ok := e.store.(*state.SessionStore)
	if !ok {
		return
	}
	rules := ss.GetSessionRules(chatID)
	if rules == nil {
		rules = &sessions.SessionRules{ChatID: chatID}
	}
	rules.AddRule(toolName, types.PermissionRule{
		Source:       types.RuleSourceSession,
		RuleBehavior: types.PermissionBehaviorAllow,
		RuleValue: types.PermissionRuleValue{
			ToolName:    toolName,
			RuleContent: ruleContent,
		},
	})
	ss.SaveSessionRules(chatID, rules)
}

// getOrCreatePermCtx returns the session-specific permCtx for the given chatID.
// If no session permCtx exists yet, it creates one by cloning basePermCtx,
// populates session type/path fields from the Chat state, and merges session rules.
func (e *Engine) getOrCreatePermCtx(chatID string) *types.ToolPermissionContext {
	// Fast path: read lock
	e.sessionPermMu.RLock()
	ctx, exists := e.sessionPermCtxs[chatID]
	e.sessionPermMu.RUnlock()
	if exists {
		return ctx
	}

	// Slow path: write lock
	e.sessionPermMu.Lock()
	defer e.sessionPermMu.Unlock()

	return e.getOrCreatePermCtxLocked(chatID)
}

// getOrCreatePermCtxLocked creates a session permission context while the
// caller holds e.sessionPermMu for writing.
func (e *Engine) getOrCreatePermCtxLocked(chatID string) *types.ToolPermissionContext {
	if ctx, exists := e.sessionPermCtxs[chatID]; exists {
		return ctx
	}
	if e.basePermCtx == nil {
		return nil
	}

	newCtx := e.basePermCtx.Clone()
	e.sessionPermCtxs[chatID] = newCtx
	e.populateSessionPaths(chatID, newCtx)
	e.mergeSessionRulesInto(chatID, newCtx)
	return newCtx
}

// populateSessionPaths fills in session type, project path, sandbox path,
// and workspace directories from the Chat struct in the state store.
func (e *Engine) populateSessionPaths(chatID string, permCtx *types.ToolPermissionContext) {
	if e.store == nil {
		return
	}

	appState, err := e.store.GetState()
	if err != nil || appState == nil {
		return
	}

	chat, ok := appState.Chats[chatID]
	if !ok {
		return
	}

	permCtx.SessionType = types.SessionType(chat.SessionType)
	permCtx.ProjectPath = chat.ProjectPath
	permCtx.SandboxPath = chat.SandboxPath

	// Ensure rule maps are initialized before writing
	if permCtx.AlwaysAllowRules == nil {
		permCtx.AlwaysAllowRules = make(map[string][]types.PermissionRule)
	}
	if permCtx.AlwaysDenyRules == nil {
		permCtx.AlwaysDenyRules = make(map[string][]types.PermissionRule)
	}
	if permCtx.AlwaysAskRules == nil {
		permCtx.AlwaysAskRules = make(map[string][]types.PermissionRule)
	}

	// Session-scoped attachment assets live under the data dir (outside the
	// project/sandbox working dir). Allow tools to read them without a
	// workspace-boundary approval so the model can open attached files by path.
	assetsDir := sessions.ResolveSessionAssetsDir(config.GetDataDir(), chatID)

	// Build permission scope based on session type.
	assetRoot := types.PermissionScopeRoot{Path: assetsDir, Kind: types.PermissionScopeAssets, Source: types.RuleSourceSession}
	switch chat.SessionType {
	case string(types.SessionTypeProject):
		if chat.ProjectPath != "" {
			absProjectPath := chat.ProjectPath
			if ap, err := filepath.Abs(chat.ProjectPath); err == nil {
				absProjectPath = ap
			}
			sessionScratch := pathguard.SessionScratchPath(config.GetDataDir(), chatID)
			permCtx.Scope = types.PermissionScope{
				WorkspaceRoots:     []types.PermissionScopeRoot{{Path: absProjectPath, Kind: types.PermissionScopeWorkspace, Source: types.RuleSourceSession}},
				AssetRoots:         []types.PermissionScopeRoot{assetRoot},
				SessionScratchRoot: sessionScratch,
				ScratchRoots:       pathguard.DefaultScratchRoots(sessionScratch),
			}
			// Auto-allow write/edit within project directory
			projectPattern := chat.ProjectPath + "/**"
			permCtx.AlwaysAllowRules["Write"] = append(permCtx.AlwaysAllowRules["Write"], types.PermissionRule{
				Source:       types.RuleSourceSession,
				RuleBehavior: types.PermissionBehaviorAllow,
				RuleValue: types.PermissionRuleValue{
					ToolName:    "Write",
					RuleContent: projectPattern,
				},
			})
			permCtx.AlwaysAllowRules["Edit"] = append(permCtx.AlwaysAllowRules["Edit"], types.PermissionRule{
				Source:       types.RuleSourceSession,
				RuleBehavior: types.PermissionBehaviorAllow,
				RuleValue: types.PermissionRuleValue{
					ToolName:    "Edit",
					RuleContent: projectPattern,
				},
			})
		}
	case string(types.SessionTypeChat):
		if chat.SandboxPath != "" {
			sessionScratch := pathguard.SessionScratchPath(config.GetDataDir(), chatID)
			permCtx.Scope = types.PermissionScope{
				WorkspaceRoots:     []types.PermissionScopeRoot{{Path: chat.SandboxPath, Kind: types.PermissionScopeWorkspace, Source: types.RuleSourceSession}},
				AssetRoots:         []types.PermissionScopeRoot{assetRoot},
				SessionScratchRoot: sessionScratch,
				ScratchRoots:       pathguard.DefaultScratchRoots(sessionScratch),
			}
			// Auto-allow write/edit within sandbox directory
			sandboxPattern := chat.SandboxPath + "/**"
			permCtx.AlwaysAllowRules["Write"] = append(permCtx.AlwaysAllowRules["Write"], types.PermissionRule{
				Source:       types.RuleSourceSession,
				RuleBehavior: types.PermissionBehaviorAllow,
				RuleValue: types.PermissionRuleValue{
					ToolName:    "Write",
					RuleContent: sandboxPattern,
				},
			})
			permCtx.AlwaysAllowRules["Edit"] = append(permCtx.AlwaysAllowRules["Edit"], types.PermissionRule{
				Source:       types.RuleSourceSession,
				RuleBehavior: types.PermissionBehaviorAllow,
				RuleValue: types.PermissionRuleValue{
					ToolName:    "Edit",
					RuleContent: sandboxPattern,
				},
			})
		} else {
			// Sandbox path lost: leave scope empty so boundary-sensitive tools
			// cannot gain session write access.
			slog.Error("populateSessionPaths: chat session has no sandbox path, locking to read-only", "chatID", chatID)
			permCtx.Scope = types.PermissionScope{}
		}
	}
}

// RemoveSessionPermCtx removes the session permission context for a chat.
func (e *Engine) RemoveSessionPermCtx(chatID string) {
	e.sessionPermMu.Lock()
	delete(e.sessionPermCtxs, chatID)
	e.sessionPermMu.Unlock()
}

// getOrCreateSessionCtx returns the session context for the given chatID.
// If no session context exists yet, it creates one.
func (e *Engine) getOrCreateSessionCtx(chatID string) *SessionContext {
	e.sessionCtxMu.RLock()
	ctx, exists := e.sessionCtxs[chatID]
	e.sessionCtxMu.RUnlock()
	if exists {
		return ctx
	}

	e.sessionCtxMu.Lock()
	defer e.sessionCtxMu.Unlock()

	if ctx, exists = e.sessionCtxs[chatID]; exists {
		return ctx
	}

	ctx = &SessionContext{}
	e.sessionCtxs[chatID] = ctx
	return ctx
}

// GetOrCreateSessionCtx is the public version of getOrCreateSessionCtx.
func (e *Engine) GetOrCreateSessionCtx(chatID string) *SessionContext {
	return e.getOrCreateSessionCtx(chatID)
}

// SetSessionModel sets the model override for a specific session.
// This replaces the global SwitchClient call for session-level model changes.
func (e *Engine) SetSessionModel(chatID string, client llm.Client, spec *llm.ModelSpec) {
	ctx := e.getOrCreateSessionCtx(chatID)
	e.sessionCtxMu.Lock()
	ctx.SetModel(client, spec, e.config.CompactConfig)
	e.sessionCtxMu.Unlock()
}

// SetSessionPrompt sets the session context prompt (working dir, write boundaries)
// for a specific session. This is merged into the SystemPrompt at each LLM call.
func (e *Engine) SetSessionPrompt(chatID string, prompt string) {
	ctx := e.getOrCreateSessionCtx(chatID)
	e.sessionCtxMu.Lock()
	ctx.SetSessionPrompt(prompt)
	e.sessionCtxMu.Unlock()
}

// RefreshSessionModels replaces cached clients for sessions using the given model.
func (e *Engine) RefreshSessionModels(modelName string, newClient func() (llm.Client, *llm.ModelSpec, error)) {
	if modelName == "" || newClient == nil {
		return
	}

	e.sessionCtxMu.Lock()
	defer e.sessionCtxMu.Unlock()

	for _, ctx := range e.sessionCtxs {
		if ctx == nil || ctx.ModelName != modelName {
			continue
		}
		client, spec, err := newClient()
		if err != nil {
			slog.Warn("failed to refresh session model client", "model", modelName, "err", err)
			continue
		}
		ctx.SetModel(client, spec, e.config.CompactConfig)
	}
}

// ClearSessionModels removes cached model overrides for sessions using the given model.
func (e *Engine) ClearSessionModels(modelName string) {
	if modelName == "" {
		return
	}

	e.sessionCtxMu.Lock()
	defer e.sessionCtxMu.Unlock()

	for _, ctx := range e.sessionCtxs {
		if ctx != nil && ctx.ModelName == modelName {
			ctx.ClearModel()
		}
	}
}

// ClearSessionModel removes the session-level model override, reverting to global default.
func (e *Engine) ClearSessionModel(chatID string) {
	ctx := e.getOrCreateSessionCtx(chatID)
	e.sessionCtxMu.Lock()
	ctx.ClearModel()
	e.sessionCtxMu.Unlock()
}

// RemoveSessionCtx removes the session context for a chat.
func (e *Engine) RemoveSessionCtx(chatID string) {
	e.sessionCtxMu.Lock()
	delete(e.sessionCtxs, chatID)
	e.sessionCtxMu.Unlock()
}

// ClearChatAnchors clears the context manager's prompt anchors for a chat,
// so the next LLM call starts with a fresh budget estimate instead of
// being anchored to a (now-stale) previous call.
func (e *Engine) ClearChatAnchors(chatID string) {
	if e.ctxMgr == nil || chatID == "" {
		return
	}
	e.ctxMgr.mu.Lock()
	delete(e.ctxMgr.anchors, chatID)
	delete(e.ctxMgr.anchorLoaded, chatID)
	e.ctxMgr.mu.Unlock()
}

// resolveSessionLLM returns the model spec, stream retryer, and compact service
// for the given session, falling back to global defaults where no override exists.
func (e *Engine) resolveSessionLLM(sessionCtx *SessionContext) (*llm.ModelSpec, *retry.StreamRetryer, *compact.LLMCompactService) {
	e.sessionCtxMu.RLock()
	spec := sessionCtx.ModelSpec
	retryer := sessionCtx.StreamRetryer
	compactSvc := sessionCtx.CompactSvc
	e.sessionCtxMu.RUnlock()

	if spec == nil {
		spec = e.modelSwitch.GetModelSpec()
	}
	if retryer == nil {
		retryer = e.modelSwitch.GetStreamRetryer()
	}
	if compactSvc == nil {
		compactSvc = e.modelSwitch.GetCompactService()
	}
	return spec, retryer, compactSvc
}

// resolveSessionReviewer builds an auto-review reviewer bound to the session's
// client and model so automatic permission review runs on the same model the
// agent uses this turn, mirroring resolveSessionLLM's session-over-global fallback.
func (e *Engine) resolveSessionReviewer(sessionCtx *SessionContext, spec *llm.ModelSpec) toolApprovalReviewer {
	e.sessionCtxMu.RLock()
	client := sessionCtx.Client
	e.sessionCtxMu.RUnlock()
	if client == nil {
		client = e.modelSwitch.GetClient()
	}
	if client == nil {
		return nil
	}
	model := e.config.Model
	if spec != nil && spec.Name != "" {
		model = spec.Name
	}
	return newLLMApprovalReviewer(client, model)
}

// sessionModelRef returns a catalog-resolvable ref (provider/model[#variant])
// for the given spec, used to propagate the parent session's model to sub-agents.
func sessionModelRef(spec *llm.ModelSpec) string {
	if spec == nil {
		return ""
	}
	return llm.ModelRef{ProviderID: spec.ProviderID, ModelID: spec.ModelID, Variant: spec.Variant}.String()
}

type OutputBudgetInput struct {
	ConfiguredDefault     int
	Spec                  *llm.ModelSpec
	EstimatedPromptTokens int
	Policy                OutputTokenPolicy
	RetryFloor            int
	Prompt                string
	ToolsAvailable        bool
	AllowTruncationRetry  bool
}

func resolveRequestOutputTokenLimit(configured int, spec *llm.ModelSpec) int {
	return resolveDynamicRequestOutputTokenLimit(OutputBudgetInput{
		ConfiguredDefault: configured,
		Spec:              spec,
		Policy:            OutputTokenPolicy{Mode: OutputTokenPolicyFixed, FixedBudget: configured},
	})
}

func resolveDynamicRequestOutputTokenLimit(input OutputBudgetInput) int {
	policy := normalizeOutputTokenPolicy(input.Policy)
	modelLimit := modelOutputTokenLimit(input.Spec)
	budget := input.ConfiguredDefault
	if budget <= 0 {
		budget = DefaultRequestOutputTokenLimit
	}

	switch policy.Mode {
	case OutputTokenPolicyFixed:
		if policy.FixedBudget > 0 {
			budget = policy.FixedBudget
		}
	case OutputTokenPolicyModelMax:
		if modelLimit > 0 {
			budget = modelLimit
		}
	case OutputTokenPolicyAuto:
		budget = autoOutputBudget(input, budget)
	}

	if input.AllowTruncationRetry && input.RetryFloor > budget && policy.Mode != OutputTokenPolicyFixed {
		budget = input.RetryFloor
	}
	if policy.UserCap > 0 && budget > policy.UserCap {
		budget = policy.UserCap
	}
	return clampOutputBudget(budget, input.Spec, input.EstimatedPromptTokens)
}

func normalizeOutputTokenPolicy(policy OutputTokenPolicy) OutputTokenPolicy {
	switch policy.Mode {
	case OutputTokenPolicyFixed, OutputTokenPolicyModelMax, OutputTokenPolicyAuto:
	default:
		policy.Mode = OutputTokenPolicyAuto
	}
	return policy
}

func autoOutputBudget(input OutputBudgetInput, fallback int) int {
	if fallback <= 0 {
		fallback = DefaultRequestOutputTokenLimit
	}
	budget := fallback
	if input.ToolsAvailable && budget < ToolUseOutputTokenLimit {
		budget = ToolUseOutputTokenLimit
	}
	if looksLikeLargeGeneration(input.Prompt) && budget < LargeGenerationOutputTokenLimit {
		budget = LargeGenerationOutputTokenLimit
	}
	if input.RetryFloor > budget {
		budget = input.RetryFloor
	}
	return budget
}

func looksLikeLargeGeneration(prompt string) bool {
	prompt = strings.ToLower(prompt)
	keywords := []string{
		"完整", "整个", "全部", "长文", "报告", "文档", "html", "网页", "website", "web page",
		"write the file", "create the file", "完整文件", "生成文件", "大文件", "不要省略", "不要略",
	}
	for _, keyword := range keywords {
		if strings.Contains(prompt, keyword) {
			return true
		}
	}
	return false
}

func isToolCallOutputTruncated(stopReason string, toolUseBlocks []*llm.ToolUseBlock, currentBudget int, usage *llm.Usage, toolDefs []llm.ToolDefinition) bool {
	if len(toolUseBlocks) == 0 {
		return false
	}
	if stopReason == string(llm.StopReasonMaxTokens) {
		return true
	}
	if usage == nil || currentBudget <= 0 || usage.OutputTokens < currentBudget {
		return false
	}

	requiredInputs := requiredInputsByToolName(toolDefs)
	for _, block := range toolUseBlocks {
		if block == nil {
			continue
		}
		if hasMissingRequiredToolInput(block.Input, requiredInputs[block.ToolName]) {
			return true
		}
	}
	return false
}

func requiredInputsByToolName(toolDefs []llm.ToolDefinition) map[string][]string {
	out := make(map[string][]string, len(toolDefs))
	for _, def := range toolDefs {
		if def.Name == "" {
			continue
		}
		out[def.Name] = parseRequiredSchemaFields(def.InputSchema)
	}
	return out
}

func parseRequiredSchemaFields(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var schema struct {
		Required   []string `json:"required"`
		Parameters struct {
			Required []string `json:"required"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil
	}
	if len(schema.Required) > 0 {
		return schema.Required
	}
	return schema.Parameters.Required
}

func hasMissingRequiredToolInput(input map[string]interface{}, required []string) bool {
	if len(required) == 0 {
		return false
	}
	for _, name := range required {
		if strings.TrimSpace(name) == "" {
			continue
		}
		value, ok := input[name]
		if !ok || value == nil {
			return true
		}
	}
	return false
}

func nextTruncatedToolCallRetryBudget(toolCallTruncated bool, currentBudget int, spec *llm.ModelSpec, estimatedPromptTokens int, policy OutputTokenPolicy, retryCount int) int {
	if !toolCallTruncated {
		return 0
	}
	policy = normalizeOutputTokenPolicy(policy)
	if policy.Mode == OutputTokenPolicyFixed || retryCount >= MaxTruncatedToolCallRetries {
		return 0
	}

	next := RetryOutputTokenLimit
	if currentBudget >= RetryOutputTokenLimit {
		next = modelOutputTokenLimit(spec)
	}
	if policy.UserCap > 0 && next > policy.UserCap {
		next = policy.UserCap
	}
	next = clampOutputBudget(next, spec, estimatedPromptTokens)
	if next <= currentBudget {
		return 0
	}
	return next
}

func resolveOutputTokenReservation(configured, requestConfigured int, spec *llm.ModelSpec) int {
	if configured > 0 {
		return clampToModelOutputTokenLimit(configured, spec)
	}
	return resolveRequestOutputTokenLimit(requestConfigured, spec)
}

func clampToModelOutputTokenLimit(tokens int, spec *llm.ModelSpec) int {
	return clampOutputBudget(tokens, spec, 0)
}

func clampOutputBudget(tokens int, spec *llm.ModelSpec, estimatedPromptTokens int) int {
	if tokens <= 0 {
		tokens = DefaultRequestOutputTokenLimit
	}
	modelLimit := modelOutputTokenLimit(spec)
	if modelLimit > 0 && tokens > modelLimit {
		tokens = modelLimit
	}
	if spec != nil && spec.ContextWindow > 0 && estimatedPromptTokens > 0 {
		remaining := spec.ContextWindow - estimatedPromptTokens - 1_024
		if remaining < 1 {
			remaining = 1
		}
		if tokens > remaining {
			tokens = remaining
		}
	}
	return tokens
}

func modelOutputTokenLimit(spec *llm.ModelSpec) int {
	if spec == nil || spec.OutputTokenLimit <= 0 {
		return 0
	}
	return spec.OutputTokenLimit
}

func cloneLLMUsage(usage *llm.Usage) *llm.Usage {
	if usage == nil {
		return nil
	}
	cp := *usage
	return &cp
}

func tokenUsageFromLLM(usage *llm.Usage) *message.TokenUsage {
	if usage == nil {
		return nil
	}
	if usage.InputTokens == 0 && usage.OutputTokens == 0 && usage.CacheReadTokens == 0 && usage.CacheCreateTokens == 0 {
		return nil
	}
	return &message.TokenUsage{
		InputTokens:       usage.InputTokens,
		OutputTokens:      usage.OutputTokens,
		CacheReadTokens:   usage.CacheReadTokens,
		CacheCreateTokens: usage.CacheCreateTokens,
	}
}

func usageInputTokens(usage *llm.Usage) int {
	if usage == nil {
		return 0
	}
	return usage.InputTokens + usage.CacheReadTokens + usage.CacheCreateTokens
}

func usageOutputTokens(usage *llm.Usage) int {
	if usage == nil {
		return 0
	}
	return usage.OutputTokens
}

// UpdateBasePermCtx updates the base permission context and propagates
// global fields to all existing session permission contexts.
func (e *Engine) UpdateBasePermCtx(update func(base *types.ToolPermissionContext)) {
	e.sessionPermMu.Lock()
	defer e.sessionPermMu.Unlock()

	update(e.basePermCtx)
	e.basePermCtx.Profile = normalizeEnginePermissionProfile(e.basePermCtx)
	e.syncApprovalReviewer()

	for _, sessionCtx := range e.sessionPermCtxs {
		sessionCtx.Profile = e.basePermCtx.Profile
		sessionCtx.AlwaysDenyRules = e.basePermCtx.AlwaysDenyRules
		sessionCtx.AlwaysAskRules = e.basePermCtx.AlwaysAskRules

		// Replace global-sourced AlwaysAllowRules while preserving session-sourced ones
		if e.basePermCtx.AlwaysAllowRules != nil || sessionCtx.AlwaysAllowRules != nil {
			// Remove old global-sourced rules from session copy
			for toolName, ruleList := range sessionCtx.AlwaysAllowRules {
				filtered := make([]types.PermissionRule, 0, len(ruleList))
				for _, r := range ruleList {
					if r.Source == types.RuleSourceSession {
						filtered = append(filtered, r)
					}
				}
				if len(filtered) > 0 {
					sessionCtx.AlwaysAllowRules[toolName] = filtered
				} else {
					delete(sessionCtx.AlwaysAllowRules, toolName)
				}
			}
			// Add current global-sourced rules from base
			if sessionCtx.AlwaysAllowRules == nil {
				sessionCtx.AlwaysAllowRules = make(map[string][]types.PermissionRule)
			}
			for toolName, rules := range e.basePermCtx.AlwaysAllowRules {
				for _, r := range rules {
					if r.Source != types.RuleSourceSession {
						sessionCtx.AlwaysAllowRules[toolName] = append(sessionCtx.AlwaysAllowRules[toolName], r)
					}
				}
			}
		}
	}
}

func (e *Engine) syncApprovalReviewer() {
	if e == nil || e.toolExec == nil {
		return
	}
	e.toolExec.setApprovalReviewer(newLLMApprovalReviewer(e.modelSwitch.GetClient(), e.config.Model))
}

// mergeSessionRulesInto loads session rules from store and merges them into
// the provided permCtx. It first clears any existing session-sourced rules,
// then loads fresh rules for the given chatID.
func (e *Engine) mergeSessionRulesInto(chatID string, permCtx *types.ToolPermissionContext) {
	if e.store == nil || permCtx == nil {
		return
	}
	store, ok := e.store.(*state.SessionStore)
	if !ok {
		return
	}

	// Clear previous session-sourced rules
	if permCtx.AlwaysAllowRules != nil {
		for toolName, ruleList := range permCtx.AlwaysAllowRules {
			filtered := make([]types.PermissionRule, 0, len(ruleList))
			for _, r := range ruleList {
				if r.Source != types.RuleSourceSession {
					filtered = append(filtered, r)
				}
			}
			if len(filtered) > 0 {
				permCtx.AlwaysAllowRules[toolName] = filtered
			} else {
				delete(permCtx.AlwaysAllowRules, toolName)
			}
		}
	}

	rules := store.GetSessionRules(chatID)
	if rules == nil {
		return
	}

	// Apply session-level permission profile if set, normalizing external input
	// before entering the permission engine.
	if rules.PermissionProfile != "" {
		permCtx.Profile = types.NormalizePermissionProfile(types.PermissionProfile(rules.PermissionProfile))
	}

	if rules.AlwaysAllowRules == nil {
		return
	}
	if permCtx.AlwaysAllowRules == nil {
		permCtx.AlwaysAllowRules = make(map[string][]types.PermissionRule)
	}
	for toolName, permRules := range rules.ParsedRules() {
		permCtx.AlwaysAllowRules[toolName] = append(permCtx.AlwaysAllowRules[toolName], permRules...)
	}
}

func normalizeEnginePermissionProfile(ctx *types.ToolPermissionContext) types.PermissionProfile {
	if ctx == nil {
		return types.PermissionProfileDefault
	}
	switch ctx.Profile {
	case types.PermissionProfileDefault, types.PermissionProfileAutoReview, types.PermissionProfileFullAccess:
		return ctx.Profile
	}
	return types.PermissionProfileDefault
}

func filterIMUnattendedAllowedTools(allowedTools []string) []string {
	blocked := map[string]bool{
		"AskUser":    true,
		"PlanStart":  true,
		"PlanSubmit": true,
	}
	if allowedTools == nil {
		return nil
	}
	filtered := make([]string, 0, len(allowedTools))
	for _, name := range allowedTools {
		if blocked[name] {
			continue
		}
		filtered = append(filtered, name)
	}
	return filtered
}

func (e *Engine) makeFileHistorySnapshot(chatID, messageID, fallbackRoot string) bool {
	s, err := e.store.GetState()
	if err != nil {
		return false
	}
	chat := s.Chats[chatID]
	if chat == nil {
		return false
	}
	rootPath := chat.ProjectPath
	if rootPath == "" {
		rootPath = chat.SandboxPath
	}
	if rootPath == "" {
		rootPath = fallbackRoot
	}
	if rootPath == "" {
		slog.Warn("filehistory: missing workspace root", "chatID", chatID)
		return false
	}
	fhState := s.FileHistory[chatID]
	if fhState == nil {
		fhState = filehistory.NewState()
	}
	mgr := filehistory.NewManager(fhState, config.GetDataDir(), chatID)
	if cfg, err := config.NewManager(config.GetConfigDir()); err == nil {
		mgr.SetIgnorePatterns(cfg.GetStringSlice("workspace_journal_ignore_patterns"))
	}
	snapshot, err := mgr.MakeSnapshot(messageID, rootPath)
	if err != nil {
		slog.Warn("filehistory: MakeSnapshot failed", "chatID", chatID, "messageID", messageID, "error", err)
		return false
	}
	if err := e.store.SetState(func(cur *state.AppState) *state.AppState {
		if cur.FileHistory == nil {
			cur.FileHistory = make(map[string]*filehistory.State)
		}
		cur.FileHistory[chatID] = mgr.State()
		return cur
	}); err != nil {
		slog.Warn("filehistory: failed to update state after snapshot", "error", err)
		return false
	}
	if recorder, ok := e.store.(interface {
		RecordFileHistorySnapshot(string, *filehistory.Snapshot) error
	}); ok {
		if err := recorder.RecordFileHistorySnapshot(chatID, snapshot); err != nil {
			slog.Warn("filehistory: failed to record snapshot", "chatID", chatID, "error", err)
		}
	}
	if gcResult, err := filehistory.GarbageCollectObjects(config.GetDataDir(), chatID, mgr.State()); err != nil {
		slog.Warn("filehistory: object gc failed after snapshot", "chatID", chatID, "error", err)
	} else if gcResult.Removed > 0 {
		slog.Debug("filehistory: object gc complete after snapshot", "chatID", chatID, "removed", gcResult.Removed, "referenced", gcResult.Referenced)
	}
	return true
}

func (e *Engine) finalizeFileHistorySnapshot(chatID, messageID string) {
	s, err := e.store.GetState()
	if err != nil {
		slog.Warn("filehistory: failed to read state before finalize", "chatID", chatID, "messageID", messageID, "error", err)
		return
	}
	fhState := s.FileHistory[chatID]
	if fhState == nil {
		return
	}
	mgr := filehistory.NewManager(fhState, config.GetDataDir(), chatID)
	if cfg, err := config.NewManager(config.GetConfigDir()); err == nil {
		mgr.SetIgnorePatterns(cfg.GetStringSlice("workspace_journal_ignore_patterns"))
	}
	snapshot, changed, err := mgr.FinalizeSnapshot(messageID)
	if err != nil {
		if !errors.Is(err, filehistory.ErrSnapshotNotFound) {
			slog.Warn("filehistory: finalize failed", "chatID", chatID, "messageID", messageID, "error", err)
		}
		return
	}
	if err := e.store.SetState(func(cur *state.AppState) *state.AppState {
		if cur.FileHistory == nil {
			cur.FileHistory = make(map[string]*filehistory.State)
		}
		cur.FileHistory[chatID] = mgr.State()
		return cur
	}); err != nil {
		slog.Warn("filehistory: failed to persist finalized state", "chatID", chatID, "messageID", messageID, "error", err)
		return
	}
	if gcResult, err := filehistory.GarbageCollectObjects(config.GetDataDir(), chatID, mgr.State()); err != nil {
		slog.Warn("filehistory: object gc failed after finalize", "chatID", chatID, "messageID", messageID, "error", err)
	} else if gcResult.Removed > 0 {
		slog.Debug("filehistory: object gc complete after finalize", "chatID", chatID, "messageID", messageID, "removed", gcResult.Removed, "referenced", gcResult.Referenced)
	}
	if changed == 0 {
		return
	}
	if recorder, ok := e.store.(interface {
		RecordFileHistorySnapshot(string, *filehistory.Snapshot) error
	}); ok {
		if err := recorder.RecordFileHistorySnapshot(chatID, snapshot); err != nil {
			slog.Warn("filehistory: failed to record finalized snapshot", "chatID", chatID, "messageID", messageID, "error", err)
		}
	}
}
