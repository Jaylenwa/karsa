package feishu

import (
	"context"
	"encoding/json"
	"fmt"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/jaylen/karsa/internal/channels"
)

// textContent builds a Lark text-message content payload as a properly-escaped
// JSON string. The SDK's NewTextMsgBuilder().Text() does not escape special
// characters (newlines, quotes, backslashes), producing invalid JSON when the
// reply contains them, which the Lark API rejects with code 230001.
func textContent(text string) (string, error) {
	b, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return "", fmt.Errorf("feishu: marshal message content: %w", err)
	}
	return string(b), nil
}

// cardContent builds an interactive-card payload carrying text as lark_md.
// Feishu only allows in-place updates (Message.Patch) on interactive cards, and
// only when the card declares config.update_multi=true — so the live
// placeholder/progress/result uses a card, not a plain text message.
func cardContent(text string) (string, error) {
	if text == "" {
		text = " "
	}
	card := map[string]any{
		"config": map[string]any{"update_multi": true, "wide_screen_mode": true},
		"elements": []any{
			map[string]any{
				"tag":  "div",
				"text": map[string]any{"tag": "lark_md", "content": text},
			},
		},
	}
	b, err := json.Marshal(card)
	if err != nil {
		return "", fmt.Errorf("feishu: marshal card content: %w", err)
	}
	return string(b), nil
}

// Send delivers a plain-text reply (used for short, non-updating messages:
// command/pairing replies and the non-live fallback).
func (c *Channel) Send(ctx context.Context, target channels.Target, reply channels.ReplyPayload) error {
	if reply.Text == "" {
		return nil
	}
	content, err := textContent(reply.Text)
	if err != nil {
		return err
	}
	_, err = c.createMessage(ctx, target.ConvID, larkim.MsgTypeText, content)
	return err
}

// SendLive posts an interactive card and returns its message ID for later
// edits. Implements channels.LiveChannel.
func (c *Channel) SendLive(ctx context.Context, target channels.Target, reply channels.ReplyPayload) (string, error) {
	content, err := cardContent(reply.Text)
	if err != nil {
		return "", err
	}
	return c.createMessage(ctx, target.ConvID, larkim.MsgTypeInteractive, content)
}

// EditLive updates the interactive card in place. Implements channels.LiveChannel.
func (c *Channel) EditLive(ctx context.Context, target channels.Target, messageID string, reply channels.ReplyPayload) error {
	if messageID == "" {
		return fmt.Errorf("feishu: edit message: empty message id")
	}
	content, err := cardContent(reply.Text)
	if err != nil {
		return err
	}

	req := larkim.NewPatchMessageReqBuilder().
		MessageId(messageID).
		Body(larkim.NewPatchMessageReqBodyBuilder().
			Content(content).
			Build()).
		Build()

	resp, err := c.api.Im.Message.Patch(ctx, req)
	if err != nil {
		return fmt.Errorf("feishu: edit message: %w", err)
	}
	if !resp.Success() {
		return fmt.Errorf("feishu: edit message failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	return nil
}
