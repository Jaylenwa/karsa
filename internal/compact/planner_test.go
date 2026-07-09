package compact

import (
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
)

func TestContextBudgetPlannerFitsBelowTrigger(t *testing.T) {
	planner := NewContextBudgetPlanner()
	decision := planner.Decide(BudgetInput{
		EstimatedTokens: 1,
		Model:           "test",
	}, BudgetConfig{
		ContextWindow:          100_000,
		OutputTokenReservation: 10_000,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		Auto:                   true,
	})

	if decision.Route != RouteFits {
		t.Fatalf("route = %s, want %s", decision.Route, RouteFits)
	}
}

func TestContextBudgetPlannerKeepsPromptBudgetWhenOutputLimitMatchesContext(t *testing.T) {
	planner := NewContextBudgetPlanner()
	decision := planner.Decide(BudgetInput{
		EstimatedTokens: 1,
		Model:           "test",
	}, BudgetConfig{
		ContextWindow:          4_096,
		OutputTokenReservation: 4_096,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		Auto:                   true,
	})

	if decision.Route != RouteFits {
		t.Fatalf("route = %s, want %s", decision.Route, RouteFits)
	}
	if decision.TriggerTokens <= 0 {
		t.Fatalf("trigger = %d, want positive prompt budget", decision.TriggerTokens)
	}
}

func TestContextBudgetPlannerCompactsAboveTrigger(t *testing.T) {
	planner := NewContextBudgetPlanner()
	decision := planner.Decide(BudgetInput{
		EstimatedTokens: 3_000,
		Model:           "test",
	}, BudgetConfig{
		ContextWindow:          5_000,
		OutputTokenReservation: 1_000,
		TriggerRatio:           0.80,
		TargetRatio:            0.50,
		Auto:                   true,
	})

	if decision.Route != RouteCompact {
		t.Fatalf("route = %s, want %s", decision.Route, RouteCompact)
	}
}

func TestContextBudgetPlannerTruncatesToolsWhenSufficient(t *testing.T) {
	planner := NewContextBudgetPlanner()

	decision := planner.Decide(BudgetInput{
		EstimatedTokens:          24_000,
		TruncatedEstimatedTokens: 10_000,
		HasOversizedToolResults:  true,
		Model:                    "test",
	}, BudgetConfig{
		ContextWindow:          30_000,
		OutputTokenReservation: 5_000,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		Auto:                   true,
	})

	if decision.Route != RouteTruncateTools {
		t.Fatalf("route = %s, want %s", decision.Route, RouteTruncateTools)
	}
}

func TestContextBudgetPlannerCompactsThenTruncatesWhenToolTruncationInsufficient(t *testing.T) {
	planner := NewContextBudgetPlanner()

	decision := planner.Decide(BudgetInput{
		EstimatedTokens:          28_000,
		TruncatedEstimatedTokens: 24_000,
		HasOversizedToolResults:  true,
		Model:                    "test",
	}, BudgetConfig{
		ContextWindow:          30_000,
		OutputTokenReservation: 5_000,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		Auto:                   true,
	})

	if decision.Route != RouteCompactThenTruncate {
		t.Fatalf("route = %s, want %s", decision.Route, RouteCompactThenTruncate)
	}
}

func TestBudgetRatiosAffectThresholds(t *testing.T) {
	cfg := BudgetConfig{ContextWindow: 100_000, OutputTokenReservation: 10_000, TriggerRatio: 0.90, TargetRatio: 0.60}
	if got := TriggerTokens(cfg); got != 81_000 {
		t.Fatalf("trigger = %d, want 81000", got)
	}
	if got := TargetTokens(cfg); got != 54_000 {
		t.Fatalf("target = %d, want 54000", got)
	}
}

func TestEstimateLLMMessagesTokensCountsSimpleMessageContent(t *testing.T) {
	estimated := EstimateLLMMessagesTokens([]llm.Message{
		llm.NewSimpleMessage("user-1", llm.RoleUser, strings.Repeat("plain text ", 1_000)),
	}, "", nil)

	if estimated <= 100 {
		t.Fatalf("estimated = %d, want simple message content counted", estimated)
	}
}

func TestUsageCalibrationRaisesAndClampsFactor(t *testing.T) {
	planner := NewContextBudgetPlanner()
	planner.RecordUsage("model", 100, &llm.Usage{InputTokens: 1_000})
	if got := planner.CalibrationFactor("model"); got <= defaultCalibrationFactor {
		t.Fatalf("factor = %f, want > %f", got, defaultCalibrationFactor)
	}
	for i := 0; i < 20; i++ {
		planner.RecordUsage("model", 100, &llm.Usage{InputTokens: 10_000})
	}
	if got := planner.CalibrationFactor("model"); got > maxCalibrationFactor || got < maxCalibrationFactor-0.01 {
		t.Fatalf("factor = %f, want near %f without exceeding it", got, maxCalibrationFactor)
	}
}

func TestSelectCompactionTailKeepsRecentTurnsWithinBudget(t *testing.T) {
	messages := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "one"},
		{ID: "a1", Type: "assistant", Content: "one"},
		{ID: "u2", Type: "user", Content: "two"},
		{ID: "a2", Type: "assistant", Content: "two"},
		{ID: "u3", Type: "user", Content: "three"},
	}

	selected := SelectCompactionTail(messages, BudgetConfig{
		ContextWindow:          50_000,
		OutputTokenReservation: 5_000,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		PreserveRecentTurns:    2,
	})

	if len(selected.Tail) != 3 || selected.Tail[0].ID != "u2" {
		t.Fatalf("tail ids = %#v", messageIDs(selected.Tail))
	}
}

func TestSelectCompactionTailKeepsLatestTurnEvenWhenOverBudget(t *testing.T) {
	messages := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "one"},
		{ID: "a1", Type: "assistant", Content: "one"},
		{ID: "u2", Type: "user", Content: strings.Repeat("very long ", 20_000)},
	}

	selected := SelectCompactionTail(messages, BudgetConfig{
		ContextWindow:          10_000,
		OutputTokenReservation: 8_000,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		PreserveRecentTurns:    2,
	})

	if got := messageIDs(selected.Head); strings.Join(got, ",") != "u1,a1" {
		t.Fatalf("head ids = %#v, want older history only", got)
	}
	if got := messageIDs(selected.Tail); strings.Join(got, ",") != "u2" {
		t.Fatalf("tail ids = %#v, want latest turn preserved", got)
	}
}

func TestSelectCompactionTailCutsWithinOversizedTurn(t *testing.T) {
	big := strings.Repeat("xx ", 6_000) // ~18000 chars -> ~4500 tokens
	messages := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "old"},
		{ID: "a1", Type: "assistant", Content: "old reply"},
		// latest turn: one user message followed by a long run of tool work
		{ID: "u2", Type: "user", Content: "start"},
		{ID: "a2", Type: "assistant", Content: "call1"},
		{ID: "tr1", Type: "tool_result", Content: big},
		{ID: "a3", Type: "assistant", Content: "call2"},
		{ID: "tr2", Type: "tool_result", Content: big},
		{ID: "a4", Type: "assistant", Content: "call3"},
		{ID: "tr3", Type: "tool_result", Content: big},
		{ID: "a5", Type: "assistant", Content: "done"},
	}

	cfg := BudgetConfig{ContextWindow: 200_000, OutputTokenReservation: 8_192, TriggerRatio: 0.93, TargetRatio: 0.70, PreserveRecentTurns: 2}
	budget := PreserveRecentBudget(cfg)
	selected := SelectCompactionTail(messages, cfg)

	if len(selected.Tail) == 0 || len(selected.Head) == 0 {
		t.Fatalf("expected both head and tail, got head=%v tail=%v", messageIDs(selected.Head), messageIDs(selected.Tail))
	}
	// The oversized turn must be cut, not preserved whole.
	if len(selected.Tail) >= 8 {
		t.Fatalf("tail not cut within turn: %v", messageIDs(selected.Tail))
	}
	// Tail must stay within (or near) the recent budget, far below the whole turn.
	if got := EstimateMessagesTokens(selected.Tail); got > budget {
		t.Fatalf("tail tokens = %d, want <= budget %d", got, budget)
	}
	// Tail must not begin with an orphaned tool_result.
	if isToolResultMessage(selected.Tail[0]) {
		t.Fatalf("tail starts with tool_result: %v", messageIDs(selected.Tail))
	}
	// Earlier history must be summarized away.
	if got := messageIDs(selected.Head); got[0] != "u1" {
		t.Fatalf("head should include oldest history, got %v", got)
	}
}

func TestSelectCompactionTailSnapsPastLeadingToolResult(t *testing.T) {
	big := strings.Repeat("yy ", 6_000) // ~18000 chars -> ~4500 tokens
	// Latest turn ends with two tool_results then a small assistant; the budget
	// cut lands on a tool_result, which must be snapped forward into the head.
	messages := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "old"},
		{ID: "a1", Type: "assistant", Content: "old reply"},
		{ID: "u2", Type: "user", Content: "start"},
		{ID: "a2", Type: "assistant", Content: "calls"},
		{ID: "tr1", Type: "tool_result", Content: big},
		{ID: "tr2", Type: "tool_result", Content: big},
		{ID: "a3", Type: "assistant", Content: "done"},
	}

	cfg := BudgetConfig{ContextWindow: 200_000, OutputTokenReservation: 8_192, TriggerRatio: 0.93, TargetRatio: 0.70, PreserveRecentTurns: 2}
	selected := SelectCompactionTail(messages, cfg)

	if len(selected.Tail) == 0 {
		t.Fatalf("expected a tail")
	}
	if isToolResultMessage(selected.Tail[0]) {
		t.Fatalf("tail starts with tool_result after snap: %v", messageIDs(selected.Tail))
	}
}

func TestSelectCompactionTailHasNoHeadWhenOnlyLatestTurnExists(t *testing.T) {
	messages := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "hello"},
	}

	selected := SelectCompactionTail(messages, BudgetConfig{
		ContextWindow:          4_096,
		OutputTokenReservation: 4_096,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		PreserveRecentTurns:    2,
	})

	if len(selected.Head) != 0 {
		t.Fatalf("head ids = %#v, want no compactable history", messageIDs(selected.Head))
	}
	if got := messageIDs(selected.Tail); strings.Join(got, ",") != "u1" {
		t.Fatalf("tail ids = %#v, want latest turn preserved", got)
	}
}

func TestSelectCompactionTailDoesNotRecompactSummaryWithoutNewUserTurn(t *testing.T) {
	messages := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "old history"},
		{ID: "a1", Type: "assistant", Content: "old reply"},
		{ID: "s1", Type: "user", Subtype: CompactSummarySubtype, Content: "summary", IsMeta: true},
		{ID: "a2", Type: "assistant", Content: "tool call"},
		{ID: "tr1", Type: "tool_result", Content: strings.Repeat("tool result ", 10_000)},
	}

	selected := SelectCompactionTail(messages, BudgetConfig{
		ContextWindow:          10_000,
		OutputTokenReservation: 2_000,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		PreserveRecentTurns:    2,
	})

	if len(selected.Head) != 0 {
		t.Fatalf("head ids = %#v, want no recompaction head", messageIDs(selected.Head))
	}
	if got := messageIDs(selected.Tail); strings.Join(got, ",") != "s1,a2,tr1" {
		t.Fatalf("tail ids = %#v, want active compact context preserved", got)
	}
}

func TestSelectCompactionTailTreatsCompactTailUserAsRecentTurn(t *testing.T) {
	messages := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "old history"},
		{ID: "a1", Type: "assistant", Content: "old reply"},
		{ID: "s1", Type: "user", Subtype: CompactSummarySubtype, Content: "summary", IsMeta: true},
		{ID: "t1", Type: "user", Subtype: CompactTailSubtype, Content: "tail user", IsMeta: true},
		{ID: "a2", Type: "assistant", Content: "reply after tail"},
	}

	selected := SelectCompactionTail(messages, BudgetConfig{
		ContextWindow:          10_000,
		OutputTokenReservation: 2_000,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		PreserveRecentTurns:    2,
	})

	if len(selected.Head) != 0 {
		t.Fatalf("head ids = %#v, want no recompaction head", messageIDs(selected.Head))
	}
	if got := messageIDs(selected.Tail); strings.Join(got, ",") != "s1,t1,a2" {
		t.Fatalf("tail ids = %#v, want compact summary and compact tail context preserved", got)
	}
}

func TestBuildLLMContextUsesLatestCompactSummary(t *testing.T) {
	messages := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "full history one"},
		{ID: "a1", Type: "assistant", Content: "full history two"},
		{ID: "s1", Type: "user", Subtype: CompactSummarySubtype, Content: "old summary", IsMeta: true},
		{ID: "t1", Type: "user", Subtype: CompactTailSubtype, Content: "old tail", IsMeta: true},
		{ID: "u2", Type: "user", Content: "after old compact"},
		{ID: "s2", Type: "user", Subtype: CompactSummarySubtype, Content: "latest summary", IsMeta: true},
		{ID: "t2", Type: "assistant", Subtype: CompactTailSubtype, Content: "latest tail", IsMeta: true},
		{ID: "u3", Type: "user", Content: "after latest compact"},
	}

	context := BuildLLMContext(messages)
	if got := messageIDs(context); strings.Join(got, ",") != "s2,t2,u3" {
		t.Fatalf("context ids = %#v, want latest summary context", got)
	}
}

func TestMergeCompactionStatePreservesVisibleHistoryAndReplacesMetaState(t *testing.T) {
	existing := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "full history one"},
		{ID: "s1", Type: "user", Subtype: CompactSummarySubtype, Content: "old summary", IsMeta: true},
		{ID: "t1", Type: "user", Subtype: CompactTailSubtype, Content: "old tail", IsMeta: true},
		{ID: "u2", Type: "user", Content: "full history two"},
	}
	compacted := []*message.AgentMessage{
		{ID: "s2", Type: "user", Subtype: CompactSummarySubtype, Content: "new summary", IsMeta: true},
		{ID: "t2", Type: "assistant", Subtype: CompactTailSubtype, Content: "new tail", IsMeta: true},
	}

	merged := MergeCompactionState(existing, compacted)
	if got := messageIDs(merged); strings.Join(got, ",") != "u1,u2,s2,t2" {
		t.Fatalf("merged ids = %#v, want visible history plus new compact state", got)
	}
	visible := GetVisibleMessagesForFrontend(merged)
	if got := messageIDs(visible); strings.Join(got, ",") != "u1,u2" {
		t.Fatalf("visible ids = %#v, want full visible history", got)
	}
}

func TestMarkCompactionTailCreatesMetaCopiesWithNewIDs(t *testing.T) {
	original := []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "recent"},
		{ID: "a1", Type: "assistant", Content: "reply"},
		{ID: "tail-copy", OriginalMessageID: "u0", Type: "user", Content: "already preserved"},
	}

	marked := MarkCompactionTail(original)
	if len(marked) != len(original) {
		t.Fatalf("marked len = %d, want %d", len(marked), len(original))
	}
	for i := range marked {
		if marked[i] == original[i] {
			t.Fatalf("marked[%d] reused original pointer", i)
		}
		if marked[i].ID == original[i].ID {
			t.Fatalf("marked[%d] reused original id %q", i, marked[i].ID)
		}
		if !marked[i].IsMeta || marked[i].Subtype != CompactTailSubtype {
			t.Fatalf("marked[%d] subtype/meta = %q/%v, want compact tail meta", i, marked[i].Subtype, marked[i].IsMeta)
		}
		wantOriginalID := original[i].ID
		if original[i].OriginalMessageID != "" {
			wantOriginalID = original[i].OriginalMessageID
		}
		if marked[i].OriginalMessageID != wantOriginalID {
			t.Fatalf("marked[%d] original id = %q, want %q", i, marked[i].OriginalMessageID, wantOriginalID)
		}
	}
}

func TestEstimateMessageTokensCountsAttachments(t *testing.T) {
	withoutAttachment := EstimateMessageTokens(&message.AgentMessage{Type: "user", Content: "hello"})
	withAttachment := EstimateMessageTokens(&message.AgentMessage{
		Type: "user",
		ContentBlocks: []message.ContentBlock{
			{
				Type: string(message.ContentBlockTypeImage),
				Image: &message.ImageBlockData{
					Name:      "diagram.png",
					MimeType:  "image/png",
					SizeBytes: 1024 * 1024,
				},
			},
			{
				Type: string(message.ContentBlockTypeFile),
				File: &message.FileBlockData{
					Name:         "notes.txt",
					MimeType:     "text/plain",
					AssetRelPath: "assets/notes.txt",
				},
			},
		},
	})
	if withAttachment <= withoutAttachment {
		t.Fatalf("attachment estimate = %d, want > %d", withAttachment, withoutAttachment)
	}
}

func TestEstimateMessageTokensUsesBlocksInsteadOfDuplicatingContent(t *testing.T) {
	withBlocks := EstimateMessageTokens(&message.AgentMessage{
		Type:    "user",
		Content: strings.Repeat("ignored ", 100),
		ContentBlocks: []message.ContentBlock{
			{Type: string(message.ContentBlockTypeText), Text: "hello"},
			{Type: string(message.ContentBlockTypeThinking), Thinking: strings.Repeat("ignored thinking ", 100)},
		},
	})
	textOnly := EstimateMessageTokens(&message.AgentMessage{
		Type:          "user",
		ContentBlocks: []message.ContentBlock{{Type: string(message.ContentBlockTypeText), Text: "hello"}},
	})
	if withBlocks != textOnly {
		t.Fatalf("estimate with blocks = %d, want text-only estimate %d", withBlocks, textOnly)
	}
}

func TestEstimateMessageTokensUsesLegacyToolFieldsOnlyWithoutBlocks(t *testing.T) {
	withBlocks := EstimateMessageTokens(&message.AgentMessage{
		Type:      "tool_result",
		ToolName:  "Read",
		ToolInput: map[string]interface{}{"path": strings.Repeat("x", 1_000)},
		ContentBlocks: []message.ContentBlock{
			{
				Type: string(message.ContentBlockTypeToolResult),
				ToolResult: &message.ToolResultBlockData{
					ToolUseID: "call_1",
					Content:   "ok",
				},
			},
		},
	})
	withoutLegacy := EstimateMessageTokens(toolResultMessage("ok"))
	if withBlocks != withoutLegacy {
		t.Fatalf("estimate with legacy fields = %d, want structured-only estimate %d", withBlocks, withoutLegacy)
	}
}

func toolResultMessage(content string) *message.AgentMessage {
	return &message.AgentMessage{
		Type: "tool_result",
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

func messageIDs(messages []*message.AgentMessage) []string {
	result := make([]string, 0, len(messages))
	for _, msg := range messages {
		result = append(result, msg.ID)
	}
	return result
}
