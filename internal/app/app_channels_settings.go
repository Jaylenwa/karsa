package app

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/jaylen/karsa/internal/channels"
	"github.com/jaylen/karsa/internal/channels/feishu"
	"github.com/jaylen/karsa/internal/channels/telegram"
	"github.com/jaylen/karsa/internal/types"
)

const (
	IMReadinessNone       = "none"
	IMReadinessUnpaired   = "unpaired"
	IMReadinessReady      = "ready"
	IMReadinessConnecting = "connecting"
	IMReadinessError      = "error"
)

// imChannelStatus is the latest connection status of one IM channel.
type imChannelStatus struct {
	State  string `json:"state"`  // channels.Status* (connected/connecting/...)
	Detail string `json:"detail"` // optional note (e.g. error message)
}

// imReadiness is the effective user-facing IM availability: transport
// connection plus pairing state. A connected gateway with no paired user is
// intentionally not "ready", because nobody can drive karsa yet.
type imReadiness struct {
	State            string            `json:"state"`            // none | unpaired | ready
	ConnectedCount   int               `json:"connectedCount"`   // connected transports
	PairedCount      int               `json:"pairedCount"`      // paired users on connected transports
	ConnectedChannel string            `json:"connectedChannel"` // first connected channel, useful for UI focus
	ChannelStates    map[string]string `json:"channelStates"`    // per-channel effective state
}

// recordIMStatus is the channels.StatusReporter: it stores the latest status per
// channel and pushes it to the frontend so the settings page can show a live
// connection indicator.
func (a *App) recordIMStatus(channelID, state, detail string) {
	a.imStatusMu.Lock()
	if a.imStatus == nil {
		a.imStatus = map[string]imChannelStatus{}
	}
	a.imStatus[channelID] = imChannelStatus{State: state, Detail: detail}
	a.imStatusMu.Unlock()

	slog.Info("IM channel status", "channel", channelID, "state", state, "detail", detail)
	a.emitEvent("im:status", map[string]any{
		"channel": channelID,
		"state":   state,
		"detail":  detail,
	})
	a.emitIMReadiness()
}

// GetIMStatus returns a snapshot of every channel's latest connection status.
func (a *App) GetIMStatus() map[string]imChannelStatus {
	a.imStatusMu.Lock()
	defer a.imStatusMu.Unlock()
	out := make(map[string]imChannelStatus, len(a.imStatus))
	for k, v := range a.imStatus {
		out[k] = v
	}
	return out
}

// GetIMReadiness returns the effective availability of phone control.
func (a *App) GetIMReadiness() imReadiness {
	connecting := a.connectingIMChannels()
	connected := a.connectedIMChannels()

	// Build the set of channels currently being wired up (connecting or
	// reconnecting) so the popover can show "connecting" instead of "none"
	// during the first handshake after app launch.
	pairing := map[string]bool{}
	for id := range connecting {
		pairing[id] = true
	}

	connectedCount := len(connected)

	pairedCount := 0
	pairedByChannel := map[string]int{}
	if a.imStore != nil {
		for _, peer := range a.imStore.ListAllowed() {
			if connected[peer.Channel] {
				pairedCount++
				pairedByChannel[peer.Channel]++
			}
		}
	}

	state := IMReadinessNone
	switch {
	case pairedCount > 0:
		state = IMReadinessReady
	case connectedCount > 0:
		state = IMReadinessUnpaired
	case a.hasErroringIMChannel():
		// No channel came up, but at least one is in a hard-error state. The
		// popover should surface "error" so the failure is visible at the
		// top level too, not only per-row.
		state = IMReadinessError
	case len(pairing) > 0:
		// Nothing is connected yet, but at least one channel is mid-handshake,
		// so don't pretend nothing is happening — surface "connecting".
		state = IMReadinessConnecting
	}

	connectedChannel := ""
	for _, cfg := range a.imChannelConfigs() {
		if connected[cfg.Platform] {
			connectedChannel = cfg.Platform
			break
		}
	}
	if connectedChannel == "" {
		for channel := range connected {
			connectedChannel = channel
			break
		}
	}

	return imReadiness{
		State:            state,
		ConnectedCount:   connectedCount,
		PairedCount:      pairedCount,
		ConnectedChannel: connectedChannel,
		ChannelStates:    a.imReadinessChannelStates(connected, pairing, pairedByChannel),
	}
}

func (a *App) imReadinessChannelStates(connected, pairing map[string]bool, pairedByChannel map[string]int) map[string]string {
	out := map[string]string{}
	status := a.GetIMStatus()
	for _, cfg := range a.imChannelConfigs() {
		state := IMReadinessNone
		switch {
		case status[cfg.Platform].State == channels.StatusError:
			// Surface a transport-level failure distinctly from "not started".
			// Without this, a stuck/broken channel looked identical to one
			// that was never configured, hiding real problems from the popover.
			state = IMReadinessError
		case connected != nil && connected[cfg.Platform]:
			state = IMReadinessUnpaired
			if pairedByChannel != nil && pairedByChannel[cfg.Platform] > 0 {
				state = IMReadinessReady
			}
		case pairing != nil && pairing[cfg.Platform]:
			// Channel is mid-handshake: not connected yet, but actively trying.
			// Reporting "none" here made the popover look perpetually unstarted
			// during the first launch before the gateway finishes connecting.
			state = IMReadinessConnecting
		}
		out[cfg.Platform] = state
	}
	return out
}

func (a *App) connectedIMChannels() map[string]bool {
	status := a.GetIMStatus()
	connected := map[string]bool{}
	for _, cfg := range a.imChannelConfigs() {
		if status[cfg.Platform].State == channels.StatusConnected {
			connected[cfg.Platform] = true
		}
	}
	return connected
}

// connectingIMChannels reports channels whose transport is currently mid-handshake
// (connecting or reconnecting). Used by readiness so the popover reflects the
// active boot-up state instead of looking permanently "none" until it succeeds.
func (a *App) connectingIMChannels() map[string]bool {
	status := a.GetIMStatus()
	out := map[string]bool{}
	for _, cfg := range a.imChannelConfigs() {
		st := status[cfg.Platform].State
		if st == channels.StatusConnecting || st == channels.StatusReconnecting {
			out[cfg.Platform] = true
		}
	}
	return out
}

// hasErroringIMChannel reports whether any configured channel is currently in
// a hard error state. Distinguishing this from "none" is what lets the popover
// show "error" instead of "not connected" when a transport has given up.
func (a *App) hasErroringIMChannel() bool {
	status := a.GetIMStatus()
	for _, cfg := range a.imChannelConfigs() {
		if status[cfg.Platform].State == channels.StatusError {
			return true
		}
	}
	return false
}

func (a *App) emitIMReadiness() {
	a.emitEvent("im:readiness", a.GetIMReadiness())
}

// GetIMConfig returns the Feishu configuration for the settings page. It never
// returns the plaintext secret: only whether one is set.
func (a *App) GetIMConfig() map[string]any {
	cfg := a.configMgr.Get().Feishu
	status := a.GetIMStatus()
	return map[string]any{
		"enabled":      cfg.Enabled,
		"appId":        cfg.AppID,
		"appSecretSet": cfg.AppSecretEnc != "",
		"status":       status[feishu.Platform],
	}
}

// SetFeishuConfig persists the Feishu config (encrypting the secret) and hot-
// reconnects the channel so changes take effect without an app restart. An empty
// appSecret keeps the previously stored one (so the UI can omit it on re-save).
func (a *App) SetFeishuConfig(enabled bool, appID, appSecret string) map[string]any {
	appID = strings.TrimSpace(appID)

	settings := a.configMgr.Get()
	fs := settings.Feishu
	fs.Enabled = enabled
	fs.AppID = appID

	if s := strings.TrimSpace(appSecret); s != "" {
		if a.imSecret == nil {
			return failure("secret box unavailable")
		}
		enc, err := a.imSecret.Encrypt(s, appID)
		if err != nil {
			return failure(fmt.Sprintf("failed to encrypt app secret: %v", err))
		}
		fs.AppSecretEnc = enc
	}
	// If the AppID changed, any secret encrypted under the old AppID (the AAD)
	// can no longer be decrypted — require it to be re-entered.
	if settings.Feishu.AppID != appID && strings.TrimSpace(appSecret) == "" {
		fs.AppSecretEnc = ""
	}

	settings.Feishu = fs
	if err := a.configMgr.Update(settings); err != nil {
		return failure(fmt.Sprintf("failed to save config: %v", err))
	}

	if err := a.reconfigureIMChannels(); err != nil {
		return failure(fmt.Sprintf("saved, but reconnect failed: %v", err))
	}
	return map[string]any{"success": true}
}

// SetFeishuEnabled flips only the Feishu channel's enabled flag and hot-
// reconnects, leaving the stored credentials untouched. This backs the settings
// toggle so it takes effect immediately — without round-tripping the credential
// edit fields (which, if mid-edit, could otherwise clobber the stored secret).
func (a *App) SetFeishuEnabled(enabled bool) map[string]any {
	settings := a.configMgr.Get()
	fs := settings.Feishu
	fs.Enabled = enabled
	settings.Feishu = fs
	if err := a.configMgr.Update(settings); err != nil {
		return failure(fmt.Sprintf("failed to save config: %v", err))
	}
	if err := a.reconfigureIMChannels(); err != nil {
		return failure(fmt.Sprintf("saved, but reconnect failed: %v", err))
	}
	return map[string]any{"success": true}
}

// UnbindFeishu clears the Feishu channel entirely — disabling it, dropping the
// stored credentials, and clearing its paired-user allowlist — then disconnects.
func (a *App) UnbindFeishu() map[string]any {
	settings := a.configMgr.Get()
	settings.Feishu = types.FeishuSettings{}
	if err := a.configMgr.Update(settings); err != nil {
		return failure(fmt.Sprintf("failed to save config: %v", err))
	}
	if a.imStore != nil {
		if n, err := a.imStore.RevokeChannel(feishu.Platform); err != nil {
			slog.Warn("unbind feishu: failed to clear paired users", "err", err)
		} else if n > 0 {
			slog.Info("unbind feishu: cleared paired users", "count", n)
		}
	}
	if err := a.reconfigureIMChannels(); err != nil {
		return failure(fmt.Sprintf("unbound, but disconnect failed: %v", err))
	}
	return map[string]any{"success": true}
}

// GetTelegramConfig returns the Telegram channel state for the channels
// popover. It never returns the bot token: only whether one is stored.
func (a *App) GetTelegramConfig() map[string]any {
	cfg := a.configMgr.Get().Telegram
	status := a.GetIMStatus()
	return map[string]any{
		"enabled":  cfg.Enabled,
		"bound":    cfg.BotTokenEnc != "",
		"botId":    cfg.BotID,
		"username": cfg.Username,
		"status":   status[telegram.Platform],
	}
}

// SetTelegramConfig validates, encrypts, and stores a Telegram bot token, then
// hot-reconnects the channel. Empty botToken keeps the existing token.
func (a *App) SetTelegramConfig(enabled bool, botToken string) map[string]any {
	settings := a.configMgr.Get()
	ts := settings.Telegram
	ts.Enabled = enabled

	if token := strings.TrimSpace(botToken); token != "" {
		if a.imSecret == nil {
			return failure("secret box unavailable")
		}
		ctx, cancel := a.telegramValidationCtx()
		bot, err := telegram.ValidateToken(ctx, token)
		cancel()
		if err != nil {
			return failure(fmt.Sprintf("failed to validate bot token: %v", err))
		}
		botID := fmt.Sprintf("%d", bot.ID)
		enc, err := a.imSecret.Encrypt(token, botID)
		if err != nil {
			return failure(fmt.Sprintf("failed to encrypt bot token: %v", err))
		}
		ts.BotID = botID
		ts.Username = bot.Username
		ts.BotTokenEnc = enc
	}

	settings.Telegram = ts
	if err := a.configMgr.Update(settings); err != nil {
		return failure(fmt.Sprintf("failed to save config: %v", err))
	}
	if err := a.reconfigureIMChannels(); err != nil {
		return failure(fmt.Sprintf("saved, but reconnect failed: %v", err))
	}
	return map[string]any{"success": true, "username": ts.Username, "botId": ts.BotID}
}

// SetTelegramEnabled flips only the enabled flag and hot-reconnects.
func (a *App) SetTelegramEnabled(enabled bool) map[string]any {
	settings := a.configMgr.Get()
	ts := settings.Telegram
	ts.Enabled = enabled
	settings.Telegram = ts
	if err := a.configMgr.Update(settings); err != nil {
		return failure(fmt.Sprintf("failed to save config: %v", err))
	}
	if err := a.reconfigureIMChannels(); err != nil {
		return failure(fmt.Sprintf("saved, but reconnect failed: %v", err))
	}
	return map[string]any{"success": true}
}

// UnbindTelegram clears the Telegram channel entirely — disabling it, dropping
// the stored token, and clearing its paired-user allowlist — then disconnects.
func (a *App) UnbindTelegram() map[string]any {
	settings := a.configMgr.Get()
	settings.Telegram = types.TelegramSettings{}
	if err := a.configMgr.Update(settings); err != nil {
		return failure(fmt.Sprintf("failed to save config: %v", err))
	}
	if a.imStore != nil {
		if n, err := a.imStore.RevokeChannel(telegram.Platform); err != nil {
			slog.Warn("unbind telegram: failed to clear paired users", "err", err)
		} else if n > 0 {
			slog.Info("unbind telegram: cleared paired users", "count", n)
		}
	}
	if err := a.reconfigureIMChannels(); err != nil {
		return failure(fmt.Sprintf("unbound, but disconnect failed: %v", err))
	}
	return map[string]any{"success": true}
}

// ListIMAllowlist returns the paired peers for the settings page.
func (a *App) ListIMAllowlist() []map[string]any {
	if a.imStore == nil {
		return []map[string]any{}
	}
	peers := a.imStore.ListAllowed()
	out := make([]map[string]any, 0, len(peers))
	for _, p := range peers {
		out = append(out, map[string]any{
			"channel":     p.Channel,
			"accountId":   p.AccountID,
			"imUserId":    p.IMUserID,
			"displayName": p.DisplayName,
			"addedAt":     p.AddedAt,
		})
	}
	return out
}

// RevokeIMPeer removes a peer from the allowlist (future messages are denied).
func (a *App) RevokeIMPeer(channel, accountID, imUserID string) map[string]any {
	if a.imStore == nil {
		return failure("IM store unavailable")
	}
	if err := a.imStore.Revoke(channel, accountID, imUserID); err != nil {
		return failure(err.Error())
	}
	a.emitIMReadiness()
	return map[string]any{"success": true}
}

// reconfigureIMChannels rebuilds the running channel set from current config
// without restarting the app. Safe to call before Startup (ctx nil) — it just
// no-ops until the manager is started.
func (a *App) reconfigureIMChannels() error {
	if a.channelMgr == nil || a.ctx == nil {
		return nil
	}
	cfgs := a.imChannelConfigs()
	err := a.channelMgr.Reconfigure(a.ctx, cfgs)
	// A stopped channel never reports its own disconnect, so its last status
	// (typically "connected") would otherwise linger and keep the UI dot green
	// after a disable/unbind. Reset any channel that is no longer enabled; the
	// enabled ones report their own connecting→connected transitions.
	a.resetStatusForDisabledChannels(cfgs)
	a.emitIMReadiness()
	return err
}

// resetStatusForDisabledChannels marks every tracked channel that is not in the
// active config as disconnected, emitting the status event so the settings page
// and popover dots go dark immediately.
func (a *App) resetStatusForDisabledChannels(active []channels.ChannelConfig) {
	enabled := make(map[string]bool, len(active))
	for _, c := range active {
		enabled[c.Platform] = true
	}
	a.imStatusMu.Lock()
	var stale []string
	for id, st := range a.imStatus {
		if !enabled[id] && st.State != channels.StatusDisconnected {
			stale = append(stale, id)
		}
	}
	a.imStatusMu.Unlock()
	for _, id := range stale {
		a.recordIMStatus(id, channels.StatusDisconnected, "")
	}
}

func failure(msg string) map[string]any {
	return map[string]any{"success": false, "error": msg}
}
