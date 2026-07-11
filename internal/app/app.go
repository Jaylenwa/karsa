package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/agent/subagent"
	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/audit"
	"github.com/jaylen/karsa/internal/automation"
	"github.com/jaylen/karsa/internal/channels"
	"github.com/jaylen/karsa/internal/commands"
	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/filewatch"
	"github.com/jaylen/karsa/internal/im"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/logger"
	karsamcp "github.com/jaylen/karsa/internal/mcp"
	"github.com/jaylen/karsa/internal/secret"
	"github.com/jaylen/karsa/internal/skills"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/state/sessions"
	"github.com/jaylen/karsa/internal/terminal"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/tools/builtins"
	"github.com/jaylen/karsa/internal/types"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// version is overridden from the release tag by the packaging scripts.
var version = "0.0.1"

func sidecarRuntimeDir() string {
	candidates := make([]string, 0, 4)
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "sidecar", "llm-runtime"))
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "sidecar", "llm-runtime"),
			filepath.Join(exeDir, "..", "Resources", "sidecar", "llm-runtime"),
		)
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(filepath.Join(candidate, "src", "server.mjs")); err == nil {
			return filepath.Clean(candidate)
		}
	}
	if len(candidates) > 0 {
		return filepath.Clean(candidates[0])
	}
	return filepath.Join(".", "sidecar", "llm-runtime")
}

func refreshCatalogFromSidecar(ctx context.Context, catalog *llm.ModelCatalog, force bool) error {
	if catalog == nil || catalog.Sidecar() == nil {
		return fmt.Errorf("catalog sidecar is not configured")
	}
	var data []byte
	var err error
	if force {
		data, err = catalog.Sidecar().RefreshCatalog(ctx)
	} else if cachePath := catalog.CachePath(); cachePath != "" {
		data, err = os.ReadFile(cachePath)
		if err != nil {
			data, err = catalog.Sidecar().RefreshCatalog(ctx)
		}
	} else {
		data, err = catalog.Sidecar().RefreshCatalog(ctx)
	}
	if err != nil {
		return err
	}
	providers, err := llm.ParseModelsDevCatalog(data)
	if err != nil {
		return err
	}
	catalog.ReplaceProviders(providers)
	clearUnconfiguredActiveModelRef(catalog)
	return catalog.SaveCatalogToFile()
}

func chooseDefaultModelRef(catalog *llm.ModelCatalog) llm.ModelRef {
	if catalog == nil {
		return llm.ModelRef{}
	}
	providers := catalog.ListProviders()
	preferred := []string{
		"openai/gpt-5",
		"openai/gpt-4.1",
	}
	for _, ref := range preferred {
		parsed, err := llm.ParseModelRef(ref)
		if err != nil {
			continue
		}
		if configuredModelRefExists(providers, parsed) {
			return parsed
		}
	}
	for _, provider := range providers {
		models := make([]*llm.ProviderModel, 0, len(provider.Models))
		for _, model := range provider.Models {
			if model != nil && isModelUsable(provider, model) {
				models = append(models, model)
			}
		}
		sort.Slice(models, func(i, j int) bool {
			left := strings.ToLower(models[i].Name)
			right := strings.ToLower(models[j].Name)
			if left == right {
				return strings.ToLower(models[i].ID) < strings.ToLower(models[j].ID)
			}
			return left < right
		})
		if len(models) > 0 {
			return llm.ModelRef{ProviderID: provider.ID, ModelID: models[0].ID}
		}
	}
	return llm.ModelRef{}
}

func configuredDefaultModelRef(catalog *llm.ModelCatalog) llm.ModelRef {
	if catalog == nil {
		return llm.ModelRef{}
	}
	if ref := catalog.GetActiveModelRef(); isConfiguredModelRef(catalog, ref) {
		return ref
	}
	return chooseDefaultModelRef(catalog)
}

func clearUnconfiguredActiveModelRef(catalog *llm.ModelCatalog) {
	if catalog == nil {
		return
	}
	ref := catalog.GetActiveModelRef()
	if ref.IsZero() || isConfiguredModelRef(catalog, ref) {
		return
	}
	catalog.SetActiveModelRef(llm.ModelRef{})
}

func configuredModelRefFromString(catalog *llm.ModelCatalog, modelName string) (llm.ModelRef, bool) {
	if catalog == nil || strings.TrimSpace(modelName) == "" {
		return llm.ModelRef{}, false
	}
	spec, err := catalog.ResolveModel(modelName)
	if err != nil || spec == nil {
		return llm.ModelRef{}, false
	}
	ref := spec.Ref()
	if !isConfiguredModelRef(catalog, ref) {
		return llm.ModelRef{}, false
	}
	return ref, true
}

func resolveRequestedModelRef(catalog *llm.ModelCatalog, modelName string, isNewChat bool) (string, bool) {
	modelName = strings.TrimSpace(modelName)
	if modelName != "" {
		ref, ok := configuredModelRefFromString(catalog, modelName)
		if !ok {
			return "", false
		}
		return ref.String(), true
	}
	if isNewChat {
		if ref := configuredDefaultModelRef(catalog); !ref.IsZero() {
			return ref.String(), true
		}
	}
	return "", true
}

func normalizeRequestedPermissionProfile(profile string) (string, bool) {
	switch strings.TrimSpace(profile) {
	case "":
		return "", true
	case string(types.PermissionProfileDefault):
		return string(types.PermissionProfileDefault), true
	case string(types.PermissionProfileAutoReview):
		return string(types.PermissionProfileAutoReview), true
	case string(types.PermissionProfileFullAccess):
		return string(types.PermissionProfileFullAccess), true
	default:
		return "", false
	}
}

func persistSessionRequestOverrides(store state.StateStore, chatID, modelName, permissionProfile string) error {
	if modelName == "" && permissionProfile == "" {
		return nil
	}
	ss, ok := store.(*state.SessionStore)
	if !ok {
		return nil
	}
	rules := ss.GetSessionRules(chatID)
	if rules == nil {
		rules = &sessions.SessionRules{ChatID: chatID}
	}
	if modelName != "" {
		rules.ModelName = modelName
	}
	if permissionProfile != "" {
		rules.PermissionProfile = permissionProfile
	}
	return ss.SaveSessionRules(chatID, rules)
}

func newSessionRules(chatID, sessionType, projectPath, sandboxPath, modelName, permissionProfile string) *sessions.SessionRules {
	return &sessions.SessionRules{
		ChatID:            chatID,
		PermissionProfile: permissionProfile,
		ModelName:         modelName,
		SessionType:       sessionType,
		ProjectPath:       projectPath,
		SandboxPath:       sandboxPath,
	}
}

func isConfiguredModelRef(catalog *llm.ModelCatalog, ref llm.ModelRef) bool {
	if catalog == nil || ref.IsZero() {
		return false
	}
	return configuredModelRefExists(catalog.ListProviders(), ref)
}

func configuredModelRefExists(providers []llm.ProviderSpec, ref llm.ModelRef) bool {
	if ref.IsZero() {
		return false
	}
	for _, provider := range providers {
		if provider.ID != ref.ProviderID {
			continue
		}
		if model := provider.Models[ref.ModelID]; model != nil && isModelUsable(provider, model) {
			return true
		}
	}
	return false
}

func isModelUsable(provider llm.ProviderSpec, model *llm.ProviderModel) bool {
	if model == nil {
		return false
	}
	return isProviderUsableStatus(llm.ModelAuthStatus(&provider, model))
}

func isProviderUsableStatus(authStatus string) bool {
	return authStatus == "configured" || authStatus == "env"
}

// App is the Wails application struct that holds all dependencies
// and exposes methods bound to the frontend.
type App struct {
	ctx            context.Context
	engineMu       sync.Mutex
	engine         *agent.Engine
	engineOnce     sync.Once
	engineErr      error
	registry       tools.Registry
	store          state.StateStore
	cmdHandler     *commands.Handler
	catalog        *llm.ModelCatalog
	configMgr      *config.Manager
	automationSvc  *automation.Service
	automationErr  string
	channelMgr     *channels.ChannelManager
	imStore        *im.Store
	imSecret       *secret.Box
	imStatusMu     sync.Mutex
	imStatus       map[string]imChannelStatus // channelID -> latest connection status
	mcpManager     *karsamcp.Manager
	version        string
	dataDir        string
	workingDir     string
	terminal       *terminal.Terminal
	fileWatcher    *filewatch.TreeWatcher
	previewWatcher *filewatch.PreviewWatcher

	// memExtractInflight tracks chats with an in-progress background memory
	// extraction pass, so we never run two at once for the same chat.
	memExtractInflight sync.Map
}

// NewApp creates a new App instance with all dependencies initialized.
func NewApp() *App {
	catalog := llm.NewModelCatalog()
	modelsPath := filepath.Join(config.GetConfigDir(), "models.json")
	modelsCachePath := filepath.Join(config.GetDataDir(), "cache", "models.dev.json")
	dataDir := config.GetDataDir()
	catalog.SetConfigPath(modelsPath)
	catalog.SetCachePath(modelsCachePath)
	catalog.SetSidecar(llm.NewSidecarManager(llm.SidecarConfig{
		RuntimeDir:       sidecarRuntimeDir(),
		ConfigPath:       modelsPath,
		CatalogCachePath: modelsCachePath,
		ProviderCacheDir: filepath.Join(dataDir, "providers"),
		PIDFile:          filepath.Join(dataDir, "providers", "llm-sidecar.pid.json"),
		TraceDir:         logger.LLMTraceDir(dataDir),
	}))

	if _, err := os.Stat(modelsPath); err == nil {
		if err := llm.LoadCatalogFromFile(modelsPath, catalog); err != nil {
			slog.Warn("failed to load models config", "path", modelsPath, "err", err)
		}
	}
	if err := refreshCatalogFromSidecar(context.Background(), catalog, false); err != nil {
		slog.Warn("failed to initialize provider catalog", "err", err)
	}

	registry := tools.NewRegistry()

	if err := audit.Init(dataDir); err != nil {
		slog.Warn("failed to initialize audit logger", "err", err)
	}

	sessionStore, err := state.NewSessionStore(dataDir)
	if err != nil {
		slog.Error("failed to create session store", "err", err)
	}
	store := state.StateStore(sessionStore)

	mcpManager := karsamcp.NewManager(dataDir)

	configMgr, err := config.NewManager(config.GetConfigDir())
	if err != nil {
		slog.Warn("failed to init config manager", "err", err)
	}

	var appRef *App
	// Config is registered before App is fully constructed, so the callback
	// resolves the App lazily once appRef is assigned below.
	configApply := func(key string, value interface{}) {
		if appRef != nil {
			appRef.applyConfigSideEffects(key, value)
		}
	}

	automationSvc, err := automation.NewService(config.GetConfigDir(), automation.WithOnChange(func() {
		if appRef != nil {
			appRef.emitAutomationChange()
		}
	}))
	automationErr := ""
	if err != nil {
		automationErr = err.Error()
		slog.Warn("failed to initialize automation service", "err", err)
	}

	if err := builtins.RegisterDefaultTools(context.Background(), registry, catalog, store, dataDir, agent.GlobalApprovalManager, mcpManager, configMgr, configApply, automationSvc); err != nil {
		slog.Error("failed to register tools", "err", err)
	}

	cmdHandler := commands.NewHandler()

	a := &App{
		registry:      registry,
		store:         store,
		cmdHandler:    cmdHandler,
		catalog:       catalog,
		configMgr:     configMgr,
		automationSvc: automationSvc,
		automationErr: automationErr,
		mcpManager:    mcpManager,
		version:       version,
		dataDir:       dataDir,
	}
	appRef = a
	a.terminal = terminal.New(a.emitEvent)
	a.fileWatcher = filewatch.NewTreeWatcher(a.emitEvent)
	a.previewWatcher = filewatch.NewPreviewWatcher(a.emitEvent)
	if automationSvc != nil {
		automationSvc.SetRunner(a)
	}

	// IM channel manager: platform-independent core wired to the agent runner.
	// Concrete transports (e.g. feishu) register with it once available.
	a.imStore = im.New(dataDir)
	if err := a.imStore.Load(); err != nil {
		// Fail closed: the store starts empty (deny-all). Surface but proceed.
		slog.Error("failed to load IM security state; allowlist is empty (deny-all)", "err", err)
	}
	a.imSecret = secret.New(filepath.Join(dataDir, ".im-key"))
	a.imStatus = map[string]imChannelStatus{}
	a.channelMgr = channels.NewChannelManager()
	a.channelMgr.SetRunner(a)
	a.channelMgr.SetStore(newIMStoreAdapter(a.imStore, a.emitIMReadiness))
	a.channelMgr.SetStatusReporter(a.recordIMStatus)
	a.channelMgr.SetQueueReporter(a.reportIMQueueEvent)
	a.channelMgr.SetOutboundResolver(a)
	// Remote IM runs must be unattended: they cannot wait for desktop approval
	// prompts, so default them to model auto-review rather than manual approval.
	a.channelMgr.SetDefaultPermissionProfile(string(types.PermissionProfileAutoReview))

	if err := skills.EnsureSkillsLoaded("", nil); err != nil {
		slog.Warn("failed to load skills", "err", err)
	}
	if a.configMgr != nil {
		skills.GetGlobalRegistry().SetDisabledSkills(a.configMgr.GetStringSlice("disabled_skills"))
	}

	if err := subagent.EnsureAgentsLoaded(""); err != nil {
		slog.Warn("failed to load agent definitions", "err", err)
	}

	cmdHandler.SetCatalog(catalog)
	cmdHandler.SetModelSwitcher(
		func(modelID string, spec *llm.ModelSpec) {
			if a.engine != nil {
				newClient, _, err := llm.NewClientFromCatalog(a.catalog, modelID)
				if err == nil {
					a.engine.SwitchClient(newClient, spec)
				} else {
					a.engine.SwitchModel(modelID, spec)
				}
			}
			if ref, err := llm.ParseModelRef(modelID); err == nil {
				a.catalog.SetActiveModelRef(ref)
			}
			a.catalog.SaveCatalogToFile()
		},
		func() string {
			if a.engine != nil {
				return a.engine.GetModel()
			}
			return ""
		},
	)

	return a
}

// emitEvent forwards an event to the frontend once the Wails context is ready.
// It is injected into the terminal and file watchers so they need no
// back-reference to App.
func (a *App) emitEvent(event string, payload interface{}) {
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, event, payload)
	}
}

// Startup is called by Wails when the application starts.
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	if a.mcpManager != nil {
		a.mcpManager.SetEventEmitter(func(event string, payload interface{}) {
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, event, payload)
			}
		})
		a.mcpManager.SetBrowserOpener(func(ctx context.Context, rawURL string) {
			if a.ctx != nil {
				wailsRuntime.BrowserOpenURL(a.ctx, rawURL)
			}
		})
		go func() {
			if err := a.mcpManager.ConnectEnabled(ctx, a.mcpScope("", "")); err != nil {
				slog.Warn("failed to auto-connect MCP servers", "err", err)
			}
		}()
	}
	subagent.InteractiveStreamHook = func(rootChatID, agentID string, output *agent.StreamOutput) {
		if a.ctx == nil {
			return
		}
		event := a.streamOutputToEvent(output)
		event.ChatID = rootChatID
		event.AgentID = agentID
		if runID, ok := agent.GlobalRunRegistry.LatestRunForChat(rootChatID); ok {
			event.RunID = runID
		}
		wailsRuntime.EventsEmit(a.ctx, "stream:"+rootChatID, event)
	}
	subagent.TranscriptUpdateHook = func(rootChatID, agentID string) {
		if a.ctx == nil || rootChatID == "" || agentID == "" {
			return
		}
		event := api.StreamEvent{
			Type:    api.StreamEventSubAgentTranscript,
			ChatID:  rootChatID,
			AgentID: agentID,
		}
		if runID, ok := agent.GlobalRunRegistry.LatestRunForChat(rootChatID); ok {
			event.RunID = runID
		}
		wailsRuntime.EventsEmit(a.ctx, "stream:"+rootChatID, event)
	}
	a.AlignTrafficLights()
	if a.automationSvc != nil {
		a.automationSvc.Start()
	}
	if a.channelMgr != nil {
		if err := a.channelMgr.BuildFromConfig(a.imChannelConfigs()); err != nil {
			slog.Warn("failed to build IM channels", "err", err)
		}
		if err := a.channelMgr.Start(ctx); err != nil {
			slog.Warn("failed to start IM channels", "err", err)
		}
	}
}

// Shutdown is called by Wails when the application is closing.
func (a *App) Shutdown(ctx context.Context) {
	if a.automationSvc != nil {
		a.automationSvc.Stop()
	}
	if a.channelMgr != nil {
		if err := a.channelMgr.Stop(ctx); err != nil {
			slog.Warn("failed to stop IM channels", "err", err)
		}
	}
	a.terminal.StopAll()
	if a.catalog != nil && a.catalog.Sidecar() != nil {
		a.catalog.Sidecar().Shutdown()
	}
	if a.fileWatcher != nil {
		a.fileWatcher.Close()
	}
	if a.previewWatcher != nil {
		a.previewWatcher.Close()
	}
	if a.mcpManager != nil {
		a.mcpManager.Close()
	}
	if store, ok := a.store.(*state.SessionStore); ok {
		store.Close()
	}
}

// getEngine lazily initializes and returns the agent engine.
func (a *App) getEngine() (*agent.Engine, error) {
	a.engineMu.Lock()
	defer a.engineMu.Unlock()
	a.engineOnce.Do(func() {
		modelRef := a.resolveModelRef()
		if modelRef == "" {
			a.engineErr = fmt.Errorf("no model configured - set a model via settings or models.json")
			return
		}

		llmClient, modelSpec, err := llm.NewClientFromCatalog(a.catalog, modelRef)
		if err != nil {
			a.engineErr = fmt.Errorf("failed to create LLM client: %w", err)
			return
		}

		engineConfig := agent.DefaultEngineConfig()
		engineConfig.Model = modelSpec.Name
		engineConfig.DynamicTools = a.mcpManager
		if a.configMgr != nil {
			settings := a.configMgr.Get()
			engineConfig.OutputTokenPolicy = outputTokenPolicyFromSettings(settings.OutputTokens)
			engineConfig.PermissionProfile = settings.PermissionProfile
		}
		compactConfig := defaultCompactConfigForModel(modelSpec)
		if modelSpec.ContextWindow > 0 {
			engineConfig.MaxContextTokens = modelSpec.ContextWindow
		}
		engineConfig.CompactConfig = compactConfig
		permCtx := &types.ToolPermissionContext{
			Profile: types.PermissionProfileDefault,
		}
		if a.configMgr != nil {
			if profile := a.configMgr.GetString("permissionProfile", ""); profile != "" {
				permCtx.Profile = types.PermissionProfile(profile)
			}
		}
		a.engine = agent.NewEngine(engineConfig, llmClient, a.registry, a.store, permCtx)
		a.engine.SetModelSpec(modelSpec)
	})

	return a.engine, a.engineErr
}

func defaultCompactConfigForModel(_ *llm.ModelSpec) *agent.CompactConfig {
	return &agent.CompactConfig{
		Enabled:             true,
		Auto:                true,
		TriggerRatio:        compact.DefaultTriggerRatio,
		TargetRatio:         compact.DefaultTargetRatio,
		PreserveRecentTurns: compact.DefaultPreserveTurns,
	}
}

func (a *App) resetEngine() {
	a.engineMu.Lock()
	a.engine = nil
	a.engineErr = nil
	a.engineOnce = sync.Once{}
	a.engineMu.Unlock()
	if a.catalog != nil && a.catalog.Sidecar() != nil {
		a.catalog.Sidecar().Shutdown()
	}
}

func (a *App) switchEngineModel(ref llm.ModelRef, spec *llm.ModelSpec) {
	a.engineMu.Lock()
	defer a.engineMu.Unlock()
	if a.engine == nil {
		a.engineErr = nil
		a.engineOnce = sync.Once{}
		return
	}
	newClient, _, err := llm.NewClientFromCatalog(a.catalog, ref.String())
	if err == nil {
		a.engine.SwitchClient(newClient, spec)
	}
}

func (a *App) resolveModelRef() string {
	if a.catalog != nil {
		if ref := configuredDefaultModelRef(a.catalog); !ref.IsZero() {
			return ref.String()
		}
	}
	return ""
}

// Health returns the application health status.
func (a *App) Health() api.HealthResponse {
	return api.HealthResponse{Status: "ok", Version: a.version}
}

// GetConfig returns the current configuration.
func (a *App) GetConfig() map[string]interface{} {
	engine, _ := a.getEngine()
	model := ""
	if engine != nil {
		model = engine.GetModel()
	}
	if spec, err := a.catalog.ResolveModel(model); err == nil {
		model = spec.Name
	}
	settings := a.configMgr.Get()
	permProfile := string(settings.PermissionProfile)
	return map[string]interface{}{
		"version":                           a.version,
		"model":                             model,
		"language":                          settings.Language,
		"permissionProfile":                 permProfile,
		"output_token_mode":                 settings.OutputTokens.Mode,
		"output_token_fixed_budget":         settings.OutputTokens.FixedBudget,
		"output_token_user_cap":             settings.OutputTokens.UserCap,
		"memory_auto_extract":               settings.Memory.AutoExtract,
		"image_summary_auto_generate":       settings.ImageSummary.AutoGenerate,
		"workspace_journal_ignore_patterns": settings.WorkspaceJournal.IgnorePatterns,
	}
}

// SetSetting persists a single setting (e.g. language, theme) to config.json.
func (a *App) SetSetting(key string, value string) map[string]interface{} {
	if err := a.configMgr.Set(key, value); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	a.applyConfigSideEffects(key, value)
	return map[string]interface{}{"success": true}
}

func (a *App) applyConfigSideEffects(key string, value interface{}) {
	// Propagate permission profile changes to the engine
	if key == "permissionProfile" && a.engine != nil {
		a.engine.UpdateBasePermCtx(func(base *types.ToolPermissionContext) {
			profile, _ := normalizeRequestedPermissionProfile(fmt.Sprint(value))
			base.Profile = types.PermissionProfile(profile)
		})
	}
	if strings.HasPrefix(key, "output_token_") {
		a.resetEngine()
	}
}

func outputTokenPolicyFromSettings(settings types.OutputTokenSettings) agent.OutputTokenPolicy {
	mode := agent.OutputTokenPolicyMode(settings.Mode)
	if mode == "" {
		mode = agent.OutputTokenPolicyAuto
	}
	return agent.OutputTokenPolicy{
		Mode:        mode,
		FixedBudget: settings.FixedBudget,
		UserCap:     settings.UserCap,
	}
}
