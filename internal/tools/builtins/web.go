package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
	"golang.org/x/net/html"
)

// WebSearchTool searches the web.
type WebSearchTool struct {
	tools.ToolDefaults
	httpClient *http.Client
}

// Name returns the unique name of the tool.
func (t *WebSearchTool) Name() string {
	return "WebSearch"
}

// Description returns a description of the tool.
func (t *WebSearchTool) Description(ctx context.Context) (string, error) {
	return "Allows searching the web and using results to inform responses. " +
		"Provides up-to-date information for current events and recent data. " +
		"Returns search result information formatted as search result blocks, including links as markdown hyperlinks. " +
		"Use this tool for accessing information beyond knowledge cutoff.\n" +
		"\n" +
		"CRITICAL REQUIREMENT - You MUST follow this:\n" +
		"- After answering the user's question, you MUST include a \"Sources:\" section at the end of your response\n" +
		"- In the Sources section, list all relevant URLs from the search results as markdown hyperlinks: [Title](URL)\n" +
		"- This is MANDATORY - never skip including sources in your response\n" +
		"\n" +
		"Usage notes:\n" +
		"- Domain filtering is supported to include or block specific websites\n" +
		"- Web search is only available in the US\n" +
		"\n" +
		"IMPORTANT - Use the correct year in search queries:\n" +
		"- The current month is April 2026. You MUST use this year when searching for recent information, documentation, or current events.", nil
}

// Category returns the tool category.
func (t *WebSearchTool) Category() tools.ToolCategory {
	return tools.CategoryWeb
}

// maxWebSearchResults caps the number of results requested from a provider.
const maxWebSearchResults = 20

// Call performs the web search via an MCP provider (Exa or Parallel).
func (t *WebSearchTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}

	query, ok := input["query"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: query")
	}
	queryStr, ok := query.(string)
	if !ok {
		return nil, fmt.Errorf("parameter 'query' must be a string")
	}

	cfg := resolveWebSearchConfig()
	chatID, _ := opts.Context["chatID"].(string)
	provider := selectWebSearchProvider(chatID, cfg)

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{
			Type:    "status",
			Message: fmt.Sprintf("Searching web (%s)", provider),
			Percent: 10,
		})
	}

	if t.httpClient == nil {
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		t.httpClient = &http.Client{Timeout: timeout}
	}

	text, err := t.search(ctx, provider, queryStr, chatID, input, cfg)
	if err != nil {
		return tools.NewToolError(fmt.Sprintf("Web search failed: %v", err)), nil
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "Search complete", Percent: 100})
	}

	if text == "" {
		text = "No search results found. Please try a different query."
	}

	result := tools.NewToolResult(text)
	result.Metadata = map[string]interface{}{"provider": provider}
	return result, nil
}

// search dispatches the query to the selected provider's MCP endpoint.
func (t *WebSearchTool) search(ctx context.Context, provider, query, chatID string, input map[string]interface{}, cfg types.WebSearchSettings) (string, error) {
	if provider == "parallel" {
		args := map[string]interface{}{
			"objective":      query,
			"search_queries": []string{query},
		}
		if chatID != "" {
			args["session_id"] = chatID
		}
		headers := map[string]string{"User-Agent": "Karsa/1.0"}
		if cfg.ParallelAPIKey != "" {
			headers["Authorization"] = "Bearer " + cfg.ParallelAPIKey
		}
		return mcpWebSearch(ctx, t.httpClient, parallelMCP, "web_search", args, headers)
	}

	args := map[string]interface{}{
		"query":      query,
		"type":       webStringInputOr(input, "type", "auto"),
		"numResults": numResults(input),
		"livecrawl":  webStringInputOr(input, "livecrawl", "fallback"),
	}
	endpoint := exaMCPBase
	if cfg.ExaAPIKey != "" {
		endpoint = exaMCPBase + "?exaApiKey=" + url.QueryEscape(cfg.ExaAPIKey)
	}
	return mcpWebSearch(ctx, t.httpClient, endpoint, "web_search_exa", args, nil)
}

// resolveWebSearchConfig loads WebSearch settings from the Karsa config file
// and applies environment variable overrides.
func resolveWebSearchConfig() types.WebSearchSettings {
	var cfg types.WebSearchSettings

	if data, err := os.ReadFile(filepath.Join(config.GetConfigDir(), "config.json")); err == nil {
		var settings types.SettingsJSON
		if json.Unmarshal(data, &settings) == nil {
			cfg = settings.WebSearch
		}
	}

	if v := os.Getenv("EXA_API_KEY"); v != "" {
		cfg.ExaAPIKey = v
	}
	if v := os.Getenv("PARALLEL_API_KEY"); v != "" {
		cfg.ParallelAPIKey = v
	}
	if v := os.Getenv("KARSA_WEBSEARCH_PROVIDER"); v != "" {
		cfg.Provider = v
	}
	if envBool("KARSA_ENABLE_EXA") {
		cfg.EnableExa = true
	}
	if envBool("KARSA_ENABLE_PARALLEL") {
		cfg.EnableParallel = true
	}

	return cfg
}

// selectWebSearchProvider picks a provider: an explicit override or enable flag
// wins; otherwise the choice is stable per-session via a hash of the chatID.
func selectWebSearchProvider(chatID string, cfg types.WebSearchSettings) string {
	switch cfg.Provider {
	case "exa", "parallel":
		return cfg.Provider
	}
	if cfg.EnableParallel {
		return "parallel"
	}
	if cfg.EnableExa {
		return "exa"
	}
	if hashString(chatID)%2 == 0 {
		return "exa"
	}
	return "parallel"
}

func hashString(s string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return h.Sum32()
}

func envBool(key string) bool {
	switch os.Getenv(key) {
	case "1", "true", "TRUE", "True":
		return true
	}
	return false
}

func numResults(input map[string]interface{}) int {
	n := 8
	switch v := input["num_results"].(type) {
	case float64:
		n = int(v)
	case int:
		n = v
	}
	if n <= 0 {
		n = 8
	}
	if n > maxWebSearchResults {
		n = maxWebSearchResults
	}
	return n
}

func webStringInputOr(input map[string]interface{}, key, fallback string) string {
	if s, ok := input[key].(string); ok && s != "" {
		return s
	}
	return fallback
}

// Schema returns the JSON schema for the tool's input.
func (t *WebSearchTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"query": map[string]interface{}{
				"type":        "string",
				"description": "The search query",
			},
			"num_results": map[string]interface{}{
				"type":        "number",
				"description": "Number of results to return (default: 8, max: 20)",
			},
			"type": map[string]interface{}{
				"type":        "string",
				"enum":        []string{"auto", "fast", "deep"},
				"description": "Search depth (Exa only): 'auto' (default), 'fast', or 'deep'",
			},
			"livecrawl": map[string]interface{}{
				"type":        "string",
				"enum":        []string{"fallback", "preferred"},
				"description": "Live crawl mode (Exa only): 'fallback' (default) or 'preferred'",
			},
		},
		"required": []string{"query"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *WebSearchTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *WebSearchTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

// WebFetchTool fetches web pages.
type WebFetchTool struct {
	tools.ToolDefaults
	httpClient *http.Client
}

// Name returns the unique name of the tool.
func (t *WebFetchTool) Name() string {
	return "WebFetch"
}

// Description returns a description of the tool.
func (t *WebFetchTool) Description(ctx context.Context) (string, error) {
	return "Fetches content from a URL and returns it as markdown, text, or raw HTML.\n" +
		"- Takes a URL and an optional format: 'markdown' (default), 'text', or 'html'\n" +
		"- HTML pages are converted to clean markdown by default\n" +
		"- Non-HTML responses (JSON, plain text, etc.) are returned as-is\n" +
		"- Use this tool to read documentation, articles, or any web page\n" +
		"\n" +
		"Usage notes:\n" +
		"- The URL must be a fully-formed http:// or https:// URL\n" +
		"- This tool is read-only and does not modify any files\n" +
		"- Large responses are truncated at 5MB\n" +
		"- Default timeout is 30s (max 120s), configurable via the 'timeout' parameter\n" +
		"- Includes a self-cleaning 15-minute cache for faster repeated fetches of the same URL\n" +
		"- For GitHub URLs, prefer using the gh CLI via Bash instead", nil
}

// Category returns the tool category.
func (t *WebFetchTool) Category() tools.ToolCategory {
	return tools.CategoryWeb
}

// Call fetches content from a URL and converts it to the requested format.
func (t *WebFetchTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}

	urlVal, ok := input["url"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: url")
	}
	urlStr, ok := urlVal.(string)
	if !ok {
		return nil, fmt.Errorf("parameter 'url' must be a string")
	}
	if !isHTTPURL(urlStr) {
		return tools.NewToolError("URL must be a fully-formed http:// or https:// URL"), nil
	}

	format := webStringInputOr(input, "format", "markdown")
	switch format {
	case "markdown", "text", "html":
	default:
		return tools.NewToolError(fmt.Sprintf("invalid format %q: must be 'markdown', 'text', or 'html'", format)), nil
	}

	cacheKey := fetchCacheKey(urlStr, format)
	if e, ok := fetchCacheGet(cacheKey); ok {
		if opts.OnProgress != nil {
			opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "Served from cache", Percent: 100})
		}
		return newFetchResult(urlStr, format, e, true), nil
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: "Fetching URL", Percent: 10})
	}

	if t.httpClient == nil {
		t.httpClient = &http.Client{}
	}

	fetchCtx, cancel := context.WithTimeout(ctx, resolveFetchTimeout(input))
	defer cancel()

	body, contentType, truncated, err := fetchURL(fetchCtx, t.httpClient, urlStr, format)
	if err != nil {
		return tools.NewToolError(fmt.Sprintf("Fetch failed: %v", err)), nil
	}

	entry := fetchCacheEntry{
		output:      convertContent(body, contentType, format),
		contentType: contentType,
		truncated:   truncated,
		expiresAt:   time.Now().Add(webFetchCacheTTL),
	}
	fetchCachePut(cacheKey, entry)

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "Fetch complete", Percent: 100})
	}

	return newFetchResult(urlStr, format, entry, false), nil
}

// newFetchResult builds a ToolResult from a (possibly cached) fetch entry.
func newFetchResult(url, format string, e fetchCacheEntry, cached bool) *tools.ToolResult {
	result := tools.NewToolResult(e.output)
	result.Metadata = map[string]interface{}{
		"url":          url,
		"content_type": e.contentType,
		"format":       format,
		"truncated":    e.truncated,
		"cached":       cached,
	}
	return result
}

// Schema returns the JSON schema for the tool's input.
func (t *WebFetchTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"url": map[string]interface{}{
				"type":        "string",
				"description": "The http:// or https:// URL to fetch",
			},
			"format": map[string]interface{}{
				"type":        "string",
				"enum":        []string{"markdown", "text", "html"},
				"description": "Output format. Defaults to 'markdown'.",
			},
			"timeout": map[string]interface{}{
				"type":        "number",
				"description": "Optional request timeout in seconds (default: 30, max: 120)",
			},
		},
		"required": []string{"url"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *WebFetchTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *WebFetchTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return tools.ReadOnlyPermissionSpec()
}

const (
	webFetchMaxBytes       = 5 * 1024 * 1024 // 5MB
	webFetchDefaultTimeout = 30 * time.Second
	webFetchMaxTimeout     = 120 * time.Second
	webFetchCacheTTL       = 15 * time.Minute
	// browserUA mimics a real browser so sites don't serve degraded content.
	browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

// fetchCacheEntry holds a previously fetched-and-converted response.
type fetchCacheEntry struct {
	output      string
	contentType string
	truncated   bool
	expiresAt   time.Time
}

// fetchCache is a process-wide, self-cleaning cache of WebFetch results keyed
// by url+format. Entries live for webFetchCacheTTL; expired entries are purged
// lazily on access. It lets repeated fetches of the same URL return instantly.
var (
	fetchCacheMu sync.Mutex
	fetchCache   = map[string]fetchCacheEntry{}
)

func fetchCacheKey(url, format string) string {
	return url + "\x00" + format
}

// fetchCacheGet returns a live cache entry, purging any expired entries first.
func fetchCacheGet(key string) (fetchCacheEntry, bool) {
	fetchCacheMu.Lock()
	defer fetchCacheMu.Unlock()
	now := time.Now()
	for k, v := range fetchCache {
		if now.After(v.expiresAt) {
			delete(fetchCache, k)
		}
	}
	e, ok := fetchCache[key]
	return e, ok
}

func fetchCachePut(key string, e fetchCacheEntry) {
	fetchCacheMu.Lock()
	defer fetchCacheMu.Unlock()
	fetchCache[key] = e
}

func isHTTPURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func resolveFetchTimeout(input map[string]interface{}) time.Duration {
	d := webFetchDefaultTimeout
	switch v := input["timeout"].(type) {
	case float64:
		d = time.Duration(v) * time.Second
	case int:
		d = time.Duration(v) * time.Second
	}
	if d <= 0 {
		d = webFetchDefaultTimeout
	}
	if d > webFetchMaxTimeout {
		d = webFetchMaxTimeout
	}
	return d
}

// fetchURL performs the GET, retrying with a fallback User-Agent when a
// Cloudflare challenge is detected. It returns the body (capped at 5MB), the
// response Content-Type, and whether the body was truncated.
func fetchURL(ctx context.Context, client *http.Client, target, format string) (string, string, bool, error) {
	resp, err := doFetch(ctx, client, target, format, browserUA)
	if err != nil {
		return "", "", false, err
	}
	if isCloudflareChallenge(resp) {
		resp.Body.Close()
		resp, err = doFetch(ctx, client, target, format, "Karsa/1.0")
		if err != nil {
			return "", "", false, err
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", false, fmt.Errorf("HTTP %d: %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	contentType := resp.Header.Get("Content-Type")
	if isUnsupportedContent(contentType) {
		return "", "", false, fmt.Errorf("unsupported content type: %s", contentType)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, webFetchMaxBytes+1))
	if err != nil {
		return "", "", false, fmt.Errorf("read body: %w", err)
	}
	truncated := len(data) > webFetchMaxBytes
	if truncated {
		data = data[:webFetchMaxBytes]
	}
	return string(data), contentType, truncated, nil
}

func doFetch(ctx context.Context, client *http.Client, target, format, userAgent string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", acceptHeader(format))
	return client.Do(req)
}

func acceptHeader(format string) string {
	switch format {
	case "text":
		return "text/plain;q=1.0, text/markdown;q=0.9, text/html;q=0.8, */*;q=0.1"
	case "html":
		return "text/html;q=1.0, application/xhtml+xml;q=0.9, text/plain;q=0.8, */*;q=0.1"
	default: // markdown
		return "text/markdown;q=1.0, text/plain;q=0.9, text/html;q=0.8, */*;q=0.1"
	}
}

// isCloudflareChallenge reports whether the response is a Cloudflare bot
// challenge, identified by a 403 status with the cf-mitigated header.
func isCloudflareChallenge(resp *http.Response) bool {
	return resp.StatusCode == http.StatusForbidden && resp.Header.Get("cf-mitigated") != ""
}

func isUnsupportedContent(contentType string) bool {
	ct := strings.ToLower(contentType)
	if ct == "" {
		return false
	}
	if strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/") {
		return true
	}
	switch {
	case strings.Contains(ct, "application/octet-stream"),
		strings.Contains(ct, "application/pdf"),
		strings.Contains(ct, "application/zip"),
		strings.Contains(ct, "font/"):
		return true
	}
	return false
}

// convertContent transforms an HTML body into the requested format. Non-HTML
// content is returned unchanged regardless of format.
func convertContent(body, contentType, format string) string {
	if !strings.Contains(strings.ToLower(contentType), "text/html") {
		return body
	}
	switch format {
	case "markdown":
		if md, err := htmltomarkdown.ConvertString(body); err == nil {
			return md
		}
		return body
	case "text":
		return extractText(body)
	default: // html
		return body
	}
}

// extractText strips tags and returns the visible text of an HTML document,
// skipping non-content elements like scripts and styles.
func extractText(htmlStr string) string {
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		return htmlStr
	}
	skip := map[string]bool{"script": true, "style": true, "noscript": true, "iframe": true, "head": true}
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && skip[n.Data] {
			return
		}
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return strings.TrimSpace(sb.String())
}
