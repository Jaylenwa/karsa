package wechat

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/channels"
)

// channelVersion is reported to iLink in every getupdates base_info.
const channelVersion = "1.0.2"

// iLink item type tags.
const (
	itemTypeText  = 1
	itemTypeImage = 2
	itemTypeVoice = 3
	itemTypeFile  = 4
	itemTypeVideo = 5
)

// iLink wire types (subset). Field names are the confirmed iLink message shape;
// the getupdates envelope list key is accepted as either update_list or updates.
type ilinkTextItem struct {
	Text string `json:"text"`
}

// ilinkCdnMedia is the CDN reference carried by every media item (inbound and
// outbound). The bytes it points at are AES-128-ECB encrypted.
type ilinkCdnMedia struct {
	EncryptQueryParam string `json:"encrypt_query_param"`
	AesKey            string `json:"aes_key"`
	EncryptType       int    `json:"encrypt_type"`
}

type ilinkImageItem struct {
	Media      ilinkCdnMedia `json:"media"`
	ThumbMedia ilinkCdnMedia `json:"thumb_media"`
	AesKey     string        `json:"aeskey"` // item-level key (hex 16 bytes), preferred over media.aes_key
	MidSize    int           `json:"mid_size"`
}

type ilinkFileItem struct {
	Media    ilinkCdnMedia `json:"media"`
	FileName string        `json:"file_name"`
	Len      string        `json:"len"`
}

type ilinkVoiceItem struct {
	Media      ilinkCdnMedia `json:"media"`
	Text       string        `json:"text"` // WeChat-side ASR transcript
	EncodeType int           `json:"encode_type"`
}

type ilinkVideoItem struct {
	Media      ilinkCdnMedia `json:"media"`
	ThumbMedia ilinkCdnMedia `json:"thumb_media"`
	VideoSize  int           `json:"video_size"`
}

type ilinkItem struct {
	Type      int             `json:"type"` // 1=text 2=image 3=voice 4=file 5=video
	TextItem  ilinkTextItem   `json:"text_item"`
	ImageItem *ilinkImageItem `json:"image_item"`
	FileItem  *ilinkFileItem  `json:"file_item"`
	VoiceItem *ilinkVoiceItem `json:"voice_item"`
	VideoItem *ilinkVideoItem `json:"video_item"`
}

type ilinkMessage struct {
	MessageID    json.Number `json:"message_id"` // numeric id; used for dedup RawID
	ClientID     string      `json:"client_id"`
	FromUserID   string      `json:"from_user_id"`
	ToUserID     string      `json:"to_user_id"`
	GroupID      string      `json:"group_id"`
	MessageType  int         `json:"message_type"` // 1=user 2=bot
	ContextToken string      `json:"context_token"`
	ItemList     []ilinkItem `json:"item_list"`
}

type getUpdatesResponse struct {
	GetUpdatesBuf string         `json:"get_updates_buf"`
	ContextToken  string         `json:"context_token"`
	Msgs          []ilinkMessage `json:"msgs"`
}

// Start runs the getupdates long-poll loop, delivering normalized inbound
// messages to sink until ctx is cancelled. Each poll holds ~35s server-side; the
// request is ctx-bound, so the manager's Stop (which cancels ctx) ends the loop
// promptly.
func (c *Channel) Start(ctx context.Context, sink channels.InboundSink) error {
	c.report(channels.StatusConnecting, "")
	url := c.baseURL + "/ilink/bot/getupdates"
	connected := false
	backoff := time.Second

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.mu.Lock()
		cursor := c.cursor
		c.mu.Unlock()

		status, raw, err := doJSON(ctx, c.client, http.MethodPost, url, c.botToken, map[string]any{
			"get_updates_buf": cursor,
			"base_info":       map[string]any{"channel_version": channelVersion},
		})
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			connected = false
			c.report(channels.StatusReconnecting, err.Error())
			if !sleepCtx(ctx, backoff) {
				return ctx.Err()
			}
			backoff = nextBackoff(backoff)
			continue
		}
		if status < 200 || status >= 300 {
			connected = false
			c.report(channels.StatusError, fmt.Sprintf("getupdates HTTP %d", status))
			slog.Warn("wechat: getupdates non-2xx", "status", status, "body", truncate(string(raw), 200))
			if !sleepCtx(ctx, backoff) {
				return ctx.Err()
			}
			backoff = nextBackoff(backoff)
			continue
		}

		var resp getUpdatesResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			slog.Warn("wechat: getupdates decode failed", "err", err, "body", truncate(string(raw), 200))
			if !sleepCtx(ctx, backoff) {
				return ctx.Err()
			}
			backoff = nextBackoff(backoff)
			continue
		}

		if !connected {
			connected = true
			c.report(channels.StatusConnected, "")
		}
		backoff = time.Second

		// Advance the cursor so the next poll only returns newer updates.
		if resp.GetUpdatesBuf != "" {
			c.mu.Lock()
			c.cursor = resp.GetUpdatesBuf
			c.mu.Unlock()
		}

		msgs := resp.Msgs
		if len(msgs) > 0 {
			slog.Info("wechat: getupdates parsed", "count", len(msgs))
		}
		for _, m := range msgs {
			if m.ContextToken == "" {
				m.ContextToken = resp.ContextToken
			}
			if msg, ok := c.toInbound(m); ok {
				// Drop iLink redeliveries that arrive with a fresh message_id: the
				// store's rawID dedup can't catch those, so fingerprint on stable
				// content instead.
				if c.seenRecently(fingerprint(m), time.Now()) {
					slog.Info("wechat: dropping duplicate redelivery", "from", msg.Sender.IMUserID, "rawID", msg.RawID)
					continue
				}
				c.hydrateAttachments(ctx, m, &msg)
				slog.Info("wechat: inbound accepted", "from", msg.Sender.IMUserID, "conv", msg.Conv.IMChatID, "kind", msg.Conv.Kind, "rawID", msg.RawID, "attachments", len(msg.Attachments))
				sink(ctx, msg)
			}
		}
	}
}

// Stop is a no-op: the getupdates loop owns no resources beyond the ctx-bound
// HTTP request, which the manager cancels by cancelling the run context.
func (c *Channel) Stop(ctx context.Context) error { return nil }

// toInbound normalizes an iLink message into a platform-neutral InboundMessage.
// Text-only v1: it returns ok=false for non-user messages and messages without
// any text item (image/voice/file/video items are logged and dropped). As a
// side effect it records reply routing (peer + context_token) for the
// conversation so a later Send can address it back.
func (c *Channel) toInbound(m ilinkMessage) (channels.InboundMessage, bool) {
	// Only user messages (message_type 1). 0 is tolerated as a missing-field
	// default; 2 is the bot's own echo and must be ignored.
	if m.MessageType != 0 && m.MessageType != 1 {
		return channels.InboundMessage{}, false
	}

	var parts []string
	hasMedia := false
	for _, it := range m.ItemList {
		switch it.Type {
		case 0, itemTypeText: // text (0 tolerated as default)
			if t := strings.TrimSpace(it.TextItem.Text); t != "" {
				parts = append(parts, t)
			}
		case itemTypeVoice: // voice: fold WeChat's ASR transcript into the text
			if it.VoiceItem != nil {
				if t := strings.TrimSpace(it.VoiceItem.Text); t != "" {
					parts = append(parts, t)
				}
			}
		case itemTypeImage, itemTypeFile, itemTypeVideo:
			hasMedia = true
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	// Accept when there is text (incl. folded voice ASR) or downloadable media.
	if text == "" && !hasMedia {
		return channels.InboundMessage{}, false
	}

	convID := m.FromUserID
	kind := channels.ConversationDM
	if m.GroupID != "" {
		convID = m.GroupID
		kind = channels.ConversationGroup
	}

	// Remember how to address a reply back to this conversation.
	c.mu.Lock()
	c.convs[convID] = convMeta{
		peerUserID:   m.FromUserID,
		groupID:      m.GroupID,
		contextToken: m.ContextToken,
	}
	c.mu.Unlock()

	return channels.InboundMessage{
		Channel:   Platform,
		AccountID: c.botID,
		Sender:    channels.Identity{IMUserID: m.FromUserID},
		Conv: channels.Conversation{
			IMChatID: convID,
			Kind:     kind,
		},
		Text:      text,
		RawID:     firstNonEmpty(m.MessageID.String(), m.ClientID, m.ContextToken),
		Mentioned: c.mentioned(m),
	}, true
}

// hydrateAttachments downloads and AES-128-ECB decrypts every image/file/video
// item into msg.Attachments. Voice items carry no downloadable payload here (the
// ASR transcript was already folded into msg.Text). Failures are logged and
// skipped so a broken media blob never blocks the text portion of the message.
func (c *Channel) hydrateAttachments(ctx context.Context, m ilinkMessage, msg *channels.InboundMessage) {
	seen := map[string]bool{}
	add := func(media ilinkCdnMedia, keyOverride, name, label string) {
		if media.EncryptQueryParam == "" {
			return
		}
		if seen[media.EncryptQueryParam] {
			return
		}
		seen[media.EncryptQueryParam] = true
		aesKey := media.AesKey
		if keyOverride != "" {
			aesKey = keyOverride
		}
		data, err := downloadAndDecryptCDN(ctx, c.client, media.EncryptQueryParam, aesKey, label)
		if err != nil {
			slog.Warn("wechat: media download failed, skipping", "label", label, "err", err)
			return
		}
		mime := http.DetectContentType(data)
		msg.Attachments = append(msg.Attachments, channels.InboundAttachment{
			Name:     name,
			MimeType: mime,
			Data:     data,
		})
	}

	for i, it := range m.ItemList {
		switch it.Type {
		case itemTypeImage:
			if it.ImageItem != nil {
				name := fmt.Sprintf("wechat-image-%d", i)
				add(it.ImageItem.Media, it.ImageItem.AesKey, name, "image")
			}
		case itemTypeFile:
			if it.FileItem != nil {
				name := it.FileItem.FileName
				if name == "" {
					name = fmt.Sprintf("wechat-file-%d", i)
				}
				add(it.FileItem.Media, "", name, "file")
			}
		case itemTypeVideo:
			if it.VideoItem != nil {
				name := fmt.Sprintf("wechat-video-%d", i)
				add(it.VideoItem.Media, "", name, "video")
			}
		}
	}
}

// mentioned reports whether the bot was @-mentioned in a group. The iLink
// mention item format is not yet confirmed, so v1 conservatively returns false:
// the manager then ignores un-mentioned group messages, avoiding reply spam.
// DMs do not depend on this.
func (c *Channel) mentioned(m ilinkMessage) bool { return false }

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// sleepCtx waits d or returns false if ctx is cancelled first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// nextBackoff doubles d up to a 30s ceiling.
func nextBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > 30*time.Second {
		return 30 * time.Second
	}
	return d
}
