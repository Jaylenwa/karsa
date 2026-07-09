package channels

import (
	"context"
	"strings"
)

// CommandHandler processes leading-slash IM commands (e.g. "/bind myproject").
// It is injected by the app, which has the state these commands act on (project
// list, conversation bindings); channels only recognizes the "/" prefix and
// dispatches. This mirrors the Runner/Store injection pattern.
type CommandHandler interface {
	// HandleCommand processes a command message. handled=true means the text was
	// treated as a command (whether it succeeded or not — reply is the
	// user-facing message); the manager then sends reply and does NOT start a
	// run. handled=false means "not a command I handle" and the manager falls
	// through to a normal run.
	HandleCommand(ctx context.Context, convKey string, msg InboundMessage) (reply string, handled bool)
}

// looksLikeCommand reports whether text begins with the command prefix.
func looksLikeCommand(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), "/")
}
