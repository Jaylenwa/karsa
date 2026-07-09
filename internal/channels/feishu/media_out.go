package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/jaylen/karsa/internal/channels"
)

var _ channels.MediaChannel = (*Channel)(nil)

// SendMedia uploads an outbound file and sends it to the conversation as an
// image or file message. Implements channels.MediaChannel.
func (c *Channel) SendMedia(ctx context.Context, target channels.Target, m channels.OutboundMedia) error {
	if len(m.Data) == 0 {
		return nil
	}
	if m.IsImage {
		return c.sendImage(ctx, target, m)
	}
	return c.sendFile(ctx, target, m)
}

func (c *Channel) sendImage(ctx context.Context, target channels.Target, m channels.OutboundMedia) error {
	upReq := larkim.NewCreateImageReqBuilder().
		Body(larkim.NewCreateImageReqBodyBuilder().
			ImageType("message").
			Image(bytes.NewReader(m.Data)).
			Build()).
		Build()
	upResp, err := c.api.Im.Image.Create(ctx, upReq)
	if err != nil {
		return fmt.Errorf("feishu: upload image: %w", err)
	}
	if !upResp.Success() {
		return fmt.Errorf("feishu: upload image failed: code=%d msg=%s", upResp.Code, upResp.Msg)
	}
	if upResp.Data == nil || upResp.Data.ImageKey == nil {
		return fmt.Errorf("feishu: upload image returned no image_key")
	}

	content, err := json.Marshal(map[string]string{"image_key": *upResp.Data.ImageKey})
	if err != nil {
		return fmt.Errorf("feishu: marshal image content: %w", err)
	}
	_, err = c.createMessage(ctx, target.ConvID, larkim.MsgTypeImage, string(content))
	return err
}

func (c *Channel) sendFile(ctx context.Context, target channels.Target, m channels.OutboundMedia) error {
	name := m.Name
	if name == "" {
		name = "file"
	}
	upReq := larkim.NewCreateFileReqBuilder().
		Body(larkim.NewCreateFileReqBodyBuilder().
			FileType("stream").
			FileName(name).
			File(bytes.NewReader(m.Data)).
			Build()).
		Build()
	upResp, err := c.api.Im.File.Create(ctx, upReq)
	if err != nil {
		return fmt.Errorf("feishu: upload file: %w", err)
	}
	if !upResp.Success() {
		return fmt.Errorf("feishu: upload file failed: code=%d msg=%s", upResp.Code, upResp.Msg)
	}
	if upResp.Data == nil || upResp.Data.FileKey == nil {
		return fmt.Errorf("feishu: upload file returned no file_key")
	}

	content, err := json.Marshal(map[string]string{"file_key": *upResp.Data.FileKey})
	if err != nil {
		return fmt.Errorf("feishu: marshal file content: %w", err)
	}
	_, err = c.createMessage(ctx, target.ConvID, larkim.MsgTypeFile, string(content))
	return err
}

// createMessage sends a message of the given type to a conversation and returns
// its message ID.
func (c *Channel) createMessage(ctx context.Context, convID, msgType, content string) (string, error) {
	req := larkim.NewCreateMessageReqBuilder().
		ReceiveIdType("chat_id").
		Body(larkim.NewCreateMessageReqBodyBuilder().
			ReceiveId(convID).
			MsgType(msgType).
			Content(content).
			Build()).
		Build()
	resp, err := c.api.Im.Message.Create(ctx, req)
	if err != nil {
		return "", fmt.Errorf("feishu: send %s message: %w", msgType, err)
	}
	if !resp.Success() {
		return "", fmt.Errorf("feishu: send %s message failed: code=%d msg=%s", msgType, resp.Code, resp.Msg)
	}
	if resp.Data != nil && resp.Data.MessageId != nil {
		return *resp.Data.MessageId, nil
	}
	return "", nil
}
