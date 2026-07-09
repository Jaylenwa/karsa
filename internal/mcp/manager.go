package mcp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/jaylen/karsa/internal/tools"
)

var ErrToolNotFound = errors.New("MCP tool not found")

type Manager struct {
	mu                   sync.RWMutex
	dataDir              string
	globalPath           string
	runtimes             map[sessionKey]*SessionRuntime
	tokens               *tokenStore
	eventMu              sync.RWMutex
	eventEmitter         func(string, interface{})
	browserOpener        func(context.Context, string)
	pendingElicitationMu sync.Mutex
	pendingElicitations  map[string]*pendingElicitation
}

func NewManager(dataDir string) *Manager {
	globalPath := filepath.Join(dataDir, "mcp.json")
	m := &Manager{
		dataDir:             dataDir,
		globalPath:          globalPath,
		runtimes:            map[sessionKey]*SessionRuntime{},
		tokens:              newTokenStore(dataDir),
		pendingElicitations: map[string]*pendingElicitation{},
	}
	_ = m.tokens.load()
	return m
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rt := range m.runtimes {
		rt.Close()
	}
	m.runtimes = map[sessionKey]*SessionRuntime{}
	m.cancelPendingElicitations()
}

func (m *Manager) SetEventEmitter(fn func(string, interface{})) {
	m.eventMu.Lock()
	defer m.eventMu.Unlock()
	m.eventEmitter = fn
}

func (m *Manager) SetBrowserOpener(fn func(context.Context, string)) {
	m.eventMu.Lock()
	defer m.eventMu.Unlock()
	m.browserOpener = fn
}

func (m *Manager) emit(event string, payload interface{}) {
	m.eventMu.RLock()
	fn := m.eventEmitter
	m.eventMu.RUnlock()
	if fn == nil {
		return
	}
	go fn(event, payload)
}

func (m *Manager) openBrowser(ctx context.Context, rawURL string) bool {
	m.eventMu.RLock()
	fn := m.browserOpener
	m.eventMu.RUnlock()
	if fn == nil || strings.TrimSpace(rawURL) == "" {
		return false
	}
	fn(ctx, rawURL)
	return true
}

func (m *Manager) ListServers(ctx context.Context, scope Scope) ([]ServerStatus, error) {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return nil, err
	}
	return rt.statuses(), nil
}

func (m *Manager) UpsertServer(_ context.Context, cfg ServerConfig) error {
	if cfg.Name == "" {
		return fmt.Errorf("server name is required")
	}
	current, _, err := LoadConfig(m.globalPath, "")
	if err != nil {
		return err
	}
	if current.Servers == nil {
		current.Servers = map[string]ServerConfig{}
	}
	existing := current.Servers[cfg.Name]
	current.Servers[cfg.Name] = preserveEmptySecrets(normalizeServerConfig(cfg.Name, cfg), existing)
	return saveGlobalConfig(m.globalPath, current)
}

func (m *Manager) DeleteServer(_ context.Context, name string) error {
	if name == "" {
		return fmt.Errorf("server name is required")
	}
	current, _, err := LoadConfig(m.globalPath, "")
	if err != nil {
		return err
	}
	delete(current.Servers, name)
	if err := saveGlobalConfig(m.globalPath, current); err != nil {
		return err
	}
	m.mu.Lock()
	for _, rt := range m.runtimes {
		if ss := rt.servers[name]; ss != nil {
			ss.Close()
		}
	}
	m.mu.Unlock()
	return nil
}

func (m *Manager) GetServerConfig(_ context.Context, scope Scope, name string) (ServerConfig, error) {
	cfg, _, err := m.serverConfig(scope, name)
	if err != nil {
		return ServerConfig{}, err
	}
	cfg = redactServerConfigForUI(cfg)
	return cfg, nil
}

func saveGlobalConfig(path string, cfg Config) error {
	data := configFile{}
	data.MCP.Servers = cfg.Servers
	return writeJSON0600(path, data)
}

func writeJSON0600(path string, value interface{}) error {
	if err := ensureParent(path); err != nil {
		return err
	}
	data, err := marshalIndented(value)
	if err != nil {
		return err
	}
	return writeFile0600(path, data)
}

func (m *Manager) Connect(ctx context.Context, scope Scope, server string) error {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return err
	}
	return rt.connect(ctx, server)
}

func (m *Manager) ConnectEnabled(ctx context.Context, scope Scope) error {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return err
	}
	return rt.connectEnabled(ctx)
}

func (m *Manager) Disconnect(scope Scope, server string) error {
	rt, err := m.runtime(context.Background(), scope)
	if err != nil {
		return err
	}
	return rt.disconnect(server)
}

func (m *Manager) Restart(ctx context.Context, scope Scope, server string) error {
	if err := m.Disconnect(scope, server); err != nil {
		return err
	}
	return m.Connect(ctx, scope, server)
}

func (m *Manager) ListTools(ctx context.Context, dynamicScope tools.DynamicScope) ([]tools.Tool, error) {
	scope := Scope{ChatID: dynamicScope.ChatID, WorkingDir: dynamicScope.WorkingDir, DataDir: dynamicScope.DataDir}
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return nil, err
	}
	exposed := stringSet(dynamicScope.ExposedTools)
	infos, err := rt.listTools(ctx, scope, false, exposed)
	if err != nil {
		return nil, err
	}
	out := make([]tools.Tool, 0, len(infos))
	for _, info := range infos {
		entry, err := rt.tool(ctx, scope, info.Name)
		if err != nil {
			continue
		}
		out = append(out, &Tool{manager: m, runtime: rt, scope: scope, entry: entry})
	}
	return out, nil
}

func (m *Manager) GetTool(ctx context.Context, dynamicScope tools.DynamicScope, name string) (tools.Tool, error) {
	scope := Scope{ChatID: dynamicScope.ChatID, WorkingDir: dynamicScope.WorkingDir, DataDir: dynamicScope.DataDir}
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return nil, err
	}
	entry, err := rt.tool(ctx, scope, name)
	if err != nil {
		return nil, err
	}
	exposed := stringSet(dynamicScope.ExposedTools)
	if entry.Info.Exposure == ExposureDisabled || (entry.Info.Exposure == ExposureDeferred && !exposed[name]) {
		return nil, fmt.Errorf("%w: %s is deferred; use ToolSearch first", ErrToolNotFound, name)
	}
	return &Tool{manager: m, runtime: rt, scope: scope, entry: entry}, nil
}

func (m *Manager) ListToolInfos(ctx context.Context, scope Scope, includeDeferred bool, exposedTools []string) ([]ToolInfo, error) {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return nil, err
	}
	return rt.listTools(ctx, scope, includeDeferred, stringSet(exposedTools))
}

func (m *Manager) ListServerToolInfos(ctx context.Context, scope Scope, server string, includeDeferred bool, exposedTools []string) ([]ToolInfo, error) {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return nil, err
	}
	return rt.listServerTools(ctx, server, includeDeferred, stringSet(exposedTools))
}

func (m *Manager) SearchTools(ctx context.Context, scope Scope, query string, maxResults int) (SearchResult, error) {
	if maxResults <= 0 {
		maxResults = 8
	}
	tools, err := m.ListToolInfos(ctx, scope, true, nil)
	if err != nil {
		return SearchResult{}, err
	}
	selected := rankTools(tools, query, maxResults)
	return SearchResult{
		Tools:   selected,
		Message: fmt.Sprintf("Found %d MCP tool(s) matching %q", len(selected), query),
	}, nil
}

func (m *Manager) ListResources(ctx context.Context, scope Scope) ([]ResourceInfo, error) {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return nil, err
	}
	return rt.listResources(ctx)
}

func (m *Manager) ListServerResources(ctx context.Context, scope Scope, server string) ([]ResourceInfo, error) {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return nil, err
	}
	return rt.listServerResources(ctx, server)
}

func (m *Manager) ReadResource(ctx context.Context, scope Scope, server, uri string) (ReadResourceResult, error) {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return ReadResourceResult{}, err
	}
	return rt.readResource(ctx, scope, server, uri)
}

func (m *Manager) ListPrompts(ctx context.Context, scope Scope) ([]PromptInfo, error) {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return nil, err
	}
	return rt.listPrompts(ctx)
}

func (m *Manager) ListServerPrompts(ctx context.Context, scope Scope, server string) ([]PromptInfo, error) {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return nil, err
	}
	return rt.listServerPrompts(ctx, server)
}

func (m *Manager) RenderPrompt(ctx context.Context, scope Scope, server, name string, args map[string]string) (RenderPromptResult, error) {
	rt, err := m.runtime(ctx, scope)
	if err != nil {
		return RenderPromptResult{}, err
	}
	return rt.renderPrompt(ctx, server, name, args)
}

func (m *Manager) serverConfig(scope Scope, server string) (ServerConfig, string, error) {
	cfg, fp, err := LoadConfig(m.globalPath, workspaceRoot(scope.WorkingDir))
	if err != nil {
		return ServerConfig{}, fp, err
	}
	serverCfg, ok := cfg.Servers[server]
	if !ok {
		return ServerConfig{}, fp, fmt.Errorf("MCP server %s not found", server)
	}
	return serverCfg, fp, nil
}

func (m *Manager) runtime(ctx context.Context, scope Scope) (*SessionRuntime, error) {
	workspace := workspaceRoot(scope.WorkingDir)
	cfg, fp, err := LoadConfig(m.globalPath, workspace)
	if err != nil {
		return nil, err
	}
	key := sessionKey{ChatID: scope.ChatID, Workspace: workspace, Fingerprint: fp}
	m.mu.Lock()
	defer m.mu.Unlock()
	if rt := m.runtimes[key]; rt != nil {
		return rt, nil
	}
	for oldKey, rt := range m.runtimes {
		if oldKey.ChatID == key.ChatID && oldKey.Workspace == key.Workspace && oldKey.Fingerprint != key.Fingerprint {
			rt.Close()
			delete(m.runtimes, oldKey)
		}
	}
	rt := newSessionRuntime(m, key, cfg)
	m.runtimes[key] = rt
	_ = ctx
	return rt, nil
}

func workspaceRoot(workingDir string) string {
	if workingDir == "" {
		return ""
	}
	abs, err := filepath.Abs(workingDir)
	if err != nil {
		return workingDir
	}
	return abs
}

func stringSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		if value != "" {
			out[value] = true
		}
	}
	return out
}

func rankTools(values []ToolInfo, query string, maxResults int) []ToolInfo {
	query = strings.TrimSpace(query)
	if strings.HasPrefix(query, "select:") {
		want := stringSet(splitCSV(strings.TrimPrefix(query, "select:")))
		var out []ToolInfo
		for _, value := range values {
			if want[value.Name] || want[value.OriginalName] {
				out = append(out, value)
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return limitTools(out, maxResults)
	}
	terms := strings.Fields(strings.ToLower(strings.TrimPrefix(query, "+")))
	type scored struct {
		tool  ToolInfo
		score int
	}
	scoredTools := make([]scored, 0, len(values))
	for _, value := range values {
		haystack := strings.ToLower(value.Name + " " + value.OriginalName + " " + value.Server + " " + value.Description)
		score := 0
		for _, term := range terms {
			if strings.Contains(strings.ToLower(value.Name), term) || strings.Contains(strings.ToLower(value.OriginalName), term) {
				score += 6
			} else if strings.Contains(strings.ToLower(value.Server), term) {
				score += 4
			} else if strings.Contains(haystack, term) {
				score += 2
			}
		}
		if query == "" || score > 0 {
			scoredTools = append(scoredTools, scored{tool: value, score: score})
		}
	}
	sort.SliceStable(scoredTools, func(i, j int) bool {
		if scoredTools[i].score == scoredTools[j].score {
			return scoredTools[i].tool.Name < scoredTools[j].tool.Name
		}
		return scoredTools[i].score > scoredTools[j].score
	})
	out := make([]ToolInfo, 0, len(scoredTools))
	for _, item := range scoredTools {
		out = append(out, item.tool)
	}
	return limitTools(out, maxResults)
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func limitTools(values []ToolInfo, maxResults int) []ToolInfo {
	if maxResults > 0 && len(values) > maxResults {
		return values[:maxResults]
	}
	return values
}
