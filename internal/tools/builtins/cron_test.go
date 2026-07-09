package builtins

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/automation"
	"github.com/jaylen/karsa/internal/tools"
)

func TestCronToolsCreateListDeleteUseAutomationStore(t *testing.T) {
	store := newFakeAutomationStore()
	createTool := NewCronCreateTool(store)

	result, err := createTool.Call(context.Background(), map[string]interface{}{
		"title":  "Daily brief",
		"cron":   "0 9 * * *",
		"prompt": "Summarize my day",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	output := requireCronOutput(t, result)
	jobID, _ := output["jobId"].(string)
	if jobID == "" {
		t.Fatalf("jobId missing from output: %#v", output)
	}
	if len(store.items) != 1 {
		t.Fatalf("items = %d, want 1", len(store.items))
	}

	listResult, err := NewCronListTool(store).Call(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	listOutput := requireCronOutput(t, listResult)
	if listOutput["count"] != 1 {
		t.Fatalf("count = %#v, want 1", listOutput["count"])
	}

	deleteResult, err := NewCronDeleteTool(store).Call(context.Background(), map[string]interface{}{"jobId": jobID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	deleteOutput := requireCronOutput(t, deleteResult)
	if deleteOutput["deleted"] != true {
		t.Fatalf("delete output = %#v", deleteOutput)
	}
	if len(store.items) != 0 {
		t.Fatalf("items after delete = %d, want 0", len(store.items))
	}
}

func TestCronCreateRejectsInvalidInput(t *testing.T) {
	store := newFakeAutomationStore()
	store.createErr = assertErr("invalid cron expression")
	result, err := NewCronCreateTool(store).Call(context.Background(), map[string]interface{}{
		"cron":   "bad",
		"prompt": "Run",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireCronError(t, result, "invalid cron expression")
}

func TestCronDeleteRequiresExistingJob(t *testing.T) {
	store := newFakeAutomationStore()
	result, err := NewCronDeleteTool(store).Call(context.Background(), map[string]interface{}{"jobId": "missing"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireCronError(t, result, "not found")
}

func TestCronNilStoreReturnsToolError(t *testing.T) {
	result, err := NewCronListTool(nil).Call(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireCronError(t, result, "automation service unavailable")
}

type fakeAutomationStore struct {
	items     map[string]automation.Automation
	createErr error
}

func newFakeAutomationStore() *fakeAutomationStore {
	return &fakeAutomationStore{items: make(map[string]automation.Automation)}
}

func (s *fakeAutomationStore) Create(req automation.CreateRequest) (automation.Automation, error) {
	if s.createErr != nil {
		return automation.Automation{}, s.createErr
	}
	now := time.Date(2026, 6, 18, 9, 0, 0, 0, time.UTC)
	next := now.Add(time.Hour)
	item := automation.Automation{
		ID:                "job-test",
		Title:             req.Title,
		Prompt:            req.Prompt,
		Cron:              req.Cron,
		Timezone:          "Local",
		Enabled:           true,
		PermissionProfile: "autoReview",
		CreatedAt:         now,
		UpdatedAt:         now,
		NextRunAt:         &next,
		LastStatus:        automation.StatusIdle,
	}
	s.items[item.ID] = item
	return item, nil
}

func (s *fakeAutomationStore) Delete(id string) error {
	if _, ok := s.items[id]; !ok {
		return automation.ErrNotFound
	}
	delete(s.items, id)
	return nil
}

func (s *fakeAutomationStore) List() []automation.Automation {
	out := make([]automation.Automation, 0, len(s.items))
	for _, item := range s.items {
		out = append(out, item)
	}
	return out
}

type assertErr string

func (e assertErr) Error() string { return string(e) }

func requireCronOutput(t *testing.T, result *tools.ToolResult) map[string]interface{} {
	t.Helper()
	if result == nil || result.IsError {
		t.Fatalf("result = %#v, want success", result)
	}
	output, ok := result.Output.(map[string]interface{})
	if !ok {
		t.Fatalf("output = %#v, want map", result.Output)
	}
	return output
}

func requireCronError(t *testing.T, result *tools.ToolResult, want string) {
	t.Helper()
	if result == nil || !result.IsError {
		t.Fatalf("result = %#v, want tool error", result)
	}
	if result.ErrorMessage == "" {
		t.Fatalf("error message is empty: %#v", result)
	}
	if want != "" && !strings.Contains(result.ErrorMessage, want) {
		t.Fatalf("error = %q, want contains %q", result.ErrorMessage, want)
	}
}
