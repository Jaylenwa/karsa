//go:build windows

package builtins

import (
	"context"
	"os/exec"
	"time"
	"unsafe"

	"github.com/jaylen/karsa/internal/processutil"
	"golang.org/x/sys/windows"
)

// runBashCommand runs cmd inside a Windows job object so the entire process tree
// (the shell and any children it spawns) is killed together when the command's
// context is cancelled — the Windows analogue of the Unix process-group kill.
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE also reaps any lingering children when the
// job handle is closed on normal completion.
func runBashCommand(ctx context.Context, cmd *exec.Cmd) error {
	processutil.ConfigureBackgroundProcess(cmd)

	// Disable exec.CommandContext's default cancel, which only kills the root
	// process; we terminate the whole job ourselves.
	cmd.Cancel = nil

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return runWithoutJob(cmd)
	}
	defer windows.CloseHandle(job)

	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		return runWithoutJob(cmd)
	}

	if err := cmd.Start(); err != nil {
		return err
	}

	// Assign the process to the job. Children inherit job membership, so the
	// whole tree is governed by TerminateJobObject / KILL_ON_JOB_CLOSE.
	if h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); err == nil {
		_ = windows.AssignProcessToJobObject(job, h)
		_ = windows.CloseHandle(h)
	}

	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()

	select {
	case err := <-waitDone:
		return err
	case <-ctx.Done():
		_ = windows.TerminateJobObject(job, 1)
		select {
		case err := <-waitDone:
			if err != nil {
				return err
			}
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
			err := <-waitDone
			if err != nil {
				return err
			}
			return ctx.Err()
		}
	}
}

// runWithoutJob is the fallback when a job object cannot be created.
func runWithoutJob(cmd *exec.Cmd) error {
	return cmd.Run()
}
