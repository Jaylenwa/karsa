package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/memory"
	"github.com/jaylen/karsa/internal/tools"
)

// resolveMemoryStore builds the layered memory store for the calling session,
// based on its working directory. Chat sandboxes are global-only while project
// sessions layer a global (personal) store with an isolated project store.
func resolveMemoryStore(opts *tools.CallOptions) *memory.Store {
	dataDir := config.GetDataDir()
	workingDir := ""
	if opts != nil {
		workingDir = opts.WorkingDir
		if opts.Context != nil {
			if dir, ok := opts.Context["dataDir"].(string); ok && dir != "" {
				dataDir = dir
			}
		}
	}
	return memory.NewStore(dataDir, workingDir)
}

// ============================================================================
// MemoryWrite
// ============================================================================

// MemoryWriteTool creates or updates a long-term memory.
type MemoryWriteTool struct {
	tools.ToolDefaults
}

func (t *MemoryWriteTool) Name() string { return "MemoryWrite" }

func (t *MemoryWriteTool) Description(ctx context.Context) (string, error) {
	return `Create or update a long-term memory that persists across sessions.

Use this to remember durable facts about the user, their preferences, project
context, feedback on how to work, or pointers to external systems. The MEMORY.md
index is regenerated automatically — never edit it by hand.

## Parameters
- filename: stable base name for the memory file, e.g. "user_role.md". Reuse the
  same filename to update an existing memory instead of creating duplicates.
- name: a short human-readable title.
- description: a one-line hook describing the memory (shown in the index and used
  for relevance matching). Be specific.
- type: one of user, feedback, project, reference.
- content: the memory body. For feedback/project, structure as the rule/fact,
  then a "Why:" line and a "How to apply:" line.
- scope (optional): "global" or "project". Leave it unset to route by type —
  user/feedback go to the shared global (personal) store, project/reference go
  to this project's isolated store. Only set it to override that default.

## When to use
### Explicit signals
- The user directly asks you to remember something.
- The user repeatedly gives the same instruction across turns or sessions; repetition itself is a signal that it should be remembered.

### About who the user is
- The user directly shares identity or context: profession, role, location, time zone, language, or expertise level.
- The user mentions life context: names and relationships of family members, colleagues, or clients; pets; or important people.
- The user states long-term constraints: health, dietary, or accessibility needs; schedule and contactable hours; or important recurring dates.
- The user expresses values or positions: what they care about or oppose.
- The user asks you to remember something.
- You learn a durable fact about the user, their preferences, or the project.

### About how to collaborate with the user
- The user expresses communication preferences: tone (formal or casual), language, length, or format.
- The user corrects your approach or confirms that a non-obvious choice is correct.
- The user confirms that a non-obvious approach worked ("yes, handle it exactly like that").
- The user shows emotion (frustration, dissatisfaction, or satisfaction); emotion is a strong signal, so remember the preference or pitfall it points to.
- A topic is sensitive and should be handled carefully in the future.

### About the current work
- You discover a non-obvious fact or pitfall that took effort to figure out and is not available elsewhere.
- A decision has been made after tradeoffs; remember the conclusion and rationale to avoid re-litigating it later.

### External resources
- The user mentions reusable external entry points: docs, links, boards, ticket IDs, accounts, dashboards, or tools/services they regularly use.
- The user has domain-specific terminology or naming conventions (professional terms or internal jargon).

### Other signals
- You completed a task or goal that took substantial effort, and the user expressed satisfaction.

## When not to use
- Do not store memory for one-off facts, temporary task state, transient appointments, raw conversation logs, secrets, passwords, tokens, or information that is likely to change soon.
- Ask before storing highly sensitive personal information, including health, finances, relationships, identity, legal issues, precise location, or anything the user may not expect to persist.
- Do NOT store ephemeral task state.`, nil
}

func (t *MemoryWriteTool) Category() tools.ToolCategory { return tools.CategoryCustom }

func (t *MemoryWriteTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	filename, _ := input["filename"].(string)
	name, _ := input["name"].(string)
	description, _ := input["description"].(string)
	typ, _ := input["type"].(string)
	content, _ := input["content"].(string)
	scope, _ := input["scope"].(string)

	if strings.TrimSpace(filename) == "" {
		return tools.NewToolError("filename is required"), nil
	}
	if strings.TrimSpace(name) == "" {
		return tools.NewToolError("name is required"), nil
	}
	if strings.TrimSpace(content) == "" {
		return tools.NewToolError("content is required"), nil
	}
	if !memory.IsValidType(typ) {
		return tools.NewToolError("type must be one of: user, feedback, project, reference"), nil
	}
	if strings.TrimSpace(scope) != "" && !memory.IsValidScope(scope) {
		return tools.NewToolError("scope must be one of: global, project"), nil
	}

	store := resolveMemoryStore(opts)
	written, landedScope, err := store.Write(scope, memory.Memory{
		Filename:    filename,
		Name:        name,
		Description: description,
		Type:        memory.Type(typ),
		Body:        content,
	})
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}
	return tools.NewToolResult(map[string]interface{}{
		"status":   "saved",
		"filename": written,
		"type":     typ,
		"scope":    string(landedScope),
	}), nil
}

func (t *MemoryWriteTool) Schema(ctx context.Context) (json.RawMessage, error) {
	return json.Marshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"filename": map[string]interface{}{
				"type":        "string",
				"description": "Stable base name for the memory file, e.g. \"user_role.md\". Reuse to update.",
			},
			"name": map[string]interface{}{
				"type":        "string",
				"description": "Short human-readable title.",
			},
			"description": map[string]interface{}{
				"type":        "string",
				"description": "One-line hook describing the memory; shown in the index.",
			},
			"type": map[string]interface{}{
				"type":        "string",
				"enum":        []string{"user", "feedback", "project", "reference"},
				"description": "The memory type.",
			},
			"content": map[string]interface{}{
				"type":        "string",
				"description": "The memory body.",
			},
			"scope": map[string]interface{}{
				"type":        "string",
				"enum":        []string{"global", "project"},
				"description": "Optional layer override. Omit to route by type (user/feedback→global, project/reference→project).",
			},
		},
		"required": []string{"filename", "name", "type", "content"},
	})
}

func (t *MemoryWriteTool) IsConcurrencySafe(input map[string]interface{}) bool { return false }
func (t *MemoryWriteTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.AlwaysSafePermissionSpec()
}

// ============================================================================
// MemoryRead
// ============================================================================

// MemoryReadTool reads a single memory file.
type MemoryReadTool struct {
	tools.ToolDefaults
}

func (t *MemoryReadTool) Name() string { return "MemoryRead" }

func (t *MemoryReadTool) Description(ctx context.Context) (string, error) {
	return `Read the full contents of a single long-term memory file.

Pass the filename as shown in the memory index (MEMORY.md), e.g. "user_role.md".
Use this when an index hook looks relevant and you need the full detail before
acting on it.`, nil
}

func (t *MemoryReadTool) Category() tools.ToolCategory { return tools.CategoryCustom }

func (t *MemoryReadTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	filename, _ := input["filename"].(string)
	if strings.TrimSpace(filename) == "" {
		return tools.NewToolError("filename is required"), nil
	}
	store := resolveMemoryStore(opts)
	m, err := store.Read(filename)
	if err != nil {
		return tools.NewToolError(fmt.Sprintf("memory %q not found", filename)), nil
	}
	return tools.NewToolResult(map[string]interface{}{
		"filename":    m.Filename,
		"name":        m.Name,
		"description": m.Description,
		"type":        string(m.Type),
		"scope":       string(m.Scope),
		"content":     m.Body,
	}), nil
}

func (t *MemoryReadTool) Schema(ctx context.Context) (json.RawMessage, error) {
	return json.Marshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"filename": map[string]interface{}{
				"type":        "string",
				"description": "Base name of the memory file, e.g. \"user_role.md\".",
			},
		},
		"required": []string{"filename"},
	})
}

func (t *MemoryReadTool) IsConcurrencySafe(input map[string]interface{}) bool { return true }
func (t *MemoryReadTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.AlwaysSafePermissionSpec()
}

// ============================================================================
// MemoryList
// ============================================================================

// MemoryListTool lists all stored memories.
type MemoryListTool struct {
	tools.ToolDefaults
}

func (t *MemoryListTool) Name() string { return "MemoryList" }

func (t *MemoryListTool) Description(ctx context.Context) (string, error) {
	return `List every stored long-term memory visible to this session — both the
global (personal) layer and, in a project session, the project layer — with each
memory's filename, title, type, scope, and one-line description.`, nil
}

func (t *MemoryListTool) Category() tools.ToolCategory { return tools.CategoryCustom }

func (t *MemoryListTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	store := resolveMemoryStore(opts)
	mems, err := store.List()
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}
	items := make([]map[string]interface{}, 0, len(mems))
	for _, m := range mems {
		items = append(items, map[string]interface{}{
			"filename":    m.Filename,
			"name":        m.Name,
			"description": m.Description,
			"type":        string(m.Type),
			"scope":       string(m.Scope),
		})
	}
	return tools.NewToolResult(map[string]interface{}{
		"count":    len(items),
		"memories": items,
	}), nil
}

func (t *MemoryListTool) Schema(ctx context.Context) (json.RawMessage, error) {
	return json.Marshal(map[string]interface{}{
		"type":       "object",
		"properties": map[string]interface{}{},
	})
}

func (t *MemoryListTool) IsConcurrencySafe(input map[string]interface{}) bool { return true }
func (t *MemoryListTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.AlwaysSafePermissionSpec()
}

// ============================================================================
// MemoryDelete
// ============================================================================

// MemoryDeleteTool removes a memory that is wrong or no longer relevant.
type MemoryDeleteTool struct {
	tools.ToolDefaults
}

func (t *MemoryDeleteTool) Name() string { return "MemoryDelete" }

func (t *MemoryDeleteTool) Description(ctx context.Context) (string, error) {
	return `Delete a long-term memory by filename. Use when a memory is outdated,
incorrect, or the user asks you to forget something. The MEMORY.md index is
regenerated automatically.`, nil
}

func (t *MemoryDeleteTool) Category() tools.ToolCategory { return tools.CategoryCustom }

func (t *MemoryDeleteTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	filename, _ := input["filename"].(string)
	if strings.TrimSpace(filename) == "" {
		return tools.NewToolError("filename is required"), nil
	}
	store := resolveMemoryStore(opts)
	landedScope, err := store.Delete(filename)
	if err != nil {
		return tools.NewToolError(fmt.Sprintf("could not delete memory %q: %v", filename, err)), nil
	}
	return tools.NewToolResult(map[string]interface{}{
		"status":   "deleted",
		"filename": filename,
		"scope":    string(landedScope),
	}), nil
}

func (t *MemoryDeleteTool) Schema(ctx context.Context) (json.RawMessage, error) {
	return json.Marshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"filename": map[string]interface{}{
				"type":        "string",
				"description": "Base name of the memory file to delete, e.g. \"user_role.md\".",
			},
		},
		"required": []string{"filename"},
	})
}

func (t *MemoryDeleteTool) IsConcurrencySafe(input map[string]interface{}) bool { return false }
func (t *MemoryDeleteTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.StateMutationPermissionSpec()
}
