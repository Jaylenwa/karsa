package mcp

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestTokenStoreWrites0600(t *testing.T) {
	dir := t.TempDir()
	store := newTokenStore(dir)
	if err := store.set("remote", tokenRecord{AccessToken: "token"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "mcp-auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("mode = %v, want 0600", got)
	}
}

func TestPersistingTokenSourceWritesOAuthMetadata(t *testing.T) {
	dir := t.TempDir()
	store := newTokenStore(dir)
	cfg := &oauth2.Config{
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://auth.example/authorize",
			TokenURL: "https://auth.example/token",
		},
		RedirectURL: "http://127.0.0.1/callback",
		Scopes:      []string{"tools"},
	}
	source := &persistingTokenSource{
		base: oauth2.StaticTokenSource(&oauth2.Token{
			AccessToken:  "access",
			RefreshToken: "refresh",
			TokenType:    "Bearer",
			Expiry:       time.Now().Add(time.Hour),
		}),
		store:           store,
		server:          "remote",
		oauthConfig:     cfg,
		tokenAuthMethod: "client_secret_post",
	}
	if _, err := source.Token(); err != nil {
		t.Fatal(err)
	}
	record, ok := store.get("remote")
	if !ok {
		t.Fatal("token was not persisted")
	}
	if record.ClientID != "client-id" || record.ClientSecret != "client-secret" || record.TokenURL != "https://auth.example/token" {
		t.Fatalf("record missing OAuth metadata: %#v", record)
	}
}

func TestBackgroundOAuthAuthorizeDoesNotOpenBrowser(t *testing.T) {
	manager := NewManager(t.TempDir())
	opened := false
	manager.SetBrowserOpener(func(context.Context, string) {
		opened = true
	})
	handler := &karsaOAuthHandler{
		manager: manager,
		server:  "remote",
		cfg: ServerConfig{
			Name: "remote",
			Type: TransportHTTP,
			URL:  "https://example.com/mcp",
			OAuth: &OAuthConfig{
				Enabled: true,
			},
		},
		httpClient:  http.DefaultClient,
		openBrowser: false,
	}
	req, resp := syntheticAuthRequestResponse(handler.cfg)
	if err := handler.Authorize(context.Background(), req, resp); err == nil {
		t.Fatal("Authorize returned nil, want auth-required error")
	}
	if opened {
		t.Fatal("background authorization opened browser")
	}
}

func TestPreserveEmptySecrets(t *testing.T) {
	next := ServerConfig{
		Headers: map[string]string{"Authorization": ""},
		Env:     map[string]string{"API_TOKEN": ""},
		OAuth:   &OAuthConfig{Enabled: true, ClientID: "id"},
	}
	existing := ServerConfig{
		Headers: map[string]string{"Authorization": "Bearer old"},
		Env:     map[string]string{"API_TOKEN": "old-token"},
		OAuth:   &OAuthConfig{Enabled: true, ClientID: "id", ClientSecret: "old-secret"},
	}
	got := preserveEmptySecrets(next, existing)
	if got.Headers["Authorization"] != "Bearer old" || got.Env["API_TOKEN"] != "old-token" || got.OAuth.ClientSecret != "old-secret" {
		t.Fatalf("secrets not preserved: %#v", got)
	}
}

func TestOAuthCallbackListenConfigCustomLoopbackPath(t *testing.T) {
	host, port, path, err := oauthCallbackListenConfig("http://127.0.0.1:4321/custom/callback")
	if err != nil {
		t.Fatal(err)
	}
	if host != "127.0.0.1" || port != "4321" || path != "/custom/callback" {
		t.Fatalf("listen config = %q %q %q", host, port, path)
	}
}

func TestOAuthCallbackListenConfigRejectsNonLoopback(t *testing.T) {
	if _, _, _, err := oauthCallbackListenConfig("https://example.com/callback"); err == nil {
		t.Fatal("expected non-loopback redirect URL to be rejected")
	}
}
