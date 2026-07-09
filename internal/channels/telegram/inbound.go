package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/channels"
)

const (
	getUpdatesTimeoutSeconds = 35
	defaultValidateTimeout   = 10 * time.Second
)

type update struct {
	UpdateID int64    `json:"update_id"`
	Message  *message `json:"message"`
}

type message struct {
	MessageID int64       `json:"message_id"`
	From      *User       `json:"from"`
	Chat      chat        `json:"chat"`
	Text      string      `json:"text"`
	Caption   string      `json:"caption"`
	Photo     []photoSize `json:"photo"`
	Entities  []entity    `json:"entities"`
}

type chat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

type entity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

type photoSize struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FileSize     int    `json:"file_size"`
}

// Start validates the token, clears any webhook, and runs getUpdates long
// polling until ctx is cancelled.
func (c *Channel) Start(ctx context.Context, sink channels.InboundSink) error {
	c.report(channels.StatusConnecting, "")

	bot, err := validateTokenWithClient(ctx, c.client, c.baseURL, c.botToken)
	if err != nil {
		c.report(channels.StatusError, err.Error())
		return err
	}
	c.mu.Lock()
	c.botID = strconv.FormatInt(bot.ID, 10)
	c.username = bot.Username
	c.mu.Unlock()

	// If the bot was previously configured with a webhook, getUpdates is
	// disabled. Clear the webhook, then advance the poll offset to the current
	// queue tail so old messages sent while karsa was offline do not replay.
	if _, err := postJSON[bool](ctx, c.client, c.baseURL, c.botToken, "deleteWebhook", map[string]any{"drop_pending_updates": false}); err != nil {
		slog.Warn("telegram: deleteWebhook failed; getUpdates may be blocked", "err", err)
	}
	c.skipBacklog(ctx)

	connected := false
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.mu.Lock()
		offset := c.offset
		c.mu.Unlock()

		params := url.Values{}
		params.Set("timeout", strconv.Itoa(getUpdatesTimeoutSeconds))
		params.Set("allowed_updates", `["message"]`)
		if offset > 0 {
			params.Set("offset", strconv.FormatInt(offset, 10))
		}

		updates, err := getJSON[[]update](ctx, c.client, c.baseURL, c.botToken, "getUpdates", params)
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

		if !connected {
			connected = true
			c.report(channels.StatusConnected, "")
		}
		backoff = time.Second

		for _, u := range updates {
			c.mu.Lock()
			if u.UpdateID >= c.offset {
				c.offset = u.UpdateID + 1
			}
			c.mu.Unlock()
			if msg, ok := c.toInbound(u); ok {
				c.hydrateAttachments(ctx, u.Message, &msg)
				sink(ctx, msg)
			}
		}
	}
}

// Stop is a no-op: getUpdates is ctx-bound and exits when the manager cancels.
func (c *Channel) Stop(ctx context.Context) error { return nil }

func (c *Channel) skipBacklog(ctx context.Context) {
	var next int64
	for {
		if ctx.Err() != nil {
			return
		}
		params := url.Values{}
		params.Set("timeout", "0")
		params.Set("limit", "100")
		params.Set("allowed_updates", `["message"]`)
		if next > 0 {
			params.Set("offset", strconv.FormatInt(next, 10))
		}
		updates, err := getJSON[[]update](ctx, c.client, c.baseURL, c.botToken, "getUpdates", params)
		if err != nil {
			slog.Warn("telegram: initial getUpdates failed; continuing from current offset", "err", err)
			return
		}
		if len(updates) == 0 {
			if next > 0 {
				c.mu.Lock()
				c.offset = next
				c.mu.Unlock()
			}
			return
		}
		for _, u := range updates {
			if u.UpdateID >= next {
				next = u.UpdateID + 1
			}
		}
	}
}

func (c *Channel) toInbound(u update) (channels.InboundMessage, bool) {
	m := u.Message
	if m == nil || m.From == nil {
		return channels.InboundMessage{}, false
	}
	text := strings.TrimSpace(firstNonEmpty(m.Text, m.Caption))
	if text == "" && len(m.Photo) == 0 {
		return channels.InboundMessage{}, false
	}

	kind := channels.ConversationGroup
	if m.Chat.Type == "private" {
		kind = channels.ConversationDM
	}
	displayName := strings.TrimSpace(strings.Join([]string{m.From.FirstName, m.From.LastName}, " "))
	if displayName == "" {
		displayName = m.From.Username
	}

	return channels.InboundMessage{
		Channel:   Platform,
		AccountID: c.currentBotID(),
		Sender: channels.Identity{
			IMUserID:    strconv.FormatInt(m.From.ID, 10),
			DisplayName: displayName,
		},
		Conv: channels.Conversation{
			IMChatID: strconv.FormatInt(m.Chat.ID, 10),
			Kind:     kind,
			Title:    firstNonEmpty(m.Chat.Title, m.Chat.Username, strings.TrimSpace(strings.Join([]string{m.Chat.FirstName, m.Chat.LastName}, " "))),
		},
		Text:      normalizeStartText(text),
		RawID:     fmt.Sprintf("%d/%d", u.UpdateID, m.MessageID),
		Mentioned: kind == channels.ConversationDM || c.mentioned(m),
	}, true
}

func (c *Channel) currentBotID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.botID
}

func (c *Channel) currentUsername() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.username
}

// normalizeStartText turns Telegram deep-link payloads into the pairing code
// that the shared allowlist gate expects.
func normalizeStartText(text string) string {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 2 && strings.HasPrefix(fields[0], "/start") {
		return fields[1]
	}
	return text
}

func (c *Channel) mentioned(m *message) bool {
	username := strings.ToLower(strings.TrimPrefix(c.currentUsername(), "@"))
	if username == "" {
		return false
	}
	lower := strings.ToLower(firstNonEmpty(m.Text, m.Caption))
	if strings.Contains(lower, "@"+username) {
		return true
	}
	for _, ent := range m.Entities {
		if ent.Type == "bot_command" && strings.HasPrefix(lower, "/start@"+username) {
			return true
		}
	}
	return false
}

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

func nextBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > 30*time.Second {
		return 30 * time.Second
	}
	return d
}
