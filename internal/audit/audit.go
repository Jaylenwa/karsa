package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	defaultStringLimit = 500
	defaultArrayLimit  = 20
	defaultDepthLimit  = 6
)

// Event is a single append-only audit entry.
type Event struct {
	Timestamp         time.Time              `json:"timestamp"`
	Type              string                 `json:"type"`
	ChatID            string                 `json:"chatId,omitempty"`
	ToolUseID         string                 `json:"toolUseId,omitempty"`
	ToolName          string                 `json:"toolName,omitempty"`
	PermissionProfile string                 `json:"permissionProfile,omitempty"`
	PermissionOutcome string                 `json:"permissionOutcome,omitempty"`
	ApprovalRoute     string                 `json:"approvalRoute,omitempty"`
	Source            string                 `json:"source,omitempty"`
	Decision          string                 `json:"decision,omitempty"`
	Reason            string                 `json:"reason,omitempty"`
	RulePattern       string                 `json:"rulePattern,omitempty"`
	WorkingDir        string                 `json:"workingDir,omitempty"`
	PlanFilePath      string                 `json:"planFilePath,omitempty"`
	QuestionCount     int                    `json:"questionCount,omitempty"`
	ArgsPreview       map[string]interface{} `json:"argsPreview,omitempty"`
	AdditionalFields  map[string]interface{} `json:"additionalFields,omitempty"`
}

// Logger appends audit events as JSONL.
type Logger struct {
	mu   sync.Mutex
	path string
}

var defaultLogger *Logger

// NewLogger creates an audit logger under <dataDir>/audit/events.jsonl.
func NewLogger(dataDir string) (*Logger, error) {
	path := filepath.Join(dataDir, "audit", "events.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	return &Logger{path: path}, nil
}

// Init configures the process-wide audit logger.
func Init(dataDir string) error {
	logger, err := NewLogger(dataDir)
	if err != nil {
		return err
	}
	defaultLogger = logger
	return nil
}

// Path returns the underlying JSONL path.
func (l *Logger) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Record appends one event to the process-wide logger. It is a no-op until Init
// succeeds.
func Record(event Event) error {
	if defaultLogger == nil {
		return nil
	}
	return defaultLogger.Record(event)
}

// Record appends one event to this logger.
func (l *Logger) Record(event Event) error {
	if l == nil {
		return nil
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}

	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	data = append(data, '\n')

	l.mu.Lock()
	defer l.mu.Unlock()

	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

// ArgsPreview returns a redacted, bounded preview suitable for audit logs.
func ArgsPreview(args map[string]interface{}) map[string]interface{} {
	if len(args) == 0 {
		return nil
	}
	preview, ok := sanitizeValue(args, 0).(map[string]interface{})
	if !ok {
		return nil
	}
	return preview
}

func sanitizeValue(value interface{}, depth int) interface{} {
	if depth >= defaultDepthLimit {
		return "<truncated>"
	}

	switch v := value.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(v))
		for key, child := range v {
			if isSensitiveKey(key) {
				out[key] = "<redacted>"
				continue
			}
			out[key] = sanitizeValue(child, depth+1)
		}
		return out
	case []interface{}:
		limit := len(v)
		truncated := false
		if limit > defaultArrayLimit {
			limit = defaultArrayLimit
			truncated = true
		}
		out := make([]interface{}, 0, limit+1)
		for i := 0; i < limit; i++ {
			out = append(out, sanitizeValue(v[i], depth+1))
		}
		if truncated {
			out = append(out, "<truncated>")
		}
		return out
	case string:
		return truncateString(v)
	default:
		return v
	}
}

func isSensitiveKey(key string) bool {
	normalized := strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToLower(key))
	sensitive := []string{
		"apikey",
		"token",
		"password",
		"passwd",
		"secret",
		"authorization",
		"credential",
		"privatekey",
	}
	for _, marker := range sensitive {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func truncateString(value string) string {
	if len(value) <= defaultStringLimit {
		return value
	}
	return value[:defaultStringLimit] + "...<truncated>"
}
