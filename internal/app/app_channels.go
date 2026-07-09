package app

import (
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/channels"
	"github.com/jaylen/karsa/internal/channels/feishu"
	"github.com/jaylen/karsa/internal/channels/telegram"
	"github.com/jaylen/karsa/internal/channels/wechat"
	"github.com/jaylen/karsa/internal/im"
	"github.com/jaylen/karsa/internal/types"
)

// StartRun implements channels.Runner. It adapts a platform-neutral RunSpec into
// a chat stream run, mirroring RunAutomation's non-frontend driving pattern: it
// generates the run/message IDs the app needs and fans stream output to the
// channel's sink via the OnStreamEvent callback.
func (a *App) StartRun(
	spec channels.RunSpec,
	onEvent func(api.StreamEvent),
	onFinish func(status string, err error),
) (channels.RunHandle, error) {
	userMessageID := uuid.NewString()
	permissionProfile := spec.PermissionProfile
	if permissionProfile == "" || permissionProfile == string(types.PermissionProfileDefault) {
		permissionProfile = string(types.PermissionProfileAutoReview)
	}
	chatID := a.startChatStream(api.ChatStreamRequest{
		Text:              spec.Text,
		ChatID:            spec.ChatID,
		RunID:             uuid.NewString(),
		PermissionProfile: permissionProfile,
		ProjectID:         spec.ProjectID,
		ProjectPath:       spec.ProjectPath,
		StartInPlanMode:   false,
		UserMessageID:     userMessageID,
		Attachments:       inboundAttachmentsToAPI(spec.Attachments),
		OriginIM:          true,
	}, &chatStreamCallbacks{
		// Tell the desktop UI an IM-driven run started so it can show the chat
		// and render output live — mirroring automation:chat_started. Without
		// this the UI only sees the result after a manual chat re-fetch.
		OnStarted: func(started chatStreamStarted) {
			msgAtts := inboundAttachmentsToMessageAttachments(spec.Attachments)
			title := spec.Text
			if title == "" && len(msgAtts) > 0 {
				title = msgAtts[0].Name
			}
			a.emitEvent("im:chat_started", map[string]any{
				"chatId":        started.ChatID,
				"runId":         started.RunID,
				"title":         title,
				"text":          spec.Text,
				"userMessageId": userMessageID,
				"projectId":     spec.ProjectID,
				"projectPath":   spec.ProjectPath,
				"isNewChat":     started.IsNewChat,
				// Inbound media (e.g. a phone photo) is persisted to disk, but the
				// live event must carry it too — otherwise the desktop renders the
				// user bubble without the image until a manual chat re-fetch.
				"attachments": msgAtts,
			})
		},
		OnStreamEvent: onEvent,
		OnFinish: func(finish chatStreamFinish) {
			if onFinish != nil {
				onFinish(finish.Status, finish.Err)
			}
		},
	})
	if chatID == "" {
		return channels.RunHandle{}, fmt.Errorf("failed to start IM-driven chat run")
	}
	return channels.RunHandle{ChatID: chatID}, nil
}

// reportIMQueueEvent surfaces IM messages that are waiting behind the current
// IM run. The desktop UI uses this to show phone-originated pending messages
// inside the 手机操控 conversation.
func (a *App) reportIMQueueEvent(event channels.QueueEvent) {
	if event.ID == "" {
		return
	}
	if event.Type == channels.QueueEventDequeued {
		a.emitEvent("im:message_dequeued", map[string]any{
			"id": event.ID,
		})
		return
	}
	if event.Type != channels.QueueEventQueued {
		return
	}
	a.emitEvent("im:message_queued", map[string]any{
		"id":           event.ID,
		"text":         event.Text,
		"channel":      event.Channel,
		"accountId":    event.AccountID,
		"senderName":   event.Sender.DisplayName,
		"senderId":     event.Sender.IMUserID,
		"conversation": event.Conv.Title,
		"attachments":  inboundAttachmentsToMessageAttachments(event.Attachments),
	})
}

// inboundAttachmentsToAPI converts resolved inbound media (e.g. a photo from the
// phone) into the chat-stream attachment shape. Vision gating happens downstream
// in attachments.PrepareAttachments, so unsupported models simply drop these.
func inboundAttachmentsToAPI(atts []channels.InboundAttachment) []api.ChatStreamAttachment {
	if len(atts) == 0 {
		return nil
	}
	out := make([]api.ChatStreamAttachment, 0, len(atts))
	for _, att := range atts {
		out = append(out, api.ChatStreamAttachment{
			Name:       att.Name,
			MimeType:   att.MimeType,
			Size:       int64(len(att.Data)),
			DataBase64: base64.StdEncoding.EncodeToString(att.Data),
		})
	}
	return out
}

// inboundAttachmentsToMessageAttachments mirrors inbound media into the
// MessageAttachment shape the frontend renders, so an IM-driven image shows up
// live (not only after a manual chat re-fetch). Images carry an inline data URL
// built from the raw bytes; non-image files surface as a named attachment.
func inboundAttachmentsToMessageAttachments(atts []channels.InboundAttachment) []api.MessageAttachment {
	if len(atts) == 0 {
		return nil
	}
	out := make([]api.MessageAttachment, 0, len(atts))
	for _, att := range atts {
		item := api.MessageAttachment{
			ID:        uuid.NewString(),
			Kind:      "file",
			Name:      att.Name,
			MimeType:  att.MimeType,
			SizeBytes: int64(len(att.Data)),
		}
		if strings.HasPrefix(att.MimeType, "image/") {
			item.Kind = "image"
			item.DataURL = fmt.Sprintf("data:%s;base64,%s", att.MimeType, base64.StdEncoding.EncodeToString(att.Data))
		}
		out = append(out, item)
	}
	return out
}

// IMChannelBound is the legacy boolean readiness check behind older frontend
// calls. "Bound" now means a connected channel with at least one paired user,
// not merely a decryptable channel config.
func (a *App) IMChannelBound() bool {
	return a.GetIMReadiness().State == IMReadinessReady
}

// imChannelConfigs assembles the IM channel configs to build (at startup and on
// every hot Reconfigure).
//
// Config source = the settings store (config.json), with the app secret stored
// encrypted and decrypted here just-in-time. Environment variables
// (KARSA_FEISHU_APP_ID/SECRET) override the stored config when present, for dev
// convenience. This is the only platform-aware spot on the app side; everything
// downstream is driven by the neutral channels.ChannelConfig. Deny-by-default:
// with no/invalid credentials or disabled config, no channel is built and the IM
// surface is simply off.
func (a *App) imChannelConfigs() []channels.ChannelConfig {
	var cfgs []channels.ChannelConfig

	if cfg := a.feishuChannelConfig(); cfg != nil {
		cfgs = append(cfgs, *cfg)
	}

	if cfg := a.wechatChannelConfig(); cfg != nil {
		cfgs = append(cfgs, *cfg)
	}

	if cfg := a.telegramChannelConfig(); cfg != nil {
		cfgs = append(cfgs, *cfg)
	}

	return cfgs
}

// feishuChannelConfig resolves the Feishu channel config, or nil if it should be
// off. Env vars win over stored settings; otherwise the stored (encrypted)
// secret is decrypted under AAD=AppID.
func (a *App) feishuChannelConfig() *channels.ChannelConfig {
	// Dev override: environment variables.
	if appID, appSecret := os.Getenv("KARSA_FEISHU_APP_ID"), os.Getenv("KARSA_FEISHU_APP_SECRET"); appID != "" && appSecret != "" {
		return &channels.ChannelConfig{
			Platform: feishu.Platform,
			Enabled:  true,
			Settings: map[string]string{"app_id": appID, "app_secret": appSecret},
		}
	}

	if a.configMgr == nil {
		return nil
	}
	fs := a.configMgr.Get().Feishu
	if !fs.Enabled || fs.AppID == "" || fs.AppSecretEnc == "" || a.imSecret == nil {
		return nil
	}
	appSecret, err := a.imSecret.Decrypt(fs.AppSecretEnc, fs.AppID)
	if err != nil {
		slog.Error("feishu: cannot decrypt stored app secret; channel disabled", "err", err)
		return nil
	}
	return &channels.ChannelConfig{
		Platform: feishu.Platform,
		Enabled:  true,
		Settings: map[string]string{"app_id": fs.AppID, "app_secret": appSecret},
	}
}

// wechatChannelConfig resolves the WeChat (iLink) channel config, or nil if it
// should be off. An env var (KARSA_WECHAT_BOT_TOKEN) wins over stored settings
// for dev convenience; otherwise the stored (encrypted) bot token is decrypted
// under AAD=BotID.
func (a *App) wechatChannelConfig() *channels.ChannelConfig {
	// Dev override: environment variable.
	if botToken := os.Getenv("KARSA_WECHAT_BOT_TOKEN"); botToken != "" {
		return &channels.ChannelConfig{
			Platform: wechat.Platform,
			Enabled:  true,
			Settings: map[string]string{"bot_token": botToken},
		}
	}

	if a.configMgr == nil {
		return nil
	}
	ws := a.configMgr.Get().WeChat
	if !ws.Enabled || ws.BotID == "" || ws.BotTokenEnc == "" || a.imSecret == nil {
		return nil
	}
	botToken, err := a.imSecret.Decrypt(ws.BotTokenEnc, ws.BotID)
	if err != nil {
		slog.Error("wechat: cannot decrypt stored bot token; channel disabled", "err", err)
		return nil
	}
	return &channels.ChannelConfig{
		Platform: wechat.Platform,
		Enabled:  true,
		Settings: map[string]string{"bot_token": botToken, "bot_id": ws.BotID, "base_url": ws.BaseURL},
	}
}

// telegramChannelConfig resolves the Telegram channel config, or nil if it
// should be off. Env var KARSA_TELEGRAM_BOT_TOKEN wins for dev convenience.
func (a *App) telegramChannelConfig() *channels.ChannelConfig {
	if botToken := os.Getenv("KARSA_TELEGRAM_BOT_TOKEN"); botToken != "" {
		return &channels.ChannelConfig{
			Platform: telegram.Platform,
			Enabled:  true,
			Settings: map[string]string{"bot_token": botToken},
		}
	}

	if a.configMgr == nil {
		return nil
	}
	ts := a.configMgr.Get().Telegram
	if !ts.Enabled || ts.BotID == "" || ts.BotTokenEnc == "" || a.imSecret == nil {
		return nil
	}
	botToken, err := a.imSecret.Decrypt(ts.BotTokenEnc, ts.BotID)
	if err != nil {
		slog.Error("telegram: cannot decrypt stored bot token; channel disabled", "err", err)
		return nil
	}
	return &channels.ChannelConfig{
		Platform: telegram.Platform,
		Enabled:  true,
		Settings: map[string]string{"bot_token": botToken, "bot_id": ts.BotID, "username": ts.Username},
	}
}

// imStoreAdapter adapts *im.Store to channels.Store: it is the single seam that
// translates between the neutral channels.Binding and the persisted im.Binding,
// keeping internal/channels free of any internal/im dependency.
type imStoreAdapter struct {
	store       *im.Store
	onReadiness func()
}

func newIMStoreAdapter(store *im.Store, onReadiness func()) *imStoreAdapter {
	return &imStoreAdapter{store: store, onReadiness: onReadiness}
}

func (a *imStoreAdapter) IsAllowed(channel, accountID, imUserID string) bool {
	return a.store.IsAllowed(channel, accountID, imUserID)
}

func (a *imStoreAdapter) Binding(convKey string) (channels.Binding, bool) {
	b, ok := a.store.Binding(convKey)
	if !ok {
		return channels.Binding{}, false
	}
	return channels.Binding{
		KarsaChatID:       b.KarsaChatID,
		WorkspaceMode:     b.WorkspaceMode,
		ProjectID:         b.ProjectID,
		ProjectPath:       b.ProjectPath,
		PermissionProfile: b.PermissionProfile,
	}, true
}

func (a *imStoreAdapter) SaveBinding(convKey string, b channels.Binding) error {
	return a.store.SaveBinding(im.Binding{
		ConvKey:           convKey,
		KarsaChatID:       b.KarsaChatID,
		WorkspaceMode:     b.WorkspaceMode,
		ProjectID:         b.ProjectID,
		ProjectPath:       b.ProjectPath,
		PermissionProfile: b.PermissionProfile,
	})
}

func (a *imStoreAdapter) RedeemPairing(channel, accountID string, sender channels.Identity, code string) (bool, error) {
	ok, err := a.store.RedeemPairing(channel, accountID, sender.IMUserID, sender.DisplayName, code)
	if ok && a.onReadiness != nil {
		a.onReadiness()
	}
	return ok, err
}

func (a *imStoreAdapter) MarkSeen(channel, rawID string) bool {
	return a.store.MarkSeen(channel, rawID)
}

func (a *imStoreAdapter) UnmarkSeen(channel, rawID string) {
	a.store.UnmarkSeen(channel, rawID)
}

// GenerateIMPairingCode mints a fresh one-time pairing code (prior code is
// invalidated). The desktop user shows it to the person being added, who DMs it
// to the bot to be added to the allowlist. The UI to display it is a later
// phase; for now the code is returned to the caller (and shown via devtools).
func (a *App) GenerateIMPairingCode() string {
	if a.imStore == nil {
		return ""
	}
	code, err := a.imStore.GeneratePairingCode(im.DefaultPairingTTL)
	if err != nil {
		slog.Error("failed to generate IM pairing code", "err", err)
		return ""
	}
	return code
}

// GetIMChatID returns the karsa chat id that all IM input funnels into, or ""
// if no IM conversation has been established yet. The desktop "手机操控" entry
// uses it to focus that single conversation.
func (a *App) GetIMChatID() string {
	if a.imStore == nil {
		return ""
	}
	b, ok := a.imStore.Binding(channels.IMSingletonConvKey)
	if !ok {
		return ""
	}
	return b.KarsaChatID
}

// EnsureIMChat returns the single karsa chat all IM input funnels into, creating
// it (and recording it in the IM binding) if it does not yet exist. Because both
// inbound phone messages and the desktop "手机操控" view drive this same chat id,
// it must be stable from the start — so we reserve it here rather than lazily on
// the first message.
func (a *App) EnsureIMChat() string {
	if a.imStore == nil {
		return ""
	}
	b, _ := a.imStore.Binding(channels.IMSingletonConvKey)
	if b.KarsaChatID != "" {
		if st, err := a.store.GetState(); err == nil && st != nil && st.Chats[b.KarsaChatID] != nil {
			return b.KarsaChatID
		}
	}
	chatID := a.CreateChat("手机操控").Chat.ID
	if chatID == "" {
		return ""
	}
	b.ConvKey = channels.IMSingletonConvKey
	b.KarsaChatID = chatID
	if b.WorkspaceMode == "" {
		b.WorkspaceMode = "sandbox"
	}
	if b.PermissionProfile == "" || b.PermissionProfile == string(types.PermissionProfileDefault) {
		b.PermissionProfile = string(types.PermissionProfileAutoReview)
	}
	if err := a.imStore.SaveBinding(b); err != nil {
		slog.Error("failed to persist IM chat binding", "err", err)
	}
	return chatID
}

// Compile-time assertions.
var (
	_ channels.Runner = (*App)(nil)
	_ channels.Store  = (*imStoreAdapter)(nil)
)
