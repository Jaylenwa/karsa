//go:build !windows

package terminal

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty/v2"
)

// unixPTY is a creack/pty-backed pseudo-terminal: a login shell whose master
// side is an *os.File.
type unixPTY struct {
	ptmx *os.File
	cmd  *exec.Cmd
}

func startPTY(cwd string, cols, rows uint16) (ptyProcess, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}

	// Use a login shell (-l) so that ~/.zprofile / ~/.zshrc (or the Bash
	// equivalents) are sourced.  When the app is launched from Finder /
	// Launchpad the GUI environment carries a minimal PATH that lacks
	// Homebrew, nvm, fnm, etc.  A login shell restores the user's full
	// PATH so commands like "npx" are discoverable.
	cmd := exec.Command(shell, "-l")
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"PROMPT_EOL_MARK=",
	)
	if cwd != "" {
		cmd.Dir = cwd
	}

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, err
	}

	return &unixPTY{ptmx: ptmx, cmd: cmd}, nil
}

func (u *unixPTY) Read(p []byte) (int, error)  { return u.ptmx.Read(p) }
func (u *unixPTY) Write(p []byte) (int, error) { return u.ptmx.Write(p) }

func (u *unixPTY) Resize(cols, rows uint16) error {
	return pty.Setsize(u.ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

func (u *unixPTY) Wait() error { return u.cmd.Wait() }

func (u *unixPTY) Close() error {
	_ = u.ptmx.Close()
	if u.cmd.Process != nil {
		_ = u.cmd.Process.Signal(syscall.SIGTERM)
	}
	return nil
}

func (u *unixPTY) Kill() error {
	if u.cmd.Process != nil {
		return u.cmd.Process.Kill()
	}
	return nil
}
