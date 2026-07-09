package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/tools"
)

type TodoItem struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
}

// TodoWriteTool manages a todo list.
type TodoWriteTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *TodoWriteTool) Name() string {
	return "TodoWrite"
}

// Description returns a description of the tool.
func (t *TodoWriteTool) Description(ctx context.Context) (string, error) {
	return `Update the todo list for the current session. Used proactively to track progress and pending tasks.

	## When to Use This Tool
	- Complex multi-step tasks (3+ distinct steps)
	- Non-trivial tasks requiring multiple operations
	- When user provides multiple tasks (numbered or comma-separated)
	- After receiving new instructions
	- When starting work on a task (mark as in_progress)
	- After completing a task (mark as completed)

	## When NOT to Use This Tool
	- Single, straightforward tasks
	- Tasks that can be completed in less than 3 trivial steps
	- Purely conversational or informational requests

	## Task States
	- pending: Task not yet started
	- in_progress: Currently working on (ONE at a time)
	- completed: Task finished successfully

	## Task Fields
	- content: Imperative form (e.g., "Fix authentication bug")
	- status: One of pending, in_progress, completed, cancelled
	- priority: One of high, medium, low

	## Requirements
	- Always pass the complete current todo list in the todos array
	- Keep at most one item in_progress
	- If unfinished work remains, prefer keeping exactly one current item in_progress
	- ONLY mark as completed when FULLY accomplished
	- If encountering errors/blockers, keep as in_progress
	- Create specific, actionable items
	- Break complex tasks into smaller steps
	- A list with only completed/cancelled items clears the current todo state`, nil
}

// Category returns the tool category.
func (t *TodoWriteTool) Category() tools.ToolCategory {
	return tools.CategoryTasks
}

// Call replaces the current session todo list.
func (t *TodoWriteTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	chatID := ""
	dataDir := config.GetDataDir()
	if opts != nil && opts.Context != nil {
		if id, ok := opts.Context["chatID"].(string); ok {
			chatID = id
		}
		if dir, ok := opts.Context["dataDir"].(string); ok && dir != "" {
			dataDir = dir
		}
	}
	if chatID == "" {
		return tools.NewToolError("TodoWrite requires a chatID in context"), nil
	}

	todos, err := parseTodoItems(input)
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}

	sessionTodos := make([]sessions.TodoItem, 0, len(todos))
	for _, todo := range todos {
		sessionTodos = append(sessionTodos, todoItemForSession(todo))
	}
	if countRemainingTodos(todos) == 0 {
		sessionTodos = nil
	}
	if err := sessions.SaveSessionTodos(dataDir, chatID, sessionTodos); err != nil {
		return nil, fmt.Errorf("save todos: %w", err)
	}
	if opts != nil && opts.StreamCallback != nil {
		opts.StreamCallback(map[string]interface{}{
			"type":  "todo_updated",
			"todos": sessionTodos,
		})
	}

	return tools.NewToolResult(map[string]interface{}{
		"status":          "updated",
		"remaining_count": countRemainingTodos(todos),
	}), nil
}

func todoItemForSession(todo TodoItem) sessions.TodoItem {
	return sessions.TodoItem{
		Content:  todo.Content,
		Status:   todo.Status,
		Priority: todo.Priority,
	}
}

// Schema returns the JSON schema for the tool's input.
func (t *TodoWriteTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"todos": map[string]interface{}{
				"type":        "array",
				"description": "The complete updated todo list for the current session",
				"items": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"content": map[string]interface{}{
							"type":        "string",
							"description": "Brief description of the task",
						},
						"status": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"pending", "in_progress", "completed", "cancelled"},
							"description": "Current status of the task",
						},
						"priority": map[string]interface{}{
							"type":        "string",
							"enum":        []string{"high", "medium", "low"},
							"description": "Priority level",
						},
					},
					"required": []string{"content", "status", "priority"},
				},
			},
		},
		"required": []string{"todos"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns false because TodoWrite replaces the complete session todo list.
func (t *TodoWriteTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return false
}

func (t *TodoWriteTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.AlwaysSafePermissionSpec()
}

func parseTodoItems(input map[string]interface{}) ([]TodoItem, error) {
	rawTodos, ok := input["todos"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: todos")
	}
	items, ok := rawTodos.([]interface{})
	if !ok {
		return nil, fmt.Errorf("parameter 'todos' must be an array")
	}
	todos := make([]TodoItem, 0, len(items))
	inProgressCount := 0
	for i, raw := range items {
		obj, ok := raw.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("todos[%d] must be an object", i)
		}
		content, _ := obj["content"].(string)
		content = strings.TrimSpace(content)
		if content == "" {
			return nil, fmt.Errorf("todos[%d].content is required", i)
		}
		status, _ := obj["status"].(string)
		status, err := parseTodoStatus(status)
		if err != nil {
			return nil, fmt.Errorf("todos[%d].status: %w", i, err)
		}
		if status == "in_progress" {
			inProgressCount++
		}
		priorityRaw, _ := obj["priority"].(string)
		priority, err := parseTodoPriority(priorityRaw)
		if err != nil {
			return nil, fmt.Errorf("todos[%d].priority: %w", i, err)
		}
		todos = append(todos, TodoItem{Content: content, Status: status, Priority: priority})
	}
	if inProgressCount > 1 {
		return nil, fmt.Errorf("todos must contain at most one in_progress item")
	}
	return todos, nil
}

func parseTodoStatus(status string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "in_progress", "completed", "cancelled":
		return strings.ToLower(strings.TrimSpace(status)), nil
	}
	return "", fmt.Errorf("must be one of pending, in_progress, completed, cancelled")
}

func parseTodoPriority(priority string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(priority)) {
	case "high", "medium", "low":
		return strings.ToLower(strings.TrimSpace(priority)), nil
	}
	return "", fmt.Errorf("must be one of high, medium, low")
}

func countRemainingTodos(todos []TodoItem) int {
	count := 0
	for _, todo := range todos {
		if todo.Status != "completed" && todo.Status != "cancelled" {
			count++
		}
	}
	return count
}
