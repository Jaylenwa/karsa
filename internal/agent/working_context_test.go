package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/types"
)

func TestWorkingContextBuilderInjectsActivePlanAndTodos(t *testing.T) {
	dataDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "working-context-chat"
	if _, err := store.SessionsManager().CreateSession(chatID, "", "", string(types.SessionTypeChat), "", "", ""); err != nil {
		t.Fatal(err)
	}

	planDir := filepath.Join(dataDir, "sessions", chatID, "plans")
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(planDir, "plan.md")
	if err := os.WriteFile(planPath, []byte("# Plan\n- keep this plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sessions.SaveSessionTodos(dataDir, chatID, []sessions.TodoItem{
		{Content: "Implement compaction-safe todos", Status: "in_progress", Priority: "high"},
		{Content: "Already done", Status: "completed", Priority: "low"},
	}); err != nil {
		t.Fatal(err)
	}

	builder := NewWorkingContextBuilder(store)
	ctx := builder.Build(WorkingContextInput{
		ChatID:  chatID,
		PermCtx: &types.ToolPermissionContext{PlanModeActive: true, PlanFilePath: planPath},
	})

	if !ctx.HasActivePlanModePrompt {
		t.Fatal("expected plan prompt")
	}
	if len(ctx.Messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(ctx.Messages))
	}
	content := ctx.Messages[0].Content()
	for _, want := range []string{"Plan mode", "keep this plan", "Current session todo list", "Implement compaction-safe todos"} {
		if !strings.Contains(content, want) {
			t.Fatalf("working context missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "Already done") {
		t.Fatalf("completed todo should not be injected:\n%s", content)
	}
}

func TestWorkingContextBuilderInjectsApprovedPlan(t *testing.T) {
	dataDir := t.TempDir()
	store, err := state.NewSessionStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "approved-plan-chat"
	if _, err := store.SessionsManager().CreateSession(chatID, "", "", string(types.SessionTypeChat), "", "", ""); err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(dataDir, "sessions", chatID, "approved.md")
	if err := os.WriteFile(planPath, []byte("approved work"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sessions.SaveSessionPlan(dataDir, chatID, &sessions.PlanWorkingState{
		PlanFilePath: planPath,
		Approved:     true,
	}); err != nil {
		t.Fatal(err)
	}

	ctx := NewWorkingContextBuilder(store).Build(WorkingContextInput{ChatID: chatID})
	if len(ctx.Messages) != 1 {
		t.Fatalf("messages = %d, want approved plan context", len(ctx.Messages))
	}
	if ctx.HasActivePlanModePrompt {
		t.Fatal("approved plan reference should not count as active plan mode prompt")
	}
	if got := ctx.Messages[0].Content(); !strings.Contains(got, "approved work") {
		t.Fatalf("approved plan content missing:\n%s", got)
	}
}

func TestWorkingContextBuilderUsesExplicitDataDirForInMemoryStore(t *testing.T) {
	dataDir := t.TempDir()
	chatID := "memory-store-chat"
	if err := sessions.SaveSessionTodos(dataDir, chatID, []sessions.TodoItem{
		{Content: "Persisted todo", Status: "pending", Priority: "medium"},
	}); err != nil {
		t.Fatal(err)
	}

	ctx := NewWorkingContextBuilder(state.NewInMemoryStore()).Build(WorkingContextInput{
		ChatID:  chatID,
		DataDir: dataDir,
	})
	if len(ctx.Messages) != 1 || !strings.Contains(ctx.Messages[0].Content(), "Persisted todo") {
		t.Fatalf("explicit data dir todo not injected: %#v", ctx.Messages)
	}
}

func TestWorkingContextBuilderSkipsCompletedTodos(t *testing.T) {
	dataDir := t.TempDir()
	chatID := "completed-todo-chat"
	if err := sessions.SaveSessionTodos(dataDir, chatID, []sessions.TodoItem{
		{Content: "Completed todo", Status: "completed", Priority: "high"},
		{Content: "Cancelled todo", Status: "cancelled", Priority: "low"},
	}); err != nil {
		t.Fatal(err)
	}

	ctx := NewWorkingContextBuilder(state.NewInMemoryStore()).Build(WorkingContextInput{
		ChatID:  chatID,
		DataDir: dataDir,
	})
	if len(ctx.Messages) != 0 {
		t.Fatalf("messages = %#v, want no todo context", ctx.Messages)
	}
}

type captureMessagesClient struct {
	messages []llm.Message
}

func (c *captureMessagesClient) Chat(_ context.Context, messages []llm.Message, _ *llm.ChatOptions) (llm.MessageStream, error) {
	c.messages = messages
	return &usageStream{
		blocks: []llm.ContentBlock{&llm.TextBlock{Text: "ok"}},
		usage:  llm.Usage{InputTokens: 10, OutputTokens: 1},
		stop:   llm.StopReasonEndTurn,
	}, nil
}

func (c *captureMessagesClient) Name() string { return "capture-messages" }

func (c *captureMessagesClient) Available(context.Context) error { return nil }
