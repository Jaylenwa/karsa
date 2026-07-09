package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/llm"
)

func (a *App) GetProviders() api.ProvidersResponse {
	providers := a.catalog.ListProviders()
	result := make([]api.ProviderSpecJSON, 0, len(providers))
	for _, provider := range providers {
		result = append(result, providerSpecToAPI(provider))
	}
	var active *api.ModelRefJSON
	if ref := a.catalog.GetActiveModelRef(); isConfiguredModelRef(a.catalog, ref) {
		value := modelRefToAPI(ref)
		active = &value
	}
	return api.ProvidersResponse{
		Model:     active,
		Providers: result,
	}
}

func (a *App) GetProviderSecret(providerID string) (api.ProviderSecretResponse, error) {
	if providerID == "" {
		return api.ProviderSecretResponse{}, fmt.Errorf("provider_id is required")
	}
	provider, ok := a.catalog.GetProviderWithSecrets(providerID)
	if !ok {
		return api.ProviderSecretResponse{}, fmt.Errorf("unknown provider: %s", providerID)
	}
	key := provider.Auth.Key
	if key == "" {
		key = provider.Key
	}
	if key == "" {
		if value, ok := provider.Options["apiKey"].(string); ok {
			key = value
		}
	}
	env := provider.Auth.Env
	if env == "" && len(provider.Env) > 0 {
		env = provider.Env[0]
	}
	if env != "" && len(provider.Env) == 0 {
		provider.Env = []string{env}
	}
	return api.ProviderSecretResponse{
		ProviderID: provider.ID,
		Key:        key,
		Env:        env,
		HasKey:     key != "",
	}, nil
}

func (a *App) GetCustomModelSecret(providerID, modelID string) (api.ProviderSecretResponse, error) {
	providerID = strings.TrimSpace(providerID)
	modelID = strings.TrimSpace(modelID)
	if providerID == "" || modelID == "" {
		return api.ProviderSecretResponse{}, fmt.Errorf("provider_id and model_id are required")
	}
	provider, ok := a.catalog.GetProviderWithSecrets(providerID)
	if !ok {
		return api.ProviderSecretResponse{}, fmt.Errorf("unknown provider: %s", providerID)
	}
	model := provider.Models[modelID]
	if model == nil {
		return api.ProviderSecretResponse{}, fmt.Errorf("unknown model: %s/%s", providerID, modelID)
	}
	return api.ProviderSecretResponse{
		ProviderID: provider.ID,
		ModelID:    model.ID,
		Key:        model.Auth.Key,
		Env:        model.Auth.Env,
		HasKey:     model.Auth.Key != "",
	}, nil
}

func (a *App) RefreshCatalog() (api.ProvidersResponse, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	if err := refreshCatalogFromSidecar(ctx, a.catalog, true); err != nil {
		return api.ProvidersResponse{}, err
	}
	a.resetEngine()
	return a.GetProviders(), nil
}

func (a *App) SetProviderAuth(req api.SetProviderAuthRequest) (api.DeleteResponse, error) {
	if req.ProviderID == "" {
		return api.DeleteResponse{}, fmt.Errorf("provider_id is required")
	}
	if req.Clear {
		if err := a.catalog.ClearProviderAuth(req.ProviderID); err != nil {
			return api.DeleteResponse{}, err
		}
		if err := a.catalog.SaveCatalogToFile(); err != nil {
			return api.DeleteResponse{}, err
		}
		a.resetEngine()
		return api.DeleteResponse{Success: true}, nil
	}
	authType := req.Type
	if authType == "" {
		authType = "api"
	}
	if err := a.catalog.SetProviderAuth(req.ProviderID, llm.ProviderAuth{
		Type:     authType,
		Key:      req.Key,
		Env:      req.Env,
		Metadata: req.Metadata,
	}, req.Options); err != nil {
		return api.DeleteResponse{}, err
	}
	if err := a.catalog.SaveCatalogToFile(); err != nil {
		return api.DeleteResponse{}, err
	}
	a.resetEngine()
	return api.DeleteResponse{Success: true}, nil
}

func (a *App) UpsertCustomProvider(req api.UpsertCustomProviderRequest) (api.ProvidersResponse, error) {
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		return api.ProvidersResponse{}, fmt.Errorf("provider_id is required")
	}
	providerName := strings.TrimSpace(req.ProviderName)
	if providerName == "" {
		providerName = providerID
	}
	provider := &llm.ProviderSpec{
		ID:      providerID,
		Name:    providerName,
		Source:  "custom",
		Env:     []string{},
		Options: map[string]interface{}{},
		Models:  map[string]*llm.ProviderModel{},
	}
	if err := a.catalog.UpsertCustomProvider(provider); err != nil {
		return api.ProvidersResponse{}, err
	}
	if err := a.catalog.SaveCatalogToFile(); err != nil {
		return api.ProvidersResponse{}, err
	}
	a.resetEngine()
	return a.GetProviders(), nil
}

func (a *App) DeleteCustomProvider(req api.DeleteCustomProviderRequest) (api.ProvidersResponse, error) {
	if err := a.catalog.DeleteCustomProvider(req.ProviderID); err != nil {
		return api.ProvidersResponse{}, err
	}
	if err := a.catalog.SaveCatalogToFile(); err != nil {
		return api.ProvidersResponse{}, err
	}
	a.resetEngine()
	return a.GetProviders(), nil
}

func (a *App) UpsertCustomModel(req api.UpsertCustomModelRequest) (api.ProvidersResponse, error) {
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		return api.ProvidersResponse{}, fmt.Errorf("provider_id is required")
	}
	modelID := strings.TrimSpace(req.Model.ID)
	if modelID == "" {
		return api.ProvidersResponse{}, fmt.Errorf("model id is required")
	}
	apiKey := strings.TrimSpace(req.APIKey)
	env := strings.TrimSpace(req.Env)
	adapterID := normalizeCustomProviderAdapterID(req.AdapterID)
	npm := customProviderAdapterNPM(adapterID)
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(req.Model.API.URL)
	}
	if baseURL == "" {
		baseURL = customProviderAdapterDefaultBaseURL(adapterID)
	}
	providerName := strings.TrimSpace(req.ProviderName)
	if providerName == "" {
		providerName = providerID
	}
	previousProviderID := strings.TrimSpace(req.PreviousProviderID)
	previousModelID := strings.TrimSpace(req.PreviousModelID)
	if previousProviderID == "" {
		previousProviderID = providerID
	}
	if previousModelID == "" {
		previousModelID = modelID
	}

	model := providerModelFromAPI(req.Model)
	model.ID = modelID
	model.ProviderID = providerID
	model.Custom = true
	model.API.AdapterID = adapterID
	model.API.NPM = npm
	model.API.URL = baseURL
	model.Options = customAdapterModelOptions(adapterID, req.AdapterOptions)
	model.Headers = map[string]string{}
	model.Auth = llm.ProviderAuth{
		Type: "api",
		Key:  apiKey,
		Env:  env,
	}
	if model.Auth.Key == "" && model.Auth.Env == "" {
		model.Auth = existingCustomModelAuth(a.catalog, previousProviderID, previousModelID)
	}
	if model.API.ID == "" {
		model.API.ID = model.ID
	}
	if model.Name == "" {
		model.Name = model.ID
	}
	if model.Status == "" {
		model.Status = "active"
	}

	provider := &llm.ProviderSpec{
		ID:      providerID,
		Name:    providerName,
		Source:  "custom",
		Env:     []string{},
		Options: map[string]interface{}{},
		Models: map[string]*llm.ProviderModel{
			model.ID: &model,
		},
	}
	if err := a.catalog.UpsertCustomProvider(provider); err != nil {
		return api.ProvidersResponse{}, err
	}
	if previousProviderID != "" && previousModelID != "" && (previousProviderID != providerID || previousModelID != model.ID) {
		wasActive := false
		if active := a.catalog.GetActiveModelRef(); active.ProviderID == previousProviderID && active.ModelID == previousModelID {
			wasActive = true
		}
		if err := a.catalog.DeleteCustomModel(previousProviderID, previousModelID); err != nil {
			return api.ProvidersResponse{}, err
		}
		if wasActive {
			a.catalog.SetActiveModelRef(llm.ModelRef{ProviderID: providerID, ModelID: model.ID})
		}
	}
	if err := a.catalog.SaveCatalogToFile(); err != nil {
		return api.ProvidersResponse{}, err
	}
	a.resetEngine()
	return a.GetProviders(), nil
}

func existingCustomModelAuth(catalog *llm.ModelCatalog, providerID, modelID string) llm.ProviderAuth {
	if catalog == nil || providerID == "" || modelID == "" {
		return llm.ProviderAuth{}
	}
	provider, ok := catalog.GetProviderWithSecrets(providerID)
	if !ok {
		return llm.ProviderAuth{}
	}
	model := provider.Models[modelID]
	if model == nil {
		return llm.ProviderAuth{}
	}
	return model.Auth
}

func (a *App) DeleteCustomModel(req api.DeleteCustomModelRequest) (api.ProvidersResponse, error) {
	if err := a.catalog.DeleteCustomModel(req.ProviderID, req.ModelID); err != nil {
		return api.ProvidersResponse{}, err
	}
	if err := a.catalog.SaveCatalogToFile(); err != nil {
		return api.ProvidersResponse{}, err
	}
	a.resetEngine()
	return a.GetProviders(), nil
}

func (a *App) SetActiveModelRef(req api.SetActiveModelRefRequest) (api.DeleteResponse, error) {
	ref := modelRefFromAPI(req.Model)
	if ref.IsZero() {
		return api.DeleteResponse{}, fmt.Errorf("model provider_id and model_id are required")
	}
	spec, err := a.catalog.ResolveModel(ref.String())
	if err != nil {
		return api.DeleteResponse{}, err
	}
	a.catalog.SetActiveModelRef(ref)
	if err := a.catalog.SaveCatalogToFile(); err != nil {
		return api.DeleteResponse{}, err
	}
	a.switchEngineModel(ref, spec)
	return api.DeleteResponse{Success: true}, nil
}

func (a *App) TestModelRef(req api.TestModelRefRequest) map[string]interface{} {
	ref := modelRefFromAPI(req.Model)
	if ref.IsZero() {
		return map[string]interface{}{"success": false, "error": "model provider_id and model_id are required"}
	}
	client, spec, err := llm.NewClientFromCatalog(a.catalog, ref.String())
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
	defer cancel()
	opts := &llm.ChatOptions{Model: spec.Name, MaxOutputTokens: 128}
	if req.Tool {
		if !llm.ModelSupportsTools(spec) {
			return map[string]interface{}{"success": false, "error": "tools are disabled for this model"}
		}
		opts.Tools = []llm.ToolDefinition{{
			Name:        "ping",
			Description: "A connectivity test tool. Call this with a short message.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"message":{"type":"string"}},"required":["message"]}`),
		}}
	}
	prompt := "Reply with exactly: OK"
	if req.Tool {
		prompt = "Call the ping tool once with message set to ok."
	}
	stream, err := client.Chat(ctx, []llm.Message{llm.NewSimpleMessage("model-test-user", llm.RoleUser, prompt)}, opts)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	if err := drainModelTestStream(ctx, stream, req.Tool); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

func drainModelTestStream(ctx context.Context, stream llm.MessageStream, requireTool bool) error {
	sawContent := false
	for {
		block, err := stream.Next(ctx)
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}
		switch block.(type) {
		case *llm.TextBlock, *llm.ThinkingBlock:
			sawContent = true
		case *llm.ToolUseBlock:
			return nil
		}
	}
	if requireTool {
		return fmt.Errorf("model completed without emitting a tool call")
	}
	if !sawContent {
		return fmt.Errorf("model completed without text output")
	}
	return nil
}

func providerSpecToAPI(p llm.ProviderSpec) api.ProviderSpecJSON {
	models := make([]api.ProviderModelJSON, 0, len(p.Models))
	for _, model := range p.Models {
		models = append(models, providerModelToAPI(p, *model))
	}
	sort.Slice(models, func(i, j int) bool {
		return strings.ToLower(models[i].Name) < strings.ToLower(models[j].Name)
	})
	env := append([]string{}, p.Env...)
	if len(env) == 0 && p.Auth.Env != "" {
		env = []string{p.Auth.Env}
	}
	return api.ProviderSpecJSON{
		ID:         p.ID,
		Name:       p.Name,
		Source:     p.Source,
		Env:        env,
		Key:        p.Key,
		AuthStatus: p.AuthStatus,
		AuthSource: p.AuthSource,
		Options:    p.Options,
		Models:     models,
		OAuth:      p.OAuth,
	}
}

func providerModelToAPI(provider llm.ProviderSpec, m llm.ProviderModel) api.ProviderModelJSON {
	return api.ProviderModelJSON{
		ID:         m.ID,
		ProviderID: m.ProviderID,
		Name:       m.Name,
		Family:     m.Family,
		Custom:     m.Custom,
		Auth: api.ProviderAuthJSON{
			Type:     m.Auth.Type,
			Key:      m.Auth.Key,
			Env:      m.Auth.Env,
			Metadata: m.Auth.Metadata,
		},
		AuthStatus: llm.ModelAuthStatus(&provider, &m),
		AuthSource: llm.ModelAuthSource(&provider, &m),
		API: api.ProviderAPIJSON{
			ID:        m.API.ID,
			URL:       m.API.URL,
			NPM:       m.API.NPM,
			AdapterID: m.API.AdapterID,
		},
		Capabilities: api.ModelCapabilitiesJSON{
			Temperature: m.Capabilities.Temperature,
			Reasoning:   m.Capabilities.Reasoning,
			Attachment:  m.Capabilities.Attachment,
			ToolCall:    m.Capabilities.ToolCall,
			Input:       modalitiesToAPI(m.Capabilities.Input),
			Output:      modalitiesToAPI(m.Capabilities.Output),
			Interleaved: m.Capabilities.Interleaved,
		},
		Limit: api.ModelLimitJSON{
			Context: m.Limit.Context,
			Input:   m.Limit.Input,
			Output:  m.Limit.Output,
		},
		Cost: api.ModelCostJSON{
			Input:  m.Cost.Input,
			Output: m.Cost.Output,
			Cache: api.ModelCostCacheJSON{
				Read:  m.Cost.Cache.Read,
				Write: m.Cost.Cache.Write,
			},
		},
		Status:      m.Status,
		Options:     m.Options,
		Headers:     m.Headers,
		ReleaseDate: m.ReleaseDate,
		Variants:    m.Variants,
	}
}

func providerModelFromAPI(m api.ProviderModelJSON) llm.ProviderModel {
	return llm.ProviderModel{
		ID:         m.ID,
		ProviderID: m.ProviderID,
		Name:       m.Name,
		Family:     m.Family,
		Custom:     m.Custom,
		Auth: llm.ProviderAuth{
			Type:     m.Auth.Type,
			Key:      m.Auth.Key,
			Env:      m.Auth.Env,
			Metadata: m.Auth.Metadata,
		},
		API: llm.ProviderAPIInfo{
			ID:        m.API.ID,
			URL:       m.API.URL,
			NPM:       m.API.NPM,
			AdapterID: m.API.AdapterID,
		},
		Capabilities: llm.ModelCapabilities{
			Temperature: m.Capabilities.Temperature,
			Reasoning:   m.Capabilities.Reasoning,
			Attachment:  m.Capabilities.Attachment,
			ToolCall:    m.Capabilities.ToolCall,
			Input:       modalitiesFromAPI(m.Capabilities.Input),
			Output:      modalitiesFromAPI(m.Capabilities.Output),
			Interleaved: m.Capabilities.Interleaved,
		},
		Limit: llm.ModelLimit{
			Context: m.Limit.Context,
			Input:   m.Limit.Input,
			Output:  m.Limit.Output,
		},
		Cost: llm.ModelCost{
			Input:  m.Cost.Input,
			Output: m.Cost.Output,
			Cache: llm.ModelCostCache{
				Read:  m.Cost.Cache.Read,
				Write: m.Cost.Cache.Write,
			},
		},
		Status:      m.Status,
		Options:     m.Options,
		Headers:     m.Headers,
		ReleaseDate: m.ReleaseDate,
		Variants:    m.Variants,
	}
}

func modalitiesToAPI(m llm.ModelModalities) api.ModelModalitiesJSON {
	return api.ModelModalitiesJSON{
		Text:  m.Text,
		Audio: m.Audio,
		Image: m.Image,
		Video: m.Video,
		PDF:   m.PDF,
	}
}

func modalitiesFromAPI(m api.ModelModalitiesJSON) llm.ModelModalities {
	return llm.ModelModalities{
		Text:  m.Text,
		Audio: m.Audio,
		Image: m.Image,
		Video: m.Video,
		PDF:   m.PDF,
	}
}

func normalizeCustomProviderAdapterID(adapterID string) string {
	switch strings.TrimSpace(adapterID) {
	case "openai_responses", "anthropic_messages", "google_gemini", "openrouter_chat":
		return strings.TrimSpace(adapterID)
	default:
		return "openai_chat_completions"
	}
}

func customProviderAdapterNPM(adapterID string) string {
	switch adapterID {
	case "openai_responses":
		return "@ai-sdk/openai"
	case "anthropic_messages":
		return "@ai-sdk/anthropic"
	case "google_gemini":
		return "@ai-sdk/google"
	case "openrouter_chat":
		return "@openrouter/ai-sdk-provider"
	default:
		return "@ai-sdk/openai-compatible"
	}
}

func customProviderAdapterDefaultBaseURL(adapterID string) string {
	switch adapterID {
	case "openai_responses":
		return "https://api.openai.com/v1"
	case "anthropic_messages":
		return "https://api.anthropic.com/v1"
	case "google_gemini":
		return "https://generativelanguage.googleapis.com/v1beta"
	case "openrouter_chat":
		return "https://openrouter.ai/api/v1"
	default:
		return ""
	}
}

func customAdapterModelOptions(adapterID string, adapterOptions map[string]interface{}) map[string]interface{} {
	cleaned := cleanAdapterOptions(adapterID, adapterOptions)
	if len(cleaned) == 0 {
		return map[string]interface{}{}
	}
	return map[string]interface{}{"adapter_options": cleaned}
}

func cleanAdapterOptions(adapterID string, raw map[string]interface{}) map[string]interface{} {
	switch adapterID {
	case "openai_responses":
		return cleanStringOptions(raw, "reasoning_effort", "reasoning_summary", "text_verbosity")
	case "openai_chat_completions":
		return cleanStringOptions(raw, "reasoning_effort", "text_verbosity")
	case "anthropic_messages":
		result := cleanStringOptions(raw, "thinking_type", "thinking_display", "effort")
		if budget := positiveIntOption(raw["thinking_budget_tokens"]); budget > 0 {
			result["thinking_budget_tokens"] = budget
		}
		if result["thinking_type"] != "adaptive" {
			delete(result, "thinking_display")
		}
		if result["thinking_type"] != "enabled" {
			delete(result, "thinking_budget_tokens")
		} else {
			delete(result, "effort")
		}
		return result
	case "google_gemini":
		result := cleanStringOptions(raw, "thinking_level")
		if include, ok := boolOption(raw["include_thoughts"]); ok {
			result["include_thoughts"] = include
		}
		return result
	case "openrouter_chat":
		return cleanStringOptions(raw, "reasoning_effort")
	default:
		return map[string]interface{}{}
	}
}

func cleanStringOptions(raw map[string]interface{}, keys ...string) map[string]interface{} {
	result := map[string]interface{}{}
	for _, key := range keys {
		if value := stringOption(raw[key]); value != "" {
			result[key] = value
		}
	}
	return result
}

func stringOption(value interface{}) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	default:
		return ""
	}
}

func positiveIntOption(value interface{}) int {
	switch v := value.(type) {
	case int:
		if v > 0 {
			return v
		}
	case int64:
		if v > 0 {
			return int(v)
		}
	case float64:
		if v > 0 {
			return int(v)
		}
	}
	return 0
}

func boolOption(value interface{}) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	default:
		return false, false
	}
}

func modelRefToAPI(ref llm.ModelRef) api.ModelRefJSON {
	return api.ModelRefJSON{
		ProviderID: ref.ProviderID,
		ModelID:    ref.ModelID,
		Variant:    ref.Variant,
	}
}

func modelRefFromAPI(ref api.ModelRefJSON) llm.ModelRef {
	return llm.ModelRef{
		ProviderID: ref.ProviderID,
		ModelID:    ref.ModelID,
		Variant:    ref.Variant,
	}
}
