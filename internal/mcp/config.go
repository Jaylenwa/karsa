package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type configFile struct {
	MCPServers map[string]ServerConfig `json:"mcpServers,omitempty"`
	MCP        struct {
		Servers map[string]ServerConfig `json:"servers,omitempty"`
	} `json:"mcp,omitempty"`
}

func LoadConfig(globalPath, workspaceRoot string) (Config, string, error) {
	cfg := Config{Servers: map[string]ServerConfig{}}
	var errs []error
	if globalPath != "" {
		if err := mergeConfigFile(&cfg, globalPath, "global"); err != nil {
			errs = append(errs, err)
		}
	}
	if workspaceRoot != "" {
		path := filepath.Join(workspaceRoot, ".mcp.json")
		if err := mergeConfigFile(&cfg, path, "workspace"); err != nil {
			errs = append(errs, err)
		}
	}
	for name, server := range cfg.Servers {
		cfg.Servers[name] = normalizeServerConfig(name, server)
	}
	fp := fingerprintConfig(cfg)
	return cfg, fp, errors.Join(errs...)
}

func mergeConfigFile(dst *Config, path string, source string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read MCP %s config %s: %w", source, path, err)
	}
	var raw configFile
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("parse MCP %s config %s: %w", source, path, err)
	}
	if dst.Servers == nil {
		dst.Servers = map[string]ServerConfig{}
	}
	for name, server := range raw.MCPServers {
		dst.Servers[name] = server
	}
	for name, server := range raw.MCP.Servers {
		dst.Servers[name] = server
	}
	return nil
}

func normalizeServerConfig(name string, cfg ServerConfig) ServerConfig {
	if cfg.Name == "" {
		cfg.Name = name
	}
	if cfg.Type == "" {
		if cfg.Command != "" {
			cfg.Type = TransportStdio
		} else if strings.TrimSpace(cfg.URL) != "" {
			cfg.Type = TransportHTTP
		}
	}
	cfg.Type = strings.ToLower(strings.TrimSpace(cfg.Type))
	if cfg.Exposure == "" {
		cfg.Exposure = ExposureDeferred
	}
	cfg.Exposure = strings.ToLower(strings.TrimSpace(cfg.Exposure))
	switch cfg.Exposure {
	case ExposureImmediate, ExposureDeferred, ExposureDisabled:
	default:
		cfg.Exposure = ExposureDeferred
	}
	if cfg.TimeoutMs <= 0 {
		cfg.TimeoutMs = DefaultTimeoutMs
	}
	// Default unknown/empty sources to "form" so legacy entries (hand-edited
	// mcp.json, older Karsa versions) open in the structured editor by default.
	switch strings.ToLower(strings.TrimSpace(cfg.Source)) {
	case SourceJSON:
		cfg.Source = SourceJSON
	default:
		cfg.Source = SourceForm
	}
	cfg.Command = expandEnvValue(cfg.Command)
	cfg.CWD = expandEnvValue(cfg.CWD)
	cfg.URL = expandEnvValue(cfg.URL)
	cfg.Env = expandEnvMap(cfg.Env)
	cfg.Headers = expandEnvMap(cfg.Headers)
	cfg.EnvHeaders = expandEnvHeaders(cfg.EnvHeaders)
	return cfg
}

func enabled(cfg ServerConfig) bool {
	return cfg.Enabled == nil || *cfg.Enabled
}

func expandEnvMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return values
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		out[k] = expandEnvValue(v)
	}
	return out
}

func expandEnvHeaders(values map[string]string) map[string]string {
	if len(values) == 0 {
		return values
	}
	out := make(map[string]string, len(values))
	for header, envName := range values {
		envName = strings.TrimSpace(envName)
		if envName == "" {
			continue
		}
		out[header] = os.Getenv(envName)
	}
	return out
}

func expandEnvValue(value string) string {
	if value == "" {
		return ""
	}
	return os.ExpandEnv(value)
}

func fingerprintConfig(cfg Config) string {
	redacted := Config{Servers: map[string]ServerConfig{}}
	names := make([]string, 0, len(cfg.Servers))
	for name := range cfg.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		server := cfg.Servers[name]
		server.Env = redactMapForFingerprint(server.Env)
		server.Headers = redactMapForFingerprint(server.Headers)
		server.EnvHeaders = redactMapForFingerprint(server.EnvHeaders)
		if server.OAuth != nil {
			oauth := *server.OAuth
			if oauth.ClientSecret != "" {
				oauth.ClientSecret = "<redacted>"
			}
			server.OAuth = &oauth
		}
		redacted.Servers[name] = server
	}
	data, _ := json.Marshal(redacted)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func redactMapForFingerprint(values map[string]string) map[string]string {
	if len(values) == 0 {
		return values
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		if isSecretKey(k) {
			out[k] = "<redacted>"
		} else {
			out[k] = v
		}
	}
	return out
}

func isSecretKey(key string) bool {
	key = strings.ToLower(key)
	return strings.Contains(key, "token") ||
		strings.Contains(key, "secret") ||
		strings.Contains(key, "password") ||
		strings.Contains(key, "authorization") ||
		strings.Contains(key, "api-key") ||
		strings.Contains(key, "apikey")
}
