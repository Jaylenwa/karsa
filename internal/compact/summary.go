package compact

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/types"
)

// ============================================================================
// LLM Summary Generation
// ============================================================================

// SummaryConfig contains configuration for summary generation.
type SummaryConfig struct {
	// Model is the model to use for summarization
	Model string
	// OutputTokenLimit limits the summary length.
	OutputTokenLimit int
}

// GenerateSummaryResult contains the result of summary generation.
type GenerateSummaryResult struct {
	// Summary is the generated summary text
	Summary string
	// Usage contains token usage statistics
	Usage *llm.Usage
	// StopReason explains why the generation stopped
	StopReason string
}

// GenerateSummary generates a summary of the given messages using the LLM.
// This is the core function that calls the LLM to create a conversation summary.
func GenerateSummary(
	ctx context.Context,
	client llm.Client,
	messages []*message.AgentMessage,
	cfg *SummaryConfig,
) (*GenerateSummaryResult, error) {
	if len(messages) == 0 {
		return &GenerateSummaryResult{
			Summary:    "Empty conversation",
			Usage:      nil,
			StopReason: "no_messages",
		}, nil
	}

	// Format messages for the prompt
	formattedMessages := FormatMessagesForSummary(messages)

	// Generate the summary prompt
	userContent := GenerateSummaryPrompt(formattedMessages)

	// Create LLM messages
	llmMessages := []llm.Message{
		llm.NewSimpleMessage(generateUUID(), llm.RoleUser, userContent),
	}

	// Create chat options
	chatOpts := &llm.ChatOptions{
		Model:           cfg.Model,
		MaxOutputTokens: cfg.OutputTokenLimit,
		Temperature:     0.3, // Lower temperature for more consistent summaries
	}

	// Call the LLM
	stream, err := client.Chat(ctx, llmMessages, chatOpts)
	if err != nil {
		return nil, fmt.Errorf("failed to call LLM for summary: %w", err)
	}

	// Collect the response
	var summary strings.Builder
	var stopReason string

	for {
		block, err := stream.Next(ctx)
		if err != nil {
			if err == io.EOF {
				stopReason = string(stream.Stop())
				break
			}
			return nil, fmt.Errorf("error reading LLM stream: %w", err)
		}

		switch b := block.(type) {
		case *llm.TextBlock:
			summary.WriteString(b.Text)
		}
	}
	// Format the summary: strip <analysis> tags, format <summary> content
	formattedSummary := FormatCompactSummary(summary.String())

	return &GenerateSummaryResult{
		Summary:    formattedSummary,
		Usage:      stream.Usage(),
		StopReason: stopReason,
	}, nil
}

// ============================================================================
// Compact Service with LLM Support
// ============================================================================

// LLMCompactService is a compaction service that uses LLM for summarization.
type LLMCompactService struct {
	client llm.Client
	model  string
}

// NewLLMCompactService creates a new compaction service with LLM support.
func NewLLMCompactService(client llm.Client, model string) *LLMCompactService {
	return &LLMCompactService{
		client: client,
		model:  model,
	}
}

func (s *LLMCompactService) CompactToBudget(
	ctx context.Context,
	messages []*message.AgentMessage,
	cfg BudgetConfig,
) (*CompactionResult, error) {
	if len(messages) < 3 {
		return nil, ErrNoCompactableHistory
	}

	cfg = NormalizeBudgetConfig(cfg)
	selection := SelectCompactionTail(messages, cfg)
	if len(selection.Head) == 0 {
		return nil, ErrNoCompactableHistory
	}

	summaryResult, err := GenerateSummary(ctx, s.client, selection.Head, &SummaryConfig{
		Model:            s.model,
		OutputTokenLimit: SummaryOutputTokenLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("generate compact summary: %w", err)
	}
	summary := summaryResult.Summary
	if summary == "" {
		return nil, fmt.Errorf("generate compact summary: empty summary")
	}
	originalTokens := EstimateMessagesTokens(messages)
	summarizedThroughID := originalMessageID(lastMessage(selection.Head))
	retainedFromID := originalMessageID(firstMessage(selection.Tail))
	compactedAt := now()

	summaryMsg := &message.AgentMessage{
		ID:        generateUUID(),
		Type:      string(types.MessageTypeUser),
		Role:      string(types.MessageTypeUser),
		Subtype:   CompactSummarySubtype,
		Content:   summary,
		Timestamp: compactedAt,
		IsMeta:    true,
		CompactMarker: &message.CompactMarker{
			CompactedAt:                compactedAt,
			SummarizedThroughMessageID: summarizedThroughID,
			RetainedFromMessageID:      retainedFromID,
			OriginalTokens:             originalTokens,
		},
	}

	result := make([]*message.AgentMessage, 0, len(selection.Tail)+1)
	result = append(result, summaryMsg)
	result = append(result, MarkCompactionTail(selection.Tail)...)
	compactedTokens := EstimateMessagesTokens(result)
	summaryMsg.CompactMarker.CompactedTokens = compactedTokens

	return &CompactionResult{
		OriginalMessages:  messages,
		CompactedMessages: result,
		SummaryMessage:    summaryMsg,
		OriginalTokens:    originalTokens,
		CompactedTokens:   compactedTokens,
		MessagesRemoved:   len(messages) - len(result),
		Strategy:          "llm_summary",
	}, nil
}

func firstMessage(messages []*message.AgentMessage) *message.AgentMessage {
	for _, msg := range messages {
		if msg != nil {
			return msg
		}
	}
	return nil
}

func lastMessage(messages []*message.AgentMessage) *message.AgentMessage {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i] != nil {
			return messages[i]
		}
	}
	return nil
}

func originalMessageID(msg *message.AgentMessage) string {
	if msg == nil {
		return ""
	}
	if msg.OriginalMessageID != "" {
		return msg.OriginalMessageID
	}
	return msg.ID
}
