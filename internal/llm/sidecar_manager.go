package llm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/processutil"
)

type SidecarConfig struct {
	RuntimeDir       string
	ConfigPath       string
	CatalogCachePath string
	ProviderCacheDir string
	PIDFile          string
	TraceDir         string
}

type SidecarManager struct {
	mu           sync.Mutex
	cfg          SidecarConfig
	client       *http.Client
	streamClient *http.Client
	cmd          *exec.Cmd
	cancel       context.CancelFunc
	port         int
	token        string
}

func NewSidecarManager(cfg SidecarConfig) *SidecarManager {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	return &SidecarManager{
		cfg: cfg,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		streamClient: &http.Client{
			Transport: transport,
		},
	}
}

func (m *SidecarManager) EnsureRunning(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.isHealthyLocked(ctx) {
		return nil
	}
	m.stopLocked()
	return m.startLocked(ctx)
}

func (m *SidecarManager) Shutdown() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *SidecarManager) RefreshCatalog(ctx context.Context) ([]byte, error) {
	if err := m.EnsureRunning(ctx); err != nil {
		return nil, err
	}
	resp, err := m.doJSON(ctx, http.MethodPost, "/catalog/refresh", map[string]interface{}{"force": true})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("sidecar refresh catalog: %s", string(body))
	}
	var out struct {
		Providers json.RawMessage `json:"providers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Providers) == 0 {
		return nil, fmt.Errorf("sidecar refresh returned no providers")
	}
	return out.Providers, nil
}

func (m *SidecarManager) StreamChat(ctx context.Context, req sidecarChatRequest) (<-chan StreamEvent, error) {
	if err := m.EnsureRunning(ctx); err != nil {
		return nil, err
	}
	resp, err := m.doJSONWithClient(ctx, m.streamClient, http.MethodPost, "/chat/stream", req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("sidecar chat stream: %s", string(body))
	}
	events := make(chan StreamEvent, 64)
	go consumeSidecarNDJSON(resp.Body, events)
	return events, nil
}

func (m *SidecarManager) doJSON(ctx context.Context, method, path string, body interface{}) (*http.Response, error) {
	return m.doJSONWithClient(ctx, m.client, method, path, body)
}

func (m *SidecarManager) doJSONWithClient(ctx context.Context, client *http.Client, method, path string, body interface{}) (*http.Response, error) {
	m.mu.Lock()
	baseURL := m.baseURLLocked()
	token := m.token
	m.mu.Unlock()
	if baseURL == "" {
		return nil, fmt.Errorf("sidecar is not running")
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	return client.Do(httpReq)
}

func (m *SidecarManager) startLocked(ctx context.Context) error {
	nodePath, err := resolveNodeRuntime(m.cfg.RuntimeDir)
	if err != nil {
		return fmt.Errorf("node runtime not found for LLM sidecar: %w", err)
	}
	if err := checkSidecarRuntime(m.cfg.RuntimeDir); err != nil {
		return err
	}
	entry := filepath.Join(m.cfg.RuntimeDir, "src", "server.mjs")
	if _, err := os.Stat(entry); err != nil {
		return fmt.Errorf("sidecar entry not found: %s", entry)
	}
	entry = filepath.Clean(entry)
	if err := m.cleanupStalePIDLocked(entry); err != nil {
		slog.Warn("failed to cleanup stale LLM sidecar", "err", err)
	}
	port, err := reservePort()
	if err != nil {
		return err
	}
	token, err := randomToken()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.cfg.CatalogCachePath), 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(m.cfg.ProviderCacheDir, 0755); err != nil {
		return err
	}
	procCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(procCtx, nodePath, entry)
	cmd.Dir = m.cfg.RuntimeDir
	cmd.Env = m.sidecarEnvLocked(port, token)
	cmd.Stdout = sidecarLogWriter{level: slog.LevelDebug}
	cmd.Stderr = sidecarLogWriter{level: slog.LevelWarn}
	processutil.ConfigureBackgroundProcess(cmd)
	if err := cmd.Start(); err != nil {
		cancel()
		return fmt.Errorf("start sidecar: %w", err)
	}
	m.cmd = cmd
	m.cancel = cancel
	m.port = port
	m.token = token
	if err := m.writePIDFileLocked(cmd.Process.Pid, entry); err != nil {
		slog.Warn("failed to write LLM sidecar pid file", "err", err)
	}
	go func() {
		err := cmd.Wait()
		if err != nil {
			slog.Warn("LLM sidecar exited", "err", err)
		}
	}()

	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(10 * time.Second)
	}
	for time.Now().Before(deadline) {
		if m.isHealthyLocked(ctx) {
			return nil
		}
		time.Sleep(120 * time.Millisecond)
	}
	return fmt.Errorf("LLM sidecar did not become healthy")
}

func resolveNodeRuntime(runtimeDir string) (string, error) {
	nodeName := "node"
	if runtime.GOOS == "windows" {
		nodeName = "node.exe"
	}
	if runtimeDir != "" {
		// Bases relative to the sidecar runtime dir. On macOS the bundle layout
		// nests node under Resources/node/bin/node (runtimeDir/../../node/bin),
		// while the flat Windows layout places node/node.exe next to the exe
		// (runtimeDir/../../node). Probe both shapes for both platforms.
		bases := []string{
			filepath.Join(runtimeDir, "..", ".."),
			filepath.Join(runtimeDir, ".."),
		}
		rels := [][]string{
			{"node", nodeName},
			{"node", "bin", nodeName},
		}
		for _, base := range bases {
			for _, rel := range rels {
				candidate := filepath.Join(append([]string{base}, rel...)...)
				if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
					return filepath.Clean(candidate), nil
				}
			}
		}
	}
	return exec.LookPath(nodeName)
}

func checkSidecarRuntime(runtimeDir string) error {
	manifest := filepath.Join(runtimeDir, "package.json")
	if _, err := os.Stat(manifest); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("LLM sidecar package.json not found at %s", manifest)
		}
		return fmt.Errorf("check LLM sidecar package.json: %w", err)
	}

	nodeModules := filepath.Join(runtimeDir, "node_modules")
	if info, err := os.Stat(nodeModules); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("LLM sidecar dependencies are not installed; run `wails dev` or `cd %s && npm install`", runtimeDir)
		}
		return fmt.Errorf("check LLM sidecar dependencies: %w", err)
	} else if !info.IsDir() {
		return fmt.Errorf("LLM sidecar dependencies path is not a directory: %s", nodeModules)
	}

	return nil
}

func (m *SidecarManager) stopLocked() {
	if m.cancel != nil {
		m.cancel()
	}
	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.cmd.Process.Kill()
	}
	m.removePIDFileLocked()
	m.cmd = nil
	m.cancel = nil
	m.port = 0
	m.token = ""
}

func (m *SidecarManager) sidecarEnvLocked(port int, token string) []string {
	env := append(os.Environ(),
		"KARSA_SIDECAR_HOST=127.0.0.1",
		"KARSA_SIDECAR_PORT="+strconv.Itoa(port),
		"KARSA_SIDECAR_TOKEN="+token,
		"KARSA_MODELS_CONFIG="+m.cfg.ConfigPath,
		"KARSA_MODELS_CACHE="+m.cfg.CatalogCachePath,
		"KARSA_PROVIDER_CACHE="+m.cfg.ProviderCacheDir,
	)
	if strings.TrimSpace(os.Getenv("KARSA_LLM_TRACE")) != "" {
		env = append(env, "KARSA_LLM_TRACE="+os.Getenv("KARSA_LLM_TRACE"))
	}
	traceDir := strings.TrimSpace(os.Getenv("KARSA_LLM_TRACE_DIR"))
	if traceDir == "" {
		traceDir = strings.TrimSpace(m.cfg.TraceDir)
	}
	if traceDir != "" {
		env = append(env, "KARSA_LLM_TRACE_DIR="+traceDir)
	}
	return env
}

type sidecarPIDFile struct {
	PID             int    `json:"pid"`
	OwnerPID        int    `json:"owner_pid"`
	OwnerExecutable string `json:"owner_executable,omitempty"`
	RuntimeDir      string `json:"runtime_dir"`
	Entry           string `json:"entry"`
	StartedAt       string `json:"started_at"`
}

func (m *SidecarManager) pidFilePathLocked() string {
	if strings.TrimSpace(m.cfg.PIDFile) != "" {
		return m.cfg.PIDFile
	}
	if strings.TrimSpace(m.cfg.ProviderCacheDir) == "" {
		return ""
	}
	return filepath.Join(m.cfg.ProviderCacheDir, "llm-sidecar.pid.json")
}

func (m *SidecarManager) writePIDFileLocked(pid int, entry string) error {
	path := m.pidFilePathLocked()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	ownerExecutable, _ := os.Executable()
	data, err := json.MarshalIndent(sidecarPIDFile{
		PID:             pid,
		OwnerPID:        os.Getpid(),
		OwnerExecutable: filepath.Clean(ownerExecutable),
		RuntimeDir:      filepath.Clean(m.cfg.RuntimeDir),
		Entry:           filepath.Clean(entry),
		StartedAt:       time.Now().Format(time.RFC3339Nano),
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func (m *SidecarManager) cleanupStalePIDLocked(entry string) error {
	path := m.pidFilePathLocked()
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var pidFile sidecarPIDFile
	if err := json.Unmarshal(data, &pidFile); err != nil {
		_ = os.Remove(path)
		return nil
	}
	if pidFile.PID <= 0 || filepath.Clean(pidFile.Entry) != filepath.Clean(entry) {
		_ = os.Remove(path)
		return nil
	}
	if processIsRunning(pidFile.OwnerPID, pidFile.OwnerExecutable) {
		return nil
	}
	process, err := os.FindProcess(pidFile.PID)
	if err != nil {
		_ = os.Remove(path)
		return nil
	}
	if !processMatchesCommand(pidFile.PID, filepath.Clean(entry)) {
		_ = os.Remove(path)
		return nil
	}
	if err := process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	_ = os.Remove(path)
	return nil
}

func (m *SidecarManager) removePIDFileLocked() {
	path := m.pidFilePathLocked()
	if path == "" {
		return
	}
	if m.cmd != nil && m.cmd.Process != nil {
		data, err := os.ReadFile(path)
		if err == nil {
			var pidFile sidecarPIDFile
			if json.Unmarshal(data, &pidFile) == nil && pidFile.PID != m.cmd.Process.Pid {
				return
			}
		}
	}
	_ = os.Remove(path)
}

func processIsRunning(pid int, commandNeedle string) bool {
	if pid <= 0 {
		return false
	}
	if strings.TrimSpace(commandNeedle) != "" {
		return processMatchesCommand(pid, filepath.Clean(commandNeedle))
	}
	return pidIsAlive(pid)
}

func processMatchesCommand(pid int, entry string) bool {
	if pid <= 0 || strings.TrimSpace(entry) == "" {
		return false
	}
	command, ok := processCommandLine(pid)
	if !ok {
		return false
	}
	return strings.Contains(command, filepath.Clean(entry))
}

// pidIsAlive and processCommandLine are implemented per-platform
// (sidecar_proc_unix.go / sidecar_proc_windows.go).

func (m *SidecarManager) isHealthyLocked(ctx context.Context) bool {
	if m.port == 0 || m.token == "" {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.baseURLLocked()+"/health", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+m.token)
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (m *SidecarManager) baseURLLocked() string {
	if m.port == 0 {
		return ""
	}
	return "http://127.0.0.1:" + strconv.Itoa(m.port)
}

func reservePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func randomToken() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

type sidecarLogWriter struct {
	level slog.Level
}

func (w sidecarLogWriter) Write(p []byte) (int, error) {
	text := string(bytes.TrimSpace(p))
	if text != "" {
		slog.Log(context.Background(), w.level, "LLM sidecar", "line", text)
	}
	return len(p), nil
}

func consumeSidecarNDJSON(body io.ReadCloser, out chan<- StreamEvent) {
	defer close(out)
	defer body.Close()
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		var ev sidecarStreamEvent
		if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
			out <- StreamEvent{Type: EventError, Error: err}
			return
		}
		out <- ev.toStreamEvent()
		if ev.Type == "done" || ev.Type == "error" {
			return
		}
	}
	if err := scanner.Err(); err != nil {
		out <- StreamEvent{Type: EventError, Error: err}
	}
}

type sidecarStreamEvent struct {
	Type              string          `json:"type"`
	Index             int             `json:"index,omitempty"`
	Text              string          `json:"text,omitempty"`
	Signature         string          `json:"signature,omitempty"`
	ToolID            string          `json:"tool_id,omitempty"`
	ToolName          string          `json:"tool_name,omitempty"`
	ToolInput         string          `json:"tool_input,omitempty"`
	ToolCallID        string          `json:"tool_call_id,omitempty"`
	ToolCallName      string          `json:"tool_call_name,omitempty"`
	ToolCallInput     json.RawMessage `json:"tool_call_input,omitempty"`
	InputTokens       int             `json:"input_tokens,omitempty"`
	OutputTokens      int             `json:"output_tokens,omitempty"`
	CacheReadTokens   int             `json:"cache_read_tokens,omitempty"`
	CacheCreateTokens int             `json:"cache_create_tokens,omitempty"`
	StopReason        string          `json:"stop_reason,omitempty"`
	Error             json.RawMessage `json:"error,omitempty"`
}

func (e sidecarStreamEvent) toStreamEvent() StreamEvent {
	ev := StreamEvent{
		Index:             e.Index,
		Text:              e.Text,
		Signature:         e.Signature,
		ToolID:            e.ToolID,
		ToolName:          e.ToolName,
		ToolInput:         e.ToolInput,
		ToolCallID:        e.ToolCallID,
		ToolCallName:      e.ToolCallName,
		ToolCallInput:     e.ToolCallInput,
		InputTokens:       e.InputTokens,
		OutputTokens:      e.OutputTokens,
		CacheReadTokens:   e.CacheReadTokens,
		CacheCreateTokens: e.CacheCreateTokens,
		StopReason:        e.StopReason,
	}
	switch e.Type {
	case "text_delta":
		ev.Type = EventTextDelta
	case "thinking_delta":
		ev.Type = EventThinkingDelta
	case "tool_call_start":
		ev.Type = EventToolCallStart
	case "tool_call_delta":
		ev.Type = EventToolCallDelta
	case "tool_call_end":
		ev.Type = EventToolCallEnd
	case "usage":
		ev.Type = EventUsage
	case "done":
		ev.Type = EventDone
	case "error":
		ev.Type = EventError
		ev.Error = errors.New(sidecarErrorMessage(e.Error))
	default:
		ev.Type = EventError
		ev.Error = fmt.Errorf("unknown sidecar event: %s", e.Type)
	}
	return ev
}

func sidecarErrorMessage(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "sidecar stream error"
	}
	var message string
	if err := json.Unmarshal(raw, &message); err == nil {
		if message != "" {
			return message
		}
		return "sidecar stream error"
	}
	var obj map[string]interface{}
	if err := json.Unmarshal(raw, &obj); err == nil {
		if value, ok := obj["message"].(string); ok && value != "" {
			return value
		}
		if nested, ok := obj["error"].(map[string]interface{}); ok {
			if value, ok := nested["message"].(string); ok && value != "" {
				return value
			}
		}
	}
	return string(raw)
}
