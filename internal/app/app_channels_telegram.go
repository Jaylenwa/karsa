package app

import (
	"context"
	"time"
)

// telegramValidationCtx returns a short-lived context for Telegram token
// validation, falling back to Background before Wails Startup.
func (a *App) telegramValidationCtx() (context.Context, context.CancelFunc) {
	base := a.ctx
	if base == nil {
		base = context.Background()
	}
	return context.WithTimeout(base, 12*time.Second)
}
