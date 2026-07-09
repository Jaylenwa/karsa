package mcp

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestListOptionalCapabilitiesWithoutSupportKeepsServerConnected(t *testing.T) {
	ctx := context.Background()
	clientSession, cleanup := initializedTestClientSession(t, func(server *sdk.Server) {
		type emptyArgs struct{}
		sdk.AddTool(server, &sdk.Tool{Name: "lookup"}, func(context.Context, *sdk.CallToolRequest, emptyArgs) (*sdk.CallToolResult, any, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "ok"}}}, nil, nil
		})
	})
	defer cleanup()

	session := &ServerSession{
		name:    "tools-only",
		cfg:     ServerConfig{TimeoutMs: DefaultTimeoutMs},
		session: clientSession,
		status:  ServerStatus{Name: "tools-only", State: StatusConnected},
	}

	resources, err := session.ListResources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(resources) != 0 {
		t.Fatalf("resources = %#v, want empty", resources)
	}
	prompts, err := session.ListPrompts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 0 {
		t.Fatalf("prompts = %#v, want empty", prompts)
	}

	status := session.Status()
	if status.State != StatusConnected || status.LastError != "" {
		t.Fatalf("status = %#v, want connected without error", status)
	}
}

func TestListToolsWithoutSupportKeepsServerConnected(t *testing.T) {
	ctx := context.Background()
	clientSession, cleanup := initializedTestClientSession(t, nil)
	defer cleanup()

	session := &ServerSession{
		name:    "empty",
		cfg:     ServerConfig{TimeoutMs: DefaultTimeoutMs},
		session: clientSession,
		status:  ServerStatus{Name: "empty", State: StatusConnected},
	}

	tools, err := session.ListToolsLocked(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 0 {
		t.Fatalf("tools = %#v, want empty", tools)
	}
	status := session.Status()
	if status.State != StatusConnected || status.LastError != "" {
		t.Fatalf("status = %#v, want connected without error", status)
	}
}

func TestRecoverLockedConvertsPanicToErrorStatus(t *testing.T) {
	session := &ServerSession{
		name:   "broken",
		status: ServerStatus{Name: "broken", State: StatusConnecting},
	}

	session.mu.Lock()
	err := func() (err error) {
		defer session.recoverLocked("connect", &err)
		panic("nil pointer")
	}()
	session.mu.Unlock()

	if err == nil {
		t.Fatal("recoverLocked returned nil error after panic")
	}
	status := session.Status()
	if status.State != StatusError || status.LastError == "" {
		t.Fatalf("status = %#v, want error with message", status)
	}
}

func TestIsMethodNotFound(t *testing.T) {
	if !isMethodNotFound(&jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "Method not found"}) {
		t.Fatal("JSON-RPC method-not-found error was not recognized")
	}
}

func TestBundledNodePathDirCandidates(t *testing.T) {
	tests := []struct {
		name string
		exe  string
		goos string
		want []string
	}{
		{
			name: "darwin app bundle",
			exe:  filepath.Join("Karsa.app", "Contents", "MacOS", "Karsa"),
			goos: "darwin",
			want: []string{filepath.Clean(filepath.Join("Karsa.app", "Contents", "Resources", "node", "bin"))},
		},
		{
			name: "linux appimage layout",
			exe:  filepath.Join("usr", "bin", "Karsa"),
			goos: "linux",
			want: []string{filepath.Clean(filepath.Join("usr", "bin", "node", "bin"))},
		},
		{
			name: "windows installer layout",
			exe:  filepath.Join("Karsa", "Karsa.exe"),
			goos: "windows",
			want: []string{
				filepath.Clean(filepath.Join("Karsa", "node")),
				filepath.Clean(filepath.Join("Karsa", "node", "bin")),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := bundledNodePathDirCandidates(tt.exe, tt.goos)
			for i := range got {
				got[i] = filepath.Clean(got[i])
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("candidates = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestPrependPathEnvForOSPreservesWindowsPathKey(t *testing.T) {
	env := []string{"Path=C:\\Windows\\System32", "OTHER=value"}
	got := prependPathEnvForOS(env, []string{"C:\\Karsa\\node", "C:\\Karsa\\node\\bin"}, "windows", ";")
	if len(got) != len(env) {
		t.Fatalf("env length = %d, want %d: %#v", len(got), len(env), got)
	}
	if !strings.HasPrefix(got[0], "Path=C:\\Karsa\\node;C:\\Karsa\\node\\bin;") {
		t.Fatalf("PATH entry = %q, want bundled node dirs prepended with original key casing", got[0])
	}
	if got[1] != "OTHER=value" {
		t.Fatalf("second env = %q, want OTHER=value", got[1])
	}
}

func TestPrependPathEnvForOSUpdatesLastPathEntry(t *testing.T) {
	env := []string{"PATH=/usr/bin", "OTHER=value", "PATH=/custom/bin"}
	got := prependPathEnvForOS(env, []string{"/app/node/bin"}, "linux", ":")
	if got[0] != "PATH=/usr/bin" {
		t.Fatalf("first PATH = %q, want original first PATH untouched", got[0])
	}
	if got[2] != "PATH=/app/node/bin:/custom/bin" {
		t.Fatalf("last PATH = %q, want bundled node prepended to effective PATH", got[2])
	}
}

func initializedTestClientSession(t *testing.T, configure func(*sdk.Server)) (*sdk.ClientSession, func()) {
	t.Helper()
	ctx := context.Background()
	impl := &sdk.Implementation{Name: "Karsa test", Version: "0.0.1"}
	server := sdk.NewServer(impl, nil)
	if configure != nil {
		configure(server)
	}
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := sdk.NewClient(impl, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		_ = serverSession.Close()
		t.Fatal(err)
	}
	return clientSession, func() {
		_ = clientSession.Close()
		_ = serverSession.Close()
	}
}
