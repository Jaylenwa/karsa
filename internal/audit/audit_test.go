package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoggerCreatesAndAppendsJSONL(t *testing.T) {
	logger, err := NewLogger(t.TempDir())
	if err != nil {
		t.Fatalf("NewLogger() error = %v", err)
	}

	if err := logger.Record(Event{Type: "first", ChatID: "chat-1"}); err != nil {
		t.Fatalf("Record(first) error = %v", err)
	}
	if err := logger.Record(Event{Type: "second", ToolName: "Bash"}); err != nil {
		t.Fatalf("Record(second) error = %v", err)
	}

	data, err := os.ReadFile(logger.Path())
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("line count = %d, want 2; data=%q", len(lines), data)
	}

	var first Event
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatalf("unmarshal first line: %v", err)
	}
	if first.Type != "first" || first.ChatID != "chat-1" || first.Timestamp.IsZero() {
		t.Fatalf("first event = %+v", first)
	}
}

func TestNewLoggerCreatesAuditPath(t *testing.T) {
	dir := t.TempDir()
	logger, err := NewLogger(dir)
	if err != nil {
		t.Fatalf("NewLogger() error = %v", err)
	}

	wantSuffix := filepath.Join("audit", "events.jsonl")
	if !strings.HasSuffix(logger.Path(), wantSuffix) {
		t.Fatalf("Path() = %q, want suffix %q", logger.Path(), wantSuffix)
	}
	if _, err := os.Stat(filepath.Dir(logger.Path())); err != nil {
		t.Fatalf("audit dir stat error = %v", err)
	}
}

func TestArgsPreviewRedactsSensitiveFieldsAndTruncatesLongStrings(t *testing.T) {
	longValue := strings.Repeat("x", defaultStringLimit+25)
	preview := ArgsPreview(map[string]interface{}{
		"apiKey":   "secret-api-key",
		"token":    "secret-token",
		"password": "secret-password",
		"nested": map[string]interface{}{
			"client_secret": "secret-client",
			"safe":          "visible",
		},
		"content": longValue,
	})

	if preview["apiKey"] != "<redacted>" || preview["token"] != "<redacted>" || preview["password"] != "<redacted>" {
		t.Fatalf("sensitive fields not redacted: %#v", preview)
	}
	nested, ok := preview["nested"].(map[string]interface{})
	if !ok {
		t.Fatalf("nested preview has type %T", preview["nested"])
	}
	if nested["client_secret"] != "<redacted>" || nested["safe"] != "visible" {
		t.Fatalf("nested preview = %#v", nested)
	}
	content, ok := preview["content"].(string)
	if !ok {
		t.Fatalf("content has type %T", preview["content"])
	}
	if len(content) <= defaultStringLimit || !strings.Contains(content, "<truncated>") {
		t.Fatalf("content was not truncated: len=%d value=%q", len(content), content)
	}
	if strings.Contains(content, longValue) {
		t.Fatalf("full long value leaked")
	}
}
