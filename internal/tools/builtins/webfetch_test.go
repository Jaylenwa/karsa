package builtins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/tools"
)

func callWebFetch(t *testing.T, input map[string]interface{}) *tools.ToolResult {
	t.Helper()
	res, err := (&WebFetchTool{}).Call(context.Background(), input, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return res
}

func TestWebFetchMarkdownConversion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><body><h1>Title</h1><p>Hello <b>world</b></p></body></html>`))
	}))
	defer srv.Close()

	res := callWebFetch(t, map[string]interface{}{"url": srv.URL})
	out, _ := res.Output.(string)
	if !strings.Contains(out, "# Title") {
		t.Fatalf("expected markdown heading, got: %q", out)
	}
	if !strings.Contains(out, "world") {
		t.Fatalf("expected body text, got: %q", out)
	}
	if res.Metadata["format"] != "markdown" {
		t.Fatalf("expected markdown format metadata, got %v", res.Metadata["format"])
	}
}

func TestWebFetchTextFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>x</title><style>.a{}</style></head><body><p>visible</p><script>var x=1</script></body></html>`))
	}))
	defer srv.Close()

	res := callWebFetch(t, map[string]interface{}{"url": srv.URL, "format": "text"})
	out, _ := res.Output.(string)
	if !strings.Contains(out, "visible") {
		t.Fatalf("expected visible text, got: %q", out)
	}
	if strings.Contains(out, "var x=1") {
		t.Fatalf("script content should be stripped, got: %q", out)
	}
}

func TestWebFetchNonHTMLPassthrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"key":"value"}`))
	}))
	defer srv.Close()

	res := callWebFetch(t, map[string]interface{}{"url": srv.URL})
	out, _ := res.Output.(string)
	if out != `{"key":"value"}` {
		t.Fatalf("expected raw JSON passthrough, got: %q", out)
	}
}

func TestWebFetchRejectsNonHTTPURL(t *testing.T) {
	res := callWebFetch(t, map[string]interface{}{"url": "ftp://example.com/file"})
	if !res.IsError {
		t.Fatalf("expected error result for non-http url")
	}
}

func TestWebFetchRejectsImage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG..."))
	}))
	defer srv.Close()

	res := callWebFetch(t, map[string]interface{}{"url": srv.URL})
	if !res.IsError {
		t.Fatalf("expected error result for image content")
	}
}

func TestWebFetchCloudflareRetry(t *testing.T) {
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if r.Header.Get("User-Agent") == browserUA {
			w.Header().Set("cf-mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("blocked"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<p>recovered</p>`))
	}))
	defer srv.Close()

	res := callWebFetch(t, map[string]interface{}{"url": srv.URL, "format": "text"})
	out, _ := res.Output.(string)
	if !strings.Contains(out, "recovered") {
		t.Fatalf("expected fallback fetch to succeed, got: %q (err=%v)", out, res.IsError)
	}
	if attempts != 2 {
		t.Fatalf("expected 2 attempts (challenge + retry), got %d", attempts)
	}
}

func TestWebFetchCachesResults(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<p>cached body</p>`))
	}))
	defer srv.Close()

	tool := &WebFetchTool{}
	in := map[string]interface{}{"url": srv.URL, "format": "text"}

	res1, err := tool.Call(context.Background(), in, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res1.Metadata["cached"] != false {
		t.Fatalf("first fetch should not be cached, got %v", res1.Metadata["cached"])
	}

	res2, err := tool.Call(context.Background(), in, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res2.Metadata["cached"] != true {
		t.Fatalf("second fetch should be cached, got %v", res2.Metadata["cached"])
	}
	if hits != 1 {
		t.Fatalf("expected exactly 1 server hit, got %d", hits)
	}
	if res1.Output != res2.Output {
		t.Fatalf("cached output mismatch: %q vs %q", res1.Output, res2.Output)
	}
}

func TestWebFetchCacheKeyedByFormat(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<h1>Heading</h1>`))
	}))
	defer srv.Close()

	tool := &WebFetchTool{}
	_, _ = tool.Call(context.Background(), map[string]interface{}{"url": srv.URL, "format": "text"}, nil)
	_, _ = tool.Call(context.Background(), map[string]interface{}{"url": srv.URL, "format": "markdown"}, nil)
	if hits != 2 {
		t.Fatalf("different formats should not share a cache entry; got %d hits", hits)
	}
}

func TestWebFetchCacheExpiry(t *testing.T) {
	key := fetchCacheKey("https://example.test/x", "text")
	fetchCachePut(key, fetchCacheEntry{output: "stale", expiresAt: time.Now().Add(-time.Minute)})
	if _, ok := fetchCacheGet(key); ok {
		t.Fatalf("expired entry should not be returned")
	}
}

func TestResolveFetchTimeout(t *testing.T) {
	if d := resolveFetchTimeout(map[string]interface{}{}); d != webFetchDefaultTimeout {
		t.Fatalf("default: got %v", d)
	}
	if d := resolveFetchTimeout(map[string]interface{}{"timeout": float64(10)}); d.Seconds() != 10 {
		t.Fatalf("override: got %v", d)
	}
	if d := resolveFetchTimeout(map[string]interface{}{"timeout": float64(999)}); d != webFetchMaxTimeout {
		t.Fatalf("cap: got %v", d)
	}
}
