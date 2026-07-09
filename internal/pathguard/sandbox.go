package pathguard

import (
	"fmt"
	"os"
	"path/filepath"
)

// CreateSandbox creates the sandbox directory for a chat session.
// The sandbox lives at <dataDir>/sessions/<chatID>/sandbox/.
func CreateSandbox(dataDir, chatID string) (string, error) {
	sandboxPath := filepath.Join(dataDir, "sessions", chatID, "sandbox")
	if err := os.MkdirAll(sandboxPath, 0o755); err != nil {
		return "", fmt.Errorf("failed to create sandbox for session %s: %w", chatID, err)
	}
	return sandboxPath, nil
}

func SessionScratchPath(dataDir, chatID string) string {
	return filepath.Join(dataDir, "sessions", chatID, "tmp")
}

// DeleteSandbox removes the sandbox directory for a chat session.
// Only the sandbox/ subdirectory is removed, not the entire session directory.
func DeleteSandbox(dataDir, chatID string) error {
	sandboxPath := filepath.Join(dataDir, "sessions", chatID, "sandbox")
	if _, err := os.Stat(sandboxPath); os.IsNotExist(err) {
		return nil
	}
	return os.RemoveAll(sandboxPath)
}
