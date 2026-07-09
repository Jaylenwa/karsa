package compact

import (
	"context"
	"io"
	"os"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state/sessions"
)

func TestGenerateSummary(t *testing.T) {
	if os.Getenv("KARSA_LIVE_LLM_TESTS") != "1" {
		t.Skip("set KARSA_LIVE_LLM_TESTS=1 to run live LLM summary test")
	}
	jsonlPath := "history.jsonl"

	msgs, err := sessions.ReadTranscript(jsonlPath)
	if err != nil {
		t.Fatalf("failed to read transcript: %v", err)
	}

	var agentMessages []*message.AgentMessage
	for _, msg := range msgs {
		agentMsg := &message.AgentMessage{
			ID:            msg.ID,
			Type:          msg.Type,
			Role:          msg.Role,
			Subtype:       msg.Subtype,
			Content:       msg.Content,
			OriginalInput: msg.OriginalInput,
			Timestamp:     time.UnixMilli(msg.Timestamp),
			ToolUseID:     msg.ToolUseID,
			ToolName:      msg.ToolName,
			ContentBlocks: convertContentBlocks(msg.ContentBlocks),
			IsMeta:        msg.IsMeta,
		}
		agentMessages = append(agentMessages, agentMsg)
	}

	t.Logf("loaded %d messages from history.jsonl", len(agentMessages))

	for i, msg := range agentMessages {
		t.Logf("message[%d]: type=%s, role=%s, content=%q", i, msg.Type, msg.Role, msg.Content)
	}

	model := "MiniMax-M2.7"
	baseURL := os.Getenv("KARSA_LIVE_LLM_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.minimax.io/anthropic"
	}
	apiKey := os.Getenv("KARSA_LIVE_LLM_API_KEY")
	if apiKey == "" {
		t.Skip("set KARSA_LIVE_LLM_API_KEY to run live LLM summary test")
	}

	catalog := llm.NewModelCatalog()
	catalog.RegisterProvider(&llm.ProviderSpec{
		ID:     "minimax",
		Name:   "MiniMax",
		Source: "test",
		Auth:   llm.ProviderAuth{Type: "api", Key: apiKey},
		Models: map[string]*llm.ProviderModel{
			model: {
				ID:         model,
				ProviderID: "minimax",
				Name:       model,
				API: llm.ProviderAPIInfo{
					ID:  model,
					URL: baseURL,
					NPM: "@ai-sdk/anthropic",
				},
				Capabilities: llm.ModelCapabilities{
					ToolCall: true,
					Input:    llm.ModelModalities{Text: true},
					Output:   llm.ModelModalities{Text: true},
				},
				Limit: llm.ModelLimit{Output: 20_000},
			},
		},
	})
	catalog.SetActiveModelRef(llm.ModelRef{ProviderID: "minimax", ModelID: model})

	client, _, err := llm.NewClientFromCatalog(catalog, "minimax/"+model)
	if err != nil {
		t.Fatalf("failed to create LLM client: %v", err)
	}

	cfg := &SummaryConfig{
		Model:            model,
		OutputTokenLimit: 20_000,
	}

	result, err := GenerateSummary(context.Background(), client, agentMessages, cfg)
	if err != nil {
		t.Fatalf("GenerateSummary failed: %v", err)
	}

	t.Logf("Summary: %s", result.Summary)
	t.Logf("StopReason: %s", result.StopReason)
	if result.Usage != nil {
		t.Logf("Usage: input=%d, output=%d, total=%d",
			result.Usage.InputTokens, result.Usage.OutputTokens, result.Usage.Total())
	}
}

func TestCompactToBudgetDoesNotRecompactSummaryWithoutNewUserTurn(t *testing.T) {
	service := NewLLMCompactService(summaryTestClient{}, "test")
	result, err := service.CompactToBudget(context.Background(), []*message.AgentMessage{
		{ID: "s1", Type: "user", Subtype: CompactSummarySubtype, Content: "summary", IsMeta: true},
		{ID: "a1", Type: "assistant", Content: "assistant after summary"},
		{ID: "tr1", Type: "tool_result", Content: "tool result after summary"},
	}, BudgetConfig{
		ContextWindow:          10_000,
		OutputTokenReservation: 2_000,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		PreserveRecentTurns:    2,
	})
	if err != ErrNoCompactableHistory {
		t.Fatalf("err = %v, want ErrNoCompactableHistory", err)
	}
	if result != nil {
		t.Fatalf("result = %#v, want nil", result)
	}
}

func TestCompactToBudgetCreatesDurableBoundaryMarker(t *testing.T) {
	service := NewLLMCompactService(summaryTestClient{}, "test")
	result, err := service.CompactToBudget(context.Background(), []*message.AgentMessage{
		{ID: "u1", Type: "user", Content: "old question"},
		{ID: "a1", Type: "assistant", Content: "old answer"},
		{ID: "u2", Type: "user", Content: "recent question"},
		{ID: "a2", Type: "assistant", Content: "recent answer"},
	}, BudgetConfig{
		ContextWindow:          50_000,
		OutputTokenReservation: 5_000,
		TriggerRatio:           0.93,
		TargetRatio:            0.70,
		PreserveRecentTurns:    1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.SummaryMessage == nil || result.SummaryMessage.CompactMarker == nil {
		t.Fatal("compact result missing summary marker")
	}
	marker := result.SummaryMessage.CompactMarker
	if marker.SummarizedThroughMessageID != "a1" {
		t.Fatalf("summarized through = %q, want a1", marker.SummarizedThroughMessageID)
	}
	if marker.RetainedFromMessageID != "u2" {
		t.Fatalf("retained from = %q, want u2", marker.RetainedFromMessageID)
	}
	if marker.OriginalTokens != result.OriginalTokens || marker.CompactedTokens != result.CompactedTokens {
		t.Fatalf("marker tokens = %d/%d, want %d/%d", marker.OriginalTokens, marker.CompactedTokens, result.OriginalTokens, result.CompactedTokens)
	}
	if marker.CompactedAt.IsZero() {
		t.Fatal("marker compactedAt is zero")
	}
	if len(result.CompactedMessages) != 3 {
		t.Fatalf("compacted len = %d, want summary plus two tail messages", len(result.CompactedMessages))
	}
	for _, msg := range result.CompactedMessages[1:] {
		if msg.OriginalMessageID == "" {
			t.Fatalf("tail message %q missing original id", msg.ID)
		}
	}
}

func convertContentBlocks(blocks []sessions.ContentBlock) []message.ContentBlock {
	if len(blocks) == 0 {
		return nil
	}
	result := make([]message.ContentBlock, 0, len(blocks))
	for _, b := range blocks {
		msgBlock := message.ContentBlock{Type: b.Type, Text: b.Text, Thinking: b.Thinking}
		if b.ToolCall != nil {
			msgBlock.ToolCall = &message.ToolCallBlockData{
				ID:    b.ToolCall.ID,
				Name:  b.ToolCall.Name,
				Input: b.ToolCall.Input,
			}
		}
		if b.ToolResult != nil {
			msgBlock.ToolResult = &message.ToolResultBlockData{
				ToolUseID: b.ToolResult.ToolUseID,
				Content:   b.ToolResult.Content,
				IsError:   b.ToolResult.IsError,
			}
		}
		result = append(result, msgBlock)
	}
	return result
}

type summaryTestClient struct{}

func (summaryTestClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	return &summaryTestStream{blocks: []llm.ContentBlock{&llm.TextBlock{Text: "summary"}}}, nil
}

func (summaryTestClient) Name() string { return "summary-test" }

func (summaryTestClient) Available(context.Context) error { return nil }

type summaryTestStream struct {
	blocks []llm.ContentBlock
	index  int
}

func (s *summaryTestStream) Next(context.Context) (llm.ContentBlock, error) {
	if s.index >= len(s.blocks) {
		return nil, io.EOF
	}
	block := s.blocks[s.index]
	s.index++
	return block, nil
}

func (s *summaryTestStream) Usage() *llm.Usage { return nil }

func (s *summaryTestStream) Stop() llm.StopReason { return llm.StopReasonEndTurn }

func (s *summaryTestStream) ContentBlocks() []llm.ContentBlock { return s.blocks }
