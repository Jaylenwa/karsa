package telegram

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"

	"github.com/jaylen/karsa/internal/channels"
)

const maxTelegramMediaBytes = 20 << 20 // 20 MiB, Telegram Bot API download cap for regular bot files.

type fileInfo struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FileSize     int    `json:"file_size"`
	FilePath     string `json:"file_path"`
}

func (c *Channel) hydrateAttachments(ctx context.Context, m *message, msg *channels.InboundMessage) {
	if m == nil || len(m.Photo) == 0 {
		return
	}
	photo, ok := largestPhoto(m.Photo)
	if !ok {
		return
	}
	att, err := c.downloadPhoto(ctx, photo)
	if err != nil {
		slog.Warn("telegram: failed to download inbound photo; skipping", "err", err)
		return
	}
	msg.Attachments = append(msg.Attachments, att)
}

func largestPhoto(photos []photoSize) (photoSize, bool) {
	if len(photos) == 0 {
		return photoSize{}, false
	}
	best := photos[0]
	bestArea := best.Width * best.Height
	for _, p := range photos[1:] {
		area := p.Width * p.Height
		if area > bestArea || (area == bestArea && p.FileSize > best.FileSize) {
			best = p
			bestArea = area
		}
	}
	return best, best.FileID != ""
}

func (c *Channel) downloadPhoto(ctx context.Context, p photoSize) (channels.InboundAttachment, error) {
	info, err := postJSON[fileInfo](ctx, c.client, c.baseURL, c.botToken, "getFile", map[string]any{
		"file_id": p.FileID,
	})
	if err != nil {
		return channels.InboundAttachment{}, err
	}
	if info.FilePath == "" {
		return channels.InboundAttachment{}, fmt.Errorf("telegram: getFile returned empty file_path")
	}
	if info.FileSize > maxTelegramMediaBytes {
		return channels.InboundAttachment{}, fmt.Errorf("telegram: file too large: %d bytes", info.FileSize)
	}

	data, err := c.downloadFilePath(ctx, info.FilePath)
	if err != nil {
		return channels.InboundAttachment{}, err
	}
	mime := http.DetectContentType(data)
	name := path.Base(info.FilePath)
	if name == "." || name == "/" || name == "" {
		name = "telegram-photo"
	}
	if !strings.Contains(name, ".") {
		name += extensionForImageMime(mime)
	}
	return channels.InboundAttachment{Name: name, MimeType: mime, Data: data}, nil
}

func (c *Channel) downloadFilePath(ctx context.Context, filePath string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, telegramFileURL(c.baseURL, c.botToken, filePath), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTelegramMediaBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxTelegramMediaBytes {
		return nil, fmt.Errorf("telegram: file body exceeds %d bytes", maxTelegramMediaBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("telegram: file download HTTP %d: %s", resp.StatusCode, truncate(string(body), 200))
	}
	return body, nil
}

func telegramFileURL(baseURL, token, filePath string) string {
	return strings.TrimRight(baseURL, "/") + "/file/bot" + token + "/" + strings.TrimLeft(filePath, "/")
}

func extensionForImageMime(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	default:
		return ".jpg"
	}
}
