package tools

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ToolCall represents a tool to be executed
type ToolCall struct {
	Tool      Tool
	Input     map[string]interface{}
	ToolUseID string
	StartTime time.Time
}

// ExecutionResult represents the result of an execution
type ExecutionResult struct {
	ToolUseID string
	ToolName  string
	Result    *ToolResult
	Error     error
	Duration  time.Duration
}

// orchestrator handles tool execution with concurrency control
type orchestrator struct {
	registry Registry
}

// newOrchestrator creates a new tool orchestrator
func newOrchestrator(registry Registry) *orchestrator {
	return &orchestrator{
		registry: registry,
	}
}

// executeConcurrent executes tools in parallel
func (o *orchestrator) executeConcurrent(ctx context.Context, calls []ToolCall, opts *CallOptions) []*ExecutionResult {
	results := make([]*ExecutionResult, len(calls))
	var wg sync.WaitGroup

	for i, tc := range calls {
		if err := ctx.Err(); err != nil {
			for j := i; j < len(calls); j++ {
				results[j] = cancelledExecutionResult(calls[j], err)
			}
			break
		}
		wg.Add(1)
		go func(idx int, call ToolCall) {
			defer wg.Done()
			results[idx] = o.executeSingle(ctx, call, opts)
		}(i, tc)
	}

	wg.Wait()
	return results
}

// executeSingle executes a single tool call
func (o *orchestrator) executeSingle(ctx context.Context, tc ToolCall, opts *CallOptions) *ExecutionResult {
	startTime := time.Now()
	result := &ExecutionResult{
		ToolUseID: tc.ToolUseID,
		ToolName:  tc.Tool.Name(),
	}

	// Execute tool
	var toolResult *ToolResult
	var err error
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = ctxErr
	} else {
		toolResult, err = tc.Tool.Call(ctx, tc.Input, callOptionsForTool(opts, tc))
	}

	result.Result = toolResult
	result.Error = err
	result.Duration = time.Since(startTime)

	return result
}

func callOptionsForTool(opts *CallOptions, tc ToolCall) *CallOptions {
	if opts == nil {
		opts = DefaultCallOptions()
	}
	cloned := *opts
	cloned.Context = make(map[string]interface{}, len(opts.Context)+2)
	for key, value := range opts.Context {
		cloned.Context[key] = value
	}
	cloned.Context["toolUseID"] = tc.ToolUseID
	cloned.Context["toolName"] = tc.Tool.Name()
	return &cloned
}

func cancelledExecutionResult(tc ToolCall, err error) *ExecutionResult {
	if err == nil {
		err = context.Canceled
	}
	return &ExecutionResult{
		ToolUseID: tc.ToolUseID,
		ToolName:  tc.Tool.Name(),
		Error:     err,
		Duration:  time.Since(tc.StartTime),
	}
}

// BatchExecutor handles batch tool execution
type BatchExecutor struct {
	orchestrator *orchestrator
	maxBatchSize int
}

// NewBatchExecutor creates a new batch executor
func NewBatchExecutor(registry Registry) *BatchExecutor {
	return &BatchExecutor{
		orchestrator: newOrchestrator(registry),
		maxBatchSize: 10,
	}
}

// ExecuteBatch executes a batch of tool calls
func (e *BatchExecutor) ExecuteBatch(ctx context.Context, calls []ToolCall, opts *CallOptions) ([]*ExecutionResult, error) {
	if len(calls) == 0 {
		return nil, nil
	}

	// Group by concurrency safety
	var concurrent []ToolCall
	var serial []ToolCall
	for _, tc := range calls {
		if tc.Tool.IsConcurrencySafe(tc.Input) {
			concurrent = append(concurrent, tc)
		} else {
			serial = append(serial, tc)
		}
	}

	results := make([]*ExecutionResult, 0, len(calls))

	// Execute concurrent tools in parallel
	if len(concurrent) > 0 {
		concurrentResults := e.orchestrator.executeConcurrent(ctx, concurrent, opts)
		results = append(results, concurrentResults...)
		if err := ctx.Err(); err != nil {
			return results, err
		}
	}

	// Execute serial tools sequentially
	for _, tc := range serial {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		result := e.orchestrator.executeSingle(ctx, tc, opts)
		results = append(results, result)
		if result.Error != nil && errors.Is(result.Error, context.Canceled) {
			return results, result.Error
		}
	}

	return results, nil
}
