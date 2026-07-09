package mcp

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"
)

const (
	oauthCallbackTimeout = 5 * time.Minute
)

type tokenRecord struct {
	AccessToken     string    `json:"access_token,omitempty"`
	RefreshToken    string    `json:"refresh_token,omitempty"`
	TokenType       string    `json:"token_type,omitempty"`
	Expiry          time.Time `json:"expiry,omitempty"`
	ClientID        string    `json:"client_id,omitempty"`
	ClientSecret    string    `json:"client_secret,omitempty"`
	AuthURL         string    `json:"auth_url,omitempty"`
	TokenURL        string    `json:"token_url,omitempty"`
	RedirectURL     string    `json:"redirect_url,omitempty"`
	Scopes          []string  `json:"scopes,omitempty"`
	TokenAuthMethod string    `json:"token_auth_method,omitempty"`
	UpdatedAt       time.Time `json:"updated_at,omitempty"`
}

type tokenStore struct {
	mu     sync.RWMutex
	path   string
	tokens map[string]tokenRecord
}

func newTokenStore(dataDir string) *tokenStore {
	return &tokenStore{
		path:   filepath.Join(dataDir, "mcp-auth.json"),
		tokens: map[string]tokenRecord{},
	}
}

func (s *tokenStore) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return json.Unmarshal(data, &s.tokens)
}

func (s *tokenStore) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.tokens, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0600)
}

func (s *tokenStore) get(server string) (tokenRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tok, ok := s.tokens[server]
	return tok, ok
}

func (s *tokenStore) set(server string, tok tokenRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tok.UpdatedAt = time.Now()
	s.tokens[server] = tok
	return s.saveLocked()
}

func (s *tokenStore) delete(server string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tokens, server)
	return s.saveLocked()
}

func (m *Manager) StartAuth(ctxScope Scope, server string) (AuthResult, error) {
	cfg, _, err := m.serverConfig(ctxScope, server)
	if err != nil {
		return AuthResult{Server: server, Status: StatusError, Message: err.Error()}, err
	}
	if cfg.OAuth == nil || !cfg.OAuth.Enabled {
		return AuthResult{
			Server:  server,
			Status:  StatusDisconnected,
			Message: "OAuth is not enabled for this MCP server",
		}, nil
	}
	handler, err := m.newOAuthHandler(server, cfg, true)
	if err != nil {
		return AuthResult{Server: server, Status: StatusError, Message: redactSecrets(err.Error())}, err
	}
	req, resp := syntheticAuthRequestResponse(cfg)
	authCtx, cancel := context.WithTimeout(context.Background(), oauthCallbackTimeout)
	defer cancel()
	if err := handler.Authorize(authCtx, req, resp); err != nil {
		msg := redactSecrets(err.Error())
		return AuthResult{Server: server, Status: StatusAuthRequired, Message: msg}, err
	}
	_ = m.Restart(context.Background(), ctxScope, server)
	return AuthResult{Server: server, Status: StatusConnected, Message: "OAuth authentication complete"}, nil
}

func (m *Manager) Logout(ctxScope Scope, server string) (AuthResult, error) {
	if server == "" {
		return AuthResult{}, fmt.Errorf("server is required")
	}
	if m.tokens != nil {
		if err := m.tokens.delete(server); err != nil {
			return AuthResult{Server: server, Status: StatusError, Message: err.Error()}, err
		}
	}
	_ = m.Disconnect(ctxScope, server)
	return AuthResult{Server: server, Status: StatusDisconnected, Message: "logged out"}, nil
}

func (m *Manager) newOAuthHandler(server string, cfg ServerConfig, openBrowser bool) (*karsaOAuthHandler, error) {
	if cfg.OAuth == nil || !cfg.OAuth.Enabled {
		return nil, nil
	}
	httpClient := httpClientWithHeaders(mergedHeaders(cfg), cfg.TimeoutMs)
	return &karsaOAuthHandler{
		manager:     m,
		server:      server,
		cfg:         cfg,
		httpClient:  httpClient,
		openBrowser: openBrowser,
	}, nil
}

type karsaOAuthHandler struct {
	mu          sync.Mutex
	manager     *Manager
	server      string
	cfg         ServerConfig
	httpClient  *http.Client
	openBrowser bool
	tokenSource oauth2.TokenSource
}

var _ auth.OAuthHandler = (*karsaOAuthHandler)(nil)

func (h *karsaOAuthHandler) TokenSource(ctx context.Context) (oauth2.TokenSource, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tokenSource != nil {
		return h.tokenSource, nil
	}
	if h.manager == nil || h.manager.tokens == nil {
		return nil, nil
	}
	record, ok := h.manager.tokens.get(h.server)
	if !ok || record.AccessToken == "" {
		return nil, nil
	}
	token := tokenFromRecord(record)
	if token.RefreshToken == "" {
		h.tokenSource = oauth2.StaticTokenSource(token)
		return h.tokenSource, nil
	}
	cfg, err := h.oauth2ConfigFromRecord(record)
	if err != nil {
		h.tokenSource = oauth2.StaticTokenSource(token)
		return h.tokenSource, nil
	}
	clientCtx := context.WithValue(ctx, oauth2.HTTPClient, h.httpClient)
	h.tokenSource = &persistingTokenSource{
		base:            cfg.TokenSource(clientCtx, token),
		store:           h.manager.tokens,
		server:          h.server,
		oauthConfig:     cfg,
		tokenAuthMethod: firstNonEmpty(record.TokenAuthMethod, "auto"),
	}
	return h.tokenSource, nil
}

func (h *karsaOAuthHandler) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	if resp != nil {
		defer drainAndClose(resp.Body)
	}
	if h.cfg.OAuth == nil || !h.cfg.OAuth.Enabled {
		return fmt.Errorf("OAuth is not enabled for MCP server %s", h.server)
	}
	if !h.openBrowser {
		if h.manager != nil {
			h.manager.emit("mcp:auth_required", AuthRequiredEvent{
				Server: h.server,
				Host:   urlHost(h.cfg.URL),
			})
		}
		return fmt.Errorf("OAuth authorization required for %s; open the server in MCP Settings and choose Auth", h.server)
	}
	prm, asm, err := h.discover(ctx, req, resp)
	if err != nil {
		return err
	}
	if asm == nil {
		return fmt.Errorf("authorization server metadata was not found")
	}
	redirectURL := strings.TrimSpace(h.cfg.OAuth.RedirectURL)
	callbackServer := (*localOAuthCallbackServer)(nil)
	callbackServer, err = startLocalOAuthCallbackServer(redirectURL)
	if err != nil {
		return err
	}
	defer callbackServer.Close()
	redirectURL = callbackServer.RedirectURL()
	clientConfig, err := h.resolveClientConfig(ctx, asm, redirectURL)
	if err != nil {
		return err
	}
	scopes := h.resolveScopes(resp, prm)
	cfg := &oauth2.Config{
		ClientID:     clientConfig.clientID,
		ClientSecret: clientConfig.clientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:   firstNonEmpty(h.cfg.OAuth.AuthURL, asm.AuthorizationEndpoint),
			TokenURL:  firstNonEmpty(h.cfg.OAuth.TokenURL, asm.TokenEndpoint),
			AuthStyle: clientConfig.authStyle,
		},
		RedirectURL: redirectURL,
		Scopes:      scopes,
	}
	if cfg.Endpoint.AuthURL == "" || cfg.Endpoint.TokenURL == "" {
		return fmt.Errorf("OAuth authUrl and tokenUrl are required")
	}
	codeVerifier := oauth2.GenerateVerifier()
	state, err := randomURLSafe(32)
	if err != nil {
		return err
	}
	resource := ""
	if prm != nil {
		resource = prm.Resource
	}
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(codeVerifier)}
	if resource != "" {
		opts = append(opts, oauth2.SetAuthURLParam("resource", resource))
	}
	authURL := cfg.AuthCodeURL(state, opts...)
	if h.manager != nil {
		h.manager.emit("mcp:auth_required", AuthRequiredEvent{
			Server: h.server,
			URL:    authURL,
			Host:   urlHost(authURL),
		})
	}
	if !h.openBrowser {
		return fmt.Errorf("OAuth authorization required for %s; open the auth URL from Settings", h.server)
	}
	if h.manager == nil || !h.manager.openBrowser(ctx, authURL) {
		return fmt.Errorf("OAuth authorization URL is ready: %s", authURL)
	}
	var codeResult oauthCallbackResult
	codeResult, err = callbackServer.Wait(ctx)
	if err != nil {
		return err
	}
	if codeResult.State != state {
		return fmt.Errorf("OAuth state mismatch")
	}
	exchangeOpts := []oauth2.AuthCodeOption{oauth2.VerifierOption(codeVerifier)}
	if resource != "" {
		exchangeOpts = append(exchangeOpts, oauth2.SetAuthURLParam("resource", resource))
	}
	clientCtx := context.WithValue(ctx, oauth2.HTTPClient, h.httpClient)
	token, err := cfg.Exchange(clientCtx, codeResult.Code, exchangeOpts...)
	if err != nil {
		return fmt.Errorf("token exchange failed: %w", err)
	}
	if h.manager != nil && h.manager.tokens != nil {
		if err := h.manager.tokens.set(h.server, recordFromTokenWithOAuth(token, cfg, clientConfig.tokenAuthMethod)); err != nil {
			return err
		}
	}
	h.mu.Lock()
	h.tokenSource = &persistingTokenSource{
		base:            cfg.TokenSource(clientCtx, token),
		store:           h.manager.tokens,
		server:          h.server,
		oauthConfig:     cfg,
		tokenAuthMethod: clientConfig.tokenAuthMethod,
	}
	h.mu.Unlock()
	if h.manager != nil {
		h.manager.emit("mcp:status_changed", map[string]interface{}{"server": h.server, "state": StatusConnected})
	}
	return nil
}

func (h *karsaOAuthHandler) oauth2ConfigFromRecord(record tokenRecord) (*oauth2.Config, error) {
	if h.cfg.OAuth == nil {
		return nil, fmt.Errorf("OAuth config missing")
	}
	tokenURL := firstNonEmpty(record.TokenURL, h.cfg.OAuth.TokenURL)
	if tokenURL == "" {
		return nil, fmt.Errorf("OAuth tokenUrl missing")
	}
	return &oauth2.Config{
		ClientID:     firstNonEmpty(record.ClientID, h.cfg.OAuth.ClientID),
		ClientSecret: firstNonEmpty(record.ClientSecret, h.cfg.OAuth.ClientSecret),
		Endpoint: oauth2.Endpoint{
			AuthURL:   firstNonEmpty(record.AuthURL, h.cfg.OAuth.AuthURL),
			TokenURL:  tokenURL,
			AuthStyle: authMethodToStyleLocal(firstNonEmpty(record.TokenAuthMethod, "auto")),
		},
		RedirectURL: firstNonEmpty(record.RedirectURL, h.cfg.OAuth.RedirectURL),
		Scopes:      firstNonEmptySlice(record.Scopes, h.cfg.OAuth.Scopes),
	}, nil
}

func (h *karsaOAuthHandler) discover(ctx context.Context, req *http.Request, resp *http.Response) (*oauthex.ProtectedResourceMetadata, *oauthex.AuthServerMeta, error) {
	if h.cfg.OAuth != nil && h.cfg.OAuth.AuthURL != "" && h.cfg.OAuth.TokenURL != "" {
		issuer := authIssuerFromEndpoint(h.cfg.OAuth.AuthURL)
		return &oauthex.ProtectedResourceMetadata{
				Resource:             h.cfg.URL,
				AuthorizationServers: []string{issuer},
				ScopesSupported:      h.cfg.OAuth.Scopes,
			}, &oauthex.AuthServerMeta{
				Issuer:                            issuer,
				AuthorizationEndpoint:             h.cfg.OAuth.AuthURL,
				TokenEndpoint:                     h.cfg.OAuth.TokenURL,
				TokenEndpointAuthMethodsSupported: []string{"client_secret_post", "client_secret_basic", "none"},
				CodeChallengeMethodsSupported:     []string{"S256"},
			}, nil
	}
	var challenges []oauthex.Challenge
	if resp != nil {
		parsed, err := oauthex.ParseWWWAuthenticate(resp.Header[http.CanonicalHeaderKey("WWW-Authenticate")])
		if err == nil {
			challenges = parsed
		}
	}
	resourceURL := h.cfg.URL
	if req != nil && req.URL != nil {
		resourceURL = req.URL.String()
	}
	prm, err := discoverProtectedResourceMetadata(ctx, challenges, resourceURL, h.httpClient)
	if err != nil {
		return nil, nil, err
	}
	if prm == nil || len(prm.AuthorizationServers) == 0 {
		return nil, nil, fmt.Errorf("protected resource metadata has no authorization servers")
	}
	asm, err := auth.GetAuthServerMetadata(ctx, prm.AuthorizationServers[0], h.httpClient)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get authorization server metadata: %w", err)
	}
	if asm == nil {
		issuer := strings.TrimRight(prm.AuthorizationServers[0], "/")
		asm = &oauthex.AuthServerMeta{
			Issuer:                issuer,
			AuthorizationEndpoint: issuer + "/authorize",
			TokenEndpoint:         issuer + "/token",
			RegistrationEndpoint:  issuer + "/register",
		}
	}
	return prm, asm, nil
}

type resolvedOAuthClientConfig struct {
	clientID        string
	clientSecret    string
	authStyle       oauth2.AuthStyle
	tokenAuthMethod string
}

func (h *karsaOAuthHandler) resolveClientConfig(ctx context.Context, asm *oauthex.AuthServerMeta, redirectURL string) (*resolvedOAuthClientConfig, error) {
	if h.cfg.OAuth != nil && h.cfg.OAuth.ClientID != "" {
		return &resolvedOAuthClientConfig{
			clientID:        h.cfg.OAuth.ClientID,
			clientSecret:    h.cfg.OAuth.ClientSecret,
			authStyle:       selectTokenAuthMethodLocal(asm.TokenEndpointAuthMethodsSupported),
			tokenAuthMethod: tokenAuthMethodLocal(asm.TokenEndpointAuthMethodsSupported, h.cfg.OAuth.ClientSecret == ""),
		}, nil
	}
	if asm.RegistrationEndpoint == "" {
		return nil, fmt.Errorf("OAuth clientId is required because the authorization server does not advertise dynamic client registration")
	}
	meta := &oauthex.ClientRegistrationMetadata{
		RedirectURIs:            []string{redirectURL},
		TokenEndpointAuthMethod: "none",
		GrantTypes:              []string{"authorization_code", "refresh_token"},
		ResponseTypes:           []string{"code"},
		ClientName:              "Karsa",
		Scope:                   strings.Join(h.cfg.OAuth.Scopes, " "),
	}
	reg, err := oauthex.RegisterClient(ctx, asm.RegistrationEndpoint, meta, h.httpClient)
	if err != nil {
		return nil, fmt.Errorf("dynamic client registration failed: %w", err)
	}
	authStyle := authMethodToStyleLocal(reg.TokenEndpointAuthMethod)
	if reg.TokenEndpointAuthMethod == "" {
		authStyle = oauth2.AuthStyleInParams
	}
	return &resolvedOAuthClientConfig{
		clientID:        reg.ClientID,
		clientSecret:    reg.ClientSecret,
		authStyle:       authStyle,
		tokenAuthMethod: firstNonEmpty(reg.TokenEndpointAuthMethod, "none"),
	}, nil
}

func (h *karsaOAuthHandler) resolveScopes(resp *http.Response, prm *oauthex.ProtectedResourceMetadata) []string {
	if h.cfg.OAuth != nil && len(h.cfg.OAuth.Scopes) > 0 {
		return h.cfg.OAuth.Scopes
	}
	if resp != nil {
		challenges, err := oauthex.ParseWWWAuthenticate(resp.Header[http.CanonicalHeaderKey("WWW-Authenticate")])
		if err == nil {
			if scopes := scopesFromChallengesLocal(challenges); len(scopes) > 0 {
				return scopes
			}
		}
	}
	if prm != nil && len(prm.ScopesSupported) > 0 {
		return prm.ScopesSupported
	}
	return nil
}

type persistingTokenSource struct {
	mu              sync.Mutex
	base            oauth2.TokenSource
	store           *tokenStore
	server          string
	oauthConfig     *oauth2.Config
	tokenAuthMethod string
	last            string
}

func (s *persistingTokenSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, err := s.base.Token()
	if err != nil {
		return nil, err
	}
	if token == nil {
		return nil, nil
	}
	signature := token.AccessToken + "|" + token.RefreshToken + "|" + token.Expiry.UTC().Format(time.RFC3339Nano)
	if s.store != nil && signature != s.last {
		if err := s.store.set(s.server, recordFromTokenWithOAuth(token, s.oauthConfig, s.tokenAuthMethod)); err != nil {
			return nil, err
		}
		s.last = signature
	}
	return token, nil
}

type localOAuthCallbackServer struct {
	server *http.Server
	ln     net.Listener
	path   string
	result chan oauthCallbackResult
	once   sync.Once
}

type oauthCallbackResult struct {
	Code  string
	State string
	Err   error
}

func startLocalOAuthCallbackServer(redirectURL string) (*localOAuthCallbackServer, error) {
	host, port, path, err := oauthCallbackListenConfig(redirectURL)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, err
	}
	cb := &localOAuthCallbackServer{
		ln:     ln,
		path:   path,
		result: make(chan oauthCallbackResult, 1),
	}
	mux := http.NewServeMux()
	mux.HandleFunc(path, cb.handle)
	cb.server = &http.Server{Handler: mux}
	go func() {
		if err := cb.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			cb.result <- oauthCallbackResult{Err: err}
		}
	}()
	return cb, nil
}

func oauthCallbackListenConfig(redirectURL string) (string, string, string, error) {
	host := "127.0.0.1"
	port := "0"
	path := "/callback"
	if strings.TrimSpace(redirectURL) == "" {
		return host, port, path, nil
	}
	parsed, err := url.Parse(redirectURL)
	if err != nil {
		return "", "", "", fmt.Errorf("invalid OAuth redirectUrl: %w", err)
	}
	if parsed.Scheme != "http" || !isLoopbackHost(parsed.Hostname()) {
		return "", "", "", fmt.Errorf("OAuth redirectUrl must be an http loopback URL")
	}
	host = parsed.Hostname()
	port = parsed.Port()
	if port == "" {
		return "", "", "", fmt.Errorf("OAuth redirectUrl must include a port")
	}
	if parsed.Path != "" {
		path = parsed.Path
	}
	return host, port, path, nil
}

func (s *localOAuthCallbackServer) RedirectURL() string {
	return "http://" + s.ln.Addr().String() + s.path
}

func (s *localOAuthCallbackServer) Wait(ctx context.Context) (oauthCallbackResult, error) {
	select {
	case result := <-s.result:
		if result.Err != nil {
			return result, result.Err
		}
		if result.Code == "" {
			return result, fmt.Errorf("OAuth callback did not include a code")
		}
		return result, nil
	case <-ctx.Done():
		return oauthCallbackResult{}, ctx.Err()
	case <-time.After(oauthCallbackTimeout):
		return oauthCallbackResult{}, fmt.Errorf("OAuth callback timed out")
	}
}

func (s *localOAuthCallbackServer) Close() {
	s.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = s.server.Shutdown(ctx)
	})
}

func (s *localOAuthCallbackServer) handle(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	result := oauthCallbackResult{
		Code:  q.Get("code"),
		State: q.Get("state"),
	}
	if errText := q.Get("error"); errText != "" {
		result.Err = fmt.Errorf("OAuth authorization failed: %s", errText)
	}
	select {
	case s.result <- result:
	default:
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, "<!doctype html><html><body><h1>Karsa MCP authentication complete</h1><p>You can return to Karsa.</p></body></html>")
}

func syntheticAuthRequestResponse(cfg ServerConfig) (*http.Request, *http.Response) {
	rawURL := cfg.URL
	if rawURL == "" && cfg.OAuth != nil && cfg.OAuth.AuthURL != "" {
		rawURL = cfg.OAuth.AuthURL
	}
	if rawURL == "" {
		rawURL = "http://127.0.0.1/mcp"
	}
	req, _ := http.NewRequest(http.MethodPost, rawURL, nil)
	resp := &http.Response{
		StatusCode: http.StatusUnauthorized,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader("")),
	}
	return req, resp
}

func discoverProtectedResourceMetadata(ctx context.Context, challenges []oauthex.Challenge, resourceURL string, client *http.Client) (*oauthex.ProtectedResourceMetadata, error) {
	for _, candidate := range protectedResourceMetadataURLsLocal(resourceMetadataURLFromChallengesLocal(challenges), resourceURL) {
		prm, err := oauthex.GetProtectedResourceMetadata(ctx, candidate.URL, candidate.Resource, client)
		if err != nil {
			continue
		}
		if prm != nil {
			return prm, nil
		}
	}
	u, err := url.Parse(resourceURL)
	if err != nil {
		return nil, err
	}
	u.Path = ""
	return &oauthex.ProtectedResourceMetadata{
		AuthorizationServers: []string{strings.TrimRight(u.String(), "/")},
		Resource:             resourceURL,
	}, nil
}

type prmURLLocal struct {
	URL      string
	Resource string
}

func protectedResourceMetadataURLsLocal(metadataURL, resourceURL string) []prmURLLocal {
	var urls []prmURLLocal
	if metadataURL != "" {
		urls = append(urls, prmURLLocal{URL: metadataURL, Resource: resourceURL})
	}
	ru, err := url.Parse(resourceURL)
	if err != nil {
		return urls
	}
	mu := *ru
	mu.Path = "/.well-known/oauth-protected-resource/" + strings.TrimLeft(ru.Path, "/")
	urls = append(urls, prmURLLocal{URL: mu.String(), Resource: resourceURL})
	mu.Path = "/.well-known/oauth-protected-resource"
	ru.Path = ""
	urls = append(urls, prmURLLocal{URL: mu.String(), Resource: ru.String()})
	return urls
}

func resourceMetadataURLFromChallengesLocal(cs []oauthex.Challenge) string {
	for _, c := range cs {
		if u := c.Params["resource_metadata"]; u != "" {
			return u
		}
	}
	return ""
}

func scopesFromChallengesLocal(cs []oauthex.Challenge) []string {
	for _, c := range cs {
		if c.Scheme == "bearer" && c.Params["scope"] != "" {
			return strings.Fields(c.Params["scope"])
		}
	}
	return nil
}

func selectTokenAuthMethodLocal(supported []string) oauth2.AuthStyle {
	preferred := []string{"client_secret_post", "client_secret_basic", "none"}
	for _, method := range preferred {
		for _, value := range supported {
			if value == method {
				return authMethodToStyleLocal(method)
			}
		}
	}
	return oauth2.AuthStyleAutoDetect
}

func authMethodToStyleLocal(method string) oauth2.AuthStyle {
	switch method {
	case "client_secret_post", "none":
		return oauth2.AuthStyleInParams
	case "client_secret_basic":
		return oauth2.AuthStyleInHeader
	case "auto":
		return oauth2.AuthStyleAutoDetect
	default:
		return oauth2.AuthStyleAutoDetect
	}
}

func tokenAuthMethodLocal(supported []string, public bool) string {
	if public {
		for _, value := range supported {
			if value == "none" {
				return "none"
			}
		}
		return "none"
	}
	for _, preferred := range []string{"client_secret_post", "client_secret_basic"} {
		for _, value := range supported {
			if value == preferred {
				return preferred
			}
		}
	}
	return "auto"
}

func tokenFromRecord(record tokenRecord) *oauth2.Token {
	tokenType := record.TokenType
	if tokenType == "" {
		tokenType = "Bearer"
	}
	return &oauth2.Token{
		AccessToken:  record.AccessToken,
		RefreshToken: record.RefreshToken,
		TokenType:    tokenType,
		Expiry:       record.Expiry,
	}
}

func recordFromTokenWithOAuth(token *oauth2.Token, cfg *oauth2.Config, tokenAuthMethod string) tokenRecord {
	if token == nil {
		return tokenRecord{}
	}
	tokenType := token.TokenType
	if tokenType == "" {
		tokenType = "Bearer"
	}
	record := tokenRecord{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		TokenType:    tokenType,
		Expiry:       token.Expiry,
	}
	if cfg != nil {
		record.ClientID = cfg.ClientID
		record.ClientSecret = cfg.ClientSecret
		record.AuthURL = cfg.Endpoint.AuthURL
		record.TokenURL = cfg.Endpoint.TokenURL
		record.RedirectURL = cfg.RedirectURL
		record.Scopes = cfg.Scopes
	}
	record.TokenAuthMethod = tokenAuthMethod
	return record
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func firstNonEmptySlice(values ...[]string) []string {
	for _, value := range values {
		if len(value) > 0 {
			return value
		}
	}
	return nil
}

func randomURLSafe(bytesLen int) (string, error) {
	buf := make([]byte, bytesLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func authIssuerFromEndpoint(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	path := strings.TrimRight(u.Path, "/")
	for _, suffix := range []string{"/authorize", "/oauth/authorize"} {
		if strings.HasSuffix(path, suffix) {
			u.Path = strings.TrimSuffix(path, suffix)
			return strings.TrimRight(u.String(), "/")
		}
	}
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/")
}

func urlHost(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Host
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func redactServerConfigForUI(cfg ServerConfig) ServerConfig {
	if cfg.OAuth != nil && cfg.OAuth.ClientSecret != "" {
		oauth := *cfg.OAuth
		oauth.ClientSecret = ""
		cfg.OAuth = &oauth
	}
	cfg.Headers = redactSecretMap(cfg.Headers)
	cfg.Env = redactSecretMap(cfg.Env)
	cfg.EnvHeaders = redactSecretMap(cfg.EnvHeaders)
	return cfg
}

func redactSecretMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return values
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		if isSecretKey(k) {
			out[k] = ""
		} else {
			out[k] = v
		}
	}
	return out
}

func preserveEmptySecrets(next ServerConfig, existing ServerConfig) ServerConfig {
	next.Headers = preserveEmptySecretMap(next.Headers, existing.Headers)
	next.Env = preserveEmptySecretMap(next.Env, existing.Env)
	next.EnvHeaders = preserveEmptySecretMap(next.EnvHeaders, existing.EnvHeaders)
	if next.OAuth != nil && existing.OAuth != nil && next.OAuth.ClientSecret == "" {
		oauth := *next.OAuth
		oauth.ClientSecret = existing.OAuth.ClientSecret
		next.OAuth = &oauth
	}
	return next
}

func preserveEmptySecretMap(next map[string]string, existing map[string]string) map[string]string {
	if len(next) == 0 || len(existing) == 0 {
		return next
	}
	out := make(map[string]string, len(next))
	for key, value := range next {
		if value == "" && isSecretKey(key) {
			out[key] = existing[key]
		} else {
			out[key] = value
		}
	}
	return out
}

func redactSecrets(value string) string {
	if strings.TrimSpace(value) == "" {
		return value
	}
	return strings.ReplaceAll(value, "\n", " ")
}

type AuthRequiredEvent struct {
	Server string `json:"server"`
	URL    string `json:"url"`
	Host   string `json:"host,omitempty"`
}
