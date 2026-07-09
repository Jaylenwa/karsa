package tools

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestExecuteBatchStopsSerialToolsAfterCancel(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register(context.Background(), serialBlockingTool{name: "first"}); err != nil {
		t.Fatal(err)
	}
	second := &countingTool{serialBlockingTool: serialBlockingTool{name: "second"}}
	if err := registry.Register(context.Background(), second); err != nil {
		t.Fatal(err)
	}

	firstTool, err := registry.Get(context.Background(), "first")
	if err != nil {
		t.Fatal(err)
	}
	secondTool, err := registry.Get(context.Background(), "second")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results, err := NewBatchExecutor(registry).ExecuteBatch(ctx, []ToolCall{
		{Tool: firstTool, ToolUseID: "first", StartTime: time.Now()},
		{Tool: secondTool, ToolUseID: "second", StartTime: time.Now()},
	}, DefaultCallOptions())
	if err == nil {
		t.Fatal("ExecuteBatch error = nil, want context cancellation")
	}
	if len(results) != 0 {
		t.Fatalf("results len = %d, want 0", len(results))
	}
	if second.calls != 0 {
		t.Fatalf("second tool calls = %d, want 0", second.calls)
	}
}

func TestExecuteBatchInjectsToolIdentityIntoCallOptions(t *testing.T) {
	registry := NewRegistry()
	tool := &identityCaptureTool{name: "identity"}
	if err := registry.Register(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	registered, err := registry.Get(context.Background(), "identity")
	if err != nil {
		t.Fatal(err)
	}

	results, err := NewBatchExecutor(registry).ExecuteBatch(context.Background(), []ToolCall{{
		Tool:      registered,
		ToolUseID: "toolu-123",
		StartTime: time.Now(),
	}}, DefaultCallOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Error != nil {
		t.Fatalf("results = %+v, want one successful result", results)
	}
	if tool.toolUseID != "toolu-123" {
		t.Fatalf("toolUseID context = %q, want toolu-123", tool.toolUseID)
	}
	if tool.toolName != "identity" {
		t.Fatalf("toolName context = %q, want identity", tool.toolName)
	}
}

type serialBlockingTool struct {
	ToolDefaults
	name string
}

func (t serialBlockingTool) Name() string { return t.name }
func (t serialBlockingTool) Description(context.Context) (string, error) {
	return t.name, nil
}
func (t serialBlockingTool) Category() ToolCategory { return CategoryText }
func (t serialBlockingTool) Call(ctx context.Context, _ map[string]interface{}, _ *CallOptions) (*ToolResult, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (t serialBlockingTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"object"}`), nil
}
func (t serialBlockingTool) IsConcurrencySafe(map[string]interface{}) bool { return false }
func (t serialBlockingTool) PermissionSpec(map[string]interface{}, string) ToolPermissionSpec {
	return AlwaysSafePermissionSpec()
}

type countingTool struct {
	serialBlockingTool
	calls int
}

func (t *countingTool) Name() string { return t.name }
func (t *countingTool) Call(_ context.Context, _ map[string]interface{}, _ *CallOptions) (*ToolResult, error) {
	t.calls++
	return NewToolResult(nil), nil
}

type identityCaptureTool struct {
	ToolDefaults
	name      string
	toolUseID string
	toolName  string
}

func (t *identityCaptureTool) Name() string { return t.name }
func (t *identityCaptureTool) Description(context.Context) (string, error) {
	return t.name, nil
}
func (t *identityCaptureTool) Category() ToolCategory { return CategoryText }
func (t *identityCaptureTool) Call(_ context.Context, _ map[string]interface{}, opts *CallOptions) (*ToolResult, error) {
	t.toolUseID, _ = opts.Context["toolUseID"].(string)
	t.toolName, _ = opts.Context["toolName"].(string)
	return NewToolResult("ok"), nil
}
func (t *identityCaptureTool) Schema(context.Context) (json.RawMessage, error) {
	return json.RawMessage(`{"type":"object"}`), nil
}
func (t *identityCaptureTool) IsConcurrencySafe(map[string]interface{}) bool { return false }
func (t *identityCaptureTool) PermissionSpec(map[string]interface{}, string) ToolPermissionSpec {
	return AlwaysSafePermissionSpec()
}
