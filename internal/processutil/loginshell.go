package processutil

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// CommandEnv returns the environment that should be used when launching
// subprocesses such as the bash tool or MCP stdio servers.  It merges the
// current process environment with the user's login-shell environment so that
// a GUI-launched app (Finder/Launchpad) picks up the full PATH (Homebrew, nvm,
// node, ...) instead of the minimal GUI PATH (often just
// /usr/bin:/bin:/usr/sbin:/sbin).
func CommandEnv() []string {
	return mergeEnvsWith(pathMergeLoginFirst, os.Environ(), cachedLoginShellEnv())
}

var (
	loginShellEnvOnce sync.Once
	loginShellEnv     []string
)

func cachedLoginShellEnv() []string {
	loginShellEnvOnce.Do(func() {
		env, err := captureLoginShellEnv()
		if err != nil || len(env) == 0 {
			loginShellEnv = os.Environ()
			return
		}
		loginShellEnv = env
	})
	return append([]string(nil), loginShellEnv...)
}

func captureLoginShellEnv() ([]string, error) {
	shellPath := preferredShellPath()
	if shellPath == "" {
		return nil, fmt.Errorf("no shell available")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Use BOTH an interactive (-i) and login (-l) shell.  This matters on
	// zsh: a login-only shell (-l) sources ~/.zprofile/~/.zlogin but NOT
	// ~/.zshrc, and many users (and tools like npm's global prefix) add their
	// PATH entries in ~/.zshrc.  Adding -i makes the shell interactive so
	// ~/.zshrc is sourced too.  For bash, -i sources ~/.bashrc as well.
	// The 3s timeout below guards against an rc file that blocks on input.
	cmd := exec.CommandContext(ctx, shellPath, "-i", "-l", "-c", "env -0")
	// Deliberately do NOT set cmd.Env.  When the app is launched from
	// Finder/Launchpad, os.Environ() carries a minimal GUI PATH that lacks
	// Homebrew, nvm, etc.  By leaving cmd.Env nil, the shell inherits the OS
	// defaults and then sources the user's profile + rc scripts
	// (~/.zprofile, ~/.zshrc, etc.) which set up the full PATH.
	ConfigureBackgroundProcess(cmd)
	output, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return ParseNullEnv(output), nil
}

func preferredShellPath() string {
	candidates := []string{}
	if shell := os.Getenv("SHELL"); shell != "" {
		candidates = append(candidates, shell)
	}
	candidates = append(candidates, "/bin/zsh", "/bin/bash", "/usr/bin/zsh", "/usr/bin/bash")

	seen := make(map[string]bool)
	for _, candidate := range candidates {
		if candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return candidate
		}
	}
	return ""
}

// LookPathEnv resolves an executable name to an absolute path using the PATH
// found in env, rather than the current process's PATH.  The platform-specific
// implementations live in loginshell_unix.go / loginshell_windows.go.
//
// This exists because exec.Command/LookPath always consult os.Getenv("PATH")
// at construction time and store any "not found" error on cmd.Err.  Setting
// cmd.Env afterwards does NOT re-trigger the lookup, so a GUI-launched app
// (whose process PATH lacks Homebrew/nvm) fails to find commands like `npx`
// even when cmd.Env carries the full PATH.  Callers must resolve the command
// to an absolute path with the augmented PATH first, then pass that to
// exec.Command.

// envValue returns the last value for key in env (exact, case-sensitive match).
// Use envValueFold for case-insensitive lookups on platforms (Windows) where
// environment variable names are not case-sensitive.
func envValue(env []string, key string) string {
	value := ""
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok && k == key {
			value = v
		}
	}
	return value
}

// ParseNullEnv splits a NUL-delimited `env -0` dump into KEY=VALUE entries,
// skipping empty or malformed records.
func ParseNullEnv(output []byte) []string {
	parts := bytes.Split(output, []byte{0})
	env := make([]string, 0, len(parts))
	for _, part := range parts {
		if len(part) == 0 || !bytes.Contains(part, []byte("=")) {
			continue
		}
		env = append(env, string(part))
	}
	return env
}

// mergeStrategy decides how to resolve a key that appears in multiple env lists.
// Return the value to use. currentVal is the value from the earliest occurrence;
// newVal is the value from the later occurrence.
type mergeStrategy func(key, currentVal, newVal string) string

// pathMergeLoginFirst is a merge strategy for mergeEnvsWith that lets the login
// shell's PATH take precedence.  When the app is launched from Finder /
// Launchpad, os.Environ() carries the minimal GUI PATH (often just
// /usr/bin:/bin:/usr/sbin:/sbin).  The login shell's PATH contains the user's
// full configuration (Homebrew, nvm, etc.), so it must win.
func pathMergeLoginFirst(key string, currentVal, newVal string) string {
	if key == "PATH" {
		return newVal
	}
	return currentVal
}

// MergeEnvs merges environments in order; later lists override earlier ones for
// duplicate keys, while preserving first-seen ordering.
func MergeEnvs(envs ...[]string) []string {
	return mergeEnvsWith(nil, envs...)
}

func mergeEnvsWith(strategy mergeStrategy, envs ...[]string) []string {
	merged := make(map[string]string)
	order := make([]string, 0)
	for _, env := range envs {
		for _, entry := range env {
			key, value, ok := strings.Cut(entry, "=")
			if !ok || key == "" {
				continue
			}
			if existing, exists := merged[key]; exists && strategy != nil {
				merged[key] = strategy(key, existing, value)
			} else {
				if !exists {
					order = append(order, key)
				}
				merged[key] = value
			}
		}
	}
	out := make([]string, 0, len(order))
	for _, key := range order {
		out = append(out, key+"="+merged[key])
	}
	return out
}
