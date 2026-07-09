package subagent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"log/slog"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

// cleanupInterval is how often the background cleanup goroutine runs.
const cleanupInterval = 5 * time.Minute

// completedMaxAge is how long completed entries are kept before cleanup.
const completedMaxAge = 30 * time.Minute

func init() {
	// Start background cleanup goroutine to prevent registry memory leaks.
	go func() {
		for {
			time.Sleep(cleanupInterval)
			removed := GlobalSubAgentRegistry.CleanupCompleted(completedMaxAge)
			if removed > 0 {
				slog.Debug("sub-agent registry cleanup", "removed", removed)
			}
		}
	}()
}

// RunConfig holds all parameters for launching a sub-agent.
type RunConfig struct {
	// Prompt is the task directive for the sub-agent.
	Prompt string

	// Description is a short (3-5 word) summary shown to the user.
	Description string

	// AgentType selects the agent definition. "" = general-purpose.
	AgentType string

	// Model overrides the LLM model. "" = default; "inherit" = parent's model.
	Model string

	// MaxTurns overrides the definition/env default. 0 = unspecified; the
	// resolved value may still be 0, which means unlimited.
	MaxTurns int

	// RunInBackground launches the agent asynchronously.
	RunInBackground bool

	// ParentChatID is the parent session's chat ID (for registry tracking).
	ParentChatID string

	// RootChatID is the original root chat session ID for recursion tracking.
	// When a sub-agent spawns another sub-agent, this propagates the root ID
	// so the recursion guard tracks depth correctly across nesting levels.
	// If empty, defaults to ParentChatID.
	RootChatID string

	// ParentAgentID is the direct sub-agent parent, when this agent was spawned
	// by another sub-agent. Empty means the root/main session spawned it.
	ParentAgentID string

	// ParentToolUseID is the Agent tool_use ID that launched this run.
	ParentToolUseID string

	// ParentPermCtx is the parent's permission context (for mode inheritance).
	ParentPermCtx *types.ToolPermissionContext

	// ParentWorkingDir is the parent's working directory.
	ParentWorkingDir string

	// Catalog is the LLM model catalog.
	Catalog *llm.ModelCatalog

	// Registry is the tool registry (parent's full pool).
	Registry tools.Registry

	// Store is the state store for sub-agent message persistence.
	Store state.StateStore

	// DataDir is the root data directory for sidechain transcript files.
	// If empty, sub-agent messages are only kept in memory.
	DataDir string

	// ApprovalMgr is the approval manager for permission prompts.
	ApprovalMgr *agent.ApprovalManager

	// OnProgress is called with progress events during execution.
	OnProgress func(event *ProgressEvent)

	// OnSpawn is called after the sub-agent has been registered and accepted by
	// the recursion guard, before execution begins. UI callers use this to expose
	// the transcript entry immediately instead of waiting for the final result.
	OnSpawn func(agentID, agentType, description string)
}

// ProgressEvent represents a sub-agent progress notification.
type ProgressEvent struct {
	Type    string // "status", "tool_call", "tool_result", "complete"
	AgentID string
	Message string
	Percent int
	Data    map[string]interface{}
}

// RunResult holds the output of a sub-agent execution.
type RunResult struct {
	AgentID          string
	AgentType        string
	Output           string
	StructuredOutput json.RawMessage
	Success          bool
	DurationMs       int64
	TotalTokens      int
	ToolUseCount     int
	IsAsync          bool
	Status           SubAgentStatus
	Error            string
}

// Run executes a sub-agent synchronously — blocks until completion.
func Run(ctx context.Context, cfg *RunConfig) (*RunResult, error) {
	return runAgent(ctx, cfg, false)
}

// RunAsync executes a sub-agent asynchronously — returns immediately,
// the result can be obtained via registry.WaitForCompletion(agentID).
func RunAsync(ctx context.Context, cfg *RunConfig) (*RunResult, error) {
	agentID, def, cleanup, err := prepareAgent(cfg)
	if err != nil {
		return nil, err
	}

	// Register in the global registry
	entry := &SubAgentEntry{
		ID:              agentID,
		AgentType:       def.AgentType,
		Description:     cfg.Description,
		Prompt:          cfg.Prompt,
		Status:          StatusRunning,
		StartedAt:       time.Now(),
		ParentID:        cfg.ParentChatID,
		ParentAgentID:   cfg.ParentAgentID,
		ParentToolUseID: cfg.ParentToolUseID,
	}
	if regErr := GlobalSubAgentRegistry.Register(entry); regErr != nil {
		cleanup.RunAll()
		return nil, regErr
	}

	// Resolve root chat ID for recursion tracking.
	// When a sub-agent spawns another sub-agent, RootChatID propagates the
	// original session ID so depth accumulates across nesting levels.
	rootChatID := cfg.RootChatID
	if rootChatID == "" {
		rootChatID = cfg.ParentChatID
	}

	// Recursion guard
	depth, depthErr := GlobalRecursionGuard.Enter(rootChatID)
	if depthErr != nil {
		GlobalSubAgentRegistry.Unregister(agentID)
		cleanup.RunAll()
		return nil, depthErr
	}

	notifyAgentSpawned(cfg, agentID, def.AgentType)

	// Create an independent context for the async goroutine so it survives
	// after the parent tool call returns. The goroutine checks its own
	// AbortController for cancellation.
	asyncCtx := context.WithoutCancel(ctx)

	// Launch goroutine.
	go func() {
		defer GlobalRecursionGuard.Leave(rootChatID)
		defer cleanup.RunAll()

		// Recover from panics to prevent registry leaks — a panicked
		// goroutine would leave the entry stuck at StatusRunning forever.
		defer func() {
			if r := recover(); r != nil {
				slog.Error("sub-agent goroutine panicked", "agent_id", agentID, "panic", r)
				GlobalSubAgentRegistry.UpdateStatus(agentID, StatusFailed, &SubAgentResult{
					IsError:      true,
					ErrorMessage: fmt.Sprintf("agent panicked: %v", r),
				})
			}
		}()

		result, err := executeAgent(asyncCtx, cfg, agentID, def, true, depth)
		if err != nil {
			GlobalSubAgentRegistry.UpdateStatus(agentID, StatusFailed, &SubAgentResult{
				IsError:      true,
				ErrorMessage: err.Error(),
			})
		} else {
			GlobalSubAgentRegistry.UpdateStatus(agentID, result.Status, subAgentResultFromRunResult(result))
		}

		// Notify via OnProgress callback
		if cfg.OnProgress != nil {
			cfg.OnProgress(&ProgressEvent{
				Type:    "complete",
				AgentID: agentID,
				Message: fmt.Sprintf("Agent %s completed", agentID),
				Percent: 100,
			})
		}
	}()

	// Return the initial "launched" result
	return &RunResult{
		AgentID:   agentID,
		AgentType: def.AgentType,
		Success:   true,
		IsAsync:   true,
		Status:    StatusRunning,
	}, nil
}

// runAgent is the shared implementation for both sync and async execution.
func runAgent(ctx context.Context, cfg *RunConfig, isAsync bool) (*RunResult, error) {
	agentID, def, cleanup, err := prepareAgent(cfg)
	if err != nil {
		return nil, err
	}

	// Register in the global registry
	entry := &SubAgentEntry{
		ID:              agentID,
		AgentType:       def.AgentType,
		Description:     cfg.Description,
		Prompt:          cfg.Prompt,
		Status:          StatusRunning,
		StartedAt:       time.Now(),
		ParentID:        cfg.ParentChatID,
		ParentAgentID:   cfg.ParentAgentID,
		ParentToolUseID: cfg.ParentToolUseID,
	}
	if regErr := GlobalSubAgentRegistry.Register(entry); regErr != nil {
		cleanup.RunAll()
		return nil, regErr
	}

	// Resolve root chat ID for recursion tracking.
	rootChatID := cfg.RootChatID
	if rootChatID == "" {
		rootChatID = cfg.ParentChatID
	}

	// Recursion guard
	depth, depthErr := GlobalRecursionGuard.Enter(rootChatID)
	if depthErr != nil {
		GlobalSubAgentRegistry.Unregister(agentID)
		cleanup.RunAll()
		return nil, depthErr
	}
	defer GlobalRecursionGuard.Leave(rootChatID)

	notifyAgentSpawned(cfg, agentID, def.AgentType)

	result, execErr := executeAgent(ctx, cfg, agentID, def, isAsync, depth)
	if execErr != nil {
		GlobalSubAgentRegistry.UpdateStatus(agentID, StatusFailed, &SubAgentResult{
			IsError:      true,
			ErrorMessage: execErr.Error(),
		})
		cleanup.RunAll()
		return nil, execErr
	}

	// Update registry
	GlobalSubAgentRegistry.UpdateStatus(agentID, result.Status, subAgentResultFromRunResult(result))

	cleanup.RunAll()
	return result, nil
}

func subAgentResultFromRunResult(result *RunResult) *SubAgentResult {
	if result == nil {
		return nil
	}
	return &SubAgentResult{
		Output:           result.Output,
		StructuredOutput: result.StructuredOutput,
		TotalTokens:      result.TotalTokens,
		ToolUseCount:     result.ToolUseCount,
		DurationMs:       result.DurationMs,
		IsError:          !result.Success,
		ErrorMessage:     result.Error,
	}
}

// prepareAgent resolves the definition, validates config, and sets up cleanup.
func prepareAgent(cfg *RunConfig) (string, *AgentDefinition, *CleanupManager, error) {
	if cfg.Prompt == "" {
		return "", nil, nil, fmt.Errorf("missing required parameter: prompt")
	}

	// Resolve agent definition
	var def *AgentDefinition
	if cfg.AgentType != "" {
		def = FindAgentDefinition(cfg.AgentType)
		if def == nil {
			return "", nil, nil, fmt.Errorf("agent type '%s' not found. Available: %s", cfg.AgentType, availableAgentTypes())
		}
	} else {
		def = GeneralPurposeAgent()
	}

	agentID := uuid.New().String()
	cleanup := NewCleanupManager(agentID)

	return agentID, def, cleanup, nil
}

func notifyAgentSpawned(cfg *RunConfig, agentID, agentType string) {
	if cfg == nil {
		return
	}
	if cfg.OnSpawn != nil {
		cfg.OnSpawn(agentID, agentType, cfg.Description)
	}
	rootChatID := cfg.RootChatID
	if rootChatID == "" {
		rootChatID = cfg.ParentChatID
	}
	if rootChatID != "" {
		emitTranscriptUpdate(rootChatID, agentID)
	}
}

// executeAgent creates the engine, runs it, and collects the result.
func executeAgent(ctx context.Context, cfg *RunConfig, agentID string, def *AgentDefinition, isAsync bool, depth int) (*RunResult, error) {
	startTime := time.Now()

	// 1. Resolve permission profile
	var permissionProfile types.PermissionProfile
	workerPermCtx := &types.ToolPermissionContext{}
	if cfg.ParentPermCtx != nil {
		permissionProfile = def.EffectivePermissionProfile(cfg.ParentPermCtx.Profile)
		workerPermCtx.Profile = permissionProfile
		workerPermCtx.Scope = cfg.ParentPermCtx.Scope.Clone()
		workerPermCtx.AlwaysAllowRules = cfg.ParentPermCtx.AlwaysAllowRules
		workerPermCtx.AlwaysDenyRules = cfg.ParentPermCtx.AlwaysDenyRules
		workerPermCtx.AlwaysAskRules = cfg.ParentPermCtx.AlwaysAskRules
		workerPermCtx.SessionType = cfg.ParentPermCtx.SessionType
		workerPermCtx.ProjectPath = cfg.ParentPermCtx.ProjectPath
		workerPermCtx.SandboxPath = cfg.ParentPermCtx.SandboxPath
		workerPermCtx.PlanFilePath = cfg.ParentPermCtx.PlanFilePath
	} else {
		permissionProfile = def.EffectivePermissionProfile(types.PermissionProfileDefault)
		workerPermCtx.Profile = permissionProfile
	}

	// 2. Resolve tools
	allTools, err := cfg.Registry.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tools for sub-agent: %w", err)
	}
	resolvedTools := ResolveAgentTools(def, allTools, isAsync)
	toolNames := ToolNames(resolvedTools)

	// 3. Build system prompt
	sysPrompt, err := BuildSystemPrompt(ctx, def, cfg.ParentWorkingDir, nil)
	if err != nil {
		return nil, fmt.Errorf("build system prompt: %w", err)
	}

	// 4. Resolve LLM client
	modelRef := def.Model
	if modelRef == "inherit" {
		modelRef = "" // use default from catalog
	}
	if cfg.Model != "" {
		modelRef = cfg.Model // caller override
	}

	llmClient, modelSpec, err := llm.NewClientFromCatalog(cfg.Catalog, modelRef)
	if err != nil {
		return nil, fmt.Errorf("resolve LLM client for sub-agent: %w", err)
	}

	// 5b. Create transcript recorder early so we can wire it into EngineConfig
	// as the SidechainRecorder. This makes the sub-agent Engine skip SetState
	// and persister entirely — zero pollution to the main state store.
	transcript := NewTranscriptRecorder(agentID, cfg.ParentChatID, cfg.DataDir)
	GlobalSubAgentRegistry.SetTranscript(agentID, transcript)
	defer transcript.Close()

	// 5b1. Create the append-only event log (phase 2b event-sourcing pilot).
	// It records the run as a causal event stream alongside the transcript;
	// the run's derived state is recoverable via Replay. In-memory only when
	// DataDir is empty. Spawn/terminal events bracket the run; tool events are
	// emitted from the OutputCallback below.
	eventLog := NewEventLog(agentID, cfg.ParentChatID, cfg.DataDir)
	GlobalSubAgentRegistry.SetEventLog(agentID, eventLog)
	defer eventLog.Close()

	spawnModel := ""
	if modelSpec != nil {
		spawnModel = modelSpec.Name
	}
	// Resolve root chat ID for recursion tracking and persisted metadata.
	rootChatID := cfg.RootChatID
	if rootChatID == "" {
		rootChatID = cfg.ParentChatID
	}
	eventLog.RecordSpawn(AgentSpawnedPayload{
		AgentType:       def.AgentType,
		Prompt:          cfg.Prompt,
		Model:           spawnModel,
		Tools:           toolNames,
		RootChatID:      rootChatID,
		ParentAgentID:   cfg.ParentAgentID,
		ParentToolUseID: cfg.ParentToolUseID,
		Depth:           depth,
	})

	// 5b2. Structured-output mode: when the agent declares an OutputSchema,
	// inject a per-agent submit_result tool via DynamicTools. The model is
	// instructed (in the system prompt) to end its run by calling it; the tool
	// validates against the schema and flags the result so the engine stops.
	// A fresh sub-agent session has nil AllowedTools, so the dynamic tool is
	// both exposed to the model and resolvable at execution without further
	// wiring. If the schema fails to compile, fall back to free-text mode.
	structuredMode := false
	var dynamicTools tools.DynamicProvider
	if len(def.OutputSchema) > 0 {
		provider, err := NewSubmitResultProvider(def.OutputSchema)
		if err != nil {
			slog.Warn("sub-agent: invalid OutputSchema, falling back to free-text mode",
				"agent_type", def.AgentType, "error", err)
		} else {
			dynamicTools = provider
			structuredMode = true
		}
	}

	// 5c. Create sub-agent engine config
	engineCfg := &agent.EngineConfig{
		SystemPrompt:         sysPrompt,
		AllowedTools:         toolNames,
		MaxTurns:             def.EffectiveMaxTurns(cfg.MaxTurns),
		ToolExecutionTimeout: tools.EffectiveDefaultToolTimeout(),
		IsSubAgent:           true,
		SidechainRecorder:    transcript,
		RootChatID:           rootChatID,
		DynamicTools:         dynamicTools,
		PreTurnHook:          makeMailboxDrainHook(agentID, eventLog),
	}

	// 5a. Populate model-derived fields from modelSpec.
	// Without Model, ChatOptions sends Model="" to the API, which causes
	// "invalid params" errors. DefaultRequestOutputTokenLimit stays on the engine default and is
	// only clamped by the model's output capability at request time.
	if modelSpec != nil {
		engineCfg.Model = modelSpec.Name
	}

	// 5b. Configure CompactConfig for sub-agent context compression.
	// Without this, long sub-agent conversations will exceed the model's
	// context window without any compaction.
	if modelSpec != nil {
		contextWindow := modelSpec.ContextWindow
		if contextWindow <= 0 {
			contextWindow = 200_000
		}
		engineCfg.CompactConfig = &agent.CompactConfig{
			Enabled:             true,
			Auto:                true,
			ContextWindow:       contextWindow,
			TriggerRatio:        compact.DefaultTriggerRatio,
			TargetRatio:         compact.DefaultTargetRatio,
			PreserveRecentTurns: compact.DefaultPreserveTurns,
		}
	}

	// 6. Create abort controller
	abortCtrl := agent.NewAbortController(agentID)

	// 6b. Write agent metadata for resume support
	if cfg.DataDir != "" {
		_ = WriteAgentMetadata(cfg.DataDir, cfg.ParentChatID, agentID, &AgentMetadata{
			AgentType:       def.AgentType,
			Description:     cfg.Description,
			Status:          string(StatusRunning),
			StartedAt:       startTime.Format(time.RFC3339),
			RootChatID:      rootChatID,
			ParentAgentID:   cfg.ParentAgentID,
			ParentToolUseID: cfg.ParentToolUseID,
			Depth:           depth,
		})
	}

	// 7. Create the engine
	eng := agent.NewEngine(engineCfg, llmClient, cfg.Registry, cfg.Store, workerPermCtx)
	eng.SetModelSpec(modelSpec)

	// 8. Build submit options
	submitOpts := &agent.SubmitOptions{
		ChatID:          agentID,
		AbortController: abortCtrl,
		WorkingDir:      cfg.ParentWorkingDir,
		Metadata: map[string]interface{}{
			"agent_id":   agentID,
			"agent_type": def.AgentType,
		},
	}

	// OutputCallback drives two things off the engine's stream: event-log
	// recording (always) and progress forwarding (only when a callback is set).
	submitOpts.OutputCallback = func(output *agent.StreamOutput) {
		// Event-log recording: capture tool calls/results as causal events.
		switch output.Type {
		case agent.StreamOutputToolCall:
			eventLog.RecordToolCall(ToolCalledPayload{
				ToolName:  output.ToolName,
				ToolUseID: output.ID,
				Args:      output.ToolArgs,
			})
		case agent.StreamOutputToolResult:
			eventLog.RecordToolReturn(ToolReturnedPayload{
				ToolUseID:      output.ToolUseID,
				IsError:        output.IsError,
				ContentPreview: output.Content,
			})
		case agent.StreamOutputAskUser:
			// A sub-agent is asking the human a question. Route it to the user
			// watching the root chat; resolution is keyed by tool_use ID, so the
			// existing ResolveAskUser path unblocks this agent's wait.
			emitInteractive(rootChatID, agentID, output)
		}

		// Progress forwarding.
		if cfg.OnProgress == nil {
			return
		}
		evt := &ProgressEvent{
			AgentID: agentID,
			Data:    make(map[string]interface{}),
		}
		switch output.Type {
		case agent.StreamOutputToolCall:
			evt.Type = "tool_call"
			evt.Message = fmt.Sprintf("Agent %s: calling %s", agentID, output.ToolName)
		case agent.StreamOutputTextDelta:
			evt.Type = "status"
			evt.Message = fmt.Sprintf("Agent %s: generating response", agentID)
		default:
			evt.Type = "status"
			evt.Message = fmt.Sprintf("Agent %s: processing", agentID)
		}
		cfg.OnProgress(evt)
	}

	// 9. Execute
	response, err := eng.SubmitMessage(ctx, cfg.Prompt, submitOpts)
	duration := time.Since(startTime)

	if err != nil {
		failed := &RunResult{
			AgentID:    agentID,
			AgentType:  def.AgentType,
			Success:    false,
			DurationMs: duration.Milliseconds(),
			Status:     StatusFailed,
			Error:      err.Error(),
		}
		recordTerminalEvent(eventLog, failed)
		updateAgentMetadataStatus(cfg.DataDir, cfg.ParentChatID, agentID, failed.Status, startTime.Add(duration))
		emitTranscriptUpdate(rootChatID, agentID)
		return failed, nil
	}

	// 11. Check abort
	if abortCtrl.IsAborted() {
		aborted := &RunResult{
			AgentID:    agentID,
			AgentType:  def.AgentType,
			Success:    false,
			DurationMs: duration.Milliseconds(),
			Status:     StatusAborted,
			Error:      "agent aborted",
		}
		recordTerminalEvent(eventLog, aborted)
		updateAgentMetadataStatus(cfg.DataDir, cfg.ParentChatID, agentID, aborted.Status, startTime.Add(duration))
		emitTranscriptUpdate(rootChatID, agentID)
		return aborted, nil
	}

	// 12. Extract output
	output := extractOutput(response)

	// 13. Count tokens
	totalTokens := 0
	if response.Usage != nil {
		totalTokens = response.Usage.InputTokens + response.Usage.OutputTokens
	}

	// 14. Build result
	result := &RunResult{
		AgentID:      agentID,
		AgentType:    def.AgentType,
		Output:       output,
		Success:      response.StopReason != "aborted" && response.StopReason != "max_turns",
		DurationMs:   duration.Milliseconds(),
		TotalTokens:  totalTokens,
		ToolUseCount: len(response.ToolCalls),
		Status:       StatusCompleted,
	}

	// 14b. Structured-output capture. The submit_result tool call carries the
	// validated final answer in its Input; pull it from the response. The
	// free-text Output is kept as a human-readable fallback.
	if structuredMode {
		// Record any rejected submit_result attempts as explicit semantic events
		// (beyond the generic tool_returned the stream already captured).
		recordSchemaValidationFailures(eventLog, response)
		if structured := captureStructuredOutput(response); structured != nil {
			result.StructuredOutput = structured
			eventLog.RecordResultSubmitted(structured)
		} else if result.Success {
			// The agent finished without submitting a structured result
			// (e.g. ignored the directive). Surface this as a failure but keep
			// the free-text Output so the caller still has something usable.
			result.Success = false
			result.Error = "agent did not submit a structured result via submit_result"
		}
	}

	if response.StopReason == "max_turns" {
		result.Success = false
		result.Error = fmt.Sprintf("agent reached max turns: %d", engineCfg.MaxTurns)
		result.Output += fmt.Sprintf("\n[Agent reached max turns: %d]", engineCfg.MaxTurns)
	}

	recordTerminalEvent(eventLog, result)
	updateAgentMetadataStatus(cfg.DataDir, cfg.ParentChatID, agentID, result.Status, startTime.Add(duration))
	emitTranscriptUpdate(rootChatID, agentID)
	return result, nil
}

func updateAgentMetadataStatus(dataDir, parentChatID, agentID string, status SubAgentStatus, completedAt time.Time) {
	if dataDir == "" {
		return
	}
	metadata, err := ReadAgentMetadata(dataDir, parentChatID, agentID)
	if err != nil {
		return
	}
	metadata.Status = string(status)
	if !completedAt.IsZero() {
		metadata.CompletedAt = completedAt.Format(time.RFC3339)
	}
	_ = WriteAgentMetadata(dataDir, parentChatID, agentID, metadata)
}

// makeMailboxDrainHook returns the engine PreTurnHook for a sub-agent. At the
// top of each turn it drains the agent's mailbox, records a message_received
// event per message, and converts each into an injected context message. This
// is the only place the engine learns about mailboxes — engine.go stays
// subagent-free. With no mailbox traffic the hook returns nil (zero behavior
// change).
func makeMailboxDrainHook(agentID string, eventLog *EventLog) func(ctx context.Context) []*message.AgentMessage {
	return func(ctx context.Context) []*message.AgentMessage {
		mb := GlobalSubAgentRegistry.Mailbox(agentID)
		if mb == nil {
			return nil
		}
		msgs := mb.Drain()
		if len(msgs) == 0 {
			return nil
		}
		out := make([]*message.AgentMessage, 0, len(msgs))
		shutdownReason := ""
		for _, m := range msgs {
			if eventLog != nil {
				eventLog.RecordMessageReceived(MessageReceivedPayload{
					MessageID: m.ID,
					FromID:    m.FromID,
					FromName:  m.FromName,
					Kind:      m.Kind,
					Preview:   mailboxMessageText(m),
				})
			}
			out = append(out, mailboxMessageToAgentMessage(m))
			if shutdownReason == "" && isShutdownMessage(m) {
				from := m.FromName
				if from == "" {
					from = m.FromID
				}
				shutdownReason = fmt.Sprintf("shutdown requested by %s", from)
			}
		}
		// A shutdown request is a soft stop: the recipient model uses *this* turn
		// to wrap up (the wind-down guidance was injected above), and the abort
		// lands at the next turn's checkpoint — engine.go checks IsAborted before
		// calling this hook, so the current turn still runs to completion.
		if shutdownReason != "" {
			agent.GlobalRunRegistry.AbortAllForChat(agentID, shutdownReason)
		}
		return out
	}
}

// isShutdownMessage reports whether a message is a structured shutdown request.
func isShutdownMessage(m *Message) bool {
	return m.Kind == MessageKindStructured && structuredType(m.Structured) == StructuredTypeShutdown
}

// mailboxMessageText renders a message's body as plain text, whether free-text
// or structured. Structured shutdown requests are rendered as explicit
// wind-down guidance instead of raw JSON.
func mailboxMessageText(m *Message) string {
	if m.Kind == MessageKindStructured {
		if structuredType(m.Structured) == StructuredTypeShutdown {
			return shutdownGuidanceText(m)
		}
		if len(m.Structured) > 0 {
			return string(m.Structured)
		}
	}
	return m.Text
}

// shutdownGuidanceText renders a shutdown request as an instruction the
// recipient model can act on. It gets this one turn to finish; the run is
// aborted at the next checkpoint (see makeMailboxDrainHook).
func shutdownGuidanceText(m *Message) string {
	var b strings.Builder
	b.WriteString("You have received a shutdown request. Stop starting new work, ")
	b.WriteString("summarize what you have, and return your final result on this turn — you will not get another turn.")
	if reason := structuredReason(m.Structured); reason != "" {
		b.WriteString("\nReason: ")
		b.WriteString(reason)
	}
	if m.Text != "" {
		b.WriteString("\nNote: ")
		b.WriteString(m.Text)
	}
	return b.String()
}

// mailboxMessageToAgentMessage formats an inbound mailbox message as a meta user
// message so the model reads it as inbound context without it surfacing in the
// visible transcript.
func mailboxMessageToAgentMessage(m *Message) *message.AgentMessage {
	from := m.FromName
	if from == "" {
		from = m.FromID
	}
	content := fmt.Sprintf("[message from %s]\n%s", from, mailboxMessageText(m))
	return &message.AgentMessage{
		ID:        uuid.NewString(),
		Type:      "user",
		Role:      "user",
		IsMeta:    true,
		Content:   content,
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{
			{Type: string(message.ContentBlockTypeText), Text: content},
		},
	}
}

// recordTerminalEvent appends the final EventAgentTerminated derived from a
// RunResult. The resulting state is recoverable via Replay.
func recordTerminalEvent(log *EventLog, r *RunResult) {
	if log == nil || r == nil {
		return
	}
	log.RecordTerminal(AgentTerminatedPayload{
		Status:       r.Status,
		Error:        r.Error,
		DurationMs:   r.DurationMs,
		TotalTokens:  r.TotalTokens,
		ToolUseCount: r.ToolUseCount,
	})
}

// recordSchemaValidationFailures emits a schema_validation_failed event for each
// errored submit_result tool call in the response.
func recordSchemaValidationFailures(log *EventLog, resp *agent.AgentResponse) {
	if log == nil || resp == nil {
		return
	}
	for _, tc := range resp.ToolCalls {
		if tc == nil || tc.ToolName != submitResultToolName {
			continue
		}
		if tc.Result != nil && tc.Result.IsError {
			log.RecordSchemaValidationFailed(tc.Result.ErrorMessage)
		}
	}
}

// captureStructuredOutput returns the arguments of the last successful
// submit_result tool call in the response, marshaled to JSON, or nil if the
// agent never called it.
func captureStructuredOutput(resp *agent.AgentResponse) json.RawMessage {
	if resp == nil {
		return nil
	}
	for i := len(resp.ToolCalls) - 1; i >= 0; i-- {
		tc := resp.ToolCalls[i]
		if tc == nil || tc.ToolName != submitResultToolName {
			continue
		}
		// Only accept a call whose validation passed (non-error result).
		if tc.Result != nil && tc.Result.IsError {
			continue
		}
		raw, err := json.Marshal(tc.Input)
		if err != nil {
			slog.Warn("sub-agent: failed to marshal submit_result input", "error", err)
			return nil
		}
		return raw
	}
	return nil
}

// extractOutput collects text content from the agent response messages.
func extractOutput(resp *agent.AgentResponse) string {
	if resp == nil {
		return ""
	}

	var sb strings.Builder
	for _, msg := range resp.Messages {
		if msg.Type == string(agent.MessageTypeAssistant) {
			// Use ContentBlocks if available
			if len(msg.ContentBlocks) > 0 {
				for _, block := range msg.ContentBlocks {
					if string(block.Type) == string(message.ContentBlockTypeText) && block.Text != "" {
						sb.WriteString(block.Text)
						sb.WriteString("\n")
					}
				}
			} else if msg.Content != "" {
				sb.WriteString(msg.Content)
				sb.WriteString("\n")
			}
		}
	}
	return sb.String()
}
