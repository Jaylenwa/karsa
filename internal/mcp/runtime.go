package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/processutil"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type SessionRuntime struct {
	mu          sync.RWMutex
	manager     *Manager
	key         sessionKey
	config      Config
	servers     map[string]*ServerSession
	toolByName  map[string]*toolEntry
	usedNames   map[string]int
	workspace   string
	fingerprint string
}

func newSessionRuntime(manager *Manager, key sessionKey, cfg Config) *SessionRuntime {
	rt := &SessionRuntime{
		manager:     manager,
		key:         key,
		config:      cfg,
		servers:     map[string]*ServerSession{},
		toolByName:  map[string]*toolEntry{},
		usedNames:   map[string]int{},
		workspace:   key.Workspace,
		fingerprint: key.Fingerprint,
	}
	names := make([]string, 0, len(cfg.Servers))
	for name := range cfg.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		serverCfg := cfg.Servers[name]
		rt.servers[name] = newServerSession(rt, name, serverCfg)
	}
	return rt
}

func (rt *SessionRuntime) Close() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for _, server := range rt.servers {
		server.Close()
	}
}

func (rt *SessionRuntime) listTools(ctx context.Context, scope Scope, includeDeferred bool, exposed map[string]bool) ([]ToolInfo, error) {
	if err := rt.refreshTools(ctx, scope); err != nil {
		return nil, err
	}
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	tools := make([]ToolInfo, 0, len(rt.toolByName))
	for _, entry := range rt.toolByName {
		exposure := entry.Info.Exposure
		if exposure == ExposureDisabled {
			continue
		}
		if exposure == ExposureDeferred && !includeDeferred && !exposed[entry.Info.Name] {
			continue
		}
		tools = append(tools, entry.Info)
	}
	sort.SliceStable(tools, func(i, j int) bool {
		if tools[i].Server == tools[j].Server {
			return tools[i].Name < tools[j].Name
		}
		return tools[i].Server < tools[j].Server
	})
	return tools, nil
}

func (rt *SessionRuntime) listServerTools(ctx context.Context, serverName string, includeDeferred bool, exposed map[string]bool) ([]ToolInfo, error) {
	rt.mu.RLock()
	server := rt.servers[serverName]
	rt.mu.RUnlock()
	if server == nil {
		return nil, fmt.Errorf("MCP server %s not found", serverName)
	}
	if !enabled(server.cfg) || server.cfg.Exposure == ExposureDisabled {
		return []ToolInfo{}, nil
	}
	tools, err := server.ListTools(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ToolInfo, 0, len(tools))
	used := map[string]int{}
	for _, remoteTool := range tools {
		if remoteTool == nil {
			continue
		}
		safeName := safeToolName(serverName, remoteTool.Name, used)
		exposure := server.cfg.Exposure
		if exposure == ExposureDeferred && !includeDeferred && !exposed[safeName] {
			continue
		}
		out = append(out, ToolInfo{
			Name:         safeName,
			Server:       serverName,
			OriginalName: remoteTool.Name,
			Description:  remoteTool.Description,
			InputSchema:  normalizeSchema(remoteTool.InputSchema),
			Exposure:     exposure,
			ReadOnly:     server.isReadOnlyTool(remoteTool.Name, remoteTool.Annotations != nil && remoteTool.Annotations.ReadOnlyHint),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (rt *SessionRuntime) tool(ctx context.Context, scope Scope, name string) (*toolEntry, error) {
	if err := rt.refreshTools(ctx, scope); err != nil {
		return nil, err
	}
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	entry, ok := rt.toolByName[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrToolNotFound, name)
	}
	return entry, nil
}

func (rt *SessionRuntime) callTool(ctx context.Context, scope Scope, name string, args map[string]interface{}) (*sdk.CallToolResult, error) {
	entry, err := rt.tool(ctx, scope, name)
	if err != nil {
		return nil, err
	}
	server := rt.servers[entry.ServerName]
	if server == nil {
		return nil, fmt.Errorf("MCP server %s not found", entry.ServerName)
	}
	return server.CallTool(ctx, entry.OriginalName, args)
}

func (rt *SessionRuntime) refreshTools(ctx context.Context, scope Scope) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	used := map[string]int{}
	toolByName := map[string]*toolEntry{}
	names := make([]string, 0, len(rt.servers))
	for name := range rt.servers {
		names = append(names, name)
	}
	sort.Strings(names)
	var firstErr error
	for _, name := range names {
		server := rt.servers[name]
		if !enabled(server.cfg) || server.cfg.Exposure == ExposureDisabled {
			continue
		}
		tools, err := server.ListToolsLocked(ctx)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		sort.SliceStable(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
		for _, remoteTool := range tools {
			if remoteTool == nil {
				continue
			}
			safeName := safeToolName(name, remoteTool.Name, used)
			schema := normalizeSchema(remoteTool.InputSchema)
			readOnly := server.isReadOnlyTool(remoteTool.Name, remoteTool.Annotations != nil && remoteTool.Annotations.ReadOnlyHint)
			info := ToolInfo{
				Name:         safeName,
				Server:       name,
				OriginalName: remoteTool.Name,
				Description:  remoteTool.Description,
				InputSchema:  schema,
				Exposure:     server.cfg.Exposure,
				ReadOnly:     readOnly,
			}
			toolByName[safeName] = &toolEntry{
				Info:         info,
				OriginalName: remoteTool.Name,
				ServerName:   name,
				Schema:       schema,
				ReadOnly:     readOnly,
			}
		}
	}
	rt.toolByName = toolByName
	rt.usedNames = used
	return firstErr
}

func (rt *SessionRuntime) statuses() []ServerStatus {
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	out := make([]ServerStatus, 0, len(rt.servers))
	names := make([]string, 0, len(rt.servers))
	for name := range rt.servers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		out = append(out, rt.servers[name].Status())
	}
	return out
}

func (rt *SessionRuntime) connect(ctx context.Context, server string) error {
	rt.mu.RLock()
	ss := rt.servers[server]
	rt.mu.RUnlock()
	if ss == nil {
		return fmt.Errorf("MCP server %s not found", server)
	}
	return ss.Connect(ctx)
}

func (rt *SessionRuntime) connectEnabled(ctx context.Context) error {
	rt.mu.RLock()
	servers := make([]*ServerSession, 0, len(rt.servers))
	names := make([]string, 0, len(rt.servers))
	for name := range rt.servers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		server := rt.servers[name]
		if server != nil && enabled(server.cfg) && server.cfg.Exposure != ExposureDisabled {
			servers = append(servers, server)
		}
	}
	rt.mu.RUnlock()

	var firstErr error
	for _, server := range servers {
		if err := server.Connect(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (rt *SessionRuntime) disconnect(server string) error {
	rt.mu.RLock()
	ss := rt.servers[server]
	rt.mu.RUnlock()
	if ss == nil {
		return fmt.Errorf("MCP server %s not found", server)
	}
	ss.Close()
	return nil
}

func (rt *SessionRuntime) listResources(ctx context.Context) ([]ResourceInfo, error) {
	rt.mu.RLock()
	servers := make([]*ServerSession, 0, len(rt.servers))
	for _, ss := range rt.servers {
		servers = append(servers, ss)
	}
	rt.mu.RUnlock()
	var out []ResourceInfo
	var firstErr error
	for _, ss := range servers {
		resources, err := ss.ListResources(ctx)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out = append(out, resources...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Server == out[j].Server {
			return out[i].URI < out[j].URI
		}
		return out[i].Server < out[j].Server
	})
	return out, firstErr
}

func (rt *SessionRuntime) listServerResources(ctx context.Context, serverName string) ([]ResourceInfo, error) {
	rt.mu.RLock()
	server := rt.servers[serverName]
	rt.mu.RUnlock()
	if server == nil {
		return nil, fmt.Errorf("MCP server %s not found", serverName)
	}
	return server.ListResources(ctx)
}

func (rt *SessionRuntime) readResource(ctx context.Context, scope Scope, server, uri string) (ReadResourceResult, error) {
	rt.mu.RLock()
	ss := rt.servers[server]
	rt.mu.RUnlock()
	if ss == nil {
		return ReadResourceResult{}, fmt.Errorf("MCP server %s not found", server)
	}
	return ss.ReadResource(ctx, scope, uri)
}

func (rt *SessionRuntime) listPrompts(ctx context.Context) ([]PromptInfo, error) {
	rt.mu.RLock()
	servers := make([]*ServerSession, 0, len(rt.servers))
	for _, ss := range rt.servers {
		servers = append(servers, ss)
	}
	rt.mu.RUnlock()
	var out []PromptInfo
	var firstErr error
	for _, ss := range servers {
		prompts, err := ss.ListPrompts(ctx)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out = append(out, prompts...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Server == out[j].Server {
			return out[i].Name < out[j].Name
		}
		return out[i].Server < out[j].Server
	})
	return out, firstErr
}

func (rt *SessionRuntime) listServerPrompts(ctx context.Context, serverName string) ([]PromptInfo, error) {
	rt.mu.RLock()
	server := rt.servers[serverName]
	rt.mu.RUnlock()
	if server == nil {
		return nil, fmt.Errorf("MCP server %s not found", serverName)
	}
	return server.ListPrompts(ctx)
}

func (rt *SessionRuntime) renderPrompt(ctx context.Context, server, name string, args map[string]string) (RenderPromptResult, error) {
	rt.mu.RLock()
	ss := rt.servers[server]
	rt.mu.RUnlock()
	if ss == nil {
		return RenderPromptResult{}, fmt.Errorf("MCP server %s not found", server)
	}
	return ss.RenderPrompt(ctx, name, args)
}

type ServerSession struct {
	mu        sync.Mutex
	runtime   *SessionRuntime
	name      string
	cfg       ServerConfig
	client    *sdk.Client
	session   *sdk.ClientSession
	status    ServerStatus
	tools     []*sdk.Tool
	resources []ResourceInfo
	prompts   []PromptInfo
}

func newServerSession(rt *SessionRuntime, name string, cfg ServerConfig) *ServerSession {
	return &ServerSession{
		runtime: rt,
		name:    name,
		cfg:     cfg,
		status: ServerStatus{
			Name:      name,
			Type:      cfg.Type,
			Enabled:   enabled(cfg),
			Exposure:  cfg.Exposure,
			State:     StatusDisconnected,
			UpdatedAt: time.Now().Format(time.RFC3339),
			// Carry the source through so the UI knows whether to open the
			// form editor or the JSON editor on the gear click.
			Source: cfg.Source,
		},
	}
}

func (s *ServerSession) Status() ServerStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := s.status
	status.ToolCount = len(s.tools)
	status.ResourceCount = len(s.resources)
	status.PromptCount = len(s.prompts)
	return status
}

func (s *ServerSession) Connect(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connectLocked(ctx)
}

func (s *ServerSession) connectLocked(ctx context.Context) (err error) {
	defer s.recoverLocked("connect", &err)
	if !enabled(s.cfg) {
		s.setStatusLocked(StatusDisconnected, "server disabled")
		return fmt.Errorf("MCP server %s is disabled", s.name)
	}
	if s.session != nil {
		return nil
	}
	s.setStatusLocked(StatusConnecting, "")
	client := sdk.NewClient(&sdk.Implementation{Name: "Karsa", Version: "0.0.1"}, &sdk.ClientOptions{
		Capabilities: &sdk.ClientCapabilities{
			RootsV2: &sdk.RootCapabilities{ListChanged: true},
			Elicitation: &sdk.ElicitationCapabilities{
				Form: &sdk.FormElicitationCapabilities{},
				URL:  &sdk.URLElicitationCapabilities{},
			},
		},
		ElicitationHandler: s.handleElicitation,
		ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) {
			s.invalidateTools()
		},
		ResourceListChangedHandler: func(context.Context, *sdk.ResourceListChangedRequest) {
			s.invalidateResources()
		},
		PromptListChangedHandler: func(context.Context, *sdk.PromptListChangedRequest) {
			s.invalidatePrompts()
		},
		LoggingMessageHandler: func(_ context.Context, req *sdk.LoggingMessageRequest) {
			slog.Debug("mcp server log", "server", s.name, "level", req.Params.Level, "logger", req.Params.Logger)
		},
	})
	transport, err := s.transport(ctx)
	if err != nil {
		s.setStatusLocked(StatusError, err.Error())
		return err
	}
	connectCtx, cancel := context.WithTimeout(ctx, timeoutFromMs(s.cfg.TimeoutMs))
	defer cancel()
	session, err := client.Connect(connectCtx, transport, nil)
	if err != nil {
		s.setStatusLocked(classifyConnectStatus(err), err.Error())
		return err
	}
	if session == nil || session.InitializeResult() == nil {
		if session != nil {
			_ = session.Close()
		}
		err := fmt.Errorf("MCP server %s returned an empty initialize response", s.name)
		s.setStatusLocked(StatusError, err.Error())
		return err
	}
	s.client = client
	s.session = session
	s.setStatusLocked(StatusConnected, "")
	return nil
}

func (s *ServerSession) transport(ctx context.Context) (sdk.Transport, error) {
	switch s.cfg.Type {
	case TransportStdio:
		if s.cfg.Command == "" {
			return nil, fmt.Errorf("stdio MCP server %s missing command", s.name)
		}
		// Use the login-shell-augmented environment (same as the bash tool) so a
		// GUI-launched app picks up the user's full PATH (Homebrew, nvm, node,
		// ...).  Plain os.Environ() carries only the minimal GUI PATH, which is
		// why commands like `npx` were reported as "not found in $PATH".
		env := processutil.CommandEnv()
		for k, v := range s.cfg.Env {
			env = append(env, k+"="+v)
		}
		env = prependBundledNodePath(env)
		// Resolve the command against the augmented PATH ourselves.  exec.Command
		// runs LookPath at construction time using the *process* PATH and never
		// re-checks after cmd.Env is set, so we must hand it an absolute path or
		// it still fails with "executable file not found in $PATH".
		resolved, err := processutil.LookPathEnv(s.cfg.Command, env)
		if err != nil {
			return nil, fmt.Errorf("stdio MCP server %s: %w", s.name, err)
		}
		cmd := exec.CommandContext(ctx, resolved, s.cfg.Args...)
		if s.cfg.CWD != "" {
			cwd := s.cfg.CWD
			if !filepath.IsAbs(cwd) && s.runtime.workspace != "" {
				cwd = filepath.Join(s.runtime.workspace, cwd)
			}
			cmd.Dir = cwd
		}
		cmd.Env = env
		processutil.ConfigureBackgroundProcess(cmd)
		return &sdk.CommandTransport{Command: cmd, TerminateDuration: 2 * time.Second}, nil
	case TransportHTTP:
		oauthHandler, err := s.runtime.manager.newOAuthHandler(s.name, s.cfg, false)
		if err != nil {
			return nil, err
		}
		return &sdk.StreamableClientTransport{
			Endpoint:     s.cfg.URL,
			HTTPClient:   httpClientWithHeaders(mergedHeaders(s.cfg), s.cfg.TimeoutMs),
			OAuthHandler: oauthHandler,
			MaxRetries:   3,
		}, nil
	case TransportSSE:
		oauthHandler, err := s.runtime.manager.newOAuthHandler(s.name, s.cfg, false)
		if err != nil {
			return nil, err
		}
		return &sdk.SSEClientTransport{
			Endpoint:   s.cfg.URL,
			HTTPClient: httpClientWithHeadersAndOAuth(mergedHeaders(s.cfg), s.cfg.TimeoutMs, oauthHandler),
		}, nil
	default:
		return nil, fmt.Errorf("unsupported MCP transport %q for %s", s.cfg.Type, s.name)
	}
}

func classifyConnectStatus(err error) string {
	if err == nil {
		return StatusConnected
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "authorization required") || strings.Contains(msg, "unauthorized") || strings.Contains(msg, "forbidden") || strings.Contains(msg, "401") || strings.Contains(msg, "403") {
		return StatusAuthRequired
	}
	return StatusError
}

func prependBundledNodePath(env []string) []string {
	dirs := bundledNodePathDirs()
	if len(dirs) == 0 {
		return env
	}
	return prependPathEnv(env, dirs)
}

func bundledNodePathDirs() []string {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return existingDirs(bundledNodePathDirCandidates(exe, runtime.GOOS))
}

func bundledNodePathDirCandidates(exe, goos string) []string {
	exeDir := filepath.Dir(exe)
	switch goos {
	case "darwin":
		resources := filepath.Join(exeDir, "..", "Resources")
		return []string{
			filepath.Join(resources, "node", "bin"),
		}
	case "linux":
		return []string{
			filepath.Join(exeDir, "node", "bin"),
		}
	case "windows":
		// Official Windows Node archives put node.exe, npm.cmd, and npx.cmd at
		// the runtime root. Keep node/bin as a fallback for custom layouts.
		return []string{
			filepath.Join(exeDir, "node"),
			filepath.Join(exeDir, "node", "bin"),
		}
	default:
		return nil
	}
}

func existingDirs(candidates []string) []string {
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			out = append(out, filepath.Clean(candidate))
		}
	}
	return out
}

func prependPathEnv(env []string, dirs []string) []string {
	return prependPathEnvForOS(env, dirs, runtime.GOOS, string(os.PathListSeparator))
}

func prependPathEnvForOS(env []string, dirs []string, goos, separator string) []string {
	if len(dirs) == 0 {
		return env
	}
	key := "PATH"
	if goos == "windows" {
		key = pathKey(env)
	}
	prefix := strings.Join(dirs, separator)
	out := append([]string(nil), env...)
	pathIndex := -1
	for i, entry := range out {
		k, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		matches := k == key
		if goos == "windows" {
			matches = strings.EqualFold(k, "PATH")
		}
		if matches {
			pathIndex = i
		}
	}
	if pathIndex >= 0 {
		k, v, _ := strings.Cut(out[pathIndex], "=")
		if v == "" {
			out[pathIndex] = k + "=" + prefix
		} else {
			out[pathIndex] = k + "=" + prefix + separator + v
		}
		return out
	}
	return append(out, key+"="+prefix)
}

func pathKey(env []string) string {
	for _, entry := range env {
		if k, _, ok := strings.Cut(entry, "="); ok && strings.EqualFold(k, "PATH") {
			return k
		}
	}
	return "PATH"
}

func isMethodNotFound(err error) bool {
	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc.CodeMethodNotFound {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "method not found") || strings.Contains(msg, "-32601")
}

func (s *ServerSession) setStatusLocked(state string, lastErr string) {
	previousState := s.status.State
	previousErr := s.status.LastError
	s.status.State = state
	s.status.LastError = lastErr
	s.status.UpdatedAt = time.Now().Format(time.RFC3339)
	if previousState == state && previousErr == lastErr {
		return
	}
	s.emitStatusLocked()
}

func (s *ServerSession) emitStatusLocked() {
	if s.runtime == nil || s.runtime.manager == nil {
		return
	}
	status := s.status
	status.ToolCount = len(s.tools)
	status.ResourceCount = len(s.resources)
	status.PromptCount = len(s.prompts)
	s.runtime.manager.emit("mcp:status_changed", status)
}

func (s *ServerSession) recoverLocked(operation string, errp *error) {
	if recovered := recover(); recovered != nil {
		err := fmt.Errorf("MCP server %s %s failed: %v", s.name, operation, recovered)
		slog.Warn("recovered MCP panic", "server", s.name, "operation", operation, "panic", recovered)
		s.setStatusLocked(StatusError, err.Error())
		*errp = err
	}
}

func (s *ServerSession) recover(operation string, errp *error) {
	if recovered := recover(); recovered != nil {
		err := fmt.Errorf("MCP server %s %s failed: %v", s.name, operation, recovered)
		slog.Warn("recovered MCP panic", "server", s.name, "operation", operation, "panic", recovered)
		s.mu.Lock()
		s.setStatusLocked(StatusError, err.Error())
		s.mu.Unlock()
		*errp = err
	}
}

func (s *ServerSession) emptyResponseErrorLocked(method string) error {
	err := fmt.Errorf("MCP server %s returned an empty %s response", s.name, method)
	s.setStatusLocked(StatusError, err.Error())
	return err
}

func (s *ServerSession) serverCapabilitiesLocked() *sdk.ServerCapabilities {
	if s.session == nil || s.session.InitializeResult() == nil {
		return nil
	}
	return s.session.InitializeResult().Capabilities
}

func (s *ServerSession) supportsToolsLocked() bool {
	caps := s.serverCapabilitiesLocked()
	return caps != nil && caps.Tools != nil
}

func (s *ServerSession) supportsResourcesLocked() bool {
	caps := s.serverCapabilitiesLocked()
	return caps != nil && caps.Resources != nil
}

func (s *ServerSession) supportsPromptsLocked() bool {
	caps := s.serverCapabilitiesLocked()
	return caps != nil && caps.Prompts != nil
}

func (s *ServerSession) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != nil {
		_ = s.session.Close()
	}
	s.session = nil
	s.client = nil
	s.setStatusLocked(StatusDisconnected, "")
}

func (s *ServerSession) invalidateTools() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = nil
}

func (s *ServerSession) invalidateResources() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resources = nil
}

func (s *ServerSession) invalidatePrompts() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prompts = nil
}

func (s *ServerSession) ListTools(ctx context.Context) ([]*sdk.Tool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listToolsLocked(ctx)
}

func (s *ServerSession) ListToolsLocked(ctx context.Context) ([]*sdk.Tool, error) {
	return s.listToolsLocked(ctx)
}

func (s *ServerSession) listToolsLocked(ctx context.Context) (out []*sdk.Tool, err error) {
	defer s.recoverLocked("list tools", &err)
	if err := s.connectLocked(ctx); err != nil {
		return nil, err
	}
	if s.tools != nil {
		return s.tools, nil
	}
	if !s.supportsToolsLocked() {
		s.tools = []*sdk.Tool{}
		s.setStatusLocked(StatusConnected, "")
		s.emitStatusLocked()
		return s.tools, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, timeoutFromMs(s.cfg.TimeoutMs))
	defer cancel()
	var all []*sdk.Tool
	cursor := ""
	for {
		result, err := s.session.ListTools(callCtx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			if isMethodNotFound(err) {
				s.tools = []*sdk.Tool{}
				s.setStatusLocked(StatusConnected, "")
				s.emitStatusLocked()
				return s.tools, nil
			}
			s.setStatusLocked(StatusError, err.Error())
			return nil, err
		}
		if result == nil {
			return nil, s.emptyResponseErrorLocked("tools/list")
		}
		all = append(all, result.Tools...)
		if result.NextCursor == "" {
			break
		}
		cursor = result.NextCursor
	}
	s.tools = all
	s.setStatusLocked(StatusConnected, "")
	s.emitStatusLocked()
	return all, nil
}

func (s *ServerSession) CallTool(ctx context.Context, name string, args map[string]interface{}) (result *sdk.CallToolResult, err error) {
	defer s.recover("call tool", &err)
	s.mu.Lock()
	err = s.connectLocked(ctx)
	session := s.session
	timeout := s.cfg.TimeoutMs
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, timeoutFromMs(timeout))
	defer cancel()
	result, err = session.CallTool(callCtx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		s.mu.Lock()
		s.setStatusLocked(StatusError, err.Error())
		s.mu.Unlock()
		return nil, err
	}
	if result == nil {
		err := fmt.Errorf("MCP server %s returned an empty tools/call response", s.name)
		s.mu.Lock()
		s.setStatusLocked(StatusError, err.Error())
		s.mu.Unlock()
		return nil, err
	}
	return result, nil
}

func (s *ServerSession) ListResources(ctx context.Context) (out []ResourceInfo, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.recoverLocked("list resources", &err)
	if err := s.connectLocked(ctx); err != nil {
		return nil, err
	}
	if s.resources != nil {
		return s.resources, nil
	}
	if !s.supportsResourcesLocked() {
		s.resources = []ResourceInfo{}
		s.setStatusLocked(StatusConnected, "")
		s.emitStatusLocked()
		return s.resources, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, timeoutFromMs(s.cfg.TimeoutMs))
	defer cancel()
	cursor := ""
	for {
		result, err := s.session.ListResources(callCtx, &sdk.ListResourcesParams{Cursor: cursor})
		if err != nil {
			if isMethodNotFound(err) {
				s.resources = []ResourceInfo{}
				s.setStatusLocked(StatusConnected, "")
				return s.resources, nil
			}
			s.setStatusLocked(StatusError, err.Error())
			return nil, err
		}
		if result == nil {
			return nil, s.emptyResponseErrorLocked("resources/list")
		}
		for _, resource := range result.Resources {
			if resource == nil {
				continue
			}
			out = append(out, ResourceInfo{
				Server:      s.name,
				URI:         resource.URI,
				Name:        resource.Name,
				Title:       resource.Title,
				Description: resource.Description,
				MIMEType:    resource.MIMEType,
				Size:        resource.Size,
			})
		}
		if result.NextCursor == "" {
			break
		}
		cursor = result.NextCursor
	}
	s.resources = out
	s.setStatusLocked(StatusConnected, "")
	s.emitStatusLocked()
	return out, nil
}

func (s *ServerSession) ReadResource(ctx context.Context, scope Scope, uri string) (out ReadResourceResult, err error) {
	defer s.recover("read resource", &err)
	s.mu.Lock()
	err = s.connectLocked(ctx)
	session := s.session
	timeout := s.cfg.TimeoutMs
	s.mu.Unlock()
	if err != nil {
		return ReadResourceResult{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, timeoutFromMs(timeout))
	defer cancel()
	result, err := session.ReadResource(callCtx, &sdk.ReadResourceParams{URI: uri})
	if err != nil {
		return ReadResourceResult{}, err
	}
	if result == nil {
		err := fmt.Errorf("MCP server %s returned an empty resources/read response", s.name)
		s.mu.Lock()
		s.setStatusLocked(StatusError, err.Error())
		s.mu.Unlock()
		return ReadResourceResult{}, err
	}
	out = ReadResourceResult{
		Server:   s.name,
		URI:      uri,
		Metadata: map[string]interface{}{},
	}
	for i, content := range result.Contents {
		if content == nil {
			continue
		}
		item := ReadResourceContent{
			URI:      content.URI,
			MIMEType: content.MIMEType,
			Text:     content.Text,
			Bytes:    len(content.Blob),
		}
		if len(content.Blob) > 0 {
			path, err := writeArtifact(scope.DataDir, scope.ChatID, s.name, fmt.Sprintf("resource_%d", i), extensionFromMIME(content.MIMEType), content.Blob)
			if err != nil {
				return ReadResourceResult{}, err
			}
			item.BlobPath = path
		}
		out.Contents = append(out.Contents, item)
	}
	return out, nil
}

func (s *ServerSession) ListPrompts(ctx context.Context) (out []PromptInfo, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.recoverLocked("list prompts", &err)
	if err := s.connectLocked(ctx); err != nil {
		return nil, err
	}
	if s.prompts != nil {
		return s.prompts, nil
	}
	if !s.supportsPromptsLocked() {
		s.prompts = []PromptInfo{}
		s.setStatusLocked(StatusConnected, "")
		s.emitStatusLocked()
		return s.prompts, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, timeoutFromMs(s.cfg.TimeoutMs))
	defer cancel()
	cursor := ""
	for {
		result, err := s.session.ListPrompts(callCtx, &sdk.ListPromptsParams{Cursor: cursor})
		if err != nil {
			if isMethodNotFound(err) {
				s.prompts = []PromptInfo{}
				s.setStatusLocked(StatusConnected, "")
				return s.prompts, nil
			}
			s.setStatusLocked(StatusError, err.Error())
			return nil, err
		}
		if result == nil {
			return nil, s.emptyResponseErrorLocked("prompts/list")
		}
		for _, prompt := range result.Prompts {
			if prompt == nil {
				continue
			}
			info := PromptInfo{
				Server:      s.name,
				Name:        prompt.Name,
				CommandName: "/mcp:" + s.name + ":" + prompt.Name,
				Title:       prompt.Title,
				Description: prompt.Description,
			}
			for _, arg := range prompt.Arguments {
				if arg == nil {
					continue
				}
				info.Arguments = append(info.Arguments, PromptArgument{
					Name:        arg.Name,
					Title:       arg.Title,
					Description: arg.Description,
					Required:    arg.Required,
				})
			}
			out = append(out, info)
		}
		if result.NextCursor == "" {
			break
		}
		cursor = result.NextCursor
	}
	s.prompts = out
	s.setStatusLocked(StatusConnected, "")
	s.emitStatusLocked()
	return out, nil
}

func (s *ServerSession) RenderPrompt(ctx context.Context, name string, args map[string]string) (out RenderPromptResult, err error) {
	defer s.recover("render prompt", &err)
	s.mu.Lock()
	err = s.connectLocked(ctx)
	session := s.session
	timeout := s.cfg.TimeoutMs
	s.mu.Unlock()
	if err != nil {
		return RenderPromptResult{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, timeoutFromMs(timeout))
	defer cancel()
	result, err := session.GetPrompt(callCtx, &sdk.GetPromptParams{Name: name, Arguments: args})
	if err != nil {
		return RenderPromptResult{}, err
	}
	if result == nil {
		err := fmt.Errorf("MCP server %s returned an empty prompts/get response", s.name)
		s.mu.Lock()
		s.setStatusLocked(StatusError, err.Error())
		s.mu.Unlock()
		return RenderPromptResult{}, err
	}
	out = RenderPromptResult{
		Server:   s.name,
		Name:     name,
		Metadata: map[string]interface{}{},
	}
	for _, msg := range result.Messages {
		if msg == nil {
			continue
		}
		out.Messages = append(out.Messages, RenderedPromptMessage{
			Role:    string(msg.Role),
			Content: contentText(msg.Content),
		})
	}
	return out, nil
}

func (s *ServerSession) isReadOnlyTool(toolName string, hint bool) bool {
	for _, configured := range s.cfg.ReadOnlyTools {
		if configured == toolName {
			return true
		}
	}
	return s.cfg.Trusted && hint
}

func contentText(content sdk.Content) string {
	switch c := content.(type) {
	case *sdk.TextContent:
		return c.Text
	case *sdk.ImageContent:
		return fmt.Sprintf("[image %s, %d bytes]", c.MIMEType, len(c.Data))
	case *sdk.AudioContent:
		return fmt.Sprintf("[audio %s, %d bytes]", c.MIMEType, len(c.Data))
	case *sdk.ResourceLink:
		if c.Title != "" {
			return fmt.Sprintf("[resource %s: %s]", c.Title, c.URI)
		}
		return fmt.Sprintf("[resource %s]", c.URI)
	case *sdk.EmbeddedResource:
		if c.Resource == nil {
			return "[resource]"
		}
		if c.Resource.Text != "" {
			return c.Resource.Text
		}
		return fmt.Sprintf("[resource %s, %d bytes]", c.Resource.URI, len(c.Resource.Blob))
	default:
		data, err := json.Marshal(content)
		if err != nil {
			return fmt.Sprintf("%v", content)
		}
		return string(data)
	}
}

func drainAndClose(r io.ReadCloser) {
	if r == nil {
		return
	}
	_, _ = io.Copy(io.Discard, r)
	_ = r.Close()
}

var _ = http.MethodGet
