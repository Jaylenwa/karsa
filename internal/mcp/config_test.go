package mcp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfigMergesWorkspaceOverGlobal(t *testing.T) {
	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(workspace, 0755); err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(global, []byte(`{
	  "mcpServers": {
	    "shared": {"command":"global-cmd", "args":["a"]},
	    "globalOnly": {"url":"https://example.com/mcp"}
	  }
	}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, ".mcp.json"), []byte(`{
	  "mcp": {"servers": {
	    "shared": {"command":"workspace-cmd", "exposure":"immediate"},
	    "workspaceOnly": {"command":"workspace-only", "enabled": false}
	  }}
	}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadConfig(global, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Servers["shared"].Command != "workspace-cmd" {
		t.Fatalf("workspace override did not win: %#v", cfg.Servers["shared"])
	}
	if cfg.Servers["shared"].Exposure != ExposureImmediate {
		t.Fatalf("exposure = %q", cfg.Servers["shared"].Exposure)
	}
	if cfg.Servers["globalOnly"].Type != TransportHTTP {
		t.Fatalf("globalOnly type = %q", cfg.Servers["globalOnly"].Type)
	}
	if enabled(cfg.Servers["workspaceOnly"]) {
		t.Fatalf("workspaceOnly should be disabled")
	}
}

func TestLoadConfigExpandsEnvHeadersAndDefaultsDeferred(t *testing.T) {
	t.Setenv("MCP_TOKEN", "secret-token")
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(path, []byte(`{
	  "mcp": {"servers": {
	    "remote": {
	      "url":"https://example.com/mcp",
	      "headers":{"X-Test":"$MCP_TOKEN"},
	      "envHeaders":{"Authorization":"MCP_TOKEN"}
	    }
	  }}
	}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadConfig(path, "")
	if err != nil {
		t.Fatal(err)
	}
	remote := cfg.Servers["remote"]
	if remote.Exposure != ExposureDeferred {
		t.Fatalf("default exposure = %q", remote.Exposure)
	}
	if remote.Headers["X-Test"] != "secret-token" || remote.EnvHeaders["Authorization"] != "secret-token" {
		t.Fatalf("env expansion failed: %#v %#v", remote.Headers, remote.EnvHeaders)
	}
}

// TestNormalizeServerConfigDefaultsSourceToForm covers the rule that missing
// or unknown source values collapse to "form" so legacy entries (hand-edited
// mcp.json, older Karsa versions) open in the structured editor by default.
func TestNormalizeServerConfigDefaultsSourceToForm(t *testing.T) {
	cases := []struct {
		name string
		in   ServerConfig
		want string
	}{
		{"missing", ServerConfig{Name: "x"}, SourceForm},
		{"empty", ServerConfig{Name: "x", Source: ""}, SourceForm},
		{"unknown", ServerConfig{Name: "x", Source: "yaml"}, SourceForm},
		{"preserved-form", ServerConfig{Name: "x", Source: SourceForm}, SourceForm},
		{"preserved-json", ServerConfig{Name: "x", Source: SourceJSON}, SourceJSON},
		{"trimmed-and-lowered", ServerConfig{Name: "x", Source: " JSON "}, SourceJSON},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeServerConfig(tc.in.Name, tc.in).Source
			if got != tc.want {
				t.Fatalf("source = %q, want %q", got, tc.want)
			}
		})
	}
}
