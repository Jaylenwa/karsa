package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

type SidecarClient struct {
	manager *SidecarManager
	spec    *ModelSpec
}

func NewSidecarClient(manager *SidecarManager, spec *ModelSpec) *SidecarClient {
	return &SidecarClient{manager: manager, spec: spec}
}

func (c *SidecarClient) Chat(ctx context.Context, messages []Message, opts *ChatOptions) (MessageStream, error) {
	if c.manager == nil {
		return nil, fmt.Errorf("LLM sidecar is not configured")
	}
	if c.spec == nil {
		return nil, fmt.Errorf("model spec is not configured")
	}
	if opts == nil {
		opts = &ChatOptions{}
	}
	model := opts.Model
	if model == "" {
		model = c.spec.Name
	}
	ref := c.spec.Ref()
	if parsed, err := ParseModelRef(model); err == nil && !parsed.IsZero() {
		ref = parsed
	}
	req := sidecarChatRequest{
		Model:         ref,
		Messages:      make([]sidecarMessage, 0, len(messages)),
		SystemPrompt:  opts.SystemPrompt,
		Tools:         make([]sidecarToolDefinition, 0, len(opts.Tools)),
		MaxTokens:     clampRequestOutputTokens(opts.MaxOutputTokens, c.spec),
		Temperature:   opts.Temperature,
		TopP:          opts.TopP,
		TopK:          opts.TopK,
		StopSequences: opts.StopSequences,
		Metadata:      opts.Metadata,
	}
	toolNames := make(map[string]string)
	for _, msg := range messages {
		req.Messages = append(req.Messages, sidecarMessageFromLLM(msg, c.spec, toolNames))
	}
	if ModelSupportsTools(c.spec) {
		for _, tool := range opts.Tools {
			req.Tools = append(req.Tools, sidecarToolDefinition{
				Name:        tool.Name,
				Description: tool.Description,
				InputSchema: tool.InputSchema,
			})
		}
	}
	events, err := c.manager.StreamChat(ctx, req)
	if err != nil {
		return nil, err
	}
	return newEventMessageStream(events), nil
}

func (c *SidecarClient) Name() string {
	if c.spec == nil {
		return "sidecar"
	}
	return c.spec.Name
}

func (c *SidecarClient) Available(ctx context.Context) error {
	if c.manager == nil {
		return fmt.Errorf("LLM sidecar is not configured")
	}
	return c.manager.EnsureRunning(ctx)
}

type sidecarChatRequest struct {
	Model         ModelRef                `json:"model"`
	Messages      []sidecarMessage        `json:"messages"`
	SystemPrompt  string                  `json:"system_prompt,omitempty"`
	Tools         []sidecarToolDefinition `json:"tools,omitempty"`
	MaxTokens     int                     `json:"max_tokens,omitempty"`
	Temperature   float32                 `json:"temperature,omitempty"`
	TopP          float32                 `json:"top_p,omitempty"`
	TopK          int                     `json:"top_k,omitempty"`
	StopSequences []string                `json:"stop_sequences,omitempty"`
	Metadata      map[string]interface{}  `json:"metadata,omitempty"`
}

type sidecarMessage struct {
	Role    string                `json:"role"`
	Content string                `json:"content,omitempty"`
	Blocks  []sidecarContentBlock `json:"blocks,omitempty"`
}

type sidecarContentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ToolID    string          `json:"tool_id,omitempty"`
	ToolName  string          `json:"tool_name,omitempty"`
	ToolInput json.RawMessage `json:"tool_input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	MimeType  string          `json:"mime_type,omitempty"`
	Data      string          `json:"data,omitempty"`
	Name      string          `json:"name,omitempty"`
}

type sidecarToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

func sidecarMessageFromLLM(msg Message, spec *ModelSpec, toolNames map[string]string) sidecarMessage {
	sm := sidecarMessage{
		Role:    string(msg.Role()),
		Content: msg.Content(),
	}
	if rm, ok := msg.(RichMessage); ok {
		for _, block := range rm.Blocks() {
			if converted, ok := sidecarBlockFromLLM(block, spec, toolNames); ok {
				sm.Blocks = append(sm.Blocks, converted)
			}
		}
	}
	return sm
}

func sidecarBlockFromLLM(block ContentBlock, spec *ModelSpec, toolNames map[string]string) (sidecarContentBlock, bool) {
	switch v := block.(type) {
	case *TextBlock:
		return sidecarContentBlock{Type: string(ContentTypeText), Text: v.Text}, true
	case *ToolUseBlock:
		if !ModelSupportsTools(spec) {
			return sidecarContentBlock{}, false
		}
		if toolNames != nil && v.ID != "" && v.ToolName != "" {
			toolNames[v.ID] = v.ToolName
		}
		raw, _ := json.Marshal(v.Input)
		return sidecarContentBlock{Type: string(ContentTypeToolUse), ToolID: v.ID, ToolName: v.ToolName, ToolInput: raw}, true
	case *ToolResultBlock:
		if !ModelSupportsTools(spec) {
			return sidecarContentBlock{Type: string(ContentTypeText), Text: v.Content}, true
		}
		name := ""
		if toolNames != nil {
			name = toolNames[v.ToolUseID]
		}
		if name == "" {
			return sidecarContentBlock{Type: string(ContentTypeText), Text: v.Content}, true
		}
		return sidecarContentBlock{Type: string(ContentTypeToolResult), ToolUseID: v.ToolUseID, ToolName: name, Text: v.Content, IsError: v.IsError}, true
	case *ThinkingBlock:
		if !ModelSupportsThinking(spec) {
			return sidecarContentBlock{}, false
		}
		return sidecarContentBlock{Type: string(ContentTypeThinking), Thinking: v.Thinking, Signature: v.Signature}, true
	case *ImageBlock:
		if !ModelSupportsVision(spec) {
			return sidecarContentBlock{}, false
		}
		return sidecarContentBlock{
			Type:     string(ContentTypeImage),
			MimeType: v.MimeType,
			Data:     base64.StdEncoding.EncodeToString(v.Data),
			Name:     v.Name,
		}, true
	default:
		return sidecarContentBlock{}, false
	}
}

func clampRequestOutputTokens(requested int, spec *ModelSpec) int {
	if requested <= 0 {
		return 0
	}
	if spec != nil && spec.OutputTokenLimit > 0 && requested > spec.OutputTokenLimit {
		return spec.OutputTokenLimit
	}
	return requested
}
