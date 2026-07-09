package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/token"
	"github.com/jaylen/karsa/internal/tools"
)

func TestPreprocessBudgetUsesFinalPayloadForTextAndThinking(t *testing.T) {
	cm := testBudgetContextManager(t, 10_000)
	duplicateContent := strings.Repeat("duplicate ", 500)
	privateThinking := strings.Repeat("private reasoning ", 500)
	messages := []*message.AgentMessage{
		{
			Type:    "user",
			Role:    "user",
			Content: duplicateContent,
			ContentBlocks: []message.ContentBlock{
				{Type: string(message.ContentBlockTypeText), Text: "hello"},
			},
		},
		{
			Type: "assistant",
			Role: "assistant",
			ContentBlocks: []message.ContentBlock{
				{Type: string(message.ContentBlockTypeThinking), Thinking: privateThinking},
				{Type: string(message.ContentBlockTypeText), Text: "visible reply"},
			},
		},
	}

	preprocessed, err := cm.PreprocessMessages(context.Background(), PreprocessInput{
		ChatID:    "chat",
		Messages:  messages,
		ModelSpec: &llm.ModelSpec{Name: "test", ContextWindow: 10_000, OutputTokenLimit: 1_000},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := compact.EstimateLLMMessagesTokens(cm.BuildLLMMessages(context.Background(), "chat", preprocessed.Messages, nil, ""), "", nil)
	if preprocessed.Decision.EstimatedTokens != want {
		t.Fatalf("estimated = %d, want final payload estimate %d", preprocessed.Decision.EstimatedTokens, want)
	}
	oldOverestimate := want + token.EstimateTokens(duplicateContent) + token.EstimateTokens(privateThinking)
	if preprocessed.Decision.EstimatedTokens >= oldOverestimate {
		t.Fatalf("estimated = %d, want less than old duplicate/thinking estimate %d", preprocessed.Decision.EstimatedTokens, oldOverestimate)
	}
}

func TestBuildToolDefinitionsSortsByName(t *testing.T) {
	registry := tools.NewRegistry()
	for _, name := range []string{"Zulu", "Alpha", "Middle"} {
		if err := registry.Register(context.Background(), permissionTestTool{name: name}); err != nil {
			t.Fatal(err)
		}
	}
	cm := newContextManager(&ContextManagerConfig{}, nil, nil, registry)

	defs := cm.BuildToolDefinitions(context.Background(), registry, nil)
	got := make([]string, 0, len(defs))
	for _, def := range defs {
		got = append(got, def.Name)
	}

	if strings.Join(got, ",") != "Alpha,Middle,Zulu" {
		t.Fatalf("tool definitions order = %v, want sorted by name", got)
	}
}

func TestPreprocessBudgetDoesNotReserveModelOutputCapabilityByDefault(t *testing.T) {
	cfg := &ContextManagerConfig{
		Model:                          "high-output",
		DefaultRequestOutputTokenLimit: DefaultRequestOutputTokenLimit,
		CompactConfig: &CompactConfig{
			Enabled:             true,
			Auto:                true,
			ContextWindow:       204_800,
			TriggerRatio:        compact.DefaultTriggerRatio,
			TargetRatio:         compact.DefaultTargetRatio,
			PreserveRecentTurns: compact.DefaultPreserveTurns,
		},
	}
	cm := newContextManager(cfg, nil, compact.NewLLMCompactService(compactNoOpClient{}, "high-output"), tools.NewRegistry())
	messages := []*message.AgentMessage{
		{Type: "user", Role: "user", Content: strings.Repeat("x", 60_000*4)},
	}

	preprocessed, err := cm.PreprocessMessages(context.Background(), PreprocessInput{
		ChatID:    "chat",
		Messages:  messages,
		ModelSpec: &llm.ModelSpec{Name: "high-output", ContextWindow: 204_800, OutputTokenLimit: 131_100},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preprocessed.Decision.Route != compact.RouteFits {
		t.Fatalf("route = %s, want %s", preprocessed.Decision.Route, compact.RouteFits)
	}
	wantTrigger := compact.TriggerTokens(compact.BudgetConfig{
		ContextWindow:          204_800,
		OutputTokenReservation: DefaultRequestOutputTokenLimit,
		TriggerRatio:           compact.DefaultTriggerRatio,
		TargetRatio:            compact.DefaultTargetRatio,
	})
	if preprocessed.Decision.TriggerTokens != wantTrigger {
		t.Fatalf("trigger = %d, want %d", preprocessed.Decision.TriggerTokens, wantTrigger)
	}
}

func TestBudgetConfigUsesExplicitCompactReservationAndClampsToModelOutput(t *testing.T) {
	cfg := &ContextManagerConfig{
		Model:                          "test",
		DefaultRequestOutputTokenLimit: DefaultRequestOutputTokenLimit,
		CompactConfig: &CompactConfig{
			Enabled:                true,
			Auto:                   true,
			ContextWindow:          100_000,
			OutputTokenReservation: 32_000,
			TriggerRatio:           compact.DefaultTriggerRatio,
			TargetRatio:            compact.DefaultTargetRatio,
			PreserveRecentTurns:    compact.DefaultPreserveTurns,
		},
	}
	cm := newContextManager(cfg, nil, nil, tools.NewRegistry())

	highOutput := cm.budgetConfig(&llm.ModelSpec{Name: "high-output", ContextWindow: 100_000, OutputTokenLimit: 80_000}, 0)
	if highOutput.OutputTokenReservation != 32_000 {
		t.Fatalf("high output reservation = %d, want 32000", highOutput.OutputTokenReservation)
	}
	wantTrigger := compact.TriggerTokens(compact.BudgetConfig{
		ContextWindow:          100_000,
		OutputTokenReservation: 32_000,
		TriggerRatio:           compact.DefaultTriggerRatio,
		TargetRatio:            compact.DefaultTargetRatio,
	})
	if got := compact.TriggerTokens(highOutput); got != wantTrigger {
		t.Fatalf("trigger = %d, want %d", got, wantTrigger)
	}

	lowOutput := cm.budgetConfig(&llm.ModelSpec{Name: "low-output", ContextWindow: 100_000, OutputTokenLimit: 4_096}, 0)
	if lowOutput.OutputTokenReservation != 4_096 {
		t.Fatalf("low output reservation = %d, want model clamp 4096", lowOutput.OutputTokenReservation)
	}
}

func TestPreprocessBudgetUsesOmittedImageTextWhenVisionUnsupported(t *testing.T) {
	cm := testBudgetContextManager(t, 10_000)
	msg := &message.AgentMessage{
		Type: "user",
		Role: "user",
		ContentBlocks: []message.ContentBlock{
			{
				Type: string(message.ContentBlockTypeImage),
				Image: &message.ImageBlockData{
					Name:      "large.png",
					MimeType:  "image/png",
					SizeBytes: 5 * 1024 * 1024,
				},
			},
		},
	}

	preprocessed, err := cm.PreprocessMessages(context.Background(), PreprocessInput{
		ChatID:    "chat",
		Messages:  []*message.AgentMessage{msg},
		ModelSpec: &llm.ModelSpec{Name: "text-only", ContextWindow: 10_000, OutputTokenLimit: 1_000},
	})
	if err != nil {
		t.Fatal(err)
	}
	if raw := compact.EstimateMessageTokens(msg); preprocessed.Decision.EstimatedTokens >= raw {
		t.Fatalf("estimated = %d, want less than raw image-size estimate %d", preprocessed.Decision.EstimatedTokens, raw)
	}
}

func TestPreprocessBudgetRoutesToolTruncationFromFinalPayload(t *testing.T) {
	cm := testBudgetContextManager(t, 30_000)
	messages := []*message.AgentMessage{
		{
			Type: "assistant",
			Role: "assistant",
			ContentBlocks: []message.ContentBlock{
				{
					Type: string(message.ContentBlockTypeToolCall),
					ToolCall: &message.ToolCallBlockData{
						ID:    "call_1",
						Name:  "Read",
						Input: map[string]interface{}{"file_path": "large.txt"},
					},
				},
			},
		},
		{
			Type:      "tool_result",
			Role:      "user",
			ToolUseID: "call_1",
			ToolName:  "Read",
			ContentBlocks: []message.ContentBlock{
				{
					Type: string(message.ContentBlockTypeToolResult),
					ToolResult: &message.ToolResultBlockData{
						ToolUseID: "call_1",
						Content:   strings.Repeat("x", 100_000),
					},
				},
			},
		},
	}

	preprocessed, err := cm.PreprocessMessages(context.Background(), PreprocessInput{
		ChatID:    "chat",
		Messages:  messages,
		ModelSpec: &llm.ModelSpec{Name: "test", ContextWindow: 30_000, OutputTokenLimit: 5_000, Compat: llm.ModelCompatConfig{SupportsTools: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preprocessed.Decision.Route != compact.RouteTruncateTools {
		t.Fatalf("route = %s, want %s", preprocessed.Decision.Route, compact.RouteTruncateTools)
	}
}

func TestPreprocessCompactionStartCallbackRoutes(t *testing.T) {
	tests := []struct {
		name       string
		messages   []*message.AgentMessage
		window     int
		wantCalled bool
		wantRoute  compact.BudgetRoute
	}{
		{
			name: "fits",
			messages: []*message.AgentMessage{
				{Type: "user", Role: "user", Content: "hello"},
			},
			window:     20_000,
			wantCalled: false,
		},
		{
			name: "compact",
			messages: []*message.AgentMessage{
				{Type: "user", Role: "user", Content: strings.Repeat("old history ", 8_000)},
				{Type: "assistant", Role: "assistant", Content: strings.Repeat("old reply ", 8_000)},
				{Type: "user", Role: "user", Content: "latest"},
			},
			window:     10_000,
			wantCalled: true,
			wantRoute:  compact.RouteCompact,
		},
		{
			name: "truncate_tools",
			messages: []*message.AgentMessage{
				{
					Type: "assistant",
					Role: "assistant",
					ContentBlocks: []message.ContentBlock{
						{
							Type: string(message.ContentBlockTypeToolCall),
							ToolCall: &message.ToolCallBlockData{
								ID:    "call_1",
								Name:  "Read",
								Input: map[string]interface{}{"file_path": "large.txt"},
							},
						},
					},
				},
				budgetToolResultMessage(strings.Repeat("x", 100_000)),
			},
			window:     30_000,
			wantCalled: false,
		},
		{
			name: "compact_then_truncate",
			messages: []*message.AgentMessage{
				{Type: "user", Role: "user", Content: strings.Repeat("old history ", 8_000)},
				{Type: "assistant", Role: "assistant", Content: strings.Repeat("old reply ", 8_000)},
				{
					Type: "assistant",
					Role: "assistant",
					ContentBlocks: []message.ContentBlock{
						{
							Type: string(message.ContentBlockTypeToolCall),
							ToolCall: &message.ToolCallBlockData{
								ID:    "call_1",
								Name:  "Read",
								Input: map[string]interface{}{"file_path": "large.txt"},
							},
						},
					},
				},
				budgetToolResultMessage(strings.Repeat("x", 100_000)),
				{Type: "user", Role: "user", Content: "latest"},
			},
			window:     30_000,
			wantCalled: true,
			wantRoute:  compact.RouteCompactThenTruncate,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cm := testBudgetContextManager(t, tt.window)
			var calls []CompactionStartInfo
			preprocessed, err := cm.PreprocessMessages(context.Background(), PreprocessInput{
				ChatID:    "chat",
				Messages:  tt.messages,
				ModelSpec: &llm.ModelSpec{Name: "test", ContextWindow: tt.window, OutputTokenLimit: tt.window / 6, Compat: llm.ModelCompatConfig{SupportsTools: true}},
				OnCompactionStart: func(info *CompactionStartInfo) {
					calls = append(calls, *info)
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if gotCalled := len(calls) > 0; gotCalled != tt.wantCalled {
				t.Fatalf("callback called = %v, want %v (route=%s)", gotCalled, tt.wantCalled, preprocessed.Decision.Route)
			}
			if tt.wantCalled && calls[0].Route != tt.wantRoute {
				t.Fatalf("callback route = %s, want %s", calls[0].Route, tt.wantRoute)
			}
		})
	}
}

func TestPreprocessDropsPersistedPlanModeInstructions(t *testing.T) {
	cm := testBudgetContextManager(t, 10_000)
	messages := []*message.AgentMessage{
		{
			ID:      "plan-system",
			Type:    string(MessageTypeSystem),
			Role:    string(MessageTypeSystem),
			Content: "Plan mode is active. The user indicated that they do not want you to execute yet -- you MUST NOT make any edits.",
			IsMeta:  true,
		},
		{
			ID:      "user",
			Type:    string(MessageTypeUser),
			Role:    string(MessageTypeUser),
			Content: "继续",
		},
	}

	preprocessed, err := cm.PreprocessMessages(context.Background(), PreprocessInput{
		ChatID:    "chat",
		Messages:  messages,
		ModelSpec: &llm.ModelSpec{Name: "test", ContextWindow: 10_000, OutputTokenLimit: 1_000},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range preprocessed.Messages {
		if msg.ID == "plan-system" {
			t.Fatal("persisted plan mode system instruction was not dropped")
		}
	}
}

func TestPreprocessDropsLegacyEmptyAssistantMessages(t *testing.T) {
	cm := testBudgetContextManager(t, 10_000)
	messages := []*message.AgentMessage{
		{
			ID:      "empty-assistant",
			Type:    string(MessageTypeAssistant),
			Role:    string(MessageTypeAssistant),
			Content: "",
		},
		{
			ID:   "thinking-only-assistant",
			Type: string(MessageTypeAssistant),
			Role: string(MessageTypeAssistant),
			ContentBlocks: []message.ContentBlock{
				{Type: string(message.ContentBlockTypeThinking), Thinking: "hidden"},
			},
		},
		{
			ID:      "user",
			Type:    string(MessageTypeUser),
			Role:    string(MessageTypeUser),
			Content: "你好",
		},
	}

	preprocessed, err := cm.PreprocessMessages(context.Background(), PreprocessInput{
		ChatID:    "chat",
		Messages:  messages,
		ModelSpec: &llm.ModelSpec{Name: "test", ContextWindow: 10_000, OutputTokenLimit: 1_000},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range preprocessed.Messages {
		if msg.ID == "empty-assistant" || msg.ID == "thinking-only-assistant" {
			t.Fatalf("legacy empty assistant message %q was not dropped", msg.ID)
		}
	}
}

func TestPreprocessBudgetCountsWorkingContextMessages(t *testing.T) {
	cm := testBudgetContextManager(t, 10_000)
	working := []llm.Message{
		llm.NewSimpleMessage("working", llm.RoleSystem, strings.Repeat("working context ", 1_000)),
	}
	preprocessed, err := cm.PreprocessMessages(context.Background(), PreprocessInput{
		ChatID:          "chat",
		Messages:        []*message.AgentMessage{{Type: string(MessageTypeUser), Role: string(MessageTypeUser), Content: "hello"}},
		ModelSpec:       &llm.ModelSpec{Name: "test", ContextWindow: 10_000, OutputTokenLimit: 1_000},
		WorkingMessages: working,
	})
	if err != nil {
		t.Fatal(err)
	}
	withoutWorking := compact.EstimateLLMMessagesTokens(cm.BuildLLMMessages(context.Background(), "chat", preprocessed.Messages, nil, ""), "", nil)
	if preprocessed.Decision.EstimatedTokens <= withoutWorking {
		t.Fatalf("estimated = %d, want greater than without working context %d", preprocessed.Decision.EstimatedTokens, withoutWorking)
	}
}

func testBudgetContextManager(t *testing.T, contextWindow int) *contextManager {
	t.Helper()
	cfg := &ContextManagerConfig{
		Model: "test",
		CompactConfig: &CompactConfig{
			Enabled:                true,
			Auto:                   true,
			ContextWindow:          contextWindow,
			OutputTokenReservation: contextWindow / 6,
			TriggerRatio:           compact.DefaultTriggerRatio,
			TargetRatio:            compact.DefaultTargetRatio,
			PreserveRecentTurns:    compact.DefaultPreserveTurns,
		},
	}
	return newContextManager(cfg, nil, compact.NewLLMCompactService(compactNoOpClient{}, "test"), tools.NewRegistry())
}

func budgetToolResultMessage(content string) *message.AgentMessage {
	return &message.AgentMessage{
		Type: "tool_result",
		Role: "user",
		ContentBlocks: []message.ContentBlock{
			{
				Type: string(message.ContentBlockTypeToolResult),
				ToolResult: &message.ToolResultBlockData{
					ToolUseID: "call_1",
					Content:   content,
				},
			},
		},
	}
}
