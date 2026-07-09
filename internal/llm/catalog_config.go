package llm

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func LoadCatalogFromFile(path string, catalog *ModelCatalog) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read catalog file: %w", err)
	}

	var cfg ModelsFileConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("parse catalog file: %w", err)
	}

	catalog.mu.Lock()
	catalog.configPath = path
	if !cfg.Model.IsZero() {
		catalog.activeModel = cfg.Model
	}
	if catalog.providers == nil {
		catalog.providers = map[string]*ProviderSpec{}
	}
	if catalog.custom == nil {
		catalog.custom = map[string]*ProviderSpec{}
	}
	for id, provider := range cfg.Providers {
		if provider == nil {
			continue
		}
		if provider.ID == "" {
			provider.ID = id
		}
		if provider.Models == nil {
			provider.Models = map[string]*ProviderModel{}
		}
		normalizeProvider(provider)
		provider.AuthStatus = providerAuthStatus(provider)
		catalog.providers[provider.ID] = provider
	}
	for id, provider := range cfg.Custom {
		if provider == nil {
			continue
		}
		if provider.ID == "" {
			provider.ID = id
		}
		normalizeProvider(provider)
		catalog.custom[provider.ID] = provider
	}
	catalog.applyCustomLocked()
	catalog.mu.Unlock()
	return nil
}

func ParseModelsDevCatalog(data []byte) (map[string]*ProviderSpec, error) {
	var raw map[string]modelsDevProvider
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse models.dev catalog: %w", err)
	}
	result := make(map[string]*ProviderSpec, len(raw))
	for id, provider := range raw {
		if provider.ID == "" {
			provider.ID = id
		}
		spec := fromModelsDevProvider(provider)
		result[spec.ID] = spec
	}
	return result, nil
}

type modelsDevProvider struct {
	API    string                    `json:"api"`
	Name   string                    `json:"name"`
	Env    []string                  `json:"env"`
	ID     string                    `json:"id"`
	NPM    string                    `json:"npm"`
	Models map[string]modelsDevModel `json:"models"`
}

type modelsDevModel struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Family       string                  `json:"family"`
	ReleaseDate  string                  `json:"release_date"`
	Attachment   bool                    `json:"attachment"`
	Reasoning    bool                    `json:"reasoning"`
	Temperature  bool                    `json:"temperature"`
	ToolCall     *bool                   `json:"tool_call"`
	Interleaved  any                     `json:"interleaved"`
	Cost         *modelsDevCost          `json:"cost"`
	Limit        modelsDevLimit          `json:"limit"`
	Modalities   *modelsDevModalities    `json:"modalities"`
	Experimental *modelsDevExperimental  `json:"experimental"`
	Status       string                  `json:"status"`
	Provider     *modelsDevModelProvider `json:"provider"`
}

type modelsDevCost struct {
	Input           float64             `json:"input"`
	Output          float64             `json:"output"`
	CacheRead       float64             `json:"cache_read"`
	CacheWrite      float64             `json:"cache_write"`
	ContextOver200K *modelsDevCostPoint `json:"context_over_200k"`
	Tiers           []modelsDevCostTier `json:"tiers"`
}

type modelsDevCostPoint struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read"`
	CacheWrite float64 `json:"cache_write"`
}

type modelsDevCostTier struct {
	Input      float64                `json:"input"`
	Output     float64                `json:"output"`
	CacheRead  float64                `json:"cache_read"`
	CacheWrite float64                `json:"cache_write"`
	Tier       map[string]interface{} `json:"tier"`
}

type modelsDevLimit struct {
	Context int `json:"context"`
	Input   int `json:"input"`
	Output  int `json:"output"`
}

type modelsDevModalities struct {
	Input  []string `json:"input"`
	Output []string `json:"output"`
}

type modelsDevModelProvider struct {
	NPM string `json:"npm"`
	API string `json:"api"`
}

type modelsDevExperimental struct {
	Modes map[string]modelsDevExperimentalMode `json:"modes"`
}

type modelsDevExperimentalMode struct {
	Cost     *modelsDevCost                 `json:"cost"`
	Provider *modelsDevExperimentalProvider `json:"provider"`
}

type modelsDevExperimentalProvider struct {
	Body    map[string]interface{} `json:"body"`
	Headers map[string]string      `json:"headers"`
}

func fromModelsDevProvider(provider modelsDevProvider) *ProviderSpec {
	models := make(map[string]*ProviderModel, len(provider.Models))
	spec := &ProviderSpec{
		ID:         provider.ID,
		Name:       provider.Name,
		Source:     "models.dev",
		Env:        append([]string{}, provider.Env...),
		Options:    map[string]interface{}{},
		Models:     models,
		AuthStatus: "missing",
	}
	for key, model := range provider.Models {
		if model.ID == "" {
			model.ID = key
		}
		models[model.ID] = fromModelsDevModel(provider, model, model.ID, model.Name, nil, nil)
		for mode, opts := range model.ExperimentalModes() {
			id := model.ID + "-" + mode
			name := strings.TrimSpace(model.Name + " " + strings.ToUpper(mode[:1]) + mode[1:])
			options := camelizeMap(opts.ProviderBody())
			headers := opts.ProviderHeaders()
			experimental := fromModelsDevModel(provider, model, id, name, options, headers)
			if opts.Cost != nil {
				experimental.Cost = fromModelsDevCost(opts.Cost)
			}
			models[id] = experimental
		}
	}
	spec.AuthStatus = providerAuthStatus(spec)
	return spec
}

func (m modelsDevModel) ExperimentalModes() map[string]modelsDevExperimentalMode {
	if m.Experimental == nil || len(m.Experimental.Modes) == 0 {
		return nil
	}
	return m.Experimental.Modes
}

func (m modelsDevExperimentalMode) ProviderBody() map[string]interface{} {
	if m.Provider == nil {
		return nil
	}
	return m.Provider.Body
}

func (m modelsDevExperimentalMode) ProviderHeaders() map[string]string {
	if m.Provider == nil {
		return nil
	}
	return m.Provider.Headers
}

func fromModelsDevModel(provider modelsDevProvider, model modelsDevModel, id, name string, options map[string]interface{}, headers map[string]string) *ProviderModel {
	if name == "" {
		name = id
	}
	npm := provider.NPM
	apiURL := provider.API
	if model.Provider != nil {
		if model.Provider.NPM != "" {
			npm = model.Provider.NPM
		}
		if model.Provider.API != "" {
			apiURL = model.Provider.API
		}
	}
	if npm == "" {
		npm = "@ai-sdk/openai-compatible"
	}
	toolCall := true
	if model.ToolCall != nil {
		toolCall = *model.ToolCall
	}
	input := modalitiesFromStrings(nil)
	output := ModelModalities{Text: true}
	if model.Modalities != nil {
		input = modalitiesFromStrings(model.Modalities.Input)
		output = modalitiesFromStrings(model.Modalities.Output)
	}
	return &ProviderModel{
		ID:         id,
		ProviderID: provider.ID,
		Name:       name,
		Family:     model.Family,
		API: ProviderAPIInfo{
			ID:        model.ID,
			URL:       apiURL,
			NPM:       npm,
			AdapterID: providerAPIAdapterID(&ProviderSpec{Options: map[string]interface{}{}}, npm),
		},
		Capabilities: ModelCapabilities{
			Temperature: model.Temperature,
			Reasoning:   model.Reasoning,
			Attachment:  model.Attachment,
			ToolCall:    toolCall,
			Input:       input,
			Output:      output,
			Interleaved: model.Interleaved,
		},
		Limit: ModelLimit{
			Context: model.Limit.Context,
			Input:   model.Limit.Input,
			Output:  model.Limit.Output,
		},
		Cost:        fromModelsDevCost(model.Cost),
		Status:      coalesce(model.Status, "active"),
		Options:     optionsOrEmpty(options),
		Headers:     stringMapOrEmpty(headers),
		ReleaseDate: model.ReleaseDate,
		Variants:    map[string]map[string]interface{}{},
	}
}

func fromModelsDevCost(cost *modelsDevCost) ModelCost {
	if cost == nil {
		return ModelCost{}
	}
	result := ModelCost{
		Input:  cost.Input,
		Output: cost.Output,
		Cache: ModelCostCache{
			Read:  cost.CacheRead,
			Write: cost.CacheWrite,
		},
	}
	if cost.ContextOver200K != nil {
		result.ExperimentalOver200K = &ModelCostPoint{
			Input:  cost.ContextOver200K.Input,
			Output: cost.ContextOver200K.Output,
			Cache: ModelCostCache{
				Read:  cost.ContextOver200K.CacheRead,
				Write: cost.ContextOver200K.CacheWrite,
			},
		}
	}
	return result
}

func modalitiesFromStrings(values []string) ModelModalities {
	m := ModelModalities{}
	if len(values) == 0 {
		m.Text = true
		return m
	}
	for _, value := range values {
		switch value {
		case "text":
			m.Text = true
		case "audio":
			m.Audio = true
		case "image":
			m.Image = true
		case "video":
			m.Video = true
		case "pdf":
			m.PDF = true
		}
	}
	return m
}

func camelizeMap(input map[string]interface{}) map[string]interface{} {
	if len(input) == 0 {
		return map[string]interface{}{}
	}
	out := make(map[string]interface{}, len(input))
	for key, value := range input {
		parts := strings.Split(key, "_")
		if len(parts) == 1 {
			out[key] = value
			continue
		}
		var b strings.Builder
		b.WriteString(parts[0])
		for _, part := range parts[1:] {
			if part == "" {
				continue
			}
			b.WriteString(strings.ToUpper(part[:1]))
			b.WriteString(part[1:])
		}
		out[b.String()] = value
	}
	return out
}

func optionsOrEmpty(input map[string]interface{}) map[string]interface{} {
	if len(input) == 0 {
		return map[string]interface{}{}
	}
	return input
}

func stringMapOrEmpty(input map[string]string) map[string]string {
	if len(input) == 0 {
		return map[string]string{}
	}
	return input
}

func coalesce(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}
