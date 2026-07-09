package mcp

import (
	"encoding/json"
	"time"

	"github.com/jaylen/karsa/internal/types"
)

const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"
	TransportSSE   = "sse"

	ExposureImmediate = "immediate"
	ExposureDeferred  = "deferred"
	ExposureDisabled  = "disabled"

	StatusDisconnected = "disconnected"
	StatusConnecting   = "connecting"
	StatusConnected    = "connected"
	StatusError        = "error"
	StatusAuthRequired = "auth_required"

	DefaultTimeoutMs = 30_000

	// SourceForm / SourceJSON record how the user originally added a server.
	// The UI uses this to pick the matching edit dialog (form vs raw JSON).
	SourceForm = "form"
	SourceJSON = "json"
)

type ServerConfig = types.McpServerConfig
type OAuthConfig = types.McpOAuthConfig
type ServerStatus = types.McpServerStatus
type ToolInfo = types.McpToolInfo
type ResourceInfo = types.McpResourceInfo
type PromptInfo = types.McpPromptInfo
type PromptArgument = types.McpPromptArgument

type Config struct {
	Servers map[string]ServerConfig `json:"servers,omitempty"`
}

type Scope struct {
	ChatID     string
	WorkingDir string
	DataDir    string
}

type SearchResult struct {
	Tools   []ToolInfo `json:"tools"`
	Message string     `json:"message,omitempty"`
}

type AuthResult struct {
	Server  string `json:"server"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	URL     string `json:"url,omitempty"`
}

type ReadResourceResult struct {
	Server   string                 `json:"server"`
	URI      string                 `json:"uri"`
	Contents []ReadResourceContent  `json:"contents"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

type ReadResourceContent struct {
	URI      string `json:"uri"`
	MIMEType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	BlobPath string `json:"blobPath,omitempty"`
	Bytes    int    `json:"bytes,omitempty"`
}

type RenderPromptResult struct {
	Server   string                  `json:"server"`
	Name     string                  `json:"name"`
	Messages []RenderedPromptMessage `json:"messages"`
	Metadata map[string]interface{}  `json:"metadata,omitempty"`
}

type RenderedPromptMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type sessionKey struct {
	ChatID      string
	Workspace   string
	Fingerprint string
}

type toolEntry struct {
	Info         ToolInfo
	OriginalName string
	ServerName   string
	Schema       json.RawMessage
	ReadOnly     bool
}

type runtimeSnapshot struct {
	Status    ServerStatus
	Tools     []ToolInfo
	Resources []ResourceInfo
	Prompts   []PromptInfo
	UpdatedAt time.Time
}
