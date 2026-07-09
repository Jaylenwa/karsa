package agent

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

func TestSubmitInputReturnsAbortedWhenToolCancels(t *testing.T) {
	registry := tools.NewRegistry()
	if err := registry.Register(context.Background(), abortBlockingTool{}); err != nil {
		t.Fatal(err)
	}

	engine := NewEngine(DefaultEngineConfig(), abortToolClient{}, registry, state.NewInMemoryStore(), &types.ToolPermissionContext{})
	engine.SetModelSpec(&llm.ModelSpec{Name: "abort-test", OutputTokenLimit: 4096, ContextWindow: 100000})

	abortCtrl := NewAbortController("chat")
	started := make(chan struct{})
	done := make(chan *AgentResponse, 1)
	go func() {
		response, err := engine.SubmitInput(context.Background(), &UserInput{Text: "run tool"}, &SubmitOptions{
			ChatID:          "chat",
			RunID:           "abort-run",
			AbortController: abortCtrl,
			OutputCallback: func(output *StreamOutput) {
				if output.Type == StreamOutputToolCall {
					close(started)
				}
			},
		})
		if err != nil {
			t.Errorf("SubmitInput error: %v", err)
		}
		done <- response
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("tool call did not start")
	}

	abortCtrl.Abort("test_abort")

	select {
	case response := <-done:
		if response == nil {
			t.Fatal("response is nil")
		}
		if response.StopReason != "aborted" {
			t.Fatalf("StopReason = %q, want aborted", response.StopReason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SubmitInput did not return after abort")
	}
}

type abortToolClient struct{}

func (abortToolClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	return &abortToolStream{blocks: []llm.ContentBlock{&llm.ToolUseBlock{
		ID:       "tool-1",
		ToolName: "AbortBlocking",
		Input:    map[string]interface{}{},
	}}}, nil
}
func (abortToolClient) Name() string                    { return "abort-tool" }
func (abortToolClient) Available(context.Context) error { return nil }

type abortToolStream struct {
	blocks []llm.ContentBlock
	index  int
}

func (s *abortToolStream) Next(context.Context) (llm.ContentBlock, error) {
	if s.index >= len(s.blocks) {
		return nil, io.EOF
	}
	block := s.blocks[s.index]
	s.index++
	return block, nil
}
func (s *abortToolStream) Usage() *llm.Usage                 { return &llm.Usage{InputTokens: 1, OutputTokens: 1} }
func (s *abortToolStream) Stop() llm.StopReason              { return llm.StopReasonToolUse }
func (s *abortToolStream) ContentBlocks() []llm.ContentBlock { return s.blocks }

type abortBlockingTool struct {
	tools.ToolDefaults
}

func (abortBlockingTool) Name() string { return "AbortBlocking" }
func (abortBlockingTool) Description(context.Context) (string, error) {
	return "blocks until cancelled", nil
}
func (abortBlockingTool) Category() tools.ToolCategory { return tools.CategoryText }
func (abortBlockingTool) Call(ctx context.Context, _ map[string]interface{}, _ *tools.CallOptions) (*tools.ToolResult, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (abortBlockingTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"object"}`), nil
}
func (abortBlockingTool) IsConcurrencySafe(map[string]interface{}) bool { return false }
func (abortBlockingTool) PermissionSpec(map[string]interface{}, string) tools.ToolPermissionSpec {
	return tools.AlwaysSafePermissionSpec()
}
