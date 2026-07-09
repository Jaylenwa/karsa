package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/channels"
	"github.com/jaylen/karsa/internal/channels/feishu"
	"github.com/jaylen/karsa/internal/channels/telegram"
	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/im"
	"github.com/jaylen/karsa/internal/secret"
	"github.com/jaylen/karsa/internal/types"
)

func newSettingsTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	cfgMgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return &App{
		configMgr: cfgMgr,
		imStore:   im.New(dir),
		imSecret:  secret.New(filepath.Join(dir, ".im-key")),
		imStatus:  map[string]imChannelStatus{},
	}
}

func TestSetFeishuConfig_EncryptsAndNeverLeaksPlaintext(t *testing.T) {
	a := newSettingsTestApp(t)
	const appID, appSecret = "cli_app_123", "super-secret-value"

	if res := a.SetFeishuConfig(true, appID, appSecret); res["success"] != true {
		t.Fatalf("SetFeishuConfig failed: %+v", res)
	}

	// Stored ciphertext must exist and must not be the plaintext.
	stored := a.configMgr.Get().Feishu
	if stored.AppSecretEnc == "" {
		t.Fatalf("app secret was not persisted")
	}
	if stored.AppSecretEnc == appSecret {
		t.Fatalf("app secret persisted in plaintext")
	}
	if !stored.Enabled || stored.AppID != appID {
		t.Fatalf("config not persisted: %+v", stored)
	}

	// GetIMConfig exposes only whether a secret is set, never the value.
	got := a.GetIMConfig()
	if got["appSecretSet"] != true {
		t.Fatalf("appSecretSet should be true")
	}
	for k, v := range got {
		if s, ok := v.(string); ok && s == appSecret {
			t.Fatalf("GetIMConfig leaked plaintext secret in key %q", k)
		}
	}

	// The config source decrypts back to the original secret (AAD=AppID).
	cfg := a.feishuChannelConfig()
	if cfg == nil {
		t.Fatalf("feishuChannelConfig returned nil for enabled config")
	}
	if cfg.Get("app_secret") != appSecret {
		t.Fatalf("decrypted secret = %q, want original", cfg.Get("app_secret"))
	}
	if cfg.Get("app_id") != appID {
		t.Fatalf("app_id = %q, want %q", cfg.Get("app_id"), appID)
	}
}

func TestSetFeishuConfig_EmptySecretKeepsPrior(t *testing.T) {
	a := newSettingsTestApp(t)
	const appID, appSecret = "cli_app_123", "secret-1"

	a.SetFeishuConfig(true, appID, appSecret)
	encBefore := a.configMgr.Get().Feishu.AppSecretEnc

	// Re-save with an empty secret (same appID): the prior ciphertext is kept.
	if res := a.SetFeishuConfig(false, appID, ""); res["success"] != true {
		t.Fatalf("re-save failed: %+v", res)
	}
	after := a.configMgr.Get().Feishu
	if after.AppSecretEnc != encBefore {
		t.Fatalf("empty secret on re-save must keep prior ciphertext")
	}
	if after.Enabled {
		t.Fatalf("enabled flag should have been updated to false")
	}
}

func TestFeishuChannelConfig_DisabledOrIncompleteIsOff(t *testing.T) {
	a := newSettingsTestApp(t)

	// Nothing configured -> off.
	if cfg := a.feishuChannelConfig(); cfg != nil {
		t.Fatalf("unconfigured feishu should be off, got %+v", cfg)
	}

	// Configured but disabled -> off.
	a.SetFeishuConfig(false, "cli_app_123", "secret-1")
	if cfg := a.feishuChannelConfig(); cfg != nil {
		t.Fatalf("disabled feishu should be off, got %+v", cfg)
	}
}

func TestGetIMReadiness_RequiresConnectedChannelAndPairedUser(t *testing.T) {
	a := newSettingsTestApp(t)

	if got := a.GetIMReadiness(); got.State != IMReadinessNone {
		t.Fatalf("unconfigured readiness = %+v, want none", got)
	}

	if res := a.SetFeishuConfig(true, "cli_app_123", "secret-1"); res["success"] != true {
		t.Fatalf("SetFeishuConfig: %+v", res)
	}
	if got := a.GetIMReadiness(); got.State != IMReadinessNone {
		t.Fatalf("configured but no connected status = %+v, want none", got)
	}

	a.imStatus[feishu.Platform] = imChannelStatus{State: channels.StatusConnected}
	if got := a.GetIMReadiness(); got.State != IMReadinessUnpaired || got.ConnectedCount != 1 || got.PairedCount != 0 {
		t.Fatalf("connected without allowlist = %+v, want unpaired", got)
	}

	code, err := a.imStore.GeneratePairingCode(time.Minute)
	if err != nil {
		t.Fatalf("GeneratePairingCode: %v", err)
	}
	if ok, err := a.imStore.RedeemPairing(feishu.Platform, "acct", "user-1", "User One", code); err != nil || !ok {
		t.Fatalf("RedeemPairing ok=%v err=%v", ok, err)
	}
	got := a.GetIMReadiness()
	if got.State != IMReadinessReady || got.PairedCount != 1 || got.ChannelStates[feishu.Platform] != IMReadinessReady {
		t.Fatalf("connected with paired user = %+v, want ready", got)
	}
}

// TestGetIMReadiness_ReportsConnectingDuringHandshake covers the popover case
// where a freshly-launched channel is mid-handshake (connecting/reconnecting).
// Without this branch the popover showed "Not connected" even though the
// transport was actively trying, which made it look like nothing was happening.
func TestGetIMReadiness_ReportsConnectingDuringHandshake(t *testing.T) {
	a := newSettingsTestApp(t)
	if res := a.SetFeishuConfig(true, "cli_app_123", "secret-1"); res["success"] != true {
		t.Fatalf("SetFeishuConfig: %+v", res)
	}

	// Pre-connect handshake.
	a.imStatus[feishu.Platform] = imChannelStatus{State: channels.StatusConnecting}
	got := a.GetIMReadiness()
	if got.State != IMReadinessConnecting {
		t.Fatalf("connecting readiness state = %q, want %q", got.State, IMReadinessConnecting)
	}
	if got.ChannelStates[feishu.Platform] != IMReadinessConnecting {
		t.Fatalf("connecting channel state = %q, want %q", got.ChannelStates[feishu.Platform], IMReadinessConnecting)
	}
	if got.ConnectedCount != 0 {
		t.Fatalf("connecting readiness should not count as connected, got %d", got.ConnectedCount)
	}

	// Mid-reconnect after a transient drop — same UI state.
	a.imStatus[feishu.Platform] = imChannelStatus{State: channels.StatusReconnecting}
	got = a.GetIMReadiness()
	if got.State != IMReadinessConnecting || got.ChannelStates[feishu.Platform] != IMReadinessConnecting {
		t.Fatalf("reconnecting readiness = %+v, want connecting", got)
	}

	// Once the gateway is fully up, the readiness state should advance.
	a.imStatus[feishu.Platform] = imChannelStatus{State: channels.StatusConnected}
	got = a.GetIMReadiness()
	if got.State != IMReadinessUnpaired || got.ChannelStates[feishu.Platform] != IMReadinessUnpaired {
		t.Fatalf("post-connect readiness = %+v, want unpaired", got)
	}

	// A transport-level failure must surface as "error" so the popover
	// can distinguish "we never tried" from "we tried and it broke".
	a.imStatus[feishu.Platform] = imChannelStatus{State: channels.StatusError, Detail: "telegram API request failed"}
	got = a.GetIMReadiness()
	if got.State != IMReadinessError {
		t.Fatalf("error readiness state = %q, want %q", got.State, IMReadinessError)
	}
	if got.ChannelStates[feishu.Platform] != IMReadinessError {
		t.Fatalf("error channel state = %q, want %q", got.ChannelStates[feishu.Platform], IMReadinessError)
	}
}

func TestTelegramChannelConfig_DecryptsStoredToken(t *testing.T) {
	a := newSettingsTestApp(t)
	const botID, token = "123456789", "123456789:secret-token"
	enc, err := a.imSecret.Encrypt(token, botID)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	settings := a.configMgr.Get()
	settings.Telegram = types.TelegramSettings{
		Enabled:     true,
		BotID:       botID,
		Username:    "karsa_bot",
		BotTokenEnc: enc,
	}
	if err := a.configMgr.Update(settings); err != nil {
		t.Fatalf("Update: %v", err)
	}

	cfg := a.telegramChannelConfig()
	if cfg == nil {
		t.Fatalf("telegramChannelConfig returned nil")
	}
	if cfg.Platform != telegram.Platform || cfg.Get("bot_token") != token || cfg.Get("username") != "karsa_bot" {
		t.Fatalf("unexpected telegram config: %+v", cfg)
	}
}
