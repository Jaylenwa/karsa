package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/tools"
)

// ============================================================================
// AskUser Tool
// ============================================================================

// QuestionOption represents a single option in a question
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Preview     string `json:"preview,omitempty"`
}

// Question represents a question to ask the user
type Question struct {
	Question    string           `json:"question"`
	Header      string           `json:"header"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multiSelect,omitempty"`
}

// AskUserInput represents the input for AskUser tool
type AskUserInput struct {
	Questions   []Question                `json:"questions"`
	Answers     map[string]string         `json:"answers,omitempty"`
	Annotations map[string]map[string]any `json:"annotations,omitempty"`
	Metadata    map[string]string         `json:"metadata,omitempty"`
}

// AskUserOutput represents the output of AskUser tool
type AskUserOutput struct {
	Questions   []Question                `json:"questions"`
	Answers     map[string]string         `json:"answers"`
	Annotations map[string]map[string]any `json:"annotations,omitempty"`
}

// AskUserTool implements the AskUser tool
type AskUserTool struct {
	tools.ToolDefaults
}

var _ tools.Tool = (*AskUserTool)(nil)

func (t *AskUserTool) Name() string {
	return "AskUser"
}

func (t *AskUserTool) Description(ctx context.Context) (string, error) {
	return "Asks the user multiple choice questions to gather information, clarify ambiguity, understand preferences, make decisions or offer them choices.\n" +
		"\n" +
		"Preview feature:\n" +
		"Use the optional `preview` field on options when presenting concrete artifacts that users need to visually compare:\n" +
		"- ASCII mockups of UI layouts or components\n" +
		"- Code snippets showing different implementations\n" +
		"- Diagram variations\n" +
		"- Configuration examples\n" +
		"\n" +
		"Preview content is rendered as markdown in a monospace box. Multi-line text with newlines is supported. When any option has a preview, the UI switches to a side-by-side layout with a vertical option list on the left and preview on the right. Do not use previews for simple preference questions where labels and descriptions suffice. Note: previews are only supported for single-select questions (not multiSelect).", nil
}

func (t *AskUserTool) Prompt(ctx context.Context) (string, error) {
	return `Use this tool when you need to ask the user questions during execution. This allows you to:
1. Gather user preferences or requirements
2. Clarify ambiguous instructions
3. Get decisions on implementation choices as you work
4. Offer choices to the user about what direction to take.

Usage notes:
- Users will always be able to select "Other" to provide custom text input
- Use multiSelect: true to allow multiple answers to be selected for a question
- If you recommend a specific option, make that the first option in the list and add "(Recommended)" at the end of the label

Plan mode note: In plan mode, use this tool to clarify requirements or choose between approaches BEFORE finalizing your plan. Do NOT use this tool to ask "Is my plan ready?" or "Should I proceed?" - use PlanSubmit for plan approval.`, nil
}

func (t *AskUserTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"questions": map[string]interface{}{
				"type": "array",
				"items": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"question": map[string]interface{}{
							"type":        "string",
							"description": "The complete question to ask the user. Should be clear, specific, and end with a question mark.",
						},
						"header": map[string]interface{}{
							"type":        "string",
							"description": "Very short label displayed as a chip/tag (max 12 chars). Examples: 'Auth method', 'Library', 'Approach'.",
						},
						"options": map[string]interface{}{
							"type": "array",
							"items": map[string]interface{}{
								"type": "object",
								"properties": map[string]interface{}{
									"label": map[string]interface{}{
										"type":        "string",
										"description": "The display text for this option that the user will see and select.",
									},
									"description": map[string]interface{}{
										"type":        "string",
										"description": "Explanation of what this option means or what will happen if chosen.",
									},
									"preview": map[string]interface{}{
										"type":        "string",
										"description": "Optional preview content rendered when this option is focused.",
									},
								},
								"required": []string{"label", "description"},
							},
							"minItems": 2,
							"maxItems": 4,
						},
						"multiSelect": map[string]interface{}{
							"type":        "boolean",
							"description": "Set to true to allow the user to select multiple options instead of just one.",
						},
					},
					"required": []string{"question", "header", "options"},
				},
				"minItems": 1,
				"maxItems": 4,
			},
			"answers": map[string]interface{}{
				"type":        "object",
				"description": "User answers collected by the interactive question component",
			},
			"annotations": map[string]interface{}{
				"type":        "object",
				"description": "Optional per-question annotations from the user",
			},
		},
		"required": []string{"questions"},
	}
	return json.Marshal(schema)
}

func (t *AskUserTool) Category() tools.ToolCategory {
	return tools.CategoryCustom
}

func (t *AskUserTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *AskUserTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

func (t *AskUserTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if isIMDrivenRun(opts) {
		return tools.NewToolError(imUnattendedToolError), nil
	}

	// Convert input to our structured type
	inputBytes, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}

	var askInput AskUserInput
	if err := json.Unmarshal(inputBytes, &askInput); err != nil {
		return nil, err
	}

	// Get chatID from CallOptions context
	chatID := ""
	if opts != nil && opts.Context != nil {
		if id, ok := opts.Context["chatID"].(string); ok {
			chatID = id
		}
	}
	if chatID == "" {
		// Fallback: return questions without waiting (no interactive session)
		if askInput.Answers == nil {
			askInput.Answers = make(map[string]string)
		}
		return &tools.ToolResult{
			Output: map[string]interface{}{
				"questions":   askInput.Questions,
				"answers":     askInput.Answers,
				"annotations": askInput.Annotations,
			},
		}, nil
	}

	// Generate a toolUseID for this question
	toolUseID := fmt.Sprintf("ask-%d", time.Now().UnixNano())

	// Convert questions to agent.QuestionData for stream event
	questionsData := make([]agent.QuestionData, len(askInput.Questions))
	for i, q := range askInput.Questions {
		optionsData := make([]agent.QuestionOptionData, len(q.Options))
		for j, o := range q.Options {
			optionsData[j] = agent.QuestionOptionData{
				Label:       o.Label,
				Description: o.Description,
				Preview:     o.Preview,
			}
		}
		questionsData[i] = agent.QuestionData{
			Question:    q.Question,
			Header:      q.Header,
			Options:     optionsData,
			MultiSelect: q.MultiSelect,
		}
	}

	// Emit ask_user stream event to frontend
	if opts != nil && opts.StreamCallback != nil {
		opts.StreamCallback(map[string]interface{}{
			"type":      "ask_user",
			"id":        toolUseID,
			"questions": askInput.Questions,
			"content":   "",
		})
	}

	// Register question request and wait for user response
	req := agent.GlobalQuestionManager.Register(chatID, toolUseID, questionsData)
	resp, err := agent.GlobalQuestionManager.Wait(ctx, req)
	if err != nil {
		slog.Warn("AskUser: wait error", "error", err)
	}

	if resp == nil {
		return &tools.ToolResult{
			Output: map[string]interface{}{
				"questions":   askInput.Questions,
				"answers":     map[string]string{},
				"annotations": map[string]map[string]any{},
				"cancelled":   true,
			},
		}, nil
	}

	return &tools.ToolResult{
		Output: map[string]interface{}{
			"questions":   askInput.Questions,
			"answers":     resp.Answers,
			"annotations": resp.Annotations,
		},
	}, nil
}
