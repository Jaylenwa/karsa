//go:build darwin

package app

import (
	"fmt"
	"os/exec"
	"strings"
)

// revealInFileManager selects the file in Finder.
func revealInFileManager(filePath string) error {
	return exec.Command("open", "-R", filePath).Run()
}

// moveToTrash moves the file to the macOS Trash via Finder.
func moveToTrash(filePath string) error {
	script := fmt.Sprintf(`tell application "Finder" to delete POSIX file "%s"`, escapeAppleScriptString(filePath))
	return exec.Command("osascript", "-e", script).Run()
}

func escapeAppleScriptString(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return value
}
