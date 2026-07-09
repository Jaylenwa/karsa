//go:build !windows

package llm

import (
	"os/exec"
	"strconv"
	"strings"
)

// pidIsAlive reports whether a process with the given PID currently exists.
func pidIsAlive(pid int) bool {
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "pid=").Output()
	return err == nil && strings.TrimSpace(string(out)) != ""
}

// processCommandLine returns the full command line of the given PID. The second
// result is false when the process cannot be inspected (e.g. it has exited).
func processCommandLine(pid int) (string, bool) {
	out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "command=").Output()
	if err != nil {
		return "", false
	}
	return string(out), true
}
