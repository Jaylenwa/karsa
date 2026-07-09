package retry

import "testing"

func TestParseHTTPStatus(t *testing.T) {
	tests := []struct {
		msg  string
		want int
	}{
		{"HTTP 529: Overloaded: The system is busy, please try again later.", 529},
		{"HTTP 429: rate_limit_exceeded: Too many requests", 429},
		{"HTTP 500: internal server error", 500},
		{"The system is busy, please try again later.", 0},
		{"", 0},
		{"HTTP 99: too short", 0},
	}
	for _, tt := range tests {
		got := parseHTTPStatus(tt.msg)
		if got != tt.want {
			t.Errorf("parseHTTPStatus(%q) = %d, want %d", tt.msg, got, tt.want)
		}
	}
}

func TestToAPIErrorParsesSidecarString(t *testing.T) {
	// Sidecar errors arrive as plain string errors with "HTTP <code>" prefix.
	err := &stringError{s: "HTTP 529: Overloaded: The system is busy, please try again later."}
	apiErr := toAPIError(err)
	if apiErr == nil {
		t.Fatal("expected non-nil APIError for sidecar-style error string")
	}
	if apiErr.StatusCode != 529 {
		t.Errorf("expected status 529, got %d", apiErr.StatusCode)
	}
	if class := classifyAPIError(apiErr); class != ErrorOverloaded {
		t.Errorf("expected ErrorOverloaded, got %v", class)
	}
}

type stringError struct{ s string }

func (e *stringError) Error() string { return e.s }
