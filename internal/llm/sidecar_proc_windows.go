//go:build windows

package llm

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/jaylen/karsa/internal/processutil"
)

// pidIsAlive reports whether a process with the given PID currently exists.
func pidIsAlive(pid int) bool {
	cmd := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH")
	processutil.ConfigureBackgroundProcess(cmd)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	text := string(out)
	// tasklist prints "INFO: No tasks are running..." when the filter matches
	// nothing; otherwise the row contains the PID.
	return !strings.Contains(text, "No tasks") && strings.Contains(text, strconv.Itoa(pid))
}

// processCommandLine returns the full command line of the given PID. tasklist
// does not expose the command line, so query the Win32_Process CIM table via
// PowerShell. The second result is false when the process cannot be inspected.
func processCommandLine(pid int) (string, bool) {
	cmd := exec.Command(
		"powershell", "-NoProfile", "-NonInteractive", "-Command",
		fmt.Sprintf("(Get-CimInstance Win32_Process -Filter 'ProcessId=%d').CommandLine", pid),
	)
	processutil.ConfigureBackgroundProcess(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return string(out), true
}
