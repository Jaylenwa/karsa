// Package projectpaths centralizes how Karsa maps an absolute project path to a
// flat on-disk key and the per-project data directory. It is the single source
// of truth shared by the memory and sessions stores so their per-project data
// (memory/, sessions/) always lands under the same projects/<encoded-path>/
// directory.
package projectpaths

import (
	"path/filepath"
	"regexp"
	"strings"
)

var filenameSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

// EncodeKey turns an absolute path into a flat directory key
// (e.g. "/Users/x/y" -> "Users-x-y").
func EncodeKey(path string) string {
	cleaned := filepath.Clean(path)
	cleaned = strings.ReplaceAll(cleaned, string(filepath.Separator), "-")
	cleaned = strings.ReplaceAll(cleaned, ":", "-") // windows drive letters
	cleaned = filenameSanitizer.ReplaceAllString(cleaned, "-")
	cleaned = strings.Trim(cleaned, "-")
	if cleaned == "" {
		return "root"
	}
	return cleaned
}

// ProjectDir returns the per-project data directory for a project path:
// <dataDir>/projects/<EncodeKey(projectPath)>.
func ProjectDir(dataDir, projectPath string) string {
	return filepath.Join(dataDir, "projects", EncodeKey(projectPath))
}
