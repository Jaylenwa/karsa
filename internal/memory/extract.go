package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// LLMFunc performs a single, non-streaming LLM completion. It is supplied by the
// caller so the memory package stays decoupled from any specific LLM backend.
type LLMFunc func(ctx context.Context, systemPrompt, userPrompt string) (string, error)

// extractOperation is one memory mutation proposed by the extraction model.
type extractOperation struct {
	Action      string `json:"action"` // "write" or "delete"
	Filename    string `json:"filename"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Scope       string `json:"scope"` // optional "global" or "project"; default by type
	Content     string `json:"content"`
}

type extractResponse struct {
	Operations []extractOperation `json:"operations"`
}

// ExtractResult summarizes what an extraction pass changed.
type ExtractResult struct {
	Written []string
	Deleted []string
}

// describeScopes renders the layers visible to the store so the extractor knows
// where memories will be routed.
func describeScopes(store *Store) string {
	if store.HasProject() {
		return "This is a PROJECT session. Two layers are visible:\n" +
			"- global: personal, shared across all projects (user/feedback default here).\n" +
			"- project: isolated to this project (project/reference default here).\n" +
			"Set \"scope\" only to override the type default."
	}
	return "This is a CHAT session with only the global layer. " +
		"All memories are stored globally; the \"scope\" field is ignored."
}

// Changed reports whether the extraction modified any memory.
func (r *ExtractResult) Changed() bool {
	return r != nil && (len(r.Written) > 0 || len(r.Deleted) > 0)
}

const extractSystemPrompt = `You maintain a long-term memory store for an AI agent across sessions.
Given a recent conversation transcript and the agent's existing memories, decide
what (if anything) is worth persisting so future sessions are better informed.

Save only durable, reusable knowledge that fits one of these types:
- user: the user's role, goals, preferences, or knowledge.
- feedback: how the user wants the agent to work — corrections, or non-obvious
  choices they confirmed. Structure the content as the rule, then a "Why:" line,
  then a "How to apply:" line.
- project: ongoing work, decisions, deadlines, or context not derivable from the
  code or git history. Use absolute dates, never relative ones.
- reference: pointers to where information lives in external systems.

Strict rules:
- Do NOT save ephemeral task state, one-off requests, or anything derivable by
  reading the repository, its files, or git history.
- Do NOT duplicate an existing memory. If new information refines an existing
  memory, emit a "write" reusing that memory's exact filename to update it.
- Prefer emitting nothing over saving something marginal. Most turns should
  produce zero operations.
- Keep descriptions specific (they are used as relevance hooks).

Memory is layered into two scopes. By default the type decides the scope, so you
rarely need to set it:
- global (shared across all projects): user, feedback.
- project (isolated to this project): project, reference.
Only include a "scope" field to override that default for a specific memory.

Respond with ONLY a JSON object, no prose, in exactly this shape:
{"operations": [
  {"action": "write", "filename": "user_role.md", "name": "...", "description": "...", "type": "user", "content": "..."},
  {"action": "delete", "filename": "stale.md"}
]}
Use an empty operations array when nothing should change.`

// Extract runs one LLM pass over a conversation transcript and persists any new
// or updated memories into the store, routing each write to its scope. It is
// best-effort and conservative: when the model proposes nothing, no files
// change.
func Extract(ctx context.Context, store *Store, transcript string, call LLMFunc) (*ExtractResult, error) {
	if call == nil {
		return nil, fmt.Errorf("nil LLMFunc")
	}
	if store == nil {
		return nil, fmt.Errorf("nil Store")
	}
	if strings.TrimSpace(transcript) == "" {
		return &ExtractResult{}, nil
	}

	existing := describeExisting(store)
	userPrompt := fmt.Sprintf("## Scopes\n%s\n\n## Existing memories\n%s\n\n## Recent conversation\n%s",
		describeScopes(store), existing, transcript)

	raw, err := call(ctx, extractSystemPrompt, userPrompt)
	if err != nil {
		return nil, fmt.Errorf("extraction call: %w", err)
	}

	resp, err := parseExtractResponse(raw)
	if err != nil {
		return nil, err
	}

	result := &ExtractResult{}
	for _, op := range resp.Operations {
		switch strings.ToLower(strings.TrimSpace(op.Action)) {
		case "write":
			if !IsValidType(op.Type) || strings.TrimSpace(op.Filename) == "" || strings.TrimSpace(op.Content) == "" {
				continue
			}
			written, _, werr := store.Write(op.Scope, Memory{
				Filename:    op.Filename,
				Name:        op.Name,
				Description: op.Description,
				Type:        Type(op.Type),
				Body:        op.Content,
			})
			if werr == nil {
				result.Written = append(result.Written, written)
			}
		case "delete":
			if strings.TrimSpace(op.Filename) == "" {
				continue
			}
			if _, derr := store.Delete(op.Filename); derr == nil {
				result.Deleted = append(result.Deleted, op.Filename)
			}
		}
	}
	return result, nil
}

// describeExisting renders the current memories across both layers so the model
// can update rather than duplicate them.
func describeExisting(store *Store) string {
	mems, err := store.List()
	if err != nil || len(mems) == 0 {
		return "(none)"
	}
	var sb strings.Builder
	for _, m := range mems {
		sb.WriteString(fmt.Sprintf("- %s [scope=%s type=%s] %s: %s\n", m.Filename, m.Scope, m.Type, m.Name, m.Description))
	}
	return sb.String()
}

// parseExtractResponse tolerates code fences and surrounding prose by extracting
// the outermost JSON object before unmarshalling.
func parseExtractResponse(raw string) (*extractResponse, error) {
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start == -1 || end == -1 || end < start {
		// No JSON object: treat as "nothing to do" rather than an error.
		return &extractResponse{}, nil
	}
	var resp extractResponse
	if err := json.Unmarshal([]byte(raw[start:end+1]), &resp); err != nil {
		return nil, fmt.Errorf("parse extraction JSON: %w", err)
	}
	return &resp, nil
}
