package mcp

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"
)

type headerRoundTripper struct {
	base    http.RoundTripper
	headers map[string]string
}

func (rt headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	for key, value := range rt.headers {
		if value == "" {
			continue
		}
		cloned.Header.Set(key, value)
	}
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(cloned)
}

func httpClientWithHeaders(headers map[string]string, timeoutMs int) *http.Client {
	if len(headers) == 0 && timeoutMs <= 0 {
		return http.DefaultClient
	}
	return &http.Client{
		Transport: headerRoundTripper{headers: headers},
		Timeout:   timeoutFromMs(timeoutMs),
	}
}

type oauthRoundTripper struct {
	base    http.RoundTripper
	handler auth.OAuthHandler
}

func (rt oauthRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	if rt.handler != nil {
		ts, err := rt.handler.TokenSource(req.Context())
		if err != nil {
			return nil, err
		}
		if ts != nil {
			token, err := ts.Token()
			if err != nil {
				return nil, err
			}
			if token != nil && token.AccessToken != "" {
				cloned.Header.Set("Authorization", "Bearer "+token.AccessToken)
			}
		}
	}
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(cloned)
}

func httpClientWithHeadersAndOAuth(headers map[string]string, timeoutMs int, handler auth.OAuthHandler) *http.Client {
	base := http.RoundTripper(headerRoundTripper{headers: headers})
	if handler != nil {
		base = oauthRoundTripper{base: base, handler: handler}
	}
	return &http.Client{
		Transport: base,
		Timeout:   timeoutFromMs(timeoutMs),
	}
}
