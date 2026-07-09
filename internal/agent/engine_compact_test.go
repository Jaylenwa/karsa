package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

func TestSubmitInputDoesNotDuplicateUserMessageWhenBudgetNeedsNoOpCompact(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("KARSA_DATA_DIR", dataDir)
	t.Setenv("KARSA_CONFIG_DIR", dataDir)
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat"
	sandboxPath := filepath.Join(dataDir, "sandbox")
	if err := os.MkdirAll(sandboxPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SessionsManager().CreateSession(chatID, "", "", string(types.SessionTypeChat), "", "", sandboxPath); err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{
			ID:          chatID,
			Messages:    nil,
			SessionType: string(types.SessionTypeChat),
			SandboxPath: sandboxPath,
		}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultEngineConfig()
	cfg.Model = "test-model"
	cfg.DefaultRequestOutputTokenLimit = 4_096
	cfg.CompactConfig = &CompactConfig{
		Enabled:                true,
		Auto:                   true,
		ContextWindow:          4_096,
		OutputTokenReservation: 4_096,
		TriggerRatio:           compact.DefaultTriggerRatio,
		TargetRatio:            compact.DefaultTargetRatio,
		PreserveRecentTurns:    compact.DefaultPreserveTurns,
	}
	engine := NewEngine(cfg, compactNoOpClient{}, tools.NewRegistry(), store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{
		Name:             "test-model",
		OutputTokenLimit: 4_096,
		ContextWindow:    4_096,
	})

	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "你好啊"}, &SubmitOptions{
		ChatID:        chatID,
		UserMessageID: "user-1",
	}); err != nil {
		t.Fatal(err)
	}

	transcript, err := store.SessionsManager().GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}

	counts := map[string]int{}
	for _, msg := range transcript {
		counts[msg.ID]++
	}
	if counts["user-1"] != 1 {
		t.Fatalf("user message count = %d, want 1; transcript ids = %#v", counts["user-1"], transcriptIDs(transcript))
	}
	if counts["user-1:file-history"] != 1 {
		t.Fatalf("snapshot count = %d, want 1; transcript ids = %#v", counts["user-1:file-history"], transcriptIDs(transcript))
	}

	visible, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	visibleCounts := map[string]int{}
	for _, msg := range visible {
		visibleCounts[msg.ID]++
	}
	if visibleCounts["user-1"] != 1 {
		t.Fatalf("visible user count = %d, want 1", visibleCounts["user-1"])
	}
}

func TestSubmitInputStoresAssistantUsage(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "usage-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	engine := NewEngine(DefaultEngineConfig(), compactNoOpClient{}, tools.NewRegistry(), store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "test-model", OutputTokenLimit: 4_096, ContextWindow: 100_000})

	resp, err := engine.SubmitInput(context.Background(), &UserInput{Text: "hello"}, &SubmitOptions{ChatID: chatID})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Usage == nil || resp.Usage.InputTokens != 10 || resp.Usage.OutputTokens != 1 {
		t.Fatalf("response usage = %#v, want input=10 output=1", resp.Usage)
	}

	stateSnapshot, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	msgs := stateSnapshot.Chats[chatID].Messages
	assistant := msgs[len(msgs)-1]
	if assistant.Type != string(MessageTypeAssistant) {
		t.Fatalf("last message type = %q, want assistant", assistant.Type)
	}
	if assistant.Usage == nil || assistant.Usage.InputTokens != 10 || assistant.Usage.OutputTokens != 1 {
		t.Fatalf("assistant usage = %#v, want input=10 output=1", assistant.Usage)
	}
}

func TestSubmitInputDoesNotPersistEmptyAssistantResponse(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "empty-response-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	engine := NewEngine(DefaultEngineConfig(), emptyResponseClient{}, tools.NewRegistry(), store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "test-model", OutputTokenLimit: 4_096, ContextWindow: 100_000})

	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "hello"}, &SubmitOptions{ChatID: chatID}); err == nil {
		t.Fatal("SubmitInput succeeded, want empty response error")
	} else if !strings.Contains(err.Error(), "模型服务返回了空响应") {
		t.Fatalf("error = %q, want model-provider empty response message", err)
	}

	stateSnapshot, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range stateSnapshot.Chats[chatID].Messages {
		if msg.Type == string(MessageTypeAssistant) {
			t.Fatalf("persisted assistant message %#v, want none", msg)
		}
	}
}

func TestSubmitInputDoesNotPersistThinkingOnlyAssistantResponse(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "thinking-only-response-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	engine := NewEngine(DefaultEngineConfig(), thinkingOnlyClient{}, tools.NewRegistry(), store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "test-model", OutputTokenLimit: 4_096, ContextWindow: 100_000})

	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "hello"}, &SubmitOptions{ChatID: chatID}); err == nil {
		t.Fatal("SubmitInput succeeded, want empty response error")
	} else if !strings.Contains(err.Error(), "模型服务返回了空响应") {
		t.Fatalf("error = %q, want model-provider empty response message", err)
	}

	stateSnapshot, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range stateSnapshot.Chats[chatID].Messages {
		if msg.Type == string(MessageTypeAssistant) {
			t.Fatalf("persisted assistant message %#v, want none", msg)
		}
	}
}

func TestSubmitInputStoresUsagePerAssistantMessageAcrossToolLoop(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "usage-tool-loop"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), usageTestTool{}); err != nil {
		t.Fatal(err)
	}

	client := &usageToolLoopClient{}
	engine := NewEngine(DefaultEngineConfig(), client, registry, store, &types.ToolPermissionContext{
		Profile: types.PermissionProfileFullAccess,
	})
	engine.SetModelSpec(&llm.ModelSpec{
		Name:             "test-model",
		OutputTokenLimit: 4_096,
		ContextWindow:    100_000,
		Compat:           llm.ModelCompatConfig{SupportsTools: true},
	})

	resp, err := engine.SubmitInput(context.Background(), &UserInput{Text: "call tool"}, &SubmitOptions{ChatID: chatID})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Usage == nil || resp.Usage.InputTokens != 30 || resp.Usage.OutputTokens != 4 {
		t.Fatalf("response usage = %#v, want summed input=30 output=4", resp.Usage)
	}

	stateSnapshot, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	var assistantUsages []*message.TokenUsage
	for _, msg := range stateSnapshot.Chats[chatID].Messages {
		if msg.Type == string(MessageTypeAssistant) {
			assistantUsages = append(assistantUsages, msg.Usage)
		}
	}
	if len(assistantUsages) != 2 {
		t.Fatalf("assistant messages = %d, want 2", len(assistantUsages))
	}
	if assistantUsages[0] == nil || assistantUsages[0].InputTokens != 11 || assistantUsages[0].OutputTokens != 1 {
		t.Fatalf("first assistant usage = %#v, want input=11 output=1", assistantUsages[0])
	}
	if assistantUsages[1] == nil || assistantUsages[1].InputTokens != 19 || assistantUsages[1].OutputTokens != 3 {
		t.Fatalf("second assistant usage = %#v, want input=19 output=3", assistantUsages[1])
	}
}

func TestSubmitInputRetriesTransientEmptyResponseAfterToolResult(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "transient-empty-after-tool"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), usageTestTool{}); err != nil {
		t.Fatal(err)
	}

	client := &transientEmptyAfterToolClient{}
	engine := NewEngine(DefaultEngineConfig(), client, registry, store, &types.ToolPermissionContext{
		Profile: types.PermissionProfileFullAccess,
	})
	engine.SetModelSpec(&llm.ModelSpec{
		Name:             "test-model",
		OutputTokenLimit: 4_096,
		ContextWindow:    100_000,
		Compat:           llm.ModelCompatConfig{SupportsTools: true},
	})

	resp, err := engine.SubmitInput(context.Background(), &UserInput{Text: "call tool"}, &SubmitOptions{ChatID: chatID})
	if err != nil {
		t.Fatal(err)
	}
	if client.calls != 3 {
		t.Fatalf("client calls = %d, want retry to make 3 calls", client.calls)
	}
	if resp.StopReason != string(llm.StopReasonEndTurn) {
		t.Fatalf("stop reason = %q, want end_turn", resp.StopReason)
	}

	stateSnapshot, err := store.GetState()
	if err != nil {
		t.Fatal(err)
	}
	var assistantTexts []string
	for _, msg := range stateSnapshot.Chats[chatID].Messages {
		if msg.Type != string(MessageTypeAssistant) {
			continue
		}
		for _, block := range msg.ContentBlocks {
			if block.Type == string(message.ContentBlockTypeText) {
				assistantTexts = append(assistantTexts, block.Text)
			}
		}
	}
	if len(assistantTexts) != 1 || assistantTexts[0] != "done" {
		t.Fatalf("assistant texts = %#v, want only final response", assistantTexts)
	}
}

func TestSubmitInputEmitsContextCompactionEventBeforeAutoCompact(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "auto-compact-event"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{
			{ID: "u1", Type: string(MessageTypeUser), Role: string(MessageTypeUser), Content: strings.Repeat("old history ", 10_000)},
			{ID: "a1", Type: string(MessageTypeAssistant), Role: string(MessageTypeAssistant), Content: strings.Repeat("old reply ", 10_000)},
		}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultEngineConfig()
	cfg.Model = "test-model"
	cfg.CompactConfig = &CompactConfig{
		Enabled:                true,
		Auto:                   true,
		ContextWindow:          10_000,
		OutputTokenReservation: 1_000,
		TriggerRatio:           compact.DefaultTriggerRatio,
		TargetRatio:            compact.DefaultTargetRatio,
		PreserveRecentTurns:    compact.DefaultPreserveTurns,
	}
	engine := NewEngine(cfg, compactNoOpClient{}, tools.NewRegistry(), store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "test-model", OutputTokenLimit: 1_000, ContextWindow: 10_000})

	var events []StreamOutputType
	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "latest"}, &SubmitOptions{
		ChatID: chatID,
		OutputCallback: func(output *StreamOutput) {
			events = append(events, output.Type)
		},
	}); err != nil {
		t.Fatal(err)
	}

	if len(events) < 2 {
		t.Fatalf("events = %#v, want compaction then text", events)
	}
	if events[0] != StreamOutputContextCompaction {
		t.Fatalf("first event = %s, want %s; events=%#v", events[0], StreamOutputContextCompaction, events)
	}
}

func TestSubmitInputEmitsContextCompactionEventAfterOverflow(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "overflow-compact-event"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{
			{ID: "u1", Type: string(MessageTypeUser), Role: string(MessageTypeUser), Content: strings.Repeat("old history ", 5_000)},
			{ID: "a1", Type: string(MessageTypeAssistant), Role: string(MessageTypeAssistant), Content: strings.Repeat("old reply ", 5_000)},
		}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultEngineConfig()
	cfg.Model = "test-model"
	cfg.CompactConfig = &CompactConfig{
		Enabled:                true,
		Auto:                   true,
		ContextWindow:          100_000,
		OutputTokenReservation: 1_000,
		TriggerRatio:           compact.DefaultTriggerRatio,
		TargetRatio:            compact.DefaultTargetRatio,
		PreserveRecentTurns:    compact.DefaultPreserveTurns,
	}
	client := &overflowOnceClient{}
	engine := NewEngine(cfg, client, tools.NewRegistry(), store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "test-model", OutputTokenLimit: 1_000, ContextWindow: 100_000})

	var events []StreamOutputType
	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "latest"}, &SubmitOptions{
		ChatID: chatID,
		OutputCallback: func(output *StreamOutput) {
			events = append(events, output.Type)
		},
	}); err != nil {
		t.Fatal(err)
	}

	if client.calls != 3 {
		t.Fatalf("client calls = %d, want 3 (overflow, summary, retry)", client.calls)
	}
	if len(events) < 2 || events[0] != StreamOutputContextCompaction {
		t.Fatalf("events = %#v, want compaction event before retry text", events)
	}
}

func TestResolveRequestOutputTokenLimitDefaultsAndClampsToModelOutput(t *testing.T) {
	highOutput := &llm.ModelSpec{Name: "high-output", OutputTokenLimit: 131_100, ContextWindow: 204_800}
	if got := resolveRequestOutputTokenLimit(0, highOutput); got != DefaultRequestOutputTokenLimit {
		t.Fatalf("default request output token limit = %d, want %d", got, DefaultRequestOutputTokenLimit)
	}
	if got := resolveOutputTokenReservation(0, 0, highOutput); got != DefaultRequestOutputTokenLimit {
		t.Fatalf("default compact reservation = %d, want %d", got, DefaultRequestOutputTokenLimit)
	}
	if got := resolveOutputTokenReservation(32_000, 0, highOutput); got != 32_000 {
		t.Fatalf("explicit compact reservation = %d, want 32000", got)
	}

	lowOutput := &llm.ModelSpec{Name: "low-output", OutputTokenLimit: 4_096, ContextWindow: 100_000}
	if got := resolveRequestOutputTokenLimit(0, lowOutput); got != 4_096 {
		t.Fatalf("low-output request output token limit = %d, want 4096", got)
	}
	if got := resolveOutputTokenReservation(32_000, 0, lowOutput); got != 4_096 {
		t.Fatalf("low-output compact reservation = %d, want 4096", got)
	}
}

func TestSwitchClientDoesNotOverwriteConfiguredRequestOutputTokenLimit(t *testing.T) {
	cfg := DefaultEngineConfig()
	cfg.DefaultRequestOutputTokenLimit = DefaultRequestOutputTokenLimit
	engine := NewEngine(cfg, compactNoOpClient{}, tools.NewRegistry(), state.NewInMemoryStore(), &types.ToolPermissionContext{})

	engine.SwitchClient(compactNoOpClient{}, &llm.ModelSpec{Name: "huge-output", OutputTokenLimit: 131_100, ContextWindow: 204_800})

	if got := engine.config.DefaultRequestOutputTokenLimit; got != DefaultRequestOutputTokenLimit {
		t.Fatalf("engine request output token limit = %d, want %d", got, DefaultRequestOutputTokenLimit)
	}
	if got := engine.modelSwitch.config.DefaultRequestOutputTokenLimit; got != DefaultRequestOutputTokenLimit {
		t.Fatalf("model switcher request output token limit = %d, want %d", got, DefaultRequestOutputTokenLimit)
	}
}

func TestSubmitInputSendsDefaultRequestOutputTokenLimitForPlainChat(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "max-tokens-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	client := &captureRequestOutputTokenLimitClient{}
	engine := NewEngine(DefaultEngineConfig(), client, tools.NewRegistry(), store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "high-output", OutputTokenLimit: 131_100, ContextWindow: 204_800})

	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "hello"}, &SubmitOptions{ChatID: chatID}); err != nil {
		t.Fatal(err)
	}
	if client.maxTokens != DefaultRequestOutputTokenLimit {
		t.Fatalf("request output token limit = %d, want %d", client.maxTokens, DefaultRequestOutputTokenLimit)
	}
}

func TestAutoOutputBudgetRaisesWhenToolsAreAvailable(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "tool-budget-max-tokens-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	client := &captureRequestOutputTokenLimitClient{}
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), usageTestTool{}); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(DefaultEngineConfig(), client, registry, store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{
		Name:             "high-output",
		OutputTokenLimit: 131_100,
		ContextWindow:    204_800,
		Compat:           llm.ModelCompatConfig{SupportsTools: true},
	})

	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "hello"}, &SubmitOptions{ChatID: chatID}); err != nil {
		t.Fatal(err)
	}
	if client.maxTokens != ToolUseOutputTokenLimit {
		t.Fatalf("request output token limit = %d, want %d", client.maxTokens, ToolUseOutputTokenLimit)
	}
}

func TestAutoOutputBudgetRaisesForLargeGeneration(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "large-generation-max-tokens-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	client := &captureRequestOutputTokenLimitClient{}
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), usageTestTool{}); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(DefaultEngineConfig(), client, registry, store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{
		Name:             "high-output",
		OutputTokenLimit: 131_100,
		ContextWindow:    204_800,
		Compat:           llm.ModelCompatConfig{SupportsTools: true},
	})

	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "生成一个完整 HTML 文件"}, &SubmitOptions{ChatID: chatID}); err != nil {
		t.Fatal(err)
	}
	if client.maxTokens != LargeGenerationOutputTokenLimit {
		t.Fatalf("request output token limit = %d, want %d", client.maxTokens, LargeGenerationOutputTokenLimit)
	}
}

func TestTruncatedToolCallRetriesWithLargerBudgetBeforeExecutingTool(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "truncated-tool-retry-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	client := &truncatedToolRetryClient{}
	tool := &recordingUsageTestTool{}
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(DefaultEngineConfig(), client, registry, store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{
		Name:             "high-output",
		OutputTokenLimit: 131_100,
		ContextWindow:    204_800,
		Compat:           llm.ModelCompatConfig{SupportsTools: true},
	})

	var toolCallEvents int
	response, err := engine.SubmitInput(context.Background(), &UserInput{Text: "生成一个完整 HTML 文件"}, &SubmitOptions{
		ChatID: chatID,
		OutputCallback: func(output *StreamOutput) {
			if output.Type == StreamOutputToolCall {
				toolCallEvents++
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.StopReason != string(llm.StopReasonEndTurn) {
		t.Fatalf("stop reason = %q, want end_turn", response.StopReason)
	}
	if client.calls != 4 {
		t.Fatalf("client calls = %d, want 4", client.calls)
	}
	wantBudgets := []int{LargeGenerationOutputTokenLimit, RetryOutputTokenLimit, 131_100, LargeGenerationOutputTokenLimit}
	if fmt.Sprint(client.maxTokensHistory) != fmt.Sprint(wantBudgets) {
		t.Fatalf("max token history = %v, want %v", client.maxTokensHistory, wantBudgets)
	}
	if tool.calls != 1 {
		t.Fatalf("tool calls = %d, want 1", tool.calls)
	}
	if got := tool.lastInput["value"]; got != "ok" {
		t.Fatalf("tool input value = %#v, want ok", got)
	}
	if toolCallEvents != 1 {
		t.Fatalf("tool_call events = %d, want 1", toolCallEvents)
	}
}

func TestIncompleteToolCallAtOutputLimitRetriesBeforeExecutingTool(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "incomplete-tool-output-limit-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	client := &incompleteToolAtLimitClient{}
	tool := &recordingUsageTestTool{}
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(DefaultEngineConfig(), client, registry, store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{
		Name:             "high-output",
		OutputTokenLimit: 131_100,
		ContextWindow:    204_800,
		Compat:           llm.ModelCompatConfig{SupportsTools: true},
	})

	var toolCallEvents int
	response, err := engine.SubmitInput(context.Background(), &UserInput{Text: "请写一个文件"}, &SubmitOptions{
		ChatID: chatID,
		OutputCallback: func(output *StreamOutput) {
			if output.Type == StreamOutputToolCall {
				toolCallEvents++
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.StopReason != string(llm.StopReasonEndTurn) {
		t.Fatalf("stop reason = %q, want end_turn", response.StopReason)
	}
	wantBudgets := []int{ToolUseOutputTokenLimit, RetryOutputTokenLimit, ToolUseOutputTokenLimit}
	if fmt.Sprint(client.maxTokensHistory) != fmt.Sprint(wantBudgets) {
		t.Fatalf("max token history = %v, want %v", client.maxTokensHistory, wantBudgets)
	}
	if tool.calls != 1 {
		t.Fatalf("tool calls = %d, want 1", tool.calls)
	}
	if got := tool.lastInput["value"]; got != "ok" {
		t.Fatalf("tool input value = %#v, want ok", got)
	}
	if toolCallEvents != 1 {
		t.Fatalf("tool_call events = %d, want 1", toolCallEvents)
	}
}

func TestSubmitInputClampsDefaultRequestOutputTokenLimitToLowModelOutput(t *testing.T) {
	store := state.NewInMemoryStore()
	const chatID = "low-output-max-tokens-chat"
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	client := &captureRequestOutputTokenLimitClient{}
	engine := NewEngine(DefaultEngineConfig(), client, tools.NewRegistry(), store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "low-output", OutputTokenLimit: 4_096, ContextWindow: 100_000})

	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "hello"}, &SubmitOptions{ChatID: chatID}); err != nil {
		t.Fatal(err)
	}
	if client.maxTokens != 4_096 {
		t.Fatalf("request output token limit = %d, want 4096", client.maxTokens)
	}
}

func TestSubmitInputSendsWorkingContextAfterCompaction(t *testing.T) {
	dataDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	const chatID = "working-context-after-compact"
	if _, err := store.SessionsManager().CreateSession(chatID, "", "", string(types.SessionTypeChat), "", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := sessions.SaveSessionTodos(dataDir, chatID, []sessions.TodoItem{
		{Content: "Survive compact", Status: "in_progress", Priority: "high"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(func(s *state.AppState) *state.AppState {
		s.Chats[chatID] = &state.Chat{ID: chatID, Messages: []*message.AgentMessage{
			{ID: "u1", Type: string(MessageTypeUser), Role: string(MessageTypeUser), Content: strings.Repeat("old history ", 10_000)},
			{ID: "a1", Type: string(MessageTypeAssistant), Role: string(MessageTypeAssistant), Content: strings.Repeat("old reply ", 10_000)},
		}}
		return s
	}); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultEngineConfig()
	cfg.Model = "test-model"
	cfg.CompactConfig = &CompactConfig{
		Enabled:                true,
		Auto:                   true,
		ContextWindow:          10_000,
		OutputTokenReservation: 1_000,
		TriggerRatio:           compact.DefaultTriggerRatio,
		TargetRatio:            compact.DefaultTargetRatio,
		PreserveRecentTurns:    compact.DefaultPreserveTurns,
	}
	client := &captureMessagesClient{}
	engine := NewEngine(cfg, client, tools.NewRegistry(), store, &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "test-model", OutputTokenLimit: 1_000, ContextWindow: 10_000})

	if _, err := engine.SubmitInput(context.Background(), &UserInput{Text: "latest"}, &SubmitOptions{
		ChatID:  chatID,
		DataDir: dataDir,
	}); err != nil {
		t.Fatal(err)
	}

	var found bool
	for _, msg := range client.messages {
		if strings.Contains(msg.Content(), "Survive compact") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("working todo context not sent after compact; messages=%d", len(client.messages))
	}
}

func transcriptIDs(messages []*sessions.TranscriptMessage) []string {
	out := make([]string, 0, len(messages))
	for _, msg := range messages {
		out = append(out, msg.ID)
	}
	return out
}

type compactNoOpClient struct{}

func (compactNoOpClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	return &compactNoOpStream{blocks: []llm.ContentBlock{&llm.TextBlock{Text: "你好"}}}, nil
}

func (compactNoOpClient) Name() string { return "compact-no-op" }

func (compactNoOpClient) Available(context.Context) error { return nil }

type compactNoOpStream struct {
	blocks []llm.ContentBlock
	index  int
}

func (s *compactNoOpStream) Next(context.Context) (llm.ContentBlock, error) {
	if s.index >= len(s.blocks) {
		return nil, io.EOF
	}
	block := s.blocks[s.index]
	s.index++
	return block, nil
}

func (s *compactNoOpStream) Usage() *llm.Usage {
	return &llm.Usage{InputTokens: 10, OutputTokens: 1}
}

func (s *compactNoOpStream) Stop() llm.StopReason { return llm.StopReasonEndTurn }

func (s *compactNoOpStream) ContentBlocks() []llm.ContentBlock { return s.blocks }

type overflowOnceClient struct {
	calls int
}

func (c *overflowOnceClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	c.calls++
	if c.calls == 1 {
		return nil, fmt.Errorf("context length exceeded")
	}
	return &usageStream{
		blocks: []llm.ContentBlock{&llm.TextBlock{Text: "ok"}},
		usage:  llm.Usage{InputTokens: 10, OutputTokens: 1},
		stop:   llm.StopReasonEndTurn,
	}, nil
}

func (c *overflowOnceClient) Name() string { return "overflow-once" }

func (c *overflowOnceClient) Available(context.Context) error { return nil }

type captureRequestOutputTokenLimitClient struct {
	maxTokens        int
	maxTokensHistory []int
}

func (c *captureRequestOutputTokenLimitClient) Chat(_ context.Context, _ []llm.Message, opts *llm.ChatOptions) (llm.MessageStream, error) {
	if opts != nil {
		c.maxTokens = opts.MaxOutputTokens
		c.maxTokensHistory = append(c.maxTokensHistory, opts.MaxOutputTokens)
	}
	return &usageStream{
		blocks: []llm.ContentBlock{&llm.TextBlock{Text: "ok"}},
		usage:  llm.Usage{InputTokens: 10, OutputTokens: 1},
		stop:   llm.StopReasonEndTurn,
	}, nil
}

func (c *captureRequestOutputTokenLimitClient) Name() string { return "capture-max-tokens" }

func (c *captureRequestOutputTokenLimitClient) Available(context.Context) error { return nil }

type emptyResponseClient struct{}

func (emptyResponseClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	return &usageStream{
		blocks: nil,
		usage:  llm.Usage{InputTokens: 10, OutputTokens: 0},
		stop:   llm.StopReasonEndTurn,
	}, nil
}

func (emptyResponseClient) Name() string { return "empty-response" }

func (emptyResponseClient) Available(context.Context) error { return nil }

type thinkingOnlyClient struct{}

func (thinkingOnlyClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	return &usageStream{
		blocks: []llm.ContentBlock{&llm.ThinkingBlock{Thinking: "private"}},
		usage:  llm.Usage{InputTokens: 10, OutputTokens: 1},
		stop:   llm.StopReasonEndTurn,
	}, nil
}

func (thinkingOnlyClient) Name() string { return "thinking-only" }

func (thinkingOnlyClient) Available(context.Context) error { return nil }

type usageToolLoopClient struct {
	calls int
}

func (c *usageToolLoopClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	c.calls++
	if c.calls == 1 {
		return &usageStream{
			blocks: []llm.ContentBlock{&llm.ToolUseBlock{
				ID:       "tool-1",
				ToolName: "UsageTest",
				Input:    map[string]interface{}{"value": "ok"},
			}},
			usage: llm.Usage{InputTokens: 11, OutputTokens: 1},
			stop:  llm.StopReasonToolUse,
		}, nil
	}
	return &usageStream{
		blocks: []llm.ContentBlock{&llm.TextBlock{Text: "done"}},
		usage:  llm.Usage{InputTokens: 19, OutputTokens: 3},
		stop:   llm.StopReasonEndTurn,
	}, nil
}

func (c *usageToolLoopClient) Name() string { return "usage-tool-loop" }

func (c *usageToolLoopClient) Available(context.Context) error { return nil }

type transientEmptyAfterToolClient struct {
	calls int
}

func (c *transientEmptyAfterToolClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	c.calls++
	switch c.calls {
	case 1:
		return &usageStream{
			blocks: []llm.ContentBlock{&llm.ToolUseBlock{
				ID:       "tool-1",
				ToolName: "UsageTest",
				Input:    map[string]interface{}{"value": "ok"},
			}},
			usage: llm.Usage{InputTokens: 11, OutputTokens: 1},
			stop:  llm.StopReasonToolUse,
		}, nil
	case 2:
		return &usageStream{
			blocks: nil,
			usage:  llm.Usage{},
			stop:   llm.StopReason("other"),
		}, nil
	default:
		return &usageStream{
			blocks: []llm.ContentBlock{&llm.TextBlock{Text: "done"}},
			usage:  llm.Usage{InputTokens: 19, OutputTokens: 3},
			stop:   llm.StopReasonEndTurn,
		}, nil
	}
}

func (c *transientEmptyAfterToolClient) Name() string { return "transient-empty-after-tool" }

func (c *transientEmptyAfterToolClient) Available(context.Context) error { return nil }

type truncatedToolRetryClient struct {
	calls            int
	maxTokensHistory []int
}

func (c *truncatedToolRetryClient) Chat(_ context.Context, _ []llm.Message, opts *llm.ChatOptions) (llm.MessageStream, error) {
	c.calls++
	maxTokens := 0
	if opts != nil {
		maxTokens = opts.MaxOutputTokens
	}
	c.maxTokensHistory = append(c.maxTokensHistory, maxTokens)
	if c.calls <= 2 {
		return &usageStream{
			blocks: []llm.ContentBlock{&llm.ToolUseBlock{
				ID:       fmt.Sprintf("truncated-%d", c.calls),
				ToolName: "UsageTest",
				Input:    map[string]interface{}{},
			}},
			usage: llm.Usage{InputTokens: 10, OutputTokens: maxTokens},
			stop:  llm.StopReasonMaxTokens,
		}, nil
	}
	if c.calls == 3 {
		return &usageStream{
			blocks: []llm.ContentBlock{&llm.ToolUseBlock{
				ID:       "complete-tool",
				ToolName: "UsageTest",
				Input:    map[string]interface{}{"value": "ok"},
			}},
			usage: llm.Usage{InputTokens: 10, OutputTokens: 10},
			stop:  llm.StopReasonToolUse,
		}, nil
	}
	return &usageStream{
		blocks: []llm.ContentBlock{&llm.TextBlock{Text: "done"}},
		usage:  llm.Usage{InputTokens: 12, OutputTokens: 1},
		stop:   llm.StopReasonEndTurn,
	}, nil
}

func (c *truncatedToolRetryClient) Name() string { return "truncated-tool-retry" }

func (c *truncatedToolRetryClient) Available(context.Context) error { return nil }

type incompleteToolAtLimitClient struct {
	calls            int
	maxTokensHistory []int
}

func (c *incompleteToolAtLimitClient) Chat(_ context.Context, _ []llm.Message, opts *llm.ChatOptions) (llm.MessageStream, error) {
	c.calls++
	maxTokens := 0
	if opts != nil {
		maxTokens = opts.MaxOutputTokens
	}
	c.maxTokensHistory = append(c.maxTokensHistory, maxTokens)
	if c.calls == 1 {
		return &usageStream{
			blocks: []llm.ContentBlock{&llm.ToolUseBlock{
				ID:       "incomplete-tool",
				ToolName: "UsageTest",
				Input:    map[string]interface{}{},
			}},
			usage: llm.Usage{InputTokens: 10, OutputTokens: maxTokens},
			stop:  llm.StopReasonToolUse,
		}, nil
	}
	if c.calls == 2 {
		return &usageStream{
			blocks: []llm.ContentBlock{&llm.ToolUseBlock{
				ID:       "complete-tool",
				ToolName: "UsageTest",
				Input:    map[string]interface{}{"value": "ok"},
			}},
			usage: llm.Usage{InputTokens: 10, OutputTokens: 10},
			stop:  llm.StopReasonToolUse,
		}, nil
	}
	return &usageStream{
		blocks: []llm.ContentBlock{&llm.TextBlock{Text: "done"}},
		usage:  llm.Usage{InputTokens: 12, OutputTokens: 1},
		stop:   llm.StopReasonEndTurn,
	}, nil
}

func (c *incompleteToolAtLimitClient) Name() string { return "incomplete-tool-at-limit" }

func (c *incompleteToolAtLimitClient) Available(context.Context) error { return nil }

type usageStream struct {
	blocks []llm.ContentBlock
	usage  llm.Usage
	stop   llm.StopReason
	index  int
}

func (s *usageStream) Next(context.Context) (llm.ContentBlock, error) {
	if s.index >= len(s.blocks) {
		return nil, io.EOF
	}
	block := s.blocks[s.index]
	s.index++
	return block, nil
}

func (s *usageStream) Usage() *llm.Usage { return &s.usage }

func (s *usageStream) Stop() llm.StopReason { return s.stop }

func (s *usageStream) ContentBlocks() []llm.ContentBlock { return s.blocks }

type usageTestTool struct{}

func (usageTestTool) Name() string { return "UsageTest" }

func (usageTestTool) Description(context.Context) (string, error) { return "usage test", nil }

func (usageTestTool) Category() tools.ToolCategory { return tools.CategoryText }

func (usageTestTool) Call(context.Context, map[string]interface{}, *tools.CallOptions) (*tools.ToolResult, error) {
	return tools.NewToolResult(map[string]string{"result": "ok"}), nil
}

func (usageTestTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"object","properties":{"value":{"type":"string"}}}`), nil
}

func (usageTestTool) IsConcurrencySafe(map[string]interface{}) bool { return true }

func (usageTestTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.AlwaysSafePermissionSpec()
}

type recordingUsageTestTool struct {
	calls     int
	lastInput map[string]interface{}
}

func (t *recordingUsageTestTool) Name() string { return "UsageTest" }

func (t *recordingUsageTestTool) Description(context.Context) (string, error) {
	return "usage test", nil
}

func (t *recordingUsageTestTool) Category() tools.ToolCategory { return tools.CategoryText }

func (t *recordingUsageTestTool) Call(_ context.Context, input map[string]interface{}, _ *tools.CallOptions) (*tools.ToolResult, error) {
	t.calls++
	t.lastInput = input
	return tools.NewToolResult(map[string]string{"result": "ok"}), nil
}

func (t *recordingUsageTestTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"object","properties":{"value":{"type":"string"}},"required":["value"]}`), nil
}

func (t *recordingUsageTestTool) IsConcurrencySafe(map[string]interface{}) bool { return true }

func (t *recordingUsageTestTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.AlwaysSafePermissionSpec()
}
