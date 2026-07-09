package logger

import (
	"path/filepath"
)

const (
	LLMTraceEnv    = "KARSA_LLM_TRACE"
	LLMTraceDirEnv = "KARSA_LLM_TRACE_DIR"
)

// LLMTraceDir returns the default root used by the sidecar for per-request LLM
// trace directories.
func LLMTraceDir(dataDir string) string {
	return filepath.Join(dataDir, "logger", "llm-traces")
}
