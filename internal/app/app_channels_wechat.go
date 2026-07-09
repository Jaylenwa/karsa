package app

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jaylen/karsa/internal/channels/wechat"
	"github.com/jaylen/karsa/internal/types"
)

// wechatLoginCtx returns the Wails runtime context, falling back to Background
// before Startup so the QR-login HTTP calls never receive a nil context.
func (a *App) wechatLoginCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// GetWeChatConfig returns the WeChat channel state for the channels popover. It
// never returns the bot token: only whether one is bound.
func (a *App) GetWeChatConfig() map[string]any {
	cfg := a.configMgr.Get().WeChat
	status := a.GetIMStatus()
	return map[string]any{
		"enabled": cfg.Enabled,
		"bound":   cfg.BotTokenEnc != "",
		"botId":   cfg.BotID,
		"status":  status[wechat.Platform],
	}
}

// StartWeChatLogin requests a fresh login QR. The frontend renders the returned
// image and then polls PollWeChatLoginStatus until the user scans and confirms.
func (a *App) StartWeChatLogin() map[string]any {
	qr, err := wechat.FetchQRCode(a.wechatLoginCtx(), "")
	if err != nil {
		return failure(fmt.Sprintf("failed to get QR code: %v", err))
	}
	// qrContent is the payload string to encode into a QR image (the iLink API
	// returns the scan URL, not a rendered image); the frontend draws the QR.
	return map[string]any{"success": true, "qrcode": qr.Code, "qrContent": qr.ImageURL}
}

// PollWeChatLoginStatus long-polls the QR status once. On "confirmed" it
// persists the (encrypted) bot token, enables the channel, and hot-reconnects.
// The frontend calls this in a loop until status is "confirmed" or "expired".
func (a *App) PollWeChatLoginStatus(qrcode string) map[string]any {
	res, err := wechat.PollLoginStatus(a.wechatLoginCtx(), "", qrcode)
	if err != nil {
		return failure(fmt.Sprintf("failed to poll status: %v", err))
	}
	if res.BotToken == "" {
		return map[string]any{"success": true, "status": res.Status}
	}

	// Confirmed: persist the token, encrypted under the bot identity (AAD=BotID).
	if a.imSecret == nil {
		return failure("secret box unavailable")
	}
	botID := wechat.BotIDFromToken(res.BotToken)
	enc, err := a.imSecret.Encrypt(res.BotToken, botID)
	if err != nil {
		return failure(fmt.Sprintf("failed to encrypt bot token: %v", err))
	}
	settings := a.configMgr.Get()
	settings.WeChat = types.WeChatSettings{
		Enabled:     true,
		BotID:       botID,
		BotTokenEnc: enc,
		BaseURL:     res.BaseURL,
	}
	if err := a.configMgr.Update(settings); err != nil {
		return failure(fmt.Sprintf("failed to save config: %v", err))
	}
	if err := a.reconfigureIMChannels(); err != nil {
		return failure(fmt.Sprintf("bound, but connect failed: %v", err))
	}
	return map[string]any{"success": true, "status": "confirmed", "botId": botID}
}

// SetWeChatEnabled flips only the WeChat channel's enabled flag and hot-
// reconnects, leaving the stored token untouched.
func (a *App) SetWeChatEnabled(enabled bool) map[string]any {
	settings := a.configMgr.Get()
	ws := settings.WeChat
	ws.Enabled = enabled
	settings.WeChat = ws
	if err := a.configMgr.Update(settings); err != nil {
		return failure(fmt.Sprintf("failed to save config: %v", err))
	}
	if err := a.reconfigureIMChannels(); err != nil {
		return failure(fmt.Sprintf("saved, but reconnect failed: %v", err))
	}
	return map[string]any{"success": true}
}

// UnbindWeChat clears the WeChat channel entirely — disabling it, dropping the
// stored token, and clearing its paired-user allowlist — then disconnects.
func (a *App) UnbindWeChat() map[string]any {
	settings := a.configMgr.Get()
	settings.WeChat = types.WeChatSettings{}
	if err := a.configMgr.Update(settings); err != nil {
		return failure(fmt.Sprintf("failed to save config: %v", err))
	}
	if a.imStore != nil {
		if n, err := a.imStore.RevokeChannel(wechat.Platform); err != nil {
			slog.Warn("unbind wechat: failed to clear paired users", "err", err)
		} else if n > 0 {
			slog.Info("unbind wechat: cleared paired users", "count", n)
		}
	}
	if err := a.reconfigureIMChannels(); err != nil {
		return failure(fmt.Sprintf("unbound, but disconnect failed: %v", err))
	}
	return map[string]any{"success": true}
}
