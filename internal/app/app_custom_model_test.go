package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/llm"
)

func TestNormalizeCustomProviderAdapterID(t *testing.T) {
	if got := normalizeCustomProviderAdapterID("anthropic_messages"); got != "anthropic_messages" {
		t.Fatalf("adapter id = %q, want anthropic_messages", got)
	}
	if got := normalizeCustomProviderAdapterID("@ai-sdk/anthropic"); got != "openai_chat_completions" {
		t.Fatalf("unknown adapter id should fall back to chat completions, got %q", got)
	}
}

func TestCustomAdapterModelOptionsFromOpenAIResponsesControls(t *testing.T) {
	options := customAdapterModelOptions("openai_responses", map[string]interface{}{
		"reasoning_effort":  "high",
		"reasoning_summary": "detailed",
		"text_verbosity":    "high",
		"providerOptions":   map[string]interface{}{"openai": map[string]interface{}{"user": "drop"}},
	})

	adapterOptions, ok := options["adapter_options"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing adapter options: %+v", options)
	}
	if adapterOptions["reasoning_effort"] != "high" || adapterOptions["reasoning_summary"] != "detailed" || adapterOptions["text_verbosity"] != "high" {
		t.Fatalf("unexpected adapter options: %+v", adapterOptions)
	}
	if _, ok := adapterOptions["providerOptions"]; ok {
		t.Fatalf("raw provider options should be dropped: %+v", adapterOptions)
	}
}

func TestCustomAdapterModelOptionsIgnoreSummaryForChatCompletions(t *testing.T) {
	options := customAdapterModelOptions("openai_chat_completions", map[string]interface{}{
		"reasoning_effort":  "low",
		"reasoning_summary": "detailed",
		"text_verbosity":    "high",
	})

	adapterOptions, ok := options["adapter_options"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing adapter options: %+v", options)
	}
	if adapterOptions["reasoning_effort"] != "low" || adapterOptions["text_verbosity"] != "high" {
		t.Fatalf("unexpected adapter options: %+v", adapterOptions)
	}
	if _, ok := adapterOptions["reasoning_summary"]; ok {
		t.Fatalf("summary should not be saved for chat completions: %+v", adapterOptions)
	}
}

func TestCustomAdapterModelOptionsFromAnthropicControls(t *testing.T) {
	options := customAdapterModelOptions("anthropic_messages", map[string]interface{}{
		"thinking_type":    "adaptive",
		"thinking_display": "summarized",
		"effort":           "high",
	})

	adapterOptions, ok := options["adapter_options"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing adapter options: %+v", options)
	}
	if adapterOptions["thinking_type"] != "adaptive" || adapterOptions["thinking_display"] != "summarized" || adapterOptions["effort"] != "high" {
		t.Fatalf("unexpected adapter options: %+v", adapterOptions)
	}
}

func TestCustomAdapterModelOptionsFromAnthropicBudgetControls(t *testing.T) {
	options := customAdapterModelOptions("anthropic_messages", map[string]interface{}{
		"thinking_type":          "enabled",
		"thinking_display":       "summarized",
		"thinking_budget_tokens": 2048,
		"effort":                 "high",
	})

	adapterOptions, ok := options["adapter_options"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing adapter options: %+v", options)
	}
	if adapterOptions["thinking_type"] != "enabled" || adapterOptions["thinking_budget_tokens"] != 2048 {
		t.Fatalf("unexpected adapter options: %+v", adapterOptions)
	}
	if _, ok := adapterOptions["thinking_display"]; ok {
		t.Fatalf("display should not be saved for enabled thinking: %+v", adapterOptions)
	}
	if _, ok := adapterOptions["effort"]; ok {
		t.Fatalf("effort should not be saved for enabled thinking: %+v", adapterOptions)
	}
}

func TestUpsertCustomModelUsesStructuredOptionsAndDropsRawModelConfig(t *testing.T) {
	catalog := llm.NewModelCatalog()
	catalog.SetConfigPath(filepath.Join(t.TempDir(), "models.json"))
	app := &App{catalog: catalog}

	_, err := app.UpsertCustomModel(api.UpsertCustomModelRequest{
		ProviderID:   "custom",
		ProviderName: "Custom",
		BaseURL:      "https://example.test/v1",
		AdapterID:    "openai_responses",
		APIKey:       "sk-test",
		Model: api.ProviderModelJSON{
			ID:         "gpt-test",
			ProviderID: "custom",
			Name:       "GPT Test",
			API:        api.ProviderAPIJSON{ID: "gpt-test", URL: "https://example.test/v1", NPM: "@ai-sdk/openai", AdapterID: "openai_responses"},
			Capabilities: api.ModelCapabilitiesJSON{
				Temperature: true,
				Reasoning:   true,
				ToolCall:    true,
				Input:       api.ModelModalitiesJSON{Text: true},
				Output:      api.ModelModalitiesJSON{Text: true},
			},
			Limit:   api.ModelLimitJSON{Context: 128000, Output: 8192},
			Cost:    api.ModelCostJSON{Cache: api.ModelCostCacheJSON{}},
			Status:  "active",
			Options: map[string]interface{}{"endpointMode": "full_url", "reasoningEffort": "low"},
			Headers: map[string]string{"X-App-Id": "should-drop"},
		},
		AdapterOptions: map[string]interface{}{
			"reasoning_effort":  "high",
			"reasoning_summary": "detailed",
			"text_verbosity":    "high",
			"thinking_type":     "disabled",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	provider, ok := catalog.GetProviderWithSecrets("custom")
	if !ok {
		t.Fatal("custom provider missing")
	}
	model := provider.Models["gpt-test"]
	if model == nil {
		t.Fatal("custom model missing")
	}
	if provider.Auth.Key != "" || provider.Auth.Env != "" {
		t.Fatalf("custom provider should not store model auth: %+v", provider.Auth)
	}
	if _, ok := provider.Options["baseURL"]; ok {
		t.Fatalf("custom provider should not store model base URL: %+v", provider.Options)
	}
	if _, ok := provider.Options["adapter_id"]; ok {
		t.Fatalf("custom provider should not store model adapter: %+v", provider.Options)
	}
	if model.Auth.Key != "sk-test" {
		t.Fatalf("model auth key = %q, want sk-test", model.Auth.Key)
	}
	if len(model.Headers) != 0 {
		t.Fatalf("raw headers should be dropped: %+v", model.Headers)
	}
	if _, ok := model.Options["endpointMode"]; ok {
		t.Fatalf("raw model options should be dropped: %+v", model.Options)
	}
	adapterOptions, ok := model.Options["adapter_options"].(map[string]interface{})
	if !ok {
		t.Fatalf("adapter options were not saved: %+v", model.Options)
	}
	if adapterOptions["reasoning_effort"] != "high" || adapterOptions["reasoning_summary"] != "detailed" || adapterOptions["text_verbosity"] != "high" {
		t.Fatalf("structured OpenAI options were not saved: %+v", adapterOptions)
	}
	if _, ok := adapterOptions["thinking_type"]; ok {
		t.Fatalf("unrelated adapter option should be dropped: %+v", adapterOptions)
	}

	data, err := os.ReadFile(catalog.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	saved := string(data)
	if strings.Contains(saved, "endpointMode") || strings.Contains(saved, "X-App-Id") {
		t.Fatalf("raw custom config should not be persisted: %s", saved)
	}
}

func TestUpsertCustomModelKeepsPerModelSecrets(t *testing.T) {
	catalog := llm.NewModelCatalog()
	catalog.SetConfigPath(filepath.Join(t.TempDir(), "models.json"))
	app := &App{catalog: catalog}

	for _, item := range []struct {
		modelID string
		key     string
	}{
		{modelID: "first", key: "sk-first"},
		{modelID: "second", key: "sk-second"},
	} {
		_, err := app.UpsertCustomModel(api.UpsertCustomModelRequest{
			ProviderID:   "custom",
			ProviderName: "Custom",
			BaseURL:      "https://example.test/v1",
			AdapterID:    "openai_chat_completions",
			APIKey:       item.key,
			Model: api.ProviderModelJSON{
				ID:         item.modelID,
				ProviderID: "custom",
				Name:       item.modelID,
				API:        api.ProviderAPIJSON{ID: item.modelID, URL: "https://example.test/v1"},
				Capabilities: api.ModelCapabilitiesJSON{
					ToolCall: true,
					Input:    api.ModelModalitiesJSON{Text: true},
					Output:   api.ModelModalitiesJSON{Text: true},
				},
				Limit:  api.ModelLimitJSON{Context: 128000, Output: 8192},
				Cost:   api.ModelCostJSON{Cache: api.ModelCostCacheJSON{}},
				Status: "active",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	first, err := catalog.ResolveModel("custom/first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := catalog.ResolveModel("custom/second")
	if err != nil {
		t.Fatal(err)
	}
	if first.APIKey != "sk-first" || second.APIKey != "sk-second" {
		t.Fatalf("resolved keys = %q/%q, want sk-first/sk-second", first.APIKey, second.APIKey)
	}
	provider, ok := catalog.GetProviderWithSecrets("custom")
	if !ok {
		t.Fatal("custom provider missing")
	}
	if provider.Auth.Key != "" {
		t.Fatalf("provider key should stay empty, got %q", provider.Auth.Key)
	}
}

func TestUpsertCustomProviderCreatesEmptyProvider(t *testing.T) {
	catalog := llm.NewModelCatalog()
	catalog.SetConfigPath(filepath.Join(t.TempDir(), "models.json"))
	app := &App{catalog: catalog}

	res, err := app.UpsertCustomProvider(api.UpsertCustomProviderRequest{
		ProviderID:   "custom",
		ProviderName: "Custom",
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, provider := range res.Providers {
		if provider.ID == "custom" && provider.Name == "Custom" && len(provider.Models) == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("empty custom provider missing from response: %+v", res.Providers)
	}
}

func TestDeleteCustomProviderRemovesProvider(t *testing.T) {
	catalog := llm.NewModelCatalog()
	catalog.SetConfigPath(filepath.Join(t.TempDir(), "models.json"))
	app := &App{catalog: catalog}
	if _, err := app.UpsertCustomProvider(api.UpsertCustomProviderRequest{
		ProviderID:   "custom",
		ProviderName: "Custom",
	}); err != nil {
		t.Fatal(err)
	}

	res, err := app.DeleteCustomProvider(api.DeleteCustomProviderRequest{ProviderID: "custom"})
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range res.Providers {
		if provider.ID == "custom" {
			t.Fatalf("deleted custom provider should not remain: %+v", res.Providers)
		}
	}
}

func TestChooseDefaultModelRefRequiresConfiguredProvider(t *testing.T) {
	catalog := llm.NewModelCatalog()
	catalog.RegisterProvider(&llm.ProviderSpec{
		ID:     "unconfigured",
		Name:   "Unconfigured",
		Models: map[string]*llm.ProviderModel{"remote-model": {ID: "remote-model", Name: "Remote Model"}},
	})
	catalog.RegisterProvider(&llm.ProviderSpec{
		ID:     "custom",
		Name:   "Custom",
		Source: "custom",
		Models: map[string]*llm.ProviderModel{"my-model": {ID: "my-model", Name: "My Model", Custom: true, Auth: llm.ProviderAuth{Type: "api", Key: "sk-test"}}},
	})

	ref := chooseDefaultModelRef(catalog)
	if ref.ProviderID != "custom" || ref.ModelID != "my-model" {
		t.Fatalf("default ref = %+v, want custom/my-model", ref)
	}
}

func TestConfiguredDefaultModelRefPrefersActiveConfiguredModel(t *testing.T) {
	catalog := llm.NewModelCatalog()
	catalog.RegisterProvider(&llm.ProviderSpec{
		ID:   "openai",
		Name: "OpenAI",
		Auth: llm.ProviderAuth{Type: "api", Key: "sk-test"},
		Models: map[string]*llm.ProviderModel{
			"gpt-4.1": {ID: "gpt-4.1", Name: "GPT-4.1"},
			"z-model": {ID: "z-model", Name: "Z Model"},
		},
	})
	catalog.SetActiveModelRef(llm.ModelRef{ProviderID: "openai", ModelID: "z-model"})

	ref := configuredDefaultModelRef(catalog)
	if ref.ProviderID != "openai" || ref.ModelID != "z-model" {
		t.Fatalf("default ref = %+v, want openai/z-model", ref)
	}
}

func TestResolveRequestedModelRefKeepsExistingSessionModelWhenRequestEmpty(t *testing.T) {
	catalog := llm.NewModelCatalog()
	catalog.RegisterProvider(&llm.ProviderSpec{
		ID:   "ikun",
		Name: "Ikun",
		Auth: llm.ProviderAuth{Type: "api", Key: "sk-test"},
		Models: map[string]*llm.ProviderModel{
			"gpt-5.5": {ID: "gpt-5.5", Name: "GPT-5.5"},
		},
	})
	catalog.RegisterProvider(&llm.ProviderSpec{
		ID:   "minimax",
		Name: "MiniMax",
		Auth: llm.ProviderAuth{Type: "api", Key: "sk-test"},
		Models: map[string]*llm.ProviderModel{
			"MiniMax-M3": {ID: "MiniMax-M3", Name: "MiniMax-M3"},
		},
	})
	catalog.SetActiveModelRef(llm.ModelRef{ProviderID: "minimax", ModelID: "MiniMax-M3"})

	got, ok := resolveRequestedModelRef(catalog, "", false)
	if !ok {
		t.Fatal("empty model request for existing session should be valid")
	}
	if got != "" {
		t.Fatalf("existing session empty model request = %q, want no override", got)
	}
}

func TestResolveRequestedModelRefDefaultsOnlyForNewChat(t *testing.T) {
	catalog := llm.NewModelCatalog()
	catalog.RegisterProvider(&llm.ProviderSpec{
		ID:   "minimax",
		Name: "MiniMax",
		Auth: llm.ProviderAuth{Type: "api", Key: "sk-test"},
		Models: map[string]*llm.ProviderModel{
			"MiniMax-M3": {ID: "MiniMax-M3", Name: "MiniMax-M3"},
		},
	})
	catalog.SetActiveModelRef(llm.ModelRef{ProviderID: "minimax", ModelID: "MiniMax-M3"})

	got, ok := resolveRequestedModelRef(catalog, "", true)
	if !ok {
		t.Fatal("empty model request for new chat should be valid")
	}
	if got != "minimax/MiniMax-M3" {
		t.Fatalf("new chat empty model request = %q, want minimax/MiniMax-M3", got)
	}
}

func TestClearUnconfiguredActiveModelRef(t *testing.T) {
	catalog := llm.NewModelCatalog()
	catalog.RegisterProvider(&llm.ProviderSpec{
		ID:     "unconfigured",
		Name:   "Unconfigured",
		Models: map[string]*llm.ProviderModel{"remote-model": {ID: "remote-model", Name: "Remote Model"}},
	})
	catalog.SetActiveModelRef(llm.ModelRef{ProviderID: "unconfigured", ModelID: "remote-model"})

	clearUnconfiguredActiveModelRef(catalog)

	if got := catalog.GetActiveModelRef(); !got.IsZero() {
		t.Fatalf("active model ref = %+v, want empty", got)
	}
}

func TestResetEngineAllowsRetryAfterModelConfiguration(t *testing.T) {
	catalog := llm.NewModelCatalog()
	app := &App{catalog: catalog}

	if _, err := app.getEngine(); err == nil || !strings.Contains(err.Error(), "no model configured") {
		t.Fatalf("expected no model configured error, got %v", err)
	}

	catalog.RegisterProvider(&llm.ProviderSpec{
		ID:     "custom",
		Name:   "Custom",
		Source: "custom",
		Models: map[string]*llm.ProviderModel{
			"my-model": {ID: "my-model", Name: "My Model", Custom: true, Auth: llm.ProviderAuth{Type: "api", Key: "sk-test"}},
		},
	})
	catalog.SetActiveModelRef(llm.ModelRef{ProviderID: "custom", ModelID: "my-model"})
	app.resetEngine()

	if got := app.resolveModelRef(); got != "custom/my-model" {
		t.Fatalf("resolveModelRef() = %q, want custom/my-model", got)
	}
}

func TestDefaultEngineAndCompactConfigDoNotUseModelOutputAsRequestBudget(t *testing.T) {
	engineCfg := agent.DefaultEngineConfig()
	spec := &llm.ModelSpec{Name: "custom/MiniMax-M2.7", ContextWindow: 204_800, OutputTokenLimit: 131_100}
	compactCfg := defaultCompactConfigForModel(spec)

	if engineCfg.DefaultRequestOutputTokenLimit != agent.DefaultRequestOutputTokenLimit {
		t.Fatalf("engine request output token limit = %d, want %d", engineCfg.DefaultRequestOutputTokenLimit, agent.DefaultRequestOutputTokenLimit)
	}
	if compactCfg.OutputTokenReservation != 0 {
		t.Fatalf("compact output token reservation = %d, want 0 to follow request default", compactCfg.OutputTokenReservation)
	}
}
