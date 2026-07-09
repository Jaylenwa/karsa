//go:build !windows

package processutil

import "os/exec"

func ConfigureBackgroundProcess(cmd *exec.Cmd) {}
