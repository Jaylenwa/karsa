package llm

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseModelsDevCatalog(t *testing.T) {
	data := []byte(`{
		"openai": {
			"id": "openai",
			"name": "OpenAI",
			"env": ["OPENAI_API_KEY"],
			"npm": "@ai-sdk/openai",
			"api": "https://api.openai.com/v1",
			"models": {
				"gpt-5": {
					"id": "gpt-5",
					"name": "GPT-5",
					"release_date": "2025-08-07",
					"attachment": true,
					"reasoning": true,
					"temperature": true,
					"tool_call": true,
					"modalities": {"input": ["text", "image"], "output": ["text"]},
					"limit": {"context": 400000, "output": 128000},
					"cost": {"input": 1.25, "output": 10, "cache_read": 0.125}
				}
			}
		}
	}`)
	providers, err := ParseModelsDevCatalog(data)
	if err != nil {
		t.Fatalf("ParseModelsDevCatalog failed: %v", err)
	}
	openai := providers["openai"]
	if openai == nil {
		t.Fatal("missing openai provider")
	}
	model := openai.Models["gpt-5"]
	if model == nil {
		t.Fatal("missing gpt-5 model")
	}
	if model.API.NPM != "@ai-sdk/openai" || model.Limit.Context != 400000 || !model.Capabilities.Input.Image {
		t.Fatalf("unexpected model parse: %+v", model)
	}
}

func TestModelSpecReflectsCapabilitySwitches(t *testing.T) {
	catalog := NewModelCatalog()
	catalog.RegisterProvider(&ProviderSpec{
		ID:   "custom",
		Name: "Custom",
		Models: map[string]*ProviderModel{
			"reasoning-vision-tools": {
				ID:   "reasoning-vision-tools",
				Name: "Reasoning Vision Tools",
				API:  ProviderAPIInfo{ID: "reasoning-vision-tools", NPM: "@ai-sdk/openai-compatible"},
				Capabilities: ModelCapabilities{
					Reasoning: true,
					ToolCall:  true,
					Input:     ModelModalities{Text: true, Image: true},
					Output:    ModelModalities{Text: true},
				},
			},
			"text-only": {
				ID:   "text-only",
				Name: "Text Only",
				API:  ProviderAPIInfo{ID: "text-only", NPM: "@ai-sdk/openai-compatible"},
				Capabilities: ModelCapabilities{
					Reasoning: false,
					ToolCall:  false,
					Input:     ModelModalities{Text: true},
					Output:    ModelModalities{Text: true},
				},
			},
		},
	})

	full, err := catalog.ResolveModel("custom/reasoning-vision-tools")
	if err != nil {
		t.Fatal(err)
	}
	if !ModelSupportsTools(full) || !ModelSupportsVision(full) || !ModelSupportsThinking(full) {
		t.Fatalf("enabled capabilities were not reflected: %+v", full.Compat)
	}

	textOnly, err := catalog.ResolveModel("custom/text-only")
	if err != nil {
		t.Fatal(err)
	}
	if ModelSupportsTools(textOnly) || ModelSupportsVision(textOnly) || ModelSupportsThinking(textOnly) {
		t.Fatalf("disabled capabilities were not reflected: %+v", textOnly.Compat)
	}
}

func TestModelRefRoundTrip(t *testing.T) {
	ref, err := ParseModelRef("openai/gpt-5#high")
	if err != nil {
		t.Fatalf("ParseModelRef failed: %v", err)
	}
	if ref.ProviderID != "openai" || ref.ModelID != "gpt-5" || ref.Variant != "high" {
		t.Fatalf("unexpected ref: %+v", ref)
	}
	if got := ref.String(); got != "openai/gpt-5#high" {
		t.Fatalf("unexpected string: %s", got)
	}
}

func TestSidecarEventMapping(t *testing.T) {
	raw := []byte(`{"type":"tool_call_end","tool_call_id":"call_1","tool_call_name":"ping","tool_call_input":{"message":"ok"}}`)
	var ev sidecarStreamEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	mapped := ev.toStreamEvent()
	if mapped.Type != EventToolCallEnd || mapped.ToolCallID != "call_1" || mapped.ToolCallName != "ping" {
		t.Fatalf("unexpected mapped event: %+v", mapped)
	}
}

func TestProviderRedactsAuth(t *testing.T) {
	catalog := NewModelCatalog()
	catalog.RegisterProvider(&ProviderSpec{
		ID:   "openai",
		Name: "OpenAI",
		Env:  []string{"OPENAI_API_KEY"},
		Auth: ProviderAuth{Type: "api", Key: "sk-secret"},
		Models: map[string]*ProviderModel{
			"gpt-5": {ID: "gpt-5", ProviderID: "openai", Name: "GPT-5"},
		},
	})
	provider, ok := catalog.GetProvider("openai")
	if !ok {
		t.Fatal("provider missing")
	}
	if provider.Auth.Key != "********" {
		t.Fatalf("provider key was not redacted: %q", provider.Auth.Key)
	}
}

func TestClearProviderAuthRemovesSavedKeySources(t *testing.T) {
	catalog := NewModelCatalog()
	catalog.RegisterProvider(&ProviderSpec{
		ID:      "openai",
		Name:    "OpenAI",
		Key:     "legacy-key",
		Options: map[string]interface{}{"apiKey": "option-key", "baseURL": "https://example.test/v1"},
		Auth:    ProviderAuth{Type: "api", Key: "auth-key", Env: "OPENAI_API_KEY"},
		Models: map[string]*ProviderModel{
			"gpt-5": {ID: "gpt-5", ProviderID: "openai", Name: "GPT-5"},
		},
	})

	if err := catalog.ClearProviderAuth("openai"); err != nil {
		t.Fatal(err)
	}
	provider, ok := catalog.GetProviderWithSecrets("openai")
	if !ok {
		t.Fatal("provider missing")
	}
	if provider.Auth.Key != "" || provider.Auth.Env != "" || provider.Key != "" {
		t.Fatalf("saved auth was not cleared: %+v", provider)
	}
	if _, ok := provider.Options["apiKey"]; ok {
		t.Fatalf("options apiKey was not cleared: %+v", provider.Options)
	}
	if got := provider.Options["baseURL"]; got != "https://example.test/v1" {
		t.Fatalf("non-auth option should remain, got %v", got)
	}
	if provider.AuthStatus != "missing" {
		t.Fatalf("auth status = %q, want missing", provider.AuthStatus)
	}
}

func TestSaveCatalogOmitsRuntimeAuthStatus(t *testing.T) {
	catalog := NewModelCatalog()
	catalog.SetConfigPath(filepath.Join(t.TempDir(), "models.json"))
	t.Setenv("MINIMAX_API_KEY", "sk-env")
	catalog.RegisterProvider(&ProviderSpec{
		ID:      "minimax",
		Name:    "MiniMax",
		Env:     []string{"MINIMAX_API_KEY"},
		Options: map[string]interface{}{"baseURL": "https://api.minimax.io/anthropic"},
		Models: map[string]*ProviderModel{
			"MiniMax-M2": {ID: "MiniMax-M2", ProviderID: "minimax", Name: "MiniMax-M2"},
		},
	})

	if err := catalog.SaveCatalogToFile(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(catalog.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "auth_status") {
		t.Fatalf("saved config should not persist runtime auth_status: %s", string(data))
	}
	if strings.Contains(string(data), "MiniMax-M2") {
		t.Fatalf("saved provider config should not persist remote model cache: %s", string(data))
	}
}

func TestLoadCatalogRecomputesStaleAuthStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	data := []byte(`{
		"version": 2,
		"providers": {
			"minimax": {
				"id": "minimax",
				"name": "MiniMax",
				"env": ["MINIMAX_API_KEY"],
				"auth_status": "env"
			}
		}
	}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}

	catalog := NewModelCatalog()
	if err := LoadCatalogFromFile(path, catalog); err != nil {
		t.Fatal(err)
	}
	provider, ok := catalog.GetProvider("minimax")
	if !ok {
		t.Fatal("provider missing")
	}
	if provider.AuthStatus != "missing" {
		t.Fatalf("auth status = %q, want missing when env is absent", provider.AuthStatus)
	}
}

func TestProviderAuthSourceReportsEnvName(t *testing.T) {
	t.Setenv("MINIMAX_API_KEY", "sk-env")
	catalog := NewModelCatalog()
	catalog.RegisterProvider(&ProviderSpec{
		ID:   "minimax",
		Name: "MiniMax",
		Env:  []string{"MINIMAX_API_KEY"},
		Models: map[string]*ProviderModel{
			"MiniMax-M2": {ID: "MiniMax-M2", ProviderID: "minimax", Name: "MiniMax-M2"},
		},
	})

	provider, ok := catalog.GetProvider("minimax")
	if !ok {
		t.Fatal("provider missing")
	}
	if provider.AuthStatus != "env" || provider.AuthSource != "env:MINIMAX_API_KEY" {
		t.Fatalf("auth state = %q/%q, want env/env:MINIMAX_API_KEY", provider.AuthStatus, provider.AuthSource)
	}
}

func TestProviderAuthStatusIncludesOptionsAPIKey(t *testing.T) {
	catalog := NewModelCatalog()
	catalog.RegisterProvider(&ProviderSpec{
		ID:      "custom",
		Name:    "Custom",
		Options: map[string]interface{}{"apiKey": "sk-option"},
		Models: map[string]*ProviderModel{
			"model": {ID: "model", ProviderID: "custom", Name: "model"},
		},
	})

	provider, ok := catalog.GetProvider("custom")
	if !ok {
		t.Fatal("provider missing")
	}
	if provider.AuthStatus != "configured" || provider.AuthSource != "options.apiKey" {
		t.Fatalf("auth state = %q/%q, want configured/options.apiKey", provider.AuthStatus, provider.AuthSource)
	}
}

func TestCheckSidecarRuntimeRequiresManifest(t *testing.T) {
	err := checkSidecarRuntime(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "package.json not found") {
		t.Fatalf("expected package.json error, got %v", err)
	}
}

func TestCheckSidecarRuntimeRequiresNodeModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"private":true}`), 0644); err != nil {
		t.Fatal(err)
	}

	err := checkSidecarRuntime(dir)
	if err == nil || !strings.Contains(err.Error(), "sidecar dependencies are not installed") {
		t.Fatalf("expected missing dependencies error, got %v", err)
	}
}

func TestResolveNodeRuntimePrefersBundledNode(t *testing.T) {
	resources := t.TempDir()
	runtimeDir := filepath.Join(resources, "sidecar", "llm-runtime")
	nodePath := filepath.Join(resources, "node", "bin", "node")
	if err := os.MkdirAll(runtimeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(nodePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nodePath, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}

	got, err := resolveNodeRuntime(runtimeDir)
	if err != nil {
		t.Fatal(err)
	}
	if got != nodePath {
		t.Fatalf("resolveNodeRuntime() = %q, want %q", got, nodePath)
	}
}

func TestSidecarPIDFileRoundTrip(t *testing.T) {
	pidPath := filepath.Join(t.TempDir(), "llm-sidecar.pid.json")
	manager := NewSidecarManager(SidecarConfig{
		RuntimeDir: "/tmp/karsa/sidecar/llm-runtime",
		PIDFile:    pidPath,
	})
	entry := filepath.Join("/tmp/karsa/sidecar/llm-runtime", "src", "server.mjs")

	if err := manager.writePIDFileLocked(12345, entry); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(pidPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"pid": 12345`) || !strings.Contains(string(data), `"owner_pid":`) || !strings.Contains(string(data), filepath.Clean(entry)) {
		t.Fatalf("unexpected pid file: %s", string(data))
	}

	manager.removePIDFileLocked()
	if _, err := os.Stat(pidPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file should be removed, got %v", err)
	}
}

func TestSidecarStreamClientHasNoWholeRequestTimeout(t *testing.T) {
	manager := NewSidecarManager(SidecarConfig{})
	if manager.client == nil || manager.client.Timeout != 30*time.Second {
		t.Fatalf("short request timeout = %v, want 30s", manager.client.Timeout)
	}
	if manager.streamClient == nil {
		t.Fatal("stream client is nil")
	}
	if manager.streamClient.Timeout != 0 {
		t.Fatalf("stream request timeout = %v, want no whole-request timeout", manager.streamClient.Timeout)
	}
}

func TestSidecarEnvIncludesLLMTraceConfig(t *testing.T) {
	traceDir := filepath.Join(t.TempDir(), "traces")
	t.Setenv("KARSA_LLM_TRACE", "1")
	t.Setenv("KARSA_LLM_TRACE_DIR", "")
	manager := NewSidecarManager(SidecarConfig{
		ConfigPath:       "/tmp/models.json",
		CatalogCachePath: "/tmp/models.dev.json",
		ProviderCacheDir: "/tmp/providers",
		TraceDir:         traceDir,
	})

	env := manager.sidecarEnvLocked(12345, "token")
	values := envMap(env)
	if values["KARSA_LLM_TRACE"] != "1" {
		t.Fatalf("KARSA_LLM_TRACE = %q, want 1", values["KARSA_LLM_TRACE"])
	}
	if values["KARSA_LLM_TRACE_DIR"] != traceDir {
		t.Fatalf("KARSA_LLM_TRACE_DIR = %q, want %q", values["KARSA_LLM_TRACE_DIR"], traceDir)
	}
}

func TestSidecarEnvAllowsLLMTraceDirOverride(t *testing.T) {
	override := filepath.Join(t.TempDir(), "override")
	t.Setenv("KARSA_LLM_TRACE", "1")
	t.Setenv("KARSA_LLM_TRACE_DIR", override)
	manager := NewSidecarManager(SidecarConfig{
		TraceDir: filepath.Join(t.TempDir(), "default"),
	})

	env := manager.sidecarEnvLocked(12345, "token")
	if got := envMap(env)["KARSA_LLM_TRACE_DIR"]; got != override {
		t.Fatalf("KARSA_LLM_TRACE_DIR = %q, want override %q", got, override)
	}
}

func TestCleanupStalePIDIgnoresDifferentEntry(t *testing.T) {
	pidPath := filepath.Join(t.TempDir(), "llm-sidecar.pid.json")
	manager := NewSidecarManager(SidecarConfig{
		RuntimeDir: "/tmp/karsa/sidecar/llm-runtime",
		PIDFile:    pidPath,
	})
	data := []byte(`{
		"pid": 1,
		"owner_pid": -1,
		"runtime_dir": "/tmp/other/sidecar/llm-runtime",
		"entry": "/tmp/other/sidecar/llm-runtime/src/server.mjs",
		"started_at": "2026-01-01T00:00:00Z"
	}`)
	if err := os.WriteFile(pidPath, data, 0600); err != nil {
		t.Fatal(err)
	}

	entry := filepath.Join("/tmp/karsa/sidecar/llm-runtime", "src", "server.mjs")
	if err := manager.cleanupStalePIDLocked(entry); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pidPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pid file with different entry should be removed, got %v", err)
	}
}

func envMap(env []string) map[string]string {
	values := map[string]string{}
	for _, item := range env {
		key, value, ok := strings.Cut(item, "=")
		if ok {
			values[key] = value
		}
	}
	return values
}

func TestCustomProviderSurvivesCatalogRefreshAndSave(t *testing.T) {
	catalog := NewModelCatalog()
	catalog.SetConfigPath(filepath.Join(t.TempDir(), "models.json"))
	if err := catalog.UpsertCustomProvider(&ProviderSpec{
		ID:      "custom",
		Name:    "Custom",
		Source:  "custom",
		Options: map[string]interface{}{"baseURL": "https://example.test/v1", "npm": "@ai-sdk/openai-compatible"},
		Models: map[string]*ProviderModel{
			"my-model": {
				ID:   "my-model",
				Name: "My Model",
				API:  ProviderAPIInfo{ID: "my-model", URL: "https://example.test/v1", NPM: "@ai-sdk/openai-compatible"},
				Capabilities: ModelCapabilities{
					Temperature: true,
					ToolCall:    true,
					Input:       ModelModalities{Text: true},
					Output:      ModelModalities{Text: true},
				},
				Limit: ModelLimit{Context: 128000, Output: 8192},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	catalog.ReplaceProviders(map[string]*ProviderSpec{
		"openai": {
			ID:      "openai",
			Name:    "OpenAI",
			Models:  map[string]*ProviderModel{},
			Options: map[string]interface{}{},
		},
	})

	if _, err := catalog.ResolveModel("custom/my-model"); err != nil {
		t.Fatalf("custom model should survive refresh: %v", err)
	}
	if err := catalog.SaveCatalogToFile(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(catalog.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"custom"`) || !strings.Contains(string(data), `"my-model"`) {
		t.Fatalf("saved config should include custom provider and model: %s", string(data))
	}
}

func TestCustomProviderUpsertPreservesExistingModels(t *testing.T) {
	catalog := NewModelCatalog()
	for _, modelID := range []string{"first", "second"} {
		if err := catalog.UpsertCustomProvider(&ProviderSpec{
			ID:      "custom",
			Name:    "Custom",
			Options: map[string]interface{}{"npm": "@ai-sdk/openai-compatible"},
			Models: map[string]*ProviderModel{
				modelID: {
					ID:   modelID,
					Name: modelID,
					API:  ProviderAPIInfo{ID: modelID, NPM: "@ai-sdk/openai-compatible"},
					Capabilities: ModelCapabilities{
						Temperature: true,
						ToolCall:    true,
						Input:       ModelModalities{Text: true},
						Output:      ModelModalities{Text: true},
					},
				},
			},
		}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := catalog.ResolveModel("custom/first"); err != nil {
		t.Fatalf("first model should remain after second upsert: %v", err)
	}
	if _, err := catalog.ResolveModel("custom/second"); err != nil {
		t.Fatalf("second model should be available: %v", err)
	}
}

func TestCustomProviderCanBeEmpty(t *testing.T) {
	catalog := NewModelCatalog()
	if err := catalog.UpsertCustomProvider(&ProviderSpec{
		ID:      "custom",
		Name:    "Custom",
		Options: map[string]interface{}{},
		Models:  map[string]*ProviderModel{},
	}); err != nil {
		t.Fatal(err)
	}
	provider, ok := catalog.GetProvider("custom")
	if !ok {
		t.Fatal("empty custom provider missing")
	}
	if len(provider.Models) != 0 {
		t.Fatalf("models = %+v, want empty", provider.Models)
	}
}

func TestSaveCatalogOmitsPureCustomProviderFromProviders(t *testing.T) {
	catalog := NewModelCatalog()
	catalog.SetConfigPath(filepath.Join(t.TempDir(), "models.json"))
	if err := catalog.UpsertCustomProvider(&ProviderSpec{
		ID:     "ikun",
		Name:   "ikun",
		Source: "custom",
		Models: map[string]*ProviderModel{},
	}); err != nil {
		t.Fatal(err)
	}

	if err := catalog.SaveCatalogToFile(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(catalog.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	var saved ModelsFileConfigV3
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if _, ok := saved.Custom["ikun"]; !ok {
		t.Fatalf("custom provider should be saved under custom: %s", string(data))
	}
	if _, ok := saved.Providers["ikun"]; ok {
		t.Fatalf("pure custom provider should not be duplicated under providers: %s", string(data))
	}
}

func TestDeleteCustomModelRemovesOnlyCustomEntry(t *testing.T) {
	catalog := NewModelCatalog()
	if err := catalog.UpsertCustomProvider(&ProviderSpec{
		ID:      "custom",
		Name:    "Custom",
		Options: map[string]interface{}{"npm": "@ai-sdk/openai-compatible"},
		Models: map[string]*ProviderModel{
			"first": {
				ID:   "first",
				Name: "first",
				API:  ProviderAPIInfo{ID: "first", NPM: "@ai-sdk/openai-compatible"},
				Capabilities: ModelCapabilities{
					Temperature: true,
					ToolCall:    true,
					Input:       ModelModalities{Text: true},
					Output:      ModelModalities{Text: true},
				},
			},
			"second": {
				ID:   "second",
				Name: "second",
				API:  ProviderAPIInfo{ID: "second", NPM: "@ai-sdk/openai-compatible"},
				Capabilities: ModelCapabilities{
					Temperature: true,
					ToolCall:    true,
					Input:       ModelModalities{Text: true},
					Output:      ModelModalities{Text: true},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := catalog.DeleteCustomModel("custom", "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.ResolveModel("custom/first"); err == nil {
		t.Fatal("deleted custom model should not resolve")
	}
	if _, err := catalog.ResolveModel("custom/second"); err != nil {
		t.Fatalf("remaining custom model should still resolve: %v", err)
	}
}

func TestDeleteLastCustomModelKeepsProviderShell(t *testing.T) {
	catalog := NewModelCatalog()
	if err := catalog.UpsertCustomProvider(&ProviderSpec{
		ID:      "custom",
		Name:    "Custom",
		Options: map[string]interface{}{"npm": "@ai-sdk/openai-compatible"},
		Models: map[string]*ProviderModel{
			"only": {
				ID:   "only",
				Name: "only",
				API:  ProviderAPIInfo{ID: "only", NPM: "@ai-sdk/openai-compatible"},
				Capabilities: ModelCapabilities{
					ToolCall: true,
					Input:    ModelModalities{Text: true},
					Output:   ModelModalities{Text: true},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := catalog.DeleteCustomModel("custom", "only"); err != nil {
		t.Fatal(err)
	}
	provider, ok := catalog.GetProvider("custom")
	if !ok {
		t.Fatal("custom provider shell should remain")
	}
	if len(provider.Models) != 0 {
		t.Fatalf("models = %+v, want empty", provider.Models)
	}
}

func TestDeleteCustomProviderRemovesProviderShell(t *testing.T) {
	catalog := NewModelCatalog()
	if err := catalog.UpsertCustomProvider(&ProviderSpec{
		ID:      "custom",
		Name:    "Custom",
		Options: map[string]interface{}{},
		Models: map[string]*ProviderModel{
			"only": {
				ID:   "only",
				Name: "only",
				Capabilities: ModelCapabilities{
					Input:  ModelModalities{Text: true},
					Output: ModelModalities{Text: true},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	catalog.SetActiveModelRef(ModelRef{ProviderID: "custom", ModelID: "only"})

	if err := catalog.DeleteCustomProvider("custom"); err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.GetProvider("custom"); ok {
		t.Fatal("custom provider should be removed")
	}
	if got := catalog.GetActiveModelRef(); !got.IsZero() {
		t.Fatalf("active model = %+v, want empty", got)
	}
}
