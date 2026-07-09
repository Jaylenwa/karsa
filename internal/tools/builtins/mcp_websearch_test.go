package builtins

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/types"
)

func TestParseMCPResponseJSON(t *testing.T) {
	body := []byte(`{"result":{"content":[{"type":"text","text":"hello results"}]}}`)
	got, err := parseMCPResponse(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "hello results" {
		t.Fatalf("got %q, want %q", got, "hello results")
	}
}

func TestParseMCPResponseSSE(t *testing.T) {
	body := []byte("event: message\n" +
		`data: {"result":{"content":[{"type":"text","text":"sse results"}]}}` + "\n\n")
	got, err := parseMCPResponse(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "sse results" {
		t.Fatalf("got %q, want %q", got, "sse results")
	}
}

func TestParseMCPResponseSkipsEmptyText(t *testing.T) {
	body := []byte(`{"result":{"content":[{"type":"text","text":""},{"type":"text","text":"second"}]}}`)
	got, err := parseMCPResponse(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "second" {
		t.Fatalf("got %q, want %q", got, "second")
	}
}

func TestSelectWebSearchProvider(t *testing.T) {
	tests := []struct {
		name   string
		chatID string
		cfg    types.WebSearchSettings
		want   string
	}{
		{"explicit exa", "x", types.WebSearchSettings{Provider: "exa"}, "exa"},
		{"explicit parallel", "x", types.WebSearchSettings{Provider: "parallel"}, "parallel"},
		{"parallel beats exa flag", "x", types.WebSearchSettings{EnableExa: true, EnableParallel: true}, "parallel"},
		{"enable exa flag", "x", types.WebSearchSettings{EnableExa: true}, "exa"},
		{"invalid provider falls through to flag", "x", types.WebSearchSettings{Provider: "bogus", EnableExa: true}, "exa"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := selectWebSearchProvider(tc.chatID, tc.cfg); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSelectWebSearchProviderHashStable(t *testing.T) {
	// With no override/flags the choice must be deterministic per chatID.
	cfg := types.WebSearchSettings{}
	first := selectWebSearchProvider("session-abc", cfg)
	for i := 0; i < 5; i++ {
		if got := selectWebSearchProvider("session-abc", cfg); got != first {
			t.Fatalf("unstable selection: got %q, want %q", got, first)
		}
	}
	if first != "exa" && first != "parallel" {
		t.Fatalf("unexpected provider %q", first)
	}
}

func TestMcpWebSearchSendsRequest(t *testing.T) {
	var gotBody mcpRequest
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":{"content":[{"type":"text","text":"ok"}]}}`))
	}))
	defer srv.Close()

	text, err := mcpWebSearch(
		context.Background(),
		srv.Client(),
		srv.URL,
		"web_search",
		map[string]interface{}{"objective": "golang"},
		map[string]string{"Authorization": "Bearer secret"},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if text != "ok" {
		t.Fatalf("got %q, want %q", text, "ok")
	}
	if gotBody.Method != "tools/call" || gotBody.Params.Name != "web_search" {
		t.Fatalf("unexpected request body: %+v", gotBody)
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("auth header not forwarded: %q", gotAuth)
	}
}

func TestMcpWebSearchHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	_, err := mcpWebSearch(context.Background(), srv.Client(), srv.URL, "web_search_exa", map[string]interface{}{}, nil)
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected HTTP 429 error, got %v", err)
	}
}
