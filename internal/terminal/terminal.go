// Package terminal manages PTY-backed shell sessions. It is decoupled from the
// Wails app: terminal output and exit notifications are delivered through an
// injected emit callback rather than a back-reference to the application.
//
// Session management lives here and is platform-agnostic; the actual pseudo-
// terminal is provided by a ptyProcess implementation selected at build time:
// a creack/pty-backed PTY on Unix (pty_unix.go) and a Windows ConPTY
// (pty_windows.go).
package terminal

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// EventEmitter delivers a terminal event (and its payload) to the frontend.
type EventEmitter func(event string, payload interface{})

// ptyProcess abstracts a shell running inside a pseudo-terminal. The two
// platform implementations (unixPTY, conPTY) keep terminal.go free of any
// OS-specific PTY handling.
type ptyProcess interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	Resize(cols, rows uint16) error
	// Wait blocks until the shell process exits.
	Wait() error
	// Close gently asks the shell to exit and releases PTY resources. It must be
	// safe to call more than once.
	Close() error
	// Kill forcefully terminates the shell process.
	Kill() error
}

type Terminal struct {
	emit     EventEmitter
	mu       sync.Mutex
	sessions map[string]*session
}

type session struct {
	id          string
	pty         ptyProcess
	processDone chan struct{}
	running     bool
	generation  uint64
}

// New creates a Terminal that publishes output via emit. emit may be nil, in
// which case output events are dropped.
func New(emit EventEmitter) *Terminal {
	return &Terminal{
		emit:     emit,
		sessions: make(map[string]*session),
	}
}

func (t *Terminal) Start(id string, cols, rows uint16, cwd string) error {
	if id == "" {
		return fmt.Errorf("terminal id is required")
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	sess := t.sessions[id]
	if sess != nil && sess.running {
		return nil
	}
	if sess == nil {
		sess = &session{id: id}
		t.sessions[id] = sess
	}

	if cols == 0 {
		cols = 80
	}
	if rows == 0 {
		rows = 24
	}

	if cwd != "" {
		info, err := os.Stat(cwd)
		if err != nil {
			return fmt.Errorf("terminal cwd is unavailable: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("terminal cwd is not a directory: %s", cwd)
		}
	}

	p, err := startPTY(cwd, cols, rows)
	if err != nil {
		return err
	}

	sess.generation++
	generation := sess.generation
	sess.pty = p
	sess.processDone = make(chan struct{})
	sess.running = true

	go t.readOutput(id, p)
	go t.waitProcess(id, generation, p, sess.processDone)

	return nil
}

func (t *Terminal) readOutput(id string, p ptyProcess) {
	buf := make([]byte, 4096)
	for {
		n, err := p.Read(buf)
		if n > 0 && t.emit != nil {
			t.emit("terminal:data", map[string]interface{}{
				"id":   id,
				"data": string(buf[:n]),
			})
		}
		if err != nil {
			return
		}
	}
}

func (t *Terminal) waitProcess(id string, generation uint64, p ptyProcess, done chan struct{}) {
	_ = p.Wait()
	_ = p.Close()
	close(done)

	t.mu.Lock()
	sess := t.sessions[id]
	isCurrent := sess != nil && sess.generation == generation && sess.pty == p
	if isCurrent {
		sess.running = false
		sess.pty = nil
		sess.processDone = nil
	}
	t.mu.Unlock()

	if isCurrent && t.emit != nil {
		t.emit("terminal:exit", map[string]interface{}{
			"id": id,
		})
	}
}

func (t *Terminal) Write(id string, data string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	sess := t.sessions[id]
	if sess == nil || !sess.running || sess.pty == nil {
		return nil
	}

	_, err := sess.pty.Write([]byte(data))
	return err
}

func (t *Terminal) Resize(id string, cols, rows uint16) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	sess := t.sessions[id]
	if sess == nil || !sess.running || sess.pty == nil || cols == 0 || rows == 0 {
		return nil
	}

	return sess.pty.Resize(cols, rows)
}

func (t *Terminal) Stop(id string) error {
	if id == "" {
		return fmt.Errorf("terminal id is required")
	}

	t.mu.Lock()
	sess := t.sessions[id]
	if sess == nil {
		t.mu.Unlock()
		return nil
	}
	delete(t.sessions, id)
	p := sess.pty
	done := sess.processDone
	sess.running = false
	sess.pty = nil
	sess.processDone = nil
	t.mu.Unlock()

	return stopTerminalProcess(p, done)
}

func (t *Terminal) StopAll() error {
	t.mu.Lock()
	sessions := make([]*session, 0, len(t.sessions))
	for id, sess := range t.sessions {
		delete(t.sessions, id)
		sessions = append(sessions, sess)
	}
	t.mu.Unlock()

	var firstErr error
	for _, sess := range sessions {
		p := sess.pty
		done := sess.processDone
		sess.running = false
		sess.pty = nil
		sess.processDone = nil
		if err := stopTerminalProcess(p, done); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func stopTerminalProcess(p ptyProcess, done chan struct{}) error {
	if p == nil {
		return nil
	}

	// Gently signal the shell to exit (SIGTERM on Unix, ClosePseudoConsole on
	// Windows), then escalate to a forceful kill if it doesn't exit in time.
	_ = p.Close()
	if done == nil {
		return nil
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = p.Kill()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
	}

	return nil
}
