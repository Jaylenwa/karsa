package builtins

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// MCP endpoints for the supported web search providers. These public endpoints
// work without credentials; optional keys (see resolveWebSearchConfig) enhance
// rate limits and result quality.
const (
	exaMCPBase  = "https://mcp.exa.ai/mcp"
	parallelMCP = "https://search.parallel.ai/mcp"
)

// mcpRequest is the JSON-RPC envelope for an MCP "tools/call" invocation.
type mcpRequest struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      int           `json:"id"`
	Method  string        `json:"method"`
	Params  mcpCallParams `json:"params"`
}

type mcpCallParams struct {
	Name      string      `json:"name"`
	Arguments interface{} `json:"arguments"`
}

// mcpResponse mirrors the relevant subset of an MCP "tools/call" result.
type mcpResponse struct {
	Result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
}

// mcpWebSearch performs an MCP "tools/call" against the given endpoint and
// returns the first non-empty text block from the response. Optional headers
// (e.g. Authorization) are applied to the request.
func mcpWebSearch(
	ctx context.Context,
	client *http.Client,
	url string,
	toolName string,
	args interface{},
	headers map[string]string,
) (string, error) {
	payload, err := json.Marshal(mcpRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params:  mcpCallParams{Name: toolName, Arguments: args},
	})
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%s request failed: %w", toolName, err)
	}
	defer resp.Body.Close()

	// Cap the response to avoid pulling unbounded data into memory.
	const maxResponseBytes = 256 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s returned HTTP %d: %s", toolName, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return parseMCPResponse(body)
}

// parseMCPResponse extracts the first non-empty text block from an MCP
// response. The body may be a plain JSON object or a Server-Sent Events stream
// where each event is prefixed with "data: ".
func parseMCPResponse(body []byte) (string, error) {
	if text, ok := parseMCPPayload(bytes.TrimSpace(body)); ok {
		return text, nil
	}

	for _, line := range strings.Split(string(body), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		if text, ok := parseMCPPayload([]byte(strings.TrimPrefix(line, "data: "))); ok {
			return text, nil
		}
	}

	return "", nil
}

// parseMCPPayload decodes a single JSON payload and returns its first non-empty
// content text. The boolean is false when the payload is not a usable result.
func parseMCPPayload(payload []byte) (string, bool) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return "", false
	}

	var parsed mcpResponse
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return "", false
	}
	for _, item := range parsed.Result.Content {
		if item.Text != "" {
			return item.Text, true
		}
	}
	return "", false
}
