package wechat

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jaylen/karsa/internal/channels"
)

var _ channels.MediaChannel = (*Channel)(nil)

// iLink getuploadurl media_type tags.
const (
	mediaTypeImage = 1
	mediaTypeVideo = 2
	mediaTypeFile  = 3
)

// SendMedia uploads an agent-produced file to the WeChat C2C CDN and sends it
// back to the conversation as a media message. The flow mirrors iLink: reserve
// an upload slot (getuploadurl), POST the AES-128-ECB ciphertext to the CDN, then
// reference the returned download param in a sendmessage media item.
func (c *Channel) SendMedia(ctx context.Context, target channels.Target, m channels.OutboundMedia) error {
	if len(m.Data) == 0 {
		return nil
	}

	c.mu.Lock()
	meta, ok := c.convs[target.ConvID]
	c.mu.Unlock()
	if !ok {
		meta = convMeta{peerUserID: target.ConvID}
	}

	mediaType := mediaTypeFile
	switch {
	case m.IsImage || strings.HasPrefix(m.MimeType, "image/"):
		mediaType = mediaTypeImage
	case strings.HasPrefix(m.MimeType, "video/"):
		mediaType = mediaTypeVideo
	}

	media, cipherSize, err := c.uploadToWeChatCDN(ctx, meta.peerUserID, m.Data, mediaType)
	if err != nil {
		return fmt.Errorf("wechat: upload media: %w", err)
	}

	item := buildMediaItem(mediaType, media, m, cipherSize)

	ret, err := c.postSendMessage(ctx, meta, []any{item})
	if err == nil {
		return nil
	}
	// ret=-2 means the context_token expired. Re-read the latest convMeta (a newer
	// inbound message may have refreshed it) and retry once.
	if ret == -2 {
		c.mu.Lock()
		fresh, ok := c.convs[target.ConvID]
		c.mu.Unlock()
		if ok && fresh.contextToken != meta.contextToken {
			if _, err2 := c.postSendMessage(ctx, fresh, []any{item}); err2 == nil {
				return nil
			}
		}
	}
	return fmt.Errorf("wechat: send media: %w", err)
}

// buildMediaItem assembles the item_list entry referencing an uploaded CDN media.
func buildMediaItem(mediaType int, media map[string]any, m channels.OutboundMedia, cipherSize int) map[string]any {
	switch mediaType {
	case mediaTypeImage:
		return map[string]any{
			"type": itemTypeImage,
			"image_item": map[string]any{
				"media":    media,
				"mid_size": cipherSize,
			},
		}
	case mediaTypeVideo:
		return map[string]any{
			"type": itemTypeVideo,
			"video_item": map[string]any{
				"media":      media,
				"video_size": cipherSize,
			},
		}
	default:
		name := m.Name
		if name == "" {
			name = "file"
		}
		return map[string]any{
			"type": itemTypeFile,
			"file_item": map[string]any{
				"media":     media,
				"file_name": name,
				"len":       strconv.Itoa(len(m.Data)),
			},
		}
	}
}

// uploadToWeChatCDN reserves an upload slot, POSTs the encrypted bytes, and
// returns the CDN media reference plus the ciphertext length. The returned map is
// the cdnMedia object embedded in the outbound item.
func (c *Channel) uploadToWeChatCDN(ctx context.Context, toUserID string, data []byte, mediaType int) (media map[string]any, cipherSize int, err error) {
	key := make([]byte, 16)
	if _, err = rand.Read(key); err != nil {
		return nil, 0, fmt.Errorf("rand key: %w", err)
	}
	filekey := randomHex(16)
	cipherSize = aesECBPaddedSize(len(data))

	upReq := map[string]any{
		"filekey":       filekey,
		"media_type":    mediaType,
		"to_user_id":    toUserID,
		"rawsize":       len(data),
		"rawfilemd5":    md5Hex(data),
		"filesize":      cipherSize,
		"no_need_thumb": true,
		"aeskey":        fmt.Sprintf("%x", key),
		"base_info":     map[string]any{"channel_version": channelVersion},
	}

	url := c.baseURL + "/ilink/bot/getuploadurl"
	status, raw, err := doJSON(ctx, c.client, http.MethodPost, url, c.botToken, upReq)
	if err != nil {
		return nil, 0, fmt.Errorf("getuploadurl: %w", err)
	}
	if status < 200 || status >= 300 {
		return nil, 0, fmt.Errorf("getuploadurl HTTP %d: %s", status, truncate(string(raw), 200))
	}
	var up struct {
		Ret           int    `json:"ret"`
		UploadFullURL string `json:"upload_full_url"`
		UploadParam   string `json:"upload_param"`
	}
	if err = json.Unmarshal(raw, &up); err != nil {
		return nil, 0, fmt.Errorf("getuploadurl decode: %w", err)
	}
	if up.Ret != 0 {
		return nil, 0, fmt.Errorf("getuploadurl ret=%d: %s", up.Ret, truncate(string(raw), 200))
	}

	cdnURL := up.UploadFullURL
	if cdnURL == "" {
		if up.UploadParam == "" {
			return nil, 0, fmt.Errorf("getuploadurl returned neither upload_full_url nor upload_param")
		}
		cdnURL = buildCdnUploadURL(up.UploadParam, filekey)
	}

	downloadParam, err := uploadBufferToCDN(ctx, c.client, cdnURL, data, key, "media-upload")
	if err != nil {
		return nil, 0, err
	}

	return map[string]any{
		"encrypt_query_param": downloadParam,
		"aes_key":             formatAesKeyForAPI(key),
		"encrypt_type":        1,
	}, cipherSize, nil
}
