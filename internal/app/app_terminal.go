package app

import "strings"

// StartTerminal starts a new PTY terminal session.
func (a *App) StartTerminal(id string, cols int, rows int, cwd string) map[string]interface{} {
	if err := a.terminal.Start(strings.TrimSpace(id), uint16(cols), uint16(rows), strings.TrimSpace(cwd)); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

// TerminalWrite sends data to the terminal.
func (a *App) TerminalWrite(id string, data string) map[string]interface{} {
	if err := a.terminal.Write(strings.TrimSpace(id), data); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

// TerminalResize resizes the terminal.
func (a *App) TerminalResize(id string, cols int, rows int) map[string]interface{} {
	if err := a.terminal.Resize(strings.TrimSpace(id), uint16(cols), uint16(rows)); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

// StopTerminal stops the terminal session.
func (a *App) StopTerminal(id string) map[string]interface{} {
	if err := a.terminal.Stop(strings.TrimSpace(id)); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}
