package agent

import (
	"sync"

	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/retry"
)

// modelSwitcher handles model and client switching for the agent
type modelSwitcher struct {
	mu     sync.RWMutex
	client llm.Client
	spec   *llm.ModelSpec
	config *EngineConfig

	streamRetryer *retry.StreamRetryer
	compactSvc    *compact.LLMCompactService
}

// newModelSwitcher creates a new ModelSwitcher
func newModelSwitcher(client llm.Client, spec *llm.ModelSpec, config *EngineConfig) *modelSwitcher {
	ms := &modelSwitcher{
		client: client,
		spec:   spec,
		config: config,
	}

	if client != nil {
		ms.streamRetryer = retry.NewStreamRetryer(client, retry.DefaultStreamRetryOptions())
	}

	if config.CompactConfig != nil && config.CompactConfig.Enabled && client != nil {
		if spec != nil {
			ms.compactSvc = compact.NewLLMCompactService(client, spec.Name)
		}
	}

	return ms
}

// SwitchModel changes the active model
func (ms *modelSwitcher) SwitchModel(modelID string, spec *llm.ModelSpec) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.config.Model = modelID
	if spec != nil {
		ms.spec = spec
	}
}

// SwitchClient replaces the LLM client and rebuilds dependent services
func (ms *modelSwitcher) SwitchClient(client llm.Client, spec *llm.ModelSpec) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.client = client
	ms.config.Model = spec.Name
	ms.spec = spec

	// Rebuild stream retryer for the new client
	ms.streamRetryer = retry.NewStreamRetryer(client, retry.DefaultStreamRetryOptions())

	// Rebuild compact service if enabled
	if ms.config.CompactConfig != nil && ms.config.CompactConfig.Enabled {
		ms.compactSvc = compact.NewLLMCompactService(client, spec.Name)
	}
}

// GetModel returns the current model name
func (ms *modelSwitcher) GetModel() string {
	ms.mu.RLock()
	defer ms.mu.RUnlock()
	return ms.config.Model
}

// GetModelSpec returns the current model spec
func (ms *modelSwitcher) GetModelSpec() *llm.ModelSpec {
	ms.mu.RLock()
	defer ms.mu.RUnlock()
	return ms.spec
}

// GetClient returns the current LLM client
func (ms *modelSwitcher) GetClient() llm.Client {
	ms.mu.RLock()
	defer ms.mu.RUnlock()
	return ms.client
}

// GetStreamRetryer returns the current stream retryer
func (ms *modelSwitcher) GetStreamRetryer() *retry.StreamRetryer {
	ms.mu.RLock()
	defer ms.mu.RUnlock()
	return ms.streamRetryer
}

// GetCompactService returns the compact service (nil if disabled)
func (ms *modelSwitcher) GetCompactService() *compact.LLMCompactService {
	ms.mu.RLock()
	defer ms.mu.RUnlock()
	return ms.compactSvc
}

// GetConfig returns a copy of the current config
func (ms *modelSwitcher) GetConfig() *EngineConfig {
	ms.mu.RLock()
	defer ms.mu.RUnlock()
	return ms.config
}
