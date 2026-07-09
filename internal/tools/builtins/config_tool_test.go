package builtins

import (
	"context"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

type fakeConfigStore struct {
	settings *types.SettingsJSON
	setCalls []configSetCall
	setErr   error
}

type configSetCall struct {
	key   string
	value interface{}
}

func newFakeConfigStore() *fakeConfigStore {
	return &fakeConfigStore{settings: &types.SettingsJSON{
		Model:             "openai/gpt-test",
		Language:          "zh-CN",
		PermissionProfile: types.PermissionProfileAutoReview,
		OutputTokens: types.OutputTokenSettings{
			Mode:        "fixed",
			FixedBudget: 1200,
			UserCap:     3000,
		},
		Memory: types.MemorySettings{AutoExtract: true},
		WorkspaceJournal: types.WorkspaceJournalSettings{
			IgnorePatterns: []string{"node_modules", "dist"},
		},
	}}
}

func (s *fakeConfigStore) Get() *types.SettingsJSON {
	copied := *s.settings
	copied.WorkspaceJournal.IgnorePatterns = append([]string{}, s.settings.WorkspaceJournal.IgnorePatterns...)
	return &copied
}

func (s *fakeConfigStore) Set(key string, value interface{}) error {
	s.setCalls = append(s.setCalls, configSetCall{key: key, value: value})
	if s.setErr != nil {
		return s.setErr
	}
	switch key {
	case "model":
		if v, ok := value.(string); ok {
			s.settings.Model = v
		}
	case "language":
		if v, ok := value.(string); ok {
			s.settings.Language = v
		}
	case "output_token_mode":
		if v, ok := value.(string); ok {
			s.settings.OutputTokens.Mode = v
		}
	case "output_token_fixed_budget":
		switch v := value.(type) {
		case int:
			s.settings.OutputTokens.FixedBudget = v
		case float64:
			s.settings.OutputTokens.FixedBudget = int(v)
		}
	case "output_token_user_cap":
		switch v := value.(type) {
		case int:
			s.settings.OutputTokens.UserCap = v
		case float64:
			s.settings.OutputTokens.UserCap = int(v)
		}
	case "memory_auto_extract":
		if v, ok := value.(bool); ok {
			s.settings.Memory.AutoExtract = v
		}
	case "workspace_journal_ignore_patterns":
		if v, ok := value.([]string); ok {
			s.settings.WorkspaceJournal.IgnorePatterns = append([]string{}, v...)
		}
	}
	return nil
}

func TestConfigToolGetReturnsPersistedValue(t *testing.T) {
	tool := NewConfigTool(newFakeConfigStore(), nil)

	result, err := tool.Call(context.Background(), map[string]interface{}{
		"action": "get",
		"key":    "model",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	output := requireConfigOutput(t, result)
	if output["value"] != "openai/gpt-test" {
		t.Fatalf("value = %#v, want model", output["value"])
	}
}

func TestConfigToolGetRejectsUnknownKey(t *testing.T) {
	tool := NewConfigTool(newFakeConfigStore(), nil)

	result, err := tool.Call(context.Background(), map[string]interface{}{
		"action": "get",
		"key":    "temperature",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireConfigError(t, result, "unknown config key")
}

func TestConfigToolSetPersistsAndApplies(t *testing.T) {
	store := newFakeConfigStore()
	var applied []configSetCall
	tool := NewConfigTool(store, func(key string, value interface{}) {
		applied = append(applied, configSetCall{key: key, value: value})
	})

	result, err := tool.Call(context.Background(), map[string]interface{}{
		"action": "set",
		"key":    "language",
		"value":  "en",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	output := requireConfigOutput(t, result)
	if output["status"] != "updated" || output["value"] != "en" {
		t.Fatalf("output = %#v, want updated language", output)
	}
	if len(store.setCalls) != 1 || store.setCalls[0].key != "language" || store.setCalls[0].value != "en" {
		t.Fatalf("set calls = %#v", store.setCalls)
	}
	if len(applied) != 1 || applied[0].key != "language" || applied[0].value != "en" {
		t.Fatalf("applied = %#v", applied)
	}
}

func TestConfigToolRejectsPermissionProfileSet(t *testing.T) {
	store := newFakeConfigStore()
	calledApply := false
	tool := NewConfigTool(store, func(string, interface{}) {
		calledApply = true
	})

	result, err := tool.Call(context.Background(), map[string]interface{}{
		"action": "set",
		"key":    "permissionProfile",
		"value":  "fullAccess",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireConfigError(t, result, "read-only")
	if len(store.setCalls) != 0 {
		t.Fatalf("set calls = %#v, want none", store.setCalls)
	}
	if calledApply {
		t.Fatal("apply callback should not be called")
	}
}

func TestConfigToolSetRejectsUnknownKey(t *testing.T) {
	store := newFakeConfigStore()
	tool := NewConfigTool(store, nil)

	result, err := tool.Call(context.Background(), map[string]interface{}{
		"action": "set",
		"key":    "theme",
		"value":  "dark",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireConfigError(t, result, "unknown config key")
	if len(store.setCalls) != 0 {
		t.Fatalf("set calls = %#v, want none", store.setCalls)
	}
}

func TestConfigToolListReturnsRealKeys(t *testing.T) {
	tool := NewConfigTool(newFakeConfigStore(), nil)

	result, err := tool.Call(context.Background(), map[string]interface{}{"action": "list"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	output := requireConfigOutput(t, result)
	settings, ok := output["settings"].(map[string]interface{})
	if !ok {
		t.Fatalf("settings = %#v, want map", output["settings"])
	}
	for _, key := range []string{
		"model",
		"language",
		"permissionProfile",
		"output_token_mode",
		"output_token_fixed_budget",
		"output_token_user_cap",
		"memory_auto_extract",
		"workspace_journal_ignore_patterns",
	} {
		if _, ok := settings[key]; !ok {
			t.Fatalf("settings missing %q: %#v", key, settings)
		}
	}
}

func TestConfigToolNilStoreReturnsToolError(t *testing.T) {
	result, err := (&ConfigTool{}).Call(context.Background(), map[string]interface{}{"action": "list"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireConfigError(t, result, "config manager unavailable")
}

func requireConfigOutput(t *testing.T, result *tools.ToolResult) map[string]interface{} {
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

func requireConfigError(t *testing.T, result *tools.ToolResult, want string) {
	t.Helper()
	if result == nil || !result.IsError {
		t.Fatalf("result = %#v, want tool error", result)
	}
	if !strings.Contains(result.ErrorMessage, want) {
		t.Fatalf("error = %q, want containing %q", result.ErrorMessage, want)
	}
}
