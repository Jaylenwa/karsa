package llm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// APIProtocol is kept as a compatibility hint for the agent-facing ModelSpec.
// Runtime provider adaptation now lives in the JS sidecar.
type APIProtocol string

const (
	APIAnthropicMessages     APIProtocol = "anthropic-messages"
	APIOpenAIChatCompletions APIProtocol = "openai-chat-completions"
	APIOpenAIResponses       APIProtocol = "openai-responses"
	APIGoogleGenerativeAI    APIProtocol = "google-generative-ai"
)

// ModelCompatConfig declares the per-model capabilities Go must know before a
// request reaches the JS sidecar.
type ModelCompatConfig struct {
	SupportsTools    bool   `json:"supports_tools"`
	SupportsThinking bool   `json:"supports_thinking"`
	SupportsVision   bool   `json:"supports_vision"`
	ThinkingFormat   string `json:"thinking_format,omitempty"`
}

// ModelRef is the canonical runtime reference for a model.
type ModelRef struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
	Variant    string `json:"variant,omitempty"`
}

func (r ModelRef) IsZero() bool {
	return strings.TrimSpace(r.ProviderID) == "" || strings.TrimSpace(r.ModelID) == ""
}

func (r ModelRef) String() string {
	if r.IsZero() {
		return ""
	}
	value := r.ProviderID + "/" + r.ModelID
	if r.Variant != "" {
		value += "#" + r.Variant
	}
	return value
}

func ParseModelRef(input string) (ModelRef, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return ModelRef{}, nil
	}
	refPart, variant, _ := strings.Cut(input, "#")
	providerID, modelID, ok := strings.Cut(refPart, "/")
	if !ok || providerID == "" || modelID == "" {
		return ModelRef{}, fmt.Errorf("model ref must be provider/model, got %q", input)
	}
	return ModelRef{ProviderID: providerID, ModelID: modelID, Variant: variant}, nil
}

type ProviderAPIInfo struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	NPM       string `json:"npm"`
	AdapterID string `json:"adapter_id,omitempty"`
}

type ModelModalities struct {
	Text  bool `json:"text"`
	Audio bool `json:"audio"`
	Image bool `json:"image"`
	Video bool `json:"video"`
	PDF   bool `json:"pdf"`
}

type ModelCapabilities struct {
	Temperature bool            `json:"temperature"`
	Reasoning   bool            `json:"reasoning"`
	Attachment  bool            `json:"attachment"`
	ToolCall    bool            `json:"toolcall"`
	Input       ModelModalities `json:"input"`
	Output      ModelModalities `json:"output"`
	Interleaved any             `json:"interleaved,omitempty"`
	Raw         json.RawMessage `json:"-"`
}

type ModelCostCache struct {
	Read  float64 `json:"read"`
	Write float64 `json:"write"`
}

type ModelCost struct {
	Input                float64         `json:"input"`
	Output               float64         `json:"output"`
	Cache                ModelCostCache  `json:"cache"`
	ExperimentalOver200K *ModelCostPoint `json:"experimental_over_200k,omitempty"`
}

type ModelCostPoint struct {
	Input  float64        `json:"input"`
	Output float64        `json:"output"`
	Cache  ModelCostCache `json:"cache"`
}

type ModelLimit struct {
	Context int `json:"context"`
	Input   int `json:"input,omitempty"`
	Output  int `json:"output"`
}

type ProviderModel struct {
	ID           string                            `json:"id"`
	ProviderID   string                            `json:"provider_id"`
	Name         string                            `json:"name"`
	Family       string                            `json:"family,omitempty"`
	Custom       bool                              `json:"custom,omitempty"`
	Auth         ProviderAuth                      `json:"auth,omitempty"`
	API          ProviderAPIInfo                   `json:"api"`
	Capabilities ModelCapabilities                 `json:"capabilities"`
	Limit        ModelLimit                        `json:"limit"`
	Cost         ModelCost                         `json:"cost"`
	Status       string                            `json:"status"`
	Options      map[string]interface{}            `json:"options,omitempty"`
	Headers      map[string]string                 `json:"headers,omitempty"`
	ReleaseDate  string                            `json:"release_date,omitempty"`
	Variants     map[string]map[string]interface{} `json:"variants,omitempty"`
}

type ProviderAuth struct {
	Type     string                 `json:"type,omitempty"`
	Key      string                 `json:"key,omitempty"`
	Env      string                 `json:"env,omitempty"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

type ProviderSpec struct {
	ID         string                    `json:"id"`
	Name       string                    `json:"name"`
	Source     string                    `json:"source,omitempty"`
	Env        []string                  `json:"env"`
	Key        string                    `json:"key,omitempty"`
	AuthStatus string                    `json:"auth_status,omitempty"`
	AuthSource string                    `json:"auth_source,omitempty"`
	Options    map[string]interface{}    `json:"options,omitempty"`
	Models     map[string]*ProviderModel `json:"models"`
	Auth       ProviderAuth              `json:"auth,omitempty"`
	OAuth      bool                      `json:"oauth,omitempty"`
}

// ModelSpec is the agent-facing compatibility shell generated from ProviderModel.
// Name is the canonical provider/model[#variant] reference.
type ModelSpec struct {
	Name             string            `json:"name"`
	ProviderID       string            `json:"provider_id,omitempty"`
	ModelID          string            `json:"model_id,omitempty"`
	Variant          string            `json:"variant,omitempty"`
	BaseURL          string            `json:"base_url,omitempty"`
	APIKey           string            `json:"api_key,omitempty"`
	API              APIProtocol       `json:"api"`
	OutputTokenLimit int               `json:"output_token_limit"`
	ContextWindow    int               `json:"context_window"`
	Input            []string          `json:"input,omitempty"`
	Compat           ModelCompatConfig `json:"compat"`
	Model            *ProviderModel    `json:"-"`
	Provider         *ProviderSpec     `json:"-"`
}

// ModelsFileConfig is the new provider catalog config persisted on disk.
type ModelsFileConfig struct {
	Version   int                      `json:"version"`
	Model     ModelRef                 `json:"model,omitempty"`
	Providers map[string]*ProviderSpec `json:"providers"`
	Custom    map[string]*ProviderSpec `json:"custom,omitempty"`
}

// ProviderConfig is the persisted user-auth/options subset of a provider.
// Runtime-derived fields such as auth_status are intentionally omitted.
type ProviderConfig struct {
	ID      string                 `json:"id"`
	Name    string                 `json:"name,omitempty"`
	Source  string                 `json:"source,omitempty"`
	Env     []string               `json:"env,omitempty"`
	Key     string                 `json:"key,omitempty"`
	Options map[string]interface{} `json:"options,omitempty"`
	Auth    ProviderAuth           `json:"auth,omitempty"`
	OAuth   bool                   `json:"oauth,omitempty"`
}

// ModelsFileConfigV3 persists only user-owned provider configuration.
type ModelsFileConfigV3 struct {
	Version   int                        `json:"version"`
	Model     ModelRef                   `json:"model,omitempty"`
	Providers map[string]*ProviderConfig `json:"providers"`
	Custom    map[string]*ProviderSpec   `json:"custom,omitempty"`
}

type ModelCatalog struct {
	mu          sync.RWMutex
	providers   map[string]*ProviderSpec
	custom      map[string]*ProviderSpec
	activeModel ModelRef
	configPath  string
	cachePath   string
	sidecar     *SidecarManager
}

func NewModelCatalog() *ModelCatalog {
	return &ModelCatalog{
		providers: make(map[string]*ProviderSpec),
		custom:    make(map[string]*ProviderSpec),
	}
}

func (c *ModelCatalog) SetSidecar(sidecar *SidecarManager) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sidecar = sidecar
}

func (c *ModelCatalog) Sidecar() *SidecarManager {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sidecar
}

func (c *ModelCatalog) SetConfigPath(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.configPath = path
}

func (c *ModelCatalog) SetCachePath(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cachePath = path
}

func (c *ModelCatalog) ConfigPath() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.configPath
}

func (c *ModelCatalog) CachePath() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cachePath
}

func (c *ModelCatalog) RegisterProvider(provider *ProviderSpec) {
	if provider == nil || provider.ID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	normalizeProvider(provider)
	c.providers[provider.ID] = provider
}

func (s *ModelSpec) Ref() ModelRef {
	if s == nil {
		return ModelRef{}
	}
	if s.ProviderID != "" && s.ModelID != "" {
		return ModelRef{ProviderID: s.ProviderID, ModelID: s.ModelID, Variant: s.Variant}
	}
	ref, _ := ParseModelRef(s.Name)
	return ref
}

func (c *ModelCatalog) ResolveModel(modelRef string) (*ModelSpec, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	ref, err := c.resolveRefLocked(modelRef)
	if err != nil {
		return nil, err
	}
	if ref.IsZero() {
		return nil, fmt.Errorf("no model specified and no active model configured")
	}
	provider := c.providers[ref.ProviderID]
	if provider == nil {
		return nil, fmt.Errorf("unknown provider: %s", ref.ProviderID)
	}
	model := provider.Models[ref.ModelID]
	if model == nil {
		return nil, fmt.Errorf("unknown model: %s/%s", ref.ProviderID, ref.ModelID)
	}
	return modelSpecFromProviderModel(provider, model, ref.Variant), nil
}

func (c *ModelCatalog) resolveRefLocked(modelRef string) (ModelRef, error) {
	if strings.TrimSpace(modelRef) == "" {
		return c.activeModel, nil
	}
	ref, err := ParseModelRef(modelRef)
	if err == nil {
		return ref, nil
	}
	// Convenience fallback: allow a unique bare model ID or display name.
	var found ModelRef
	for providerID, provider := range c.providers {
		for modelID, model := range provider.Models {
			if modelID == modelRef || model.Name == modelRef {
				if !found.IsZero() {
					return ModelRef{}, fmt.Errorf("ambiguous model %q; use provider/model", modelRef)
				}
				found = ModelRef{ProviderID: providerID, ModelID: modelID}
			}
		}
	}
	if !found.IsZero() {
		return found, nil
	}
	return ModelRef{}, err
}

func modelSpecFromProviderModel(provider *ProviderSpec, model *ProviderModel, variant string) *ModelSpec {
	ref := ModelRef{ProviderID: provider.ID, ModelID: model.ID, Variant: variant}
	input := []string{"text"}
	if model.Capabilities.Input.Image {
		input = append(input, "image")
	}
	if model.Capabilities.Input.PDF {
		input = append(input, "pdf")
	}
	api := APIOpenAIChatCompletions
	switch {
	case model.API.AdapterID == "anthropic_messages":
		api = APIAnthropicMessages
	case model.API.AdapterID == "google_gemini":
		api = APIGoogleGenerativeAI
	case model.API.AdapterID == "openai_responses":
		api = APIOpenAIResponses
	case strings.Contains(model.API.NPM, "anthropic"):
		api = APIAnthropicMessages
	case strings.Contains(model.API.NPM, "google"):
		api = APIGoogleGenerativeAI
	case model.API.NPM == "@ai-sdk/openai":
		api = APIOpenAIResponses
	}
	return &ModelSpec{
		Name:             ref.String(),
		ProviderID:       provider.ID,
		ModelID:          model.ID,
		Variant:          variant,
		BaseURL:          model.API.URL,
		APIKey:           modelAuthKey(provider, model),
		API:              api,
		OutputTokenLimit: model.Limit.Output,
		ContextWindow:    model.Limit.Context,
		Input:            input,
		Compat: ModelCompatConfig{
			SupportsTools:    model.Capabilities.ToolCall,
			SupportsThinking: model.Capabilities.Reasoning,
			SupportsVision:   model.Capabilities.Input.Image,
			ThinkingFormat:   thinkingFormatForModel(model),
		},
		Model:    model,
		Provider: provider,
	}
}

func thinkingFormatForModel(model *ProviderModel) string {
	if model != nil && model.Capabilities.Reasoning {
		return "native"
	}
	return "none"
}

func providerAuthKey(provider *ProviderSpec) string {
	if provider == nil {
		return ""
	}
	if provider.Auth.Key != "" {
		return provider.Auth.Key
	}
	if provider.Auth.Env != "" {
		return os.Getenv(provider.Auth.Env)
	}
	for _, env := range provider.Env {
		if value := os.Getenv(env); value != "" {
			return value
		}
	}
	if provider.Key != "" {
		return provider.Key
	}
	if value, ok := provider.Options["apiKey"].(string); ok {
		return value
	}
	return ""
}

func modelAuthKey(provider *ProviderSpec, model *ProviderModel) string {
	if model != nil {
		if model.Auth.Key != "" {
			return model.Auth.Key
		}
		if model.Auth.Env != "" {
			return os.Getenv(model.Auth.Env)
		}
		if model.Custom {
			return ""
		}
	}
	return providerAuthKey(provider)
}

func (c *ModelCatalog) ListProviders() []ProviderSpec {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make([]ProviderSpec, 0, len(c.providers))
	for _, p := range c.providers {
		cp := cloneProviderForAPI(p, false)
		result = append(result, *cp)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func (c *ModelCatalog) ListModels() []ModelSpec {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make([]ModelSpec, 0)
	for _, p := range c.providers {
		for _, m := range p.Models {
			result = append(result, *modelSpecFromProviderModel(p, m, ""))
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func (c *ModelCatalog) GetProvider(id string) (*ProviderSpec, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	p, ok := c.providers[id]
	if !ok {
		return nil, false
	}
	return cloneProviderForAPI(p, false), true
}

func (c *ModelCatalog) GetProviderWithSecrets(id string) (*ProviderSpec, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	p, ok := c.providers[id]
	if !ok {
		return nil, false
	}
	return cloneProviderForAPI(p, true), true
}

func (c *ModelCatalog) GetActiveModel() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.activeModel.String()
}

func (c *ModelCatalog) GetActiveModelRef() ModelRef {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.activeModel
}

func (c *ModelCatalog) SetActiveModelRef(ref ModelRef) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.activeModel = ref
}

func (c *ModelCatalog) SetProviderAuth(providerID string, auth ProviderAuth, options map[string]interface{}) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	provider := c.providers[providerID]
	if provider == nil {
		return fmt.Errorf("unknown provider: %s", providerID)
	}
	provider.Auth = auth
	if provider.Options == nil {
		provider.Options = map[string]interface{}{}
	}
	for key, value := range options {
		if value == nil || value == "" {
			delete(provider.Options, key)
			continue
		}
		provider.Options[key] = value
	}
	provider.AuthStatus = providerAuthStatus(provider)
	if customProvider := c.custom[providerID]; customProvider != nil {
		customProvider.Auth = auth
		if customProvider.Options == nil {
			customProvider.Options = map[string]interface{}{}
		}
		for key, value := range options {
			if value == nil || value == "" {
				delete(customProvider.Options, key)
				continue
			}
			customProvider.Options[key] = value
		}
		customProvider.AuthStatus = providerAuthStatus(customProvider)
	}
	return nil
}

func (c *ModelCatalog) ClearProviderAuth(providerID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	provider := c.providers[providerID]
	if provider == nil {
		return fmt.Errorf("unknown provider: %s", providerID)
	}
	clearProviderAuth(provider)
	if customProvider := c.custom[providerID]; customProvider != nil {
		clearProviderAuth(customProvider)
	}
	return nil
}

func (c *ModelCatalog) ReplaceProviders(providers map[string]*ProviderSpec) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current := c.providers
	c.providers = make(map[string]*ProviderSpec, len(providers))
	for id, provider := range providers {
		if provider == nil {
			continue
		}
		normalizeProvider(provider)
		if existing := current[id]; existing != nil {
			if provider.Auth.Type == "" {
				provider.Auth = existing.Auth
			}
			if len(existing.Options) > 0 {
				if provider.Options == nil {
					provider.Options = map[string]interface{}{}
				}
				for key, value := range existing.Options {
					if _, exists := provider.Options[key]; !exists {
						provider.Options[key] = value
					}
				}
			}
		}
		provider.AuthStatus = providerAuthStatus(provider)
		c.providers[id] = provider
	}
	c.applyCustomLocked()
}

func (c *ModelCatalog) UpsertCustomProvider(provider *ProviderSpec) error {
	if provider == nil {
		return fmt.Errorf("provider is required")
	}
	if strings.TrimSpace(provider.ID) == "" {
		return fmt.Errorf("provider id is required")
	}
	if strings.TrimSpace(provider.Name) == "" {
		provider.Name = provider.ID
	}
	provider.ID = strings.TrimSpace(provider.ID)
	provider.Source = "custom"
	normalizeProvider(provider)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.custom == nil {
		c.custom = map[string]*ProviderSpec{}
	}
	if existing := c.custom[provider.ID]; existing != nil {
		mergeCustomProvider(existing, cloneProviderForAPI(provider, true))
		normalizeProvider(existing)
	} else {
		c.custom[provider.ID] = cloneProviderForAPI(provider, true)
	}
	c.applyCustomLocked()
	return nil
}

func (c *ModelCatalog) DeleteCustomProvider(providerID string) error {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return fmt.Errorf("provider id is required")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	customProvider := c.custom[providerID]
	if customProvider == nil {
		return fmt.Errorf("unknown custom provider: %s", providerID)
	}
	delete(c.custom, providerID)
	if currentProvider := c.providers[providerID]; currentProvider != nil {
		if currentProvider.Source == "custom" {
			delete(c.providers, providerID)
		} else {
			for modelID, model := range currentProvider.Models {
				if model != nil && model.Custom {
					delete(currentProvider.Models, modelID)
				}
			}
			normalizeProvider(currentProvider)
		}
	}
	if c.activeModel.ProviderID == providerID {
		c.activeModel = ModelRef{}
	}
	c.applyCustomLocked()
	return nil
}

func (c *ModelCatalog) DeleteCustomModel(providerID, modelID string) error {
	providerID = strings.TrimSpace(providerID)
	modelID = strings.TrimSpace(modelID)
	if providerID == "" || modelID == "" {
		return fmt.Errorf("provider id and model id are required")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	customProvider := c.custom[providerID]
	if customProvider == nil || customProvider.Models[modelID] == nil {
		return fmt.Errorf("unknown custom model: %s/%s", providerID, modelID)
	}
	delete(customProvider.Models, modelID)
	if currentProvider := c.providers[providerID]; currentProvider != nil {
		if model := currentProvider.Models[modelID]; model != nil && model.Custom {
			delete(currentProvider.Models, modelID)
		}
		if len(customProvider.Models) == 0 && hasNonCustomModels(currentProvider) {
			delete(c.custom, providerID)
		}
	}
	if c.activeModel.ProviderID == providerID && c.activeModel.ModelID == modelID {
		c.activeModel = ModelRef{}
	}
	c.applyCustomLocked()
	return nil
}

func hasNonCustomModels(provider *ProviderSpec) bool {
	if provider == nil {
		return false
	}
	for _, model := range provider.Models {
		if model != nil && !model.Custom {
			return true
		}
	}
	return false
}

func (c *ModelCatalog) applyCustomLocked() {
	if c.providers == nil {
		c.providers = map[string]*ProviderSpec{}
	}
	for id, customProvider := range c.custom {
		if customProvider == nil {
			continue
		}
		custom := cloneProviderForAPI(customProvider, true)
		normalizeProvider(custom)
		existing := c.providers[id]
		if existing == nil {
			c.providers[id] = custom
			continue
		}
		mergeCustomProvider(existing, custom)
	}
}

func (c *ModelCatalog) SaveCatalogToFile() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.configPath == "" {
		return fmt.Errorf("catalog config path not set")
	}
	if err := os.MkdirAll(filepath.Dir(c.configPath), 0755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	cfg := ModelsFileConfigV3{
		Version:   3,
		Model:     c.activeModel,
		Providers: make(map[string]*ProviderConfig, len(c.providers)),
		Custom:    make(map[string]*ProviderSpec, len(c.custom)),
	}
	for id, provider := range c.providers {
		if shouldOmitProviderConfigForSave(id, provider, c.custom) {
			continue
		}
		cfg.Providers[id] = providerConfigForSave(provider)
	}
	for id, provider := range c.custom {
		cfg.Custom[id] = customProviderForSave(provider)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal catalog: %w", err)
	}
	return os.WriteFile(c.configPath, data, 0600)
}

func shouldOmitProviderConfigForSave(id string, provider *ProviderSpec, custom map[string]*ProviderSpec) bool {
	if provider == nil || custom[id] == nil {
		return false
	}
	return provider.Source == "custom" && !hasNonCustomModels(provider)
}

func ModelSupportsVision(spec *ModelSpec) bool {
	return spec != nil && spec.Compat.SupportsVision
}

func ModelSupportsThinking(spec *ModelSpec) bool {
	return spec != nil && spec.Compat.SupportsThinking && spec.Compat.ThinkingFormat == "native"
}

func ModelSupportsTools(spec *ModelSpec) bool {
	return spec == nil || spec.Compat.SupportsTools
}

func providerAuthStatus(provider *ProviderSpec) string {
	status, _ := providerAuthState(provider)
	return status
}

func providerAuthSource(provider *ProviderSpec) string {
	_, source := providerAuthState(provider)
	return source
}

func ModelAuthStatus(provider *ProviderSpec, model *ProviderModel) string {
	status, _ := modelAuthState(provider, model)
	return status
}

func ModelAuthSource(provider *ProviderSpec, model *ProviderModel) string {
	_, source := modelAuthState(provider, model)
	return source
}

func modelAuthState(provider *ProviderSpec, model *ProviderModel) (string, string) {
	if model == nil {
		return "missing", "none"
	}
	if model.Auth.Key != "" {
		return "configured", "model.auth.key"
	}
	if model.Auth.Env != "" && os.Getenv(model.Auth.Env) != "" {
		return "env", "env:" + model.Auth.Env
	}
	if model.Custom {
		return "missing", "none"
	}
	return providerAuthState(provider)
}

func providerAuthState(provider *ProviderSpec) (string, string) {
	if provider == nil {
		return "missing", "none"
	}
	if provider.OAuth {
		return "oauth_unsupported", "oauth"
	}
	if provider.Auth.Key != "" {
		return "configured", "auth.key"
	}
	if provider.Auth.Env != "" && os.Getenv(provider.Auth.Env) != "" {
		return "env", "env:" + provider.Auth.Env
	}
	for _, env := range provider.Env {
		if os.Getenv(env) != "" {
			return "env", "env:" + env
		}
	}
	if provider.Key != "" {
		return "configured", "legacy.key"
	}
	if apiKey, ok := provider.Options["apiKey"].(string); ok && apiKey != "" {
		return "configured", "options.apiKey"
	}
	return "missing", "none"
}

func clearProviderAuth(provider *ProviderSpec) {
	if provider == nil {
		return
	}
	provider.Auth = ProviderAuth{}
	provider.Key = ""
	if provider.Options != nil {
		delete(provider.Options, "apiKey")
	}
	provider.AuthStatus = providerAuthStatus(provider)
	provider.AuthSource = providerAuthSource(provider)
}

func cloneProviderForAPI(provider *ProviderSpec, includeSecrets bool) *ProviderSpec {
	if provider == nil {
		return nil
	}
	cp := *provider
	cp.Env = append([]string{}, provider.Env...)
	cp.Options = cloneMap(provider.Options)
	cp.Models = make(map[string]*ProviderModel, len(provider.Models))
	for id, model := range provider.Models {
		m := *model
		m.Auth = model.Auth
		m.Options = cloneMap(model.Options)
		m.Headers = cloneStringMap(model.Headers)
		m.Variants = cloneVariantMap(model.Variants)
		cp.Models[id] = &m
	}
	cp.Auth = provider.Auth
	cp.AuthStatus = providerAuthStatus(provider)
	cp.AuthSource = providerAuthSource(provider)
	if !includeSecrets {
		cp.Key = redactSecret(cp.Key)
		cp.Auth.Key = redactSecret(cp.Auth.Key)
		if apiKey, ok := cp.Options["apiKey"].(string); ok {
			cp.Options["apiKey"] = redactSecret(apiKey)
		}
		for _, model := range cp.Models {
			if model != nil {
				model.Auth.Key = redactSecret(model.Auth.Key)
			}
		}
	}
	return &cp
}

func providerConfigForSave(provider *ProviderSpec) *ProviderConfig {
	if provider == nil {
		return nil
	}
	return &ProviderConfig{
		ID:      provider.ID,
		Name:    provider.Name,
		Source:  provider.Source,
		Env:     append([]string{}, provider.Env...),
		Key:     provider.Key,
		Options: cloneMap(provider.Options),
		Auth:    provider.Auth,
		OAuth:   provider.OAuth,
	}
}

func customProviderForSave(provider *ProviderSpec) *ProviderSpec {
	cp := cloneProviderForAPI(provider, true)
	if cp == nil {
		return nil
	}
	cp.AuthStatus = ""
	cp.AuthSource = ""
	return cp
}

func normalizeProvider(provider *ProviderSpec) {
	if provider == nil {
		return
	}
	provider.ID = strings.TrimSpace(provider.ID)
	if provider.Name == "" {
		provider.Name = provider.ID
	}
	if provider.Env == nil {
		provider.Env = []string{}
	}
	if provider.Options == nil {
		provider.Options = map[string]interface{}{}
	}
	if provider.Models == nil {
		provider.Models = map[string]*ProviderModel{}
	}
	for id, model := range provider.Models {
		if model == nil {
			delete(provider.Models, id)
			continue
		}
		if model.ID == "" {
			model.ID = id
		}
		model.ProviderID = provider.ID
		if model.Name == "" {
			model.Name = model.ID
		}
		if provider.Source == "custom" {
			model.Custom = true
		}
		if model.Auth.Type == "" && (model.Auth.Key != "" || model.Auth.Env != "") {
			model.Auth.Type = "api"
		}
		if model.API.ID == "" {
			model.API.ID = model.ID
		}
		if model.API.NPM == "" {
			model.API.NPM = providerAPIProvider(provider)
		}
		if model.API.AdapterID == "" {
			model.API.AdapterID = providerAPIAdapterID(provider, model.API.NPM)
		}
		if model.API.URL == "" {
			model.API.URL = providerAPIURL(provider)
		}
		if model.Status == "" {
			model.Status = "active"
		}
		if !model.Capabilities.Input.Text && !model.Capabilities.Input.Image && !model.Capabilities.Input.PDF && !model.Capabilities.Input.Audio && !model.Capabilities.Input.Video {
			model.Capabilities.Input.Text = true
		}
		if !model.Capabilities.Output.Text && !model.Capabilities.Output.Image && !model.Capabilities.Output.PDF && !model.Capabilities.Output.Audio && !model.Capabilities.Output.Video {
			model.Capabilities.Output.Text = true
		}
		if model.Options == nil {
			model.Options = map[string]interface{}{}
		}
		if model.Headers == nil {
			model.Headers = map[string]string{}
		}
		if model.Variants == nil {
			model.Variants = map[string]map[string]interface{}{}
		}
	}
	provider.AuthStatus = providerAuthStatus(provider)
	provider.AuthSource = providerAuthSource(provider)
}

func mergeCustomProvider(base, custom *ProviderSpec) {
	if base == nil || custom == nil {
		return
	}
	if custom.Name != "" {
		base.Name = custom.Name
	}
	if custom.Source != "" {
		base.Source = custom.Source
	}
	if len(custom.Env) > 0 {
		base.Env = append([]string{}, custom.Env...)
	}
	if custom.Auth.Type != "" || custom.Auth.Key != "" || custom.Auth.Env != "" {
		base.Auth = custom.Auth
	}
	if len(custom.Options) > 0 {
		if base.Options == nil {
			base.Options = map[string]interface{}{}
		}
		for key, value := range custom.Options {
			base.Options[key] = value
		}
	}
	if base.Models == nil {
		base.Models = map[string]*ProviderModel{}
	}
	for id, model := range custom.Models {
		cp := *model
		cp.Custom = true
		cp.Auth = model.Auth
		cp.Options = cloneMap(model.Options)
		cp.Headers = cloneStringMap(model.Headers)
		cp.Variants = cloneVariantMap(model.Variants)
		base.Models[id] = &cp
	}
	base.AuthStatus = providerAuthStatus(base)
	base.AuthSource = providerAuthSource(base)
}

func providerAPIProvider(provider *ProviderSpec) string {
	if provider == nil {
		return "@ai-sdk/openai-compatible"
	}
	if npm, ok := provider.Options["npm"].(string); ok && npm != "" {
		return npm
	}
	return "@ai-sdk/openai-compatible"
}

func providerAPIAdapterID(provider *ProviderSpec, npm string) string {
	if provider != nil {
		if adapterID, ok := provider.Options["adapter_id"].(string); ok && adapterID != "" {
			return adapterID
		}
		if adapterID, ok := provider.Options["adapterID"].(string); ok && adapterID != "" {
			return adapterID
		}
	}
	switch npm {
	case "@ai-sdk/openai":
		return "openai_responses"
	case "@ai-sdk/anthropic":
		return "anthropic_messages"
	case "@ai-sdk/google", "@ai-sdk/google-vertex":
		return "google_gemini"
	case "@openrouter/ai-sdk-provider":
		return "openrouter_chat"
	default:
		return "openai_chat_completions"
	}
}

func providerAPIURL(provider *ProviderSpec) string {
	if provider == nil {
		return ""
	}
	if baseURL, ok := provider.Options["baseURL"].(string); ok {
		return baseURL
	}
	if baseURL, ok := provider.Options["baseUrl"].(string); ok {
		return baseURL
	}
	return ""
}

func redactSecret(value string) string {
	if value == "" {
		return ""
	}
	if strings.HasPrefix(value, "$") {
		return value
	}
	return "********"
}

func cloneMap(in map[string]interface{}) map[string]interface{} {
	if len(in) == 0 {
		return map[string]interface{}{}
	}
	out := make(map[string]interface{}, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneVariantMap(in map[string]map[string]interface{}) map[string]map[string]interface{} {
	if len(in) == 0 {
		return map[string]map[string]interface{}{}
	}
	out := make(map[string]map[string]interface{}, len(in))
	for k, v := range in {
		out[k] = cloneMap(v)
	}
	return out
}
