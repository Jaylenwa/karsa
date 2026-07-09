package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func timeoutFromMs(ms int) time.Duration {
	if ms <= 0 {
		ms = DefaultTimeoutMs
	}
	return time.Duration(ms) * time.Millisecond
}

func mergedHeaders(cfg ServerConfig) map[string]string {
	headers := make(map[string]string, len(cfg.Headers)+len(cfg.EnvHeaders))
	for k, v := range cfg.Headers {
		headers[k] = v
	}
	for k, v := range cfg.EnvHeaders {
		headers[k] = v
	}
	return headers
}

func normalizeSchema(raw any) json.RawMessage {
	if raw == nil {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	data, err := json.Marshal(raw)
	if err != nil || len(data) == 0 || string(data) == "null" {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return json.RawMessage(data)
}

func artifactsDir(dataDir, chatID string) string {
	if dataDir == "" {
		home, _ := os.UserHomeDir()
		dataDir = filepath.Join(home, ".karsa")
	}
	if chatID == "" {
		chatID = "global"
	}
	return filepath.Join(dataDir, "mcp-artifacts", safeSegment(chatID))
}

func writeArtifact(dataDir, chatID, server, name, ext string, data []byte) (string, error) {
	dir := artifactsDir(dataDir, chatID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if ext == "" {
		ext = ".bin"
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	filename := fmt.Sprintf("%d_%s_%s%s", time.Now().UnixNano(), safeSegment(server), safeSegment(name), ext)
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, data, 0600); err != nil {
		return "", err
	}
	return path, nil
}

func extensionFromMIME(mimeType string) string {
	switch strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0])) {
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "audio/mpeg":
		return ".mp3"
	case "audio/wav":
		return ".wav"
	case "application/json":
		return ".json"
	case "text/plain":
		return ".txt"
	default:
		return ".bin"
	}
}

func ensureParent(path string) error {
	return os.MkdirAll(filepath.Dir(path), 0700)
}

func marshalIndented(value interface{}) ([]byte, error) {
	return json.MarshalIndent(value, "", "  ")
}

func writeFile0600(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}
