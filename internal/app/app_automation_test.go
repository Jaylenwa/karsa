package app

import (
	"testing"

	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/automation"
	"github.com/jaylen/karsa/internal/types"
)

func TestAutomationAPICreateListUpdateDelete(t *testing.T) {
	t.Setenv("KARSA_CONFIG_DIR", t.TempDir())
	a := &App{}
	svc, err := automation.NewService(t.TempDir(), automation.WithRunner(fakeAutomationRunner{}))
	if err != nil {
		t.Fatal(err)
	}
	a.automationSvc = svc

	create := a.CreateAutomation(api.CreateAutomationRequest{
		Title:  "Daily",
		Prompt: "Summarize",
		Cron:   "0 9 * * *",
	})
	if create["success"] != true {
		t.Fatalf("create = %#v", create)
	}
	item, ok := create["automation"].(api.AutomationJSON)
	if !ok {
		t.Fatalf("automation = %#v", create["automation"])
	}
	if item.PermissionProfile != string(types.PermissionProfileAutoReview) {
		t.Fatalf("permissionProfile = %q, want autoReview", item.PermissionProfile)
	}
	if item.ChatID == "" {
		t.Fatalf("chatId is empty: %#v", item)
	}

	list := a.ListAutomations()
	if len(list.Automations) != 1 || list.Automations[0].ID != item.ID {
		t.Fatalf("list = %#v", list)
	}

	enabled := false
	update := a.UpdateAutomation(item.ID, api.UpdateAutomationRequest{Enabled: &enabled})
	if update["success"] != true {
		t.Fatalf("update = %#v", update)
	}
	updated := update["automation"].(api.AutomationJSON)
	if updated.Enabled {
		t.Fatalf("updated enabled = true, want false")
	}

	deleted := a.DeleteAutomation(item.ID)
	if deleted["success"] != true {
		t.Fatalf("delete = %#v", deleted)
	}
	if got := a.ListAutomations(); len(got.Automations) != 0 {
		t.Fatalf("list after delete = %#v", got)
	}
}

func TestAutomationAPIRunNowUsesFakeRunner(t *testing.T) {
	runner := fakeAutomationRunner{}
	svc, err := automation.NewService(t.TempDir(), automation.WithRunner(runner))
	if err != nil {
		t.Fatal(err)
	}
	a := &App{automationSvc: svc}
	item, err := svc.Create(automation.CreateRequest{Title: "Manual", Prompt: "Run it", Cron: "0 9 * * *"})
	if err != nil {
		t.Fatal(err)
	}
	result := a.RunAutomationNow(item.ID)
	if result["success"] != true {
		t.Fatalf("run now = %#v", result)
	}
	run := result["run"].(api.AutomationRunJSON)
	if run.Status != automation.StatusRunning || run.ChatID != item.ChatID {
		t.Fatalf("run = %#v", run)
	}
}

type fakeAutomationRunner struct{}

func (fakeAutomationRunner) RunAutomation(req automation.RunRequest, onFinish func(string, error)) (automation.RunResult, error) {
	chatID := req.ChatID
	if chatID == "" {
		chatID = "fake-chat"
	}
	return automation.RunResult{ChatID: chatID, RunID: req.RunID}, nil
}
