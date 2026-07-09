//go:build unix

package builtins

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func runBashCommand(ctx context.Context, cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = nil

	if err := cmd.Start(); err != nil {
		return err
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	select {
	case err := <-waitDone:
		return err
	case <-ctx.Done():
		pid := cmd.Process.Pid
		_ = terminateProcessGroup(pid, syscall.SIGTERM)
		select {
		case err := <-waitDone:
			if err != nil {
				return err
			}
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
			_ = terminateProcessGroup(pid, syscall.SIGKILL)
			err := <-waitDone
			if err != nil {
				return err
			}
			return ctx.Err()
		}
	}
}

func terminateProcessGroup(pid int, sig syscall.Signal) error {
	if pid <= 0 {
		return os.ErrProcessDone
	}
	err := syscall.Kill(-pid, sig)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
