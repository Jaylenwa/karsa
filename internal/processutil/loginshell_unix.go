//go:build !windows

package processutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// LookPathEnv resolves file against the PATH carried in env (see the doc on the
// shared declaration in loginshell.go for why this is needed instead of
// exec.LookPath).  Unix semantics: a name containing "/" is used as-is; an
// executable is any non-directory file with an executable permission bit set.
func LookPathEnv(file string, env []string) (string, error) {
	if strings.Contains(file, "/") {
		if err := checkExecutable(file); err != nil {
			return "", &exec.Error{Name: file, Err: err}
		}
		return file, nil
	}
	for _, dir := range filepath.SplitList(envValue(env, "PATH")) {
		if dir == "" {
			dir = "."
		}
		candidate := filepath.Join(dir, file)
		if err := checkExecutable(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
}

func checkExecutable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return os.ErrPermission
	}
	if info.Mode()&0111 == 0 {
		return os.ErrPermission
	}
	return nil
}
