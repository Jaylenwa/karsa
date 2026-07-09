package types

import "encoding/json"

// ============================================================================
// Elicitation
// ============================================================================

// ElicitRequest represents a request for user elicitation
type ElicitRequest struct {
	Message       string         `json:"message"`
	Terminated    bool           `json:"terminated,omitempty"`
	ActionOptions []ElicitAction `json:"action_options,omitempty"`
}

// ElicitAction represents an action option in an elicitation
type ElicitAction struct {
	Label  string `json:"label"`
	Action string `json:"action"`
}

// ============================================================================
// MCP Protocol Types
// ============================================================================

// JSONRPCRequest represents a JSON-RPC request
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
	ID      interface{}     `json:"id,omitempty"`
}

// JSONRPCResponse represents a JSON-RPC response
type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
	ID      interface{}     `json:"id,omitempty"`
}

// JSONRPCError represents a JSON-RPC error
type JSONRPCError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// ============================================================================
// Karsa MCP Configuration / UI Types
// ============================================================================

type McpSettings struct {
	Servers map[string]McpServerConfig `json:"servers,omitempty"`
}

type McpServerConfig struct {
	Name          string            `json:"name,omitempty"`
	Type          string            `json:"type,omitempty"` // stdio, http, sse
	Command       string            `json:"command,omitempty"`
	Args          []string          `json:"args,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	CWD           string            `json:"cwd,omitempty"`
	URL           string            `json:"url,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	EnvHeaders    map[string]string `json:"envHeaders,omitempty"`
	OAuth         *McpOAuthConfig   `json:"oauth,omitempty"`
	TimeoutMs     int               `json:"timeoutMs,omitempty"`
	Enabled       *bool             `json:"enabled,omitempty"`
	Exposure      string            `json:"exposure,omitempty"` // immediate, deferred, disabled
	ReadOnlyTools []string          `json:"readOnlyTools,omitempty"`
	Trusted       bool              `json:"trusted,omitempty"`
	// Source records how the user originally added this server ("json" via
	// the JSON import dialog, "form" via the structured editor). The UI uses
	// it to decide which edit dialog the gear button opens, so an entry that
	// came in as JSON stays editable as JSON and vice versa. Missing values
	// are treated as "form" by the normalizer (legacy data, hand-edited
	// mcp.json files, etc.) so they round-trip through the structured editor.
	Source string `json:"source,omitempty"`
}

type McpOAuthConfig struct {
	Enabled      bool     `json:"enabled,omitempty"`
	ClientID     string   `json:"clientId,omitempty"`
	ClientSecret string   `json:"clientSecret,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
	AuthURL      string   `json:"authUrl,omitempty"`
	TokenURL     string   `json:"tokenUrl,omitempty"`
	RedirectURL  string   `json:"redirectUrl,omitempty"`
}

type McpServerStatus struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	Enabled       bool   `json:"enabled"`
	Exposure      string `json:"exposure"`
	State         string `json:"state"`
	LastError     string `json:"lastError,omitempty"`
	ToolCount     int    `json:"toolCount,omitempty"`
	ResourceCount int    `json:"resourceCount,omitempty"`
	PromptCount   int    `json:"promptCount,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
	// Source mirrors McpServerConfig.Source so the UI can pick the right edit
	// dialog without an extra round-trip to GetMCPServerConfig.
	Source string `json:"source,omitempty"`
}

type McpToolInfo struct {
	Name         string          `json:"name"`
	Server       string          `json:"server"`
	OriginalName string          `json:"originalName"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"inputSchema,omitempty"`
	Exposure     string          `json:"exposure"`
	ReadOnly     bool            `json:"readOnly"`
}

type McpResourceInfo struct {
	Server      string `json:"server"`
	URI         string `json:"uri"`
	Name        string `json:"name,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MIMEType    string `json:"mimeType,omitempty"`
	Size        int64  `json:"size,omitempty"`
}

type McpPromptInfo struct {
	Server      string              `json:"server"`
	Name        string              `json:"name"`
	CommandName string              `json:"commandName"`
	Title       string              `json:"title,omitempty"`
	Description string              `json:"description,omitempty"`
	Arguments   []McpPromptArgument `json:"arguments,omitempty"`
}

type McpPromptArgument struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}
