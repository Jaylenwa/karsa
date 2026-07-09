package wechat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jaylen/karsa/internal/channels"
)

// Send delivers a plain-text reply via the iLink sendmessage endpoint. The reply
// is addressed back to the original sender (or group) and threaded with the
// conversation's most recent context_token, both recalled from the routing
// recorded when the inbound message was received.
func (c *Channel) Send(ctx context.Context, target channels.Target, reply channels.ReplyPayload) error {
	if reply.Text == "" {
		return nil
	}

	c.mu.Lock()
	meta, ok := c.convs[target.ConvID]
	c.mu.Unlock()
	if !ok {
		// No remembered routing (e.g. a reply after a restart). Best-effort: use
		// the target conv id as the recipient.
		meta = convMeta{peerUserID: target.ConvID}
	}

	items := []any{
		map[string]any{
			"type":      1,
			"text_item": map[string]any{"text": reply.Text},
		},
	}
	_, err := c.postSendMessage(ctx, meta, items)
	if err != nil {
		return fmt.Errorf("wechat: sendmessage: %w", err)
	}
	return nil
}

// postSendMessage wraps item_list in iLink's mandatory message envelope and POSTs
// it to sendmessage. The bot message is wrapped in "msg", and several fields are
// mandatory even when empty (from_user_id, client_id, message_state, base_info);
// omitting any of them makes iLink return HTTP 200 with {"ret":-2} and silently
// drop the message. Returns the application-level "ret" so callers can react to
// recoverable failures (e.g. ret=-2 = expired context_token).
func (c *Channel) postSendMessage(ctx context.Context, meta convMeta, items []any) (ret int, err error) {
	msg := map[string]any{
		"from_user_id":  "",
		"to_user_id":    meta.peerUserID,
		"client_id":     clientID(),
		"message_type":  2, // sent by the bot
		"message_state": 2, // FINISH (send complete)
		"context_token": meta.contextToken,
		"item_list":     items,
	}
	if meta.groupID != "" {
		msg["group_id"] = meta.groupID
	}
	body := map[string]any{
		"msg":       msg,
		"base_info": map[string]any{"channel_version": channelVersion},
	}

	url := c.baseURL + "/ilink/bot/sendmessage"
	status, raw, err := doJSON(ctx, c.client, http.MethodPost, url, c.botToken, body)
	if err != nil {
		return 0, err
	}
	if status < 200 || status >= 300 {
		return 0, fmt.Errorf("HTTP %d: %s", status, truncate(string(raw), 200))
	}
	// iLink reports application-level failures with a non-zero "ret" on an
	// otherwise 200 response, then silently drops the message. Surface those.
	var ack struct {
		Ret int `json:"ret"`
	}
	if json.Unmarshal(raw, &ack) == nil && ack.Ret != 0 {
		return ack.Ret, fmt.Errorf("ret=%d: %s", ack.Ret, truncate(string(raw), 200))
	}
	return 0, nil
}
