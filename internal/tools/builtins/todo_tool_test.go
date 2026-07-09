package builtins

import (
	"context"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/tools"
)

func TestTodoWriteStoresCompleteListPerChat(t *testing.T) {
	dataDir := t.TempDir()
	tool := &TodoWriteTool{}

	_, err := tool.Call(context.Background(), map[string]interface{}{
		"todos": []interface{}{
			map[string]interface{}{"content": "First", "status": "in_progress", "priority": "high"},
			map[string]interface{}{"content": "Second", "status": "pending", "priority": "low"},
		},
	}, &tools.CallOptions{Context: map[string]interface{}{"chatID": "chat-a", "dataDir": dataDir}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = tool.Call(context.Background(), map[string]interface{}{
		"todos": []interface{}{
			map[string]interface{}{"content": "Other chat", "status": "pending", "priority": "medium"},
		},
	}, &tools.CallOptions{Context: map[string]interface{}{"chatID": "chat-b", "dataDir": dataDir}})
	if err != nil {
		t.Fatal(err)
	}

	aTodos, err := sessions.LoadSessionTodos(dataDir, "chat-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(aTodos) != 2 || aTodos[0].Content != "First" || aTodos[1].Priority != "low" {
		t.Fatalf("chat-a todos = %#v", aTodos)
	}
	bTodos, err := sessions.LoadSessionTodos(dataDir, "chat-b")
	if err != nil {
		t.Fatal(err)
	}
	if len(bTodos) != 1 || bTodos[0].Content != "Other chat" {
		t.Fatalf("chat-b todos = %#v", bTodos)
	}
}

func TestTodoWriteResultIsCompact(t *testing.T) {
	dataDir := t.TempDir()
	tool := &TodoWriteTool{}

	result, err := tool.Call(context.Background(), map[string]interface{}{
		"todos": []interface{}{
			map[string]interface{}{"content": "First", "status": "completed", "priority": "high"},
			map[string]interface{}{"content": "Second", "status": "pending", "priority": "low"},
		},
	}, &tools.CallOptions{Context: map[string]interface{}{"chatID": "chat-a", "dataDir": dataDir}})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.IsError {
		t.Fatalf("result = %#v, want success", result)
	}
	output, ok := result.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("output = %#v, want object", result.Output)
	}
	if output["status"] != "updated" || output["remaining_count"] != 1 {
		t.Fatalf("output = %#v, want compact update status", output)
	}
	if _, ok := output["todos"]; ok {
		t.Fatalf("output contains full todos: %#v", output)
	}
	stored, err := sessions.LoadSessionTodos(dataDir, "chat-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 || stored[0].Status != "completed" || stored[1].Status != "pending" {
		t.Fatalf("stored todos = %#v, want complete snapshot while work remains", stored)
	}
}

func TestTodoWriteRequiresChatID(t *testing.T) {
	tool := &TodoWriteTool{}
	result, err := tool.Call(context.Background(), map[string]interface{}{
		"todos": []interface{}{},
	}, &tools.CallOptions{Context: map[string]interface{}{"dataDir": t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsError {
		t.Fatalf("result = %#v, want tool error", result)
	}
}

func TestTodoWriteRejectsLegacyInput(t *testing.T) {
	tool := &TodoWriteTool{}

	result, err := tool.Call(context.Background(), map[string]interface{}{
		"content":  "Legacy item",
		"priority": "high",
	}, &tools.CallOptions{Context: map[string]interface{}{"chatID": "chat-a", "dataDir": t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsError || !strings.Contains(result.ErrorMessage, "missing required parameter: todos") {
		t.Fatalf("result = %#v, want missing todos tool error", result)
	}
}

func TestTodoWriteRejectsInvalidStatusAndPriority(t *testing.T) {
	tool := &TodoWriteTool{}

	tests := []struct {
		name string
		item map[string]interface{}
		want string
	}{
		{
			name: "status",
			item: map[string]interface{}{"content": "Bad status", "status": "started", "priority": "high"},
			want: "status",
		},
		{
			name: "priority",
			item: map[string]interface{}{"content": "Bad priority", "status": "pending", "priority": "urgent"},
			want: "priority",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := tool.Call(context.Background(), map[string]interface{}{
				"todos": []interface{}{tc.item},
			}, &tools.CallOptions{Context: map[string]interface{}{"chatID": "chat-a", "dataDir": t.TempDir()}})
			if err != nil {
				t.Fatal(err)
			}
			if result == nil || !result.IsError || !strings.Contains(result.ErrorMessage, tc.want) {
				t.Fatalf("result = %#v, want %q tool error", result, tc.want)
			}
		})
	}
}

func TestTodoWriteRejectsMultipleInProgress(t *testing.T) {
	tool := &TodoWriteTool{}

	result, err := tool.Call(context.Background(), map[string]interface{}{
		"todos": []interface{}{
			map[string]interface{}{"content": "First", "status": "in_progress", "priority": "high"},
			map[string]interface{}{"content": "Second", "status": "in_progress", "priority": "medium"},
		},
	}, &tools.CallOptions{Context: map[string]interface{}{"chatID": "chat-a", "dataDir": t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsError || !strings.Contains(result.ErrorMessage, "at most one in_progress") {
		t.Fatalf("result = %#v, want in_progress tool error", result)
	}
}

func TestTodoWriteClearsCompletedTodos(t *testing.T) {
	dataDir := t.TempDir()
	tool := &TodoWriteTool{}
	var events []map[string]interface{}

	_, err := tool.Call(context.Background(), map[string]interface{}{
		"todos": []interface{}{
			map[string]interface{}{"content": "Finished", "status": "completed", "priority": "high"},
			map[string]interface{}{"content": "No longer needed", "status": "cancelled", "priority": "low"},
		},
	}, &tools.CallOptions{
		Context: map[string]interface{}{"chatID": "chat-a", "dataDir": dataDir},
		StreamCallback: func(event map[string]interface{}) {
			events = append(events, event)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	todos, err := sessions.LoadSessionTodos(dataDir, "chat-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(todos) != 0 {
		t.Fatalf("stored todos = %#v, want empty", todos)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	payload, ok := events[0]["todos"].([]sessions.TodoItem)
	if !ok {
		t.Fatalf("todos payload = %#v, want []sessions.TodoItem", events[0]["todos"])
	}
	if len(payload) != 0 {
		t.Fatalf("event todos = %#v, want empty", payload)
	}
}

func TestTodoWriteIsNotConcurrencySafe(t *testing.T) {
	if (&TodoWriteTool{}).IsConcurrencySafe(nil) {
		t.Fatal("TodoWrite should not be concurrency safe")
	}
}

func TestTodoWriteEmitsUpdatedTodos(t *testing.T) {
	dataDir := t.TempDir()
	tool := &TodoWriteTool{}
	var events []map[string]interface{}

	_, err := tool.Call(context.Background(), map[string]interface{}{
		"todos": []interface{}{
			map[string]interface{}{"content": "Track progress", "status": "in_progress", "priority": "high"},
			map[string]interface{}{"content": "Verify UI", "status": "pending", "priority": "medium"},
		},
	}, &tools.CallOptions{
		Context: map[string]interface{}{"chatID": "chat-a", "dataDir": dataDir},
		StreamCallback: func(event map[string]interface{}) {
			events = append(events, event)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	if events[0]["type"] != "todo_updated" {
		t.Fatalf("event type = %#v, want todo_updated", events[0]["type"])
	}
	todos, ok := events[0]["todos"].([]sessions.TodoItem)
	if !ok {
		t.Fatalf("todos payload = %#v, want []sessions.TodoItem", events[0]["todos"])
	}
	if len(todos) != 2 || todos[0].Content != "Track progress" || todos[1].Status != "pending" {
		t.Fatalf("todos = %#v", todos)
	}
}
