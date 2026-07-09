package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const defaultBaseURL = "https://api.telegram.org"

type apiResponse[T any] struct {
	OK          bool   `json:"ok"`
	Result      T      `json:"result"`
	Description string `json:"description"`
	ErrorCode   int    `json:"error_code"`
}

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

func apiURL(baseURL, token, method string) string {
	return strings.TrimRight(baseURL, "/") + "/bot" + token + "/" + method
}

func postJSON[T any](ctx context.Context, client *http.Client, baseURL, token, method string, body any) (T, error) {
	var zero T
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return zero, fmt.Errorf("telegram: marshal %s: %w", method, err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(baseURL, token, method), r)
	if err != nil {
		return zero, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return zero, fmt.Errorf("telegram: %s HTTP %d: %s", method, resp.StatusCode, truncate(string(raw), 200))
	}
	var parsed apiResponse[T]
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return zero, fmt.Errorf("telegram: decode %s: %w", method, err)
	}
	if !parsed.OK {
		return zero, fmt.Errorf("telegram: %s failed: code=%d desc=%s", method, parsed.ErrorCode, parsed.Description)
	}
	return parsed.Result, nil
}

func getJSON[T any](ctx context.Context, client *http.Client, baseURL, token, method string, params url.Values) (T, error) {
	var zero T
	u := apiURL(baseURL, token, method)
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return zero, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return zero, fmt.Errorf("telegram: %s HTTP %d: %s", method, resp.StatusCode, truncate(string(raw), 200))
	}
	var parsed apiResponse[T]
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return zero, fmt.Errorf("telegram: decode %s: %w", method, err)
	}
	if !parsed.OK {
		return zero, fmt.Errorf("telegram: %s failed: code=%d desc=%s", method, parsed.ErrorCode, parsed.Description)
	}
	return parsed.Result, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// ValidateToken verifies a bot token and returns the bot identity.
func ValidateToken(ctx context.Context, token string) (User, error) {
	client := &http.Client{Timeout: defaultValidateTimeout}
	return validateTokenWithClient(ctx, client, defaultBaseURL, token)
}

func validateTokenWithClient(ctx context.Context, client *http.Client, baseURL, token string) (User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return User{}, fmt.Errorf("telegram: bot token is required")
	}
	user, err := getJSON[User](ctx, client, baseURL, token, "getMe", nil)
	if err != nil {
		return User{}, err
	}
	if !user.IsBot {
		return User{}, fmt.Errorf("telegram: token owner is not a bot")
	}
	return user, nil
}
