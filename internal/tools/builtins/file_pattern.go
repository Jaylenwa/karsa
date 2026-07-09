package builtins

import (
	"path/filepath"
	"strings"
)

// ============================================================================
// File Pattern Generation & Matching (shared by file tools)
// ============================================================================

// generateFilePattern generates a glob pattern from a file path.
func generateFilePattern(filePath string, workingDir string) string {
	if filePath == "" {
		return ""
	}

	if workingDir != "" && strings.HasPrefix(filePath, workingDir+"/") {
		rel, err := filepath.Rel(workingDir, filePath)
		if err == nil {
			ext := filepath.Ext(rel)
			if ext != "" {
				return filepath.Join(workingDir, "**/*"+ext)
			}
			return filepath.Join(workingDir, "**/"+filepath.Base(rel))
		}
	}

	dir := filepath.Dir(filePath)
	ext := filepath.Ext(filePath)
	if ext != "" {
		return filepath.Join(dir, "*"+ext)
	}
	return filepath.Join(dir, "*")
}

// globMatch matches a string against a glob pattern supporting *, **, and ?.
func globMatch(pattern, str string) bool {
	if pattern == str {
		return true
	}

	if strings.Contains(pattern, "**") {
		return doubleStarGlobMatch(pattern, str)
	}

	matched, err := filepath.Match(pattern, str)
	if err != nil {
		return strings.HasPrefix(str, pattern)
	}
	return matched
}

// doubleStarGlobMatch handles glob patterns with ** (recursive directory match).
func doubleStarGlobMatch(pattern, str string) bool {
	parts := strings.SplitN(pattern, "**", 2)
	if len(parts) != 2 {
		return false
	}

	prefix := parts[0]
	suffix := parts[1]

	if prefix != "" && !strings.HasPrefix(str, prefix) {
		return false
	}

	if suffix == "" {
		return true
	}

	remaining := str[len(prefix):]
	for i := 0; i <= len(remaining); i++ {
		candidate := remaining[i:]
		if prefix != "" && i > 0 && remaining[i-1] != '/' {
			continue
		}
		if suffixMatches(suffix, candidate) {
			return true
		}
	}

	return false
}

// suffixMatches checks if a suffix pattern matches a string.
func suffixMatches(suffix, str string) bool {
	if strings.Contains(suffix, "**") {
		return doubleStarGlobMatch(suffix, str)
	}

	if strings.ContainsAny(suffix, "*?[") {
		matched, err := filepath.Match(suffix, str)
		return err == nil && matched
	}

	return strings.HasSuffix(str, suffix)
}

// extractFilePath extracts the file path from tool input, trying both "file_path" and "filePath" keys.
func extractFilePath(input map[string]interface{}) string {
	if v, ok := input["file_path"].(string); ok && v != "" {
		return v
	}
	if v, ok := input["filePath"].(string); ok && v != "" {
		return v
	}
	return ""
}
