//go:build windows

package processutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// LookPathEnv resolves file against the PATH carried in env (see the doc on the
// shared declaration in loginshell.go for why this is needed instead of
// exec.LookPath).  Windows semantics: the current directory is searched before
// PATH, names are tried with each PATHEXT extension (so `npx` resolves to
// `npx.cmd`), and there is no executable permission bit — any non-directory
// file counts.  Environment variable names are matched case-insensitively
// because Windows often exposes PATH as `Path`.
func LookPathEnv(file string, env []string) (string, error) {
	exts := pathExtensions(env)

	// A name containing a path separator or drive letter is resolved only at
	// that location (still applying extensions).
	if strings.ContainsAny(file, `:\/`) {
		if resolved, ok := findWithExtensions(file, exts); ok {
			return resolved, nil
		}
		return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
	}

	// Windows searches the current directory first, then each PATH entry.
	dirs := append([]string{"."}, filepath.SplitList(envValueFold(env, "PATH"))...)
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if resolved, ok := findWithExtensions(filepath.Join(dir, file), exts); ok {
			return resolved, nil
		}
	}
	return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
}

// findWithExtensions returns the first existing file among path itself (if it
// already ends in a known extension) and path+ext for each extension.
func findWithExtensions(path string, exts []string) (string, bool) {
	if hasKnownExtension(path, exts) && isFile(path) {
		return path, true
	}
	for _, ext := range exts {
		candidate := path + ext
		if isFile(candidate) {
			return candidate, true
		}
	}
	return "", false
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func hasKnownExtension(path string, exts []string) bool {
	lower := strings.ToLower(path)
	for _, ext := range exts {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// pathExtensions returns the lowercased, dot-prefixed extensions from PATHEXT,
// falling back to the Windows defaults when it is unset.
func pathExtensions(env []string) []string {
	raw := envValueFold(env, "PATHEXT")
	if raw == "" {
		raw = `.COM;.EXE;.BAT;.CMD`
	}
	var exts []string
	for _, ext := range strings.Split(strings.ToLower(raw), ";") {
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		exts = append(exts, ext)
	}
	return exts
}

// envValueFold is a case-insensitive variant of envValue for Windows, where
// environment variable names (e.g. PATH vs Path) are not case-sensitive.
func envValueFold(env []string, key string) string {
	value := ""
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok && strings.EqualFold(k, key) {
			value = v
		}
	}
	return value
}
