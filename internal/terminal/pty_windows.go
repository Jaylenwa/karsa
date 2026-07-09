//go:build windows

package terminal

import (
	"fmt"
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// conPTY is a Windows ConPTY-backed pseudo-terminal. A pseudoconsole (HPCON)
// is wired to two anonymous pipes; we write the shell's input on `in` and read
// its output from `out`. The attached shell process is tracked by procHnd for
// Wait/Kill.
type conPTY struct {
	hpc     windows.Handle
	in      *os.File // we write -> shell stdin
	out     *os.File // we read  <- shell stdout
	procHnd windows.Handle

	closeOnce sync.Once
	waitOnce  sync.Once
	waitErr   error
}

// shellCommandLine returns the shell to launch in the terminal. Windows
// PowerShell (5.1) is always present at System32 and on PATH, matching the
// PowerShell-based command execution used elsewhere on Windows.
func shellCommandLine() string {
	return "powershell.exe"
}

func startPTY(cwd string, cols, rows uint16) (ptyProcess, error) {
	// Two anonymous pipes. The pseudoconsole reads from inRead and writes to
	// outWrite; we keep the opposite ends (inWrite / outRead).
	var inRead, inWrite, outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return nil, fmt.Errorf("create input pipe: %w", err)
	}
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		windows.CloseHandle(inRead)
		windows.CloseHandle(inWrite)
		return nil, fmt.Errorf("create output pipe: %w", err)
	}

	var hpc windows.Handle
	size := windows.Coord{X: int16(cols), Y: int16(rows)}
	if err := windows.CreatePseudoConsole(size, inRead, outWrite, 0, &hpc); err != nil {
		windows.CloseHandle(inRead)
		windows.CloseHandle(inWrite)
		windows.CloseHandle(outRead)
		windows.CloseHandle(outWrite)
		return nil, fmt.Errorf("create pseudo console: %w", err)
	}
	// The pseudoconsole duplicated the ends it owns; release our copies so EOF
	// propagates correctly when either side closes.
	windows.CloseHandle(inRead)
	windows.CloseHandle(outWrite)

	cleanup := func() {
		windows.ClosePseudoConsole(hpc)
		windows.CloseHandle(inWrite)
		windows.CloseHandle(outRead)
	}

	// STARTUPINFOEX carrying the pseudoconsole as a proc-thread attribute.
	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("alloc attribute list: %w", err)
	}
	defer attrList.Delete()
	// PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE takes the HPCON *by value* in the
	// lpValue slot (cbSize == sizeof(HPCON)), not a pointer to it. Reinterpret
	// the handle's bits as unsafe.Pointer without a uintptr->Pointer conversion
	// so `go vet`'s unsafeptr check stays clean; the handle is an opaque kernel
	// value, not a Go heap pointer, so there is nothing for the GC to track.
	hpcValue := *(*unsafe.Pointer)(unsafe.Pointer(&hpc))
	if err := attrList.Update(
		windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE,
		hpcValue,
		unsafe.Sizeof(hpc),
	); err != nil {
		cleanup()
		return nil, fmt.Errorf("set pseudoconsole attribute: %w", err)
	}

	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = attrList.List()

	// CreateProcess may modify the command-line buffer in place, so pass a
	// mutable UTF-16 slice rather than an immutable string pointer.
	cmdLine, err := windows.UTF16FromString(shellCommandLine())
	if err != nil {
		cleanup()
		return nil, err
	}
	var cwdPtr *uint16
	if cwd != "" {
		cwdPtr, err = windows.UTF16PtrFromString(cwd)
		if err != nil {
			cleanup()
			return nil, err
		}
	}

	var pi windows.ProcessInformation
	// inheritHandles must be false for ConPTY: the pseudoconsole is passed via
	// the attribute list, not through handle inheritance.
	if err := windows.CreateProcess(
		nil,
		&cmdLine[0],
		nil,
		nil,
		false,
		windows.EXTENDED_STARTUPINFO_PRESENT,
		nil, // inherit the parent environment (Windows GUI apps carry full PATH)
		cwdPtr,
		&si.StartupInfo,
		&pi,
	); err != nil {
		cleanup()
		return nil, fmt.Errorf("create process: %w", err)
	}
	windows.CloseHandle(pi.Thread)

	return &conPTY{
		hpc:     hpc,
		in:      os.NewFile(uintptr(inWrite), "conpty-in"),
		out:     os.NewFile(uintptr(outRead), "conpty-out"),
		procHnd: pi.Process,
	}, nil
}

func (c *conPTY) Read(p []byte) (int, error)  { return c.out.Read(p) }
func (c *conPTY) Write(p []byte) (int, error) { return c.in.Write(p) }

func (c *conPTY) Resize(cols, rows uint16) error {
	return windows.ResizePseudoConsole(c.hpc, windows.Coord{X: int16(cols), Y: int16(rows)})
}

func (c *conPTY) Wait() error {
	c.waitOnce.Do(func() {
		_, c.waitErr = windows.WaitForSingleObject(c.procHnd, windows.INFINITE)
		windows.CloseHandle(c.procHnd)
	})
	return c.waitErr
}

func (c *conPTY) Close() error {
	c.closeOnce.Do(func() {
		// Closing the pseudoconsole signals the attached shell to exit; closing
		// the pipe ends unblocks any pending Read/Write.
		windows.ClosePseudoConsole(c.hpc)
		_ = c.in.Close()
		_ = c.out.Close()
	})
	return nil
}

func (c *conPTY) Kill() error {
	return windows.TerminateProcess(c.procHnd, 1)
}
