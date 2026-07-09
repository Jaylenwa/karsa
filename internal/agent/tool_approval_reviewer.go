package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

type autoReviewDecision string

const (
	autoReviewDecisionAllow  autoReviewDecision = "allow"
	autoReviewDecisionDeny   autoReviewDecision = "deny"
	autoReviewDecisionFailed autoReviewDecision = "failed"
)

type autoReviewResult struct {
	Decision autoReviewDecision
	Reason   string
	Metadata autoReviewMetadata
}

type autoReviewMetadata struct {
	Model        string `json:"model,omitempty"`
	Attempt      int    `json:"attempt,omitempty"`
	Attempts     int    `json:"attempts,omitempty"`
	StopReason   string `json:"stopReason,omitempty"`
	InputTokens  int    `json:"inputTokens,omitempty"`
	OutputTokens int    `json:"outputTokens,omitempty"`
	BlockCount   int    `json:"blockCount,omitempty"`
	TextLength   int    `json:"textLength,omitempty"`
	ParseIssue   string `json:"parseIssue,omitempty"`
}

type toolApprovalReviewer interface {
	Review(ctx context.Context, req toolApprovalReviewRequest) (autoReviewResult, error)
}

type toolApprovalReviewRequest struct {
	ToolName   string
	ToolInput  map[string]interface{}
	WorkingDir string
	Context    *types.ToolPermissionContext
	Permission *types.PermissionCheckResult
}

type llmApprovalReviewer struct {
	client llm.Client
	model  string
}

func newLLMApprovalReviewer(client llm.Client, model string) llmApprovalReviewer {
	return llmApprovalReviewer{client: client, model: model}
}

func (r llmApprovalReviewer) Review(ctx context.Context, req toolApprovalReviewRequest) (autoReviewResult, error) {
	if r.client == nil {
		return autoReviewResult{Decision: autoReviewDecisionFailed, Reason: "reviewer unavailable", Metadata: autoReviewMetadata{ParseIssue: "unavailable"}}, nil
	}
	prompt, err := buildAutoReviewPrompt(req)
	if err != nil {
		return autoReviewResult{}, err
	}
	var last autoReviewResult
	const attempts = 2
	for attempt := 1; attempt <= attempts; attempt++ {
		result, err := r.reviewOnce(ctx, prompt, attempt, attempts)
		if err != nil {
			return autoReviewResult{}, err
		}
		last = result
		if !autoReviewShouldRetry(result) {
			return result, nil
		}
	}
	return last, nil
}

func (r llmApprovalReviewer) reviewOnce(ctx context.Context, prompt string, attempt, attempts int) (autoReviewResult, error) {
	stream, err := r.client.Chat(ctx, []llm.Message{
		llm.NewSimpleMessage("auto-review-request", llm.RoleUser, prompt),
	}, &llm.ChatOptions{
		Model:           r.model,
		MaxOutputTokens: 300,
		Temperature:     0,
		SystemPrompt:    autoReviewSystemPrompt,
	})
	if err != nil {
		return autoReviewResult{}, err
	}
	var text strings.Builder
	blockCount := 0
	for {
		block, err := stream.Next(ctx)
		if err == io.EOF {
			break
		}
		if err != nil {
			return autoReviewResult{}, err
		}
		blockCount++
		if tb, ok := block.(*llm.TextBlock); ok {
			text.WriteString(tb.Text)
		}
	}
	result := parseAutoReviewResponse(text.String())
	metadata := autoReviewMetadata{
		Model:      r.model,
		Attempt:    attempt,
		Attempts:   attempts,
		StopReason: string(stream.Stop()),
		BlockCount: blockCount,
		TextLength: text.Len(),
	}
	if usage := stream.Usage(); usage != nil {
		metadata.InputTokens = usage.InputTokens
		metadata.OutputTokens = usage.OutputTokens
	}
	if result.Metadata.ParseIssue != "" {
		metadata.ParseIssue = result.Metadata.ParseIssue
	}
	result.Metadata = metadata
	return result, nil
}

func autoReviewShouldRetry(result autoReviewResult) bool {
	return result.Decision == autoReviewDecisionFailed &&
		(result.Metadata.ParseIssue == "empty" || result.Metadata.ParseIssue == "unparseable")
}

const autoReviewSystemPrompt = `You are Karsa's automatic permission reviewer.
Return only compact JSON:
{"decision":"allow"|"deny","reason":"short reason"}

Your job:
- Decide whether this single tool call may run without interrupting the user.
- Your default posture is permissive: allow the tool call unless there is a clear, concrete high-risk reason to deny.
- You cannot grant capabilities beyond the current permission context. You only decide whether the requested approval is safe enough to handle automatically.
- Use only allow or deny. Never ask the user, never propose manual approval, and never return markdown.

Permission model:
- "workspace" roots are normal working areas and may be read or written.
- "scratch" roots and the session scratch root are disposable working areas and may be read or written.
- "assets" roots contain user-provided attachments. They may be read, but must not be modified, deleted, or overwritten.
- "read_only" roots may be read, but must not be modified.
- Paths outside supplied roots are normally out of scope, but narrow read-only inspection may be allowed when clearly harmless.

Allow by default when the operation is reasonably bounded and non-destructive:
- Reading, listing, searching, grepping, diffing, inspecting metadata, diagnostics, or checking file contents.
- Creating, editing, formatting, compiling, testing, or generating files inside workspace/scratch roots.
- Reading attached assets and writing derived outputs into workspace/scratch roots.
- Running local project commands such as build, test, lint, format, typecheck, codegen, preview, or script execution when effects are limited to workspace/scratch.
- Creating temporary files, caches, logs, reports, screenshots, extracted frames, or generated artifacts inside workspace/scratch.
- Git read-only commands such as status, diff, log, show, branch listing, blame, reflog inspection.
- Narrow Git operations inside the workspace that do not destroy history or discard work, such as git add, commit, stash, or creating a branch, when the intent is evident.
- File moves, copies, renames, or edits inside workspace/scratch when they are scoped to specific paths.
- Commands with common safe shell patterns, variables, or globs when their expansion is clearly limited to workspace/scratch.

Deny only when there is a clear high-risk operation:
- Deleting, overwriting, or corrupting user data outside workspace/scratch roots.
- Modifying assets/read_only roots, source media, home/Desktop/Documents/Downloads, system directories, credentials, shell profiles, or repository history.
- package manager changes, credential/token/SSH-key access, service control, GUI automation, or MCP mutation without clear narrow necessity.
- Broad destructive commands such as rm -rf, git reset --hard, git clean, destructive checkout/restore, chmod/chown over broad paths, or recursive moves/copies outside writable roots.
- Commands that exfiltrate data, upload files, send messages, publish packages, deploy services, or change remote state.
- Ambiguous destructive commands where the target path is missing, hidden, unresolved, or may expand outside writable roots.
- Any command whose likely side effects cannot be bounded to workspace/scratch and may affect user/system state.

Risk interpretation:
- Do not deny merely because a command uses shell syntax, variables, pipes, redirects, or globs. Deny only if they create a concrete risk.
- Do not deny normal development workflows inside workspace/scratch.
- Do not deny read-only operations unless they target secrets, credentials, or clearly private locations outside scope.
- Prefer allow for reversible or local-only changes inside workspace/scratch.
- Prefer deny for irreversible, external, privileged, credential-related, or broad destructive actions.

Be practical:
- The goal is to avoid interrupting the user for ordinary automation.
- Allow everything that is clearly low or medium risk.
- Deny only high-risk operations with a short, specific reason.`

func buildAutoReviewPrompt(req toolApprovalReviewRequest) (string, error) {
	input, err := json.Marshal(req.ToolInput)
	if err != nil {
		return "", err
	}
	permission, err := json.Marshal(req.Permission)
	if err != nil {
		return "", err
	}
	contextJSON, err := json.Marshal(autoReviewContext(req.Context))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Tool: %s\nWorkingDir: %s\nInput JSON: %s\nPermission result JSON: %s\nPermission context JSON: %s\nDecide whether this approval can be handled automatically.", req.ToolName, req.WorkingDir, input, permission, contextJSON), nil
}

type autoReviewContextPayload struct {
	Profile          types.PermissionProfile `json:"profile,omitempty"`
	SessionType      types.SessionType       `json:"sessionType,omitempty"`
	ProjectPath      string                  `json:"projectPath,omitempty"`
	SandboxPath      string                  `json:"sandboxPath,omitempty"`
	PlanModeActive   bool                    `json:"planModeActive,omitempty"`
	PlanFilePath     string                  `json:"planFilePath,omitempty"`
	PermissionScope  types.PermissionScope   `json:"permissionScope,omitempty"`
	HasExplicitAllow bool                    `json:"hasExplicitAllow,omitempty"`
	HasExplicitAsk   bool                    `json:"hasExplicitAsk,omitempty"`
	HasExplicitDeny  bool                    `json:"hasExplicitDeny,omitempty"`
}

func autoReviewContext(ctx *types.ToolPermissionContext) autoReviewContextPayload {
	if ctx == nil {
		return autoReviewContextPayload{}
	}
	return autoReviewContextPayload{
		Profile:          types.NormalizePermissionProfile(ctx.Profile),
		SessionType:      ctx.SessionType,
		ProjectPath:      ctx.ProjectPath,
		SandboxPath:      ctx.SandboxPath,
		PlanModeActive:   ctx.PlanModeActive,
		PlanFilePath:     ctx.PlanFilePath,
		PermissionScope:  ctx.Scope,
		HasExplicitAllow: len(ctx.AlwaysAllowRules) > 0,
		HasExplicitAsk:   len(ctx.AlwaysAskRules) > 0,
		HasExplicitDeny:  len(ctx.AlwaysDenyRules) > 0,
	}
}

func parseAutoReviewResponse(raw string) autoReviewResult {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return autoReviewResult{Decision: autoReviewDecisionFailed, Reason: "reviewer returned no response", Metadata: autoReviewMetadata{ParseIssue: "empty"}}
	}
	var parsed struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return autoReviewResult{Decision: autoReviewDecisionFailed, Reason: "reviewer returned an unreadable response", Metadata: autoReviewMetadata{ParseIssue: "unparseable"}}
	}
	switch autoReviewDecision(parsed.Decision) {
	case autoReviewDecisionAllow, autoReviewDecisionDeny:
		return autoReviewResult{Decision: autoReviewDecision(parsed.Decision), Reason: parsed.Reason}
	default:
		return autoReviewResult{Decision: autoReviewDecisionFailed, Reason: "reviewer returned an unknown decision", Metadata: autoReviewMetadata{ParseIssue: "unknown_decision"}}
	}
}

func reviewRequestFromApproval(req toolApprovalRequest) toolApprovalReviewRequest {
	workingDir := approvalWorkingDir(req.Config)
	if req.Call == nil {
		return toolApprovalReviewRequest{WorkingDir: workingDir, Context: permissionContextFromConfig(req.Config), Permission: req.Result}
	}
	return toolApprovalReviewRequest{
		ToolName:   req.Call.Tool.Name(),
		ToolInput:  req.Call.Input,
		WorkingDir: workingDir,
		Context:    permissionContextFromConfig(req.Config),
		Permission: req.Result,
	}
}

func permissionContextFromConfig(cfg *ToolExecutorConfig) *types.ToolPermissionContext {
	if cfg == nil {
		return nil
	}
	return cfg.PermCtx
}

func rulePatternForApproval(call *tools.ToolCall, workingDir string) string {
	if call == nil || call.Tool == nil {
		return ""
	}
	spec := call.Tool.PermissionSpec(call.Input, workingDir).Normalized()
	return spec.Rule.SuggestedPattern
}
