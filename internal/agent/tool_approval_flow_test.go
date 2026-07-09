package agent

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

func TestApprovalDisplayPattern(t *testing.T) {
	if got := approvalDisplayPattern("Write", "/tmp/source.go"); got != "Write(/tmp/source.go)" {
		t.Fatalf("approvalDisplayPattern = %q, want formatted pattern", got)
	}
	if got := approvalDisplayPattern("Write", ""); got != "" {
		t.Fatalf("approvalDisplayPattern empty = %q, want empty", got)
	}
}

func TestToolApprovalFlowHardDenyEmitsDeniedResult(t *testing.T) {
	store := state.NewInMemoryStore()
	executor := newToolExecutor(tools.NewRegistry(), store, NewApprovalManager())
	flow := newToolApprovalFlow(executor)
	call := &tools.ToolCall{
		Tool:      permissionTestTool{name: "Write"},
		Input:     map[string]interface{}{"file_path": "/tmp/source.go"},
		ToolUseID: "tool-1",
	}
	var output *StreamOutput

	result, err := flow.Handle(context.Background(), toolApprovalRequest{
		Call:   call,
		ChatID: "chat-1",
		Config: &ToolExecutorConfig{},
		Result: &types.PermissionCheckResult{
			Allowed:          false,
			Reason:           "denied by test",
			RequiresApproval: false,
			Source:           "test",
		},
		Callback: func(event *StreamOutput) {
			output = event
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Denied {
		t.Fatal("Denied = false, want true")
	}
	if output == nil || !output.IsError || output.Type != StreamOutputToolResult {
		t.Fatalf("output = %#v, want denied tool result", output)
	}
	if !strings.Contains(output.Content, "denied by test") {
		t.Fatalf("output content = %q, want denial reason", output.Content)
	}
}

func TestManualApprovalActorEmitsRequestAndAllows(t *testing.T) {
	approval := NewApprovalManager()
	actor := manualApprovalActor{manager: approval}
	call := &tools.ToolCall{
		Tool:      permissionTestTool{name: "Write"},
		Input:     map[string]interface{}{"file_path": "/tmp/source.go"},
		ToolUseID: "tool-1",
	}
	var output *StreamOutput
	done := make(chan approvalActorResult, 1)
	errCh := make(chan error, 1)

	go func() {
		result, err := actor.Approve(context.Background(), toolApprovalRequest{
			Call:   call,
			ChatID: "chat-1",
			Config: &ToolExecutorConfig{WorkingDir: "/tmp"},
			Result: &types.PermissionCheckResult{
				Allowed:          false,
				Reason:           "requires approval",
				RequiresApproval: true,
				Source:           "test_source",
			},
			Callback: func(event *StreamOutput) {
				output = event
			},
		})
		if err != nil {
			errCh <- err
			return
		}
		done <- result
	}()

	deadline := time.After(2 * time.Second)
	for output == nil {
		select {
		case err := <-errCh:
			t.Fatal(err)
		case <-deadline:
			t.Fatal("approval request was not emitted")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	if output.Type != StreamOutputApprovalRequest || output.PermissionSource != "test_source" || output.RulePattern != "Write(/tmp/source.go)" {
		t.Fatalf("output = %#v, want approval request with source and display pattern", output)
	}
	if _, _, _, _, err := approval.ResolveDetailed("tool-1", ApprovalAllow); err != nil {
		t.Fatalf("resolve approval: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatal(err)
	case result := <-done:
		if result.Decision != ApprovalAllow {
			t.Fatalf("decision = %q, want allow", result.Decision)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("manual actor did not return")
	}
}

func TestSubAgentApprovalActorAllowsWithoutPrompt(t *testing.T) {
	var prompted bool
	result, err := subAgentApprovalActor{}.Approve(context.Background(), toolApprovalRequest{
		Call:   &tools.ToolCall{Tool: permissionTestTool{name: "Write"}, ToolUseID: "tool-1"},
		ChatID: "chat-1",
		Config: &ToolExecutorConfig{IsSubAgent: true},
		Result: &types.PermissionCheckResult{Allowed: false, RequiresApproval: true, Reason: "requires approval"},
		Callback: func(*StreamOutput) {
			prompted = true
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Decision != ApprovalAllow {
		t.Fatalf("decision = %q, want allow", result.Decision)
	}
	if prompted {
		t.Fatal("sub-agent actor emitted an approval prompt")
	}
}

func TestAutoReviewApprovalActorFailsWithoutReviewerAndDoesNotPrompt(t *testing.T) {
	executor := newToolExecutor(tools.NewRegistry(), state.NewInMemoryStore(), NewApprovalManager())
	flow := newToolApprovalFlow(executor)
	call := &tools.ToolCall{
		Tool:      permissionTestTool{name: "Write"},
		Input:     map[string]interface{}{"file_path": "/tmp/source.go"},
		ToolUseID: "tool-1",
	}
	var events []*StreamOutput

	result, err := flow.Handle(context.Background(), toolApprovalRequest{
		Call:   call,
		ChatID: "chat-1",
		Config: &ToolExecutorConfig{WorkingDir: "/tmp"},
		Result: &types.PermissionCheckResult{
			Allowed:          false,
			Reason:           "requires approval",
			RequiresApproval: true,
			Source:           "test_source",
			ApprovalRoute:    string(types.RouteAutoReview),
		},
		Callback: func(event *StreamOutput) {
			events = append(events, event)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Denied {
		t.Fatal("Denied = false, want deny when reviewer is unavailable")
	}
	if !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "failed") {
		t.Fatalf("events = %#v, want failed auto-review update", events)
	}
	for _, event := range events {
		if event.Type == StreamOutputApprovalRequest {
			t.Fatal("auto-review failure emitted manual prompt")
		}
	}
}

func TestAutoReviewApprovalActorAllowsWithoutManualPrompt(t *testing.T) {
	approval := NewApprovalManager()
	executor := newToolExecutor(tools.NewRegistry(), state.NewInMemoryStore(), approval)
	executor.setApprovalReviewer(fakeApprovalReviewer{result: autoReviewResult{Decision: autoReviewDecisionAllow, Reason: "safe"}})
	flow := newToolApprovalFlow(executor)
	var events []*StreamOutput

	result, err := flow.Handle(context.Background(), toolApprovalRequest{
		Call:   &tools.ToolCall{Tool: permissionTestTool{name: "Write"}, Input: map[string]interface{}{"file_path": "/tmp/source.go"}, ToolUseID: "tool-1"},
		ChatID: "chat-1",
		Config: &ToolExecutorConfig{WorkingDir: "/tmp"},
		Result: &types.PermissionCheckResult{
			Allowed:          false,
			Reason:           "requires approval",
			RequiresApproval: true,
			Source:           "test_source",
			ApprovalRoute:    string(types.RouteAutoReview),
		},
		Callback: func(event *StreamOutput) {
			events = append(events, event)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Denied {
		t.Fatal("Denied = true, want auto-review allow")
	}
	if len(events) != 2 {
		t.Fatalf("events = %#v, want reviewing and allowed updates", events)
	}
	if events[0].Type != StreamOutputAutoReviewUpdate || events[0].AutoReviewStatus != "reviewing" {
		t.Fatalf("first event = %#v, want reviewing update", events[0])
	}
	if events[1].Type != StreamOutputAutoReviewUpdate || events[1].AutoReviewStatus != "allowed" || events[1].Content != "safe" {
		t.Fatalf("second event = %#v, want allowed update", events[1])
	}
	for _, event := range events {
		if event.Type == StreamOutputApprovalRequest {
			t.Fatal("auto-review allow emitted manual prompt")
		}
	}
}

func TestAutoReviewApprovalActorInvalidDecisionFailsWithoutManualPrompt(t *testing.T) {
	executor := newToolExecutor(tools.NewRegistry(), state.NewInMemoryStore(), NewApprovalManager())
	executor.setApprovalReviewer(fakeApprovalReviewer{result: autoReviewResult{Decision: autoReviewDecision("ask"), Reason: "uncertain"}})
	flow := newToolApprovalFlow(executor)
	call := &tools.ToolCall{
		Tool:      permissionTestTool{name: "Write"},
		Input:     map[string]interface{}{"file_path": "/tmp/source.go"},
		ToolUseID: "tool-1",
	}
	var events []*StreamOutput

	result, err := flow.Handle(context.Background(), toolApprovalRequest{
		Call:   call,
		ChatID: "chat-1",
		Config: &ToolExecutorConfig{WorkingDir: "/tmp"},
		Result: &types.PermissionCheckResult{
			Allowed:          false,
			Reason:           "requires approval",
			RequiresApproval: true,
			Source:           "test_source",
			ApprovalRoute:    string(types.RouteAutoReview),
		},
		Callback: func(event *StreamOutput) {
			events = append(events, event)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Denied {
		t.Fatal("Denied = false, want invalid reviewer decision to deny")
	}
	if !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "reviewing") || !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "failed") {
		t.Fatalf("events = %#v, want reviewing and failed updates", events)
	}
	for _, event := range events {
		if event.Type == StreamOutputApprovalRequest {
			t.Fatal("auto-review invalid decision emitted manual prompt")
		}
	}
}

func TestAutoReviewApprovalActorCanReviewBoundaryPrompt(t *testing.T) {
	approval := NewApprovalManager()
	executor := newToolExecutor(tools.NewRegistry(), state.NewInMemoryStore(), approval)
	executor.setApprovalReviewer(fakeApprovalReviewer{result: autoReviewResult{Decision: autoReviewDecisionAllow, Reason: "safe"}})
	flow := newToolApprovalFlow(executor)
	call := &tools.ToolCall{
		Tool:      permissionTestTool{name: "Write"},
		Input:     map[string]interface{}{"file_path": "/tmp/outside.go"},
		ToolUseID: "tool-1",
	}
	var events []*StreamOutput
	result, err := flow.Handle(context.Background(), toolApprovalRequest{
		Call:   call,
		ChatID: "chat-1",
		Config: &ToolExecutorConfig{WorkingDir: "/tmp"},
		Result: &types.PermissionCheckResult{
			Allowed:          false,
			Reason:           "outside workspace",
			RequiresApproval: true,
			Source:           "workspace_boundary",
			ApprovalRoute:    string(types.RouteAutoReview),
		},
		Callback: func(event *StreamOutput) {
			events = append(events, event)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Denied {
		t.Fatal("Denied = true, want auto-review allow for boundary prompt")
	}
	if !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "reviewing") || !hasStreamEvent(events, StreamOutputAutoReviewUpdate, "allowed") {
		t.Fatalf("events = %#v, want reviewing and allowed auto-review updates", events)
	}
	for _, event := range events {
		if event.Type == StreamOutputApprovalRequest {
			t.Fatal("boundary auto-review emitted manual approval prompt")
		}
	}
}

func TestToolApprovalFlowRequiresApprovalAllowsNilConfig(t *testing.T) {
	approval := NewApprovalManager()
	executor := newToolExecutor(tools.NewRegistry(), state.NewInMemoryStore(), approval)
	flow := newToolApprovalFlow(executor)
	call := &tools.ToolCall{
		Tool:      permissionTestTool{name: "Write"},
		Input:     map[string]interface{}{"file_path": "/tmp/source.go"},
		ToolUseID: "tool-1",
	}
	var output *StreamOutput
	done := make(chan toolApprovalFlowResult, 1)
	errCh := make(chan error, 1)

	go func() {
		result, err := flow.Handle(context.Background(), toolApprovalRequest{
			Call:   call,
			ChatID: "chat-1",
			Result: &types.PermissionCheckResult{
				Allowed:          false,
				Reason:           "requires approval",
				RequiresApproval: true,
				Source:           "test_source",
			},
			Callback: func(event *StreamOutput) {
				output = event
			},
		})
		if err != nil {
			errCh <- err
			return
		}
		done <- result
	}()

	deadline := time.After(2 * time.Second)
	for output == nil {
		select {
		case err := <-errCh:
			t.Fatal(err)
		case <-deadline:
			t.Fatal("approval request was not emitted")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	if _, _, _, _, err := approval.ResolveDetailed("tool-1", ApprovalDeny); err != nil {
		t.Fatalf("resolve approval: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatal(err)
	case result := <-done:
		if !result.Denied {
			t.Fatal("Denied = false, want deny")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("approval flow did not return")
	}
}

func TestParseAutoReviewResponse(t *testing.T) {
	result := parseAutoReviewResponse(`{"decision":"allow","reason":"workspace safe"}`)
	if result.Decision != autoReviewDecisionAllow || result.Reason != "workspace safe" {
		t.Fatalf("result = %#v, want allow", result)
	}

	result = parseAutoReviewResponse(`not json`)
	if result.Decision != autoReviewDecisionFailed || result.Metadata.ParseIssue != "unparseable" {
		t.Fatalf("decision = %q, want failed for invalid JSON", result.Decision)
	}

	result = parseAutoReviewResponse(`{"decision":"ask","reason":"uncertain"}`)
	if result.Decision != autoReviewDecisionFailed || result.Metadata.ParseIssue != "unknown_decision" {
		t.Fatalf("decision = %q, want failed for ask decision", result.Decision)
	}
}

func TestBuildAutoReviewPromptIncludesPermissionContext(t *testing.T) {
	req := toolApprovalReviewRequest{
		ToolName:   "Bash",
		ToolInput:  map[string]interface{}{"command": "ffmpeg -i assets/video.mp4 sandbox/frames/frame_%02d.png"},
		WorkingDir: "/session/sandbox",
		Context: &types.ToolPermissionContext{
			Profile:     types.PermissionProfileAutoReview,
			SessionType: types.SessionTypeChat,
			SandboxPath: "/session/sandbox",
			Scope: types.PermissionScope{
				WorkspaceRoots: []types.PermissionScopeRoot{{Path: "/session/sandbox", Kind: types.PermissionScopeWorkspace, Source: types.RuleSourceSession}},
				ScratchRoots:   []types.PermissionScopeRoot{{Path: "/private/tmp", Kind: types.PermissionScopeScratch, Source: types.RuleSourcePolicySettings}},
				AssetRoots:     []types.PermissionScopeRoot{{Path: "/session/assets", Kind: types.PermissionScopeAssets, Source: types.RuleSourceSession}},
			},
		},
		Permission: &types.PermissionCheckResult{
			Allowed:          false,
			Reason:           "shell_mutates_filesystem",
			RequiresApproval: true,
			Source:           "shell_mutates_filesystem",
			Outcome:          string(types.OutcomeAsk),
			ApprovalRoute:    string(types.RouteAutoReview),
		},
	}

	prompt, err := buildAutoReviewPrompt(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"profile":"autoReview"`,
		`"sandboxPath":"/session/sandbox"`,
		`"assetRoots":[{"path":"/session/assets"`,
		`"scratchRoots":[{"path":"/private/tmp"`,
		`Permission context JSON:`,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestAutoReviewSystemPromptNamesLowRiskAssetToScratchWorkflow(t *testing.T) {
	for _, want := range []string{
		`Return only compact JSON`,
		`"allow"|"deny"`,
		`"assets" roots contain user-provided attachments`,
		`"scratch" roots and the session scratch root are disposable`,
		`extracting frames from an uploaded video`,
		`do not deny only because the permission engine asked for review`,
	} {
		if !strings.Contains(autoReviewSystemPrompt, want) {
			t.Fatalf("autoReviewSystemPrompt missing %q", want)
		}
	}
}

func TestLLMAutoReviewRetriesEmptyResponse(t *testing.T) {
	client := &autoReviewTestClient{
		streams: []*autoReviewTestStream{
			{stop: llm.StopReasonEndTurn, usage: &llm.Usage{InputTokens: 10, OutputTokens: 0}},
			{blocks: []llm.ContentBlock{&llm.TextBlock{Text: `{"decision":"allow","reason":"safe after retry"}`}}, stop: llm.StopReasonEndTurn, usage: &llm.Usage{InputTokens: 10, OutputTokens: 8}},
		},
	}
	reviewer := newLLMApprovalReviewer(client, "test-model")
	result, err := reviewer.Review(context.Background(), toolApprovalReviewRequest{
		ToolName:   "Bash",
		ToolInput:  map[string]interface{}{"command": "touch ok"},
		WorkingDir: "/tmp",
		Permission: &types.PermissionCheckResult{Reason: "requires approval"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if client.calls != 2 {
		t.Fatalf("calls = %d, want retry after empty response", client.calls)
	}
	if result.Decision != autoReviewDecisionAllow || result.Reason != "safe after retry" {
		t.Fatalf("result = %#v, want allow from retry", result)
	}
	if result.Metadata.Attempt != 2 || result.Metadata.Attempts != 2 || result.Metadata.Model != "test-model" || result.Metadata.OutputTokens != 8 {
		t.Fatalf("metadata = %#v, want retry diagnostics", result.Metadata)
	}
}

func hasStreamEvent(events []*StreamOutput, eventType StreamOutputType, status string) bool {
	for _, event := range events {
		if event == nil || event.Type != eventType {
			continue
		}
		if status == "" || event.AutoReviewStatus == status {
			return true
		}
	}
	return false
}

type fakeApprovalReviewer struct {
	result autoReviewResult
	err    error
}

func (r fakeApprovalReviewer) Review(context.Context, toolApprovalReviewRequest) (autoReviewResult, error) {
	return r.result, r.err
}

type autoReviewTestClient struct {
	streams []*autoReviewTestStream
	calls   int
}

func (c *autoReviewTestClient) Chat(context.Context, []llm.Message, *llm.ChatOptions) (llm.MessageStream, error) {
	c.calls++
	if len(c.streams) == 0 {
		return &autoReviewTestStream{}, nil
	}
	stream := c.streams[0]
	c.streams = c.streams[1:]
	return stream, nil
}

func (c *autoReviewTestClient) Name() string { return "auto-review-test-client" }

func (c *autoReviewTestClient) Available(context.Context) error { return nil }

type autoReviewTestStream struct {
	blocks []llm.ContentBlock
	usage  *llm.Usage
	stop   llm.StopReason
	idx    int
}

func (s *autoReviewTestStream) Next(context.Context) (llm.ContentBlock, error) {
	if s.idx >= len(s.blocks) {
		return nil, io.EOF
	}
	block := s.blocks[s.idx]
	s.idx++
	return block, nil
}

func (s *autoReviewTestStream) Usage() *llm.Usage { return s.usage }

func (s *autoReviewTestStream) Stop() llm.StopReason { return s.stop }

func (s *autoReviewTestStream) ContentBlocks() []llm.ContentBlock { return s.blocks }
