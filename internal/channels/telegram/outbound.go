package telegram

import (
	"context"
	"strconv"

	"github.com/jaylen/karsa/internal/channels"
)

// Send delivers a plain-text reply through Telegram sendMessage.
func (c *Channel) Send(ctx context.Context, target channels.Target, reply channels.ReplyPayload) error {
	if reply.Text == "" {
		return nil
	}
	chatID, err := strconv.ParseInt(target.ConvID, 10, 64)
	if err != nil {
		return err
	}
	_, err = postJSON[message](ctx, c.client, c.baseURL, c.botToken, "sendMessage", map[string]any{
		"chat_id": chatID,
		"text":    reply.Text,
	})
	return err
}
