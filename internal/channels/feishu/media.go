package feishu

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/jaylen/karsa/internal/channels"
)

// hydrateAttachments downloads any image media referenced by the message and
// attaches the bytes, so the router can feed them to the agent. Best-effort: a
// reference that fails to download is logged and skipped. messageID is the Lark
// message the resources belong to.
func (c *Channel) hydrateAttachments(ctx context.Context, messageID string, msg *channels.InboundMessage) {
	for _, ref := range msg.Media {
		if ref.Kind != "image" || ref.URL == "" {
			continue
		}
		att, err := c.downloadImage(ctx, messageID, ref.URL)
		if err != nil {
			slog.Warn("feishu: failed to download inbound image; skipping", "err", err)
			continue
		}
		msg.Attachments = append(msg.Attachments, att)
	}
}

// downloadImage fetches an image resource (by message + image_key) and returns
// it as an InboundAttachment with a sniffed MIME type.
func (c *Channel) downloadImage(ctx context.Context, messageID, imageKey string) (channels.InboundAttachment, error) {
	req := larkim.NewGetMessageResourceReqBuilder().
		MessageId(messageID).
		FileKey(imageKey).
		Type("image").
		Build()

	resp, err := c.api.Im.MessageResource.Get(ctx, req)
	if err != nil {
		return channels.InboundAttachment{}, err
	}
	if !resp.Success() {
		return channels.InboundAttachment{}, fmt.Errorf("feishu: get message resource failed: code=%d msg=%s", resp.Code, resp.Msg)
	}

	data, err := io.ReadAll(resp.File)
	if err != nil {
		return channels.InboundAttachment{}, err
	}

	mime := http.DetectContentType(data)
	name := resp.FileName
	if name == "" {
		name = imageKey
	}
	return channels.InboundAttachment{Name: name, MimeType: mime, Data: data}, nil
}
