package wechat

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// dedupWindow is how long a content fingerprint blocks a redelivery. iLink's
// getupdates has been observed to redeliver the same logical message once, a few
// seconds later, with a *different* message_id — so the store's rawID dedup
// misses it. 30s comfortably covers that gap without risking suppression of a
// genuinely re-sent identical message minutes later.
const dedupWindow = 30 * time.Second

// fingerprint builds a content hash identifying the logical message, derived
// only from stable sender/conversation/content fields. It deliberately EXCLUDES
// the volatile message_id, client_id, and context_token: those are exactly the
// fields iLink mutates across a redelivery, so including them would defeat the
// purpose.
func fingerprint(m ilinkMessage) string {
	h := sha256.New()
	write := func(s string) {
		h.Write([]byte(s))
		h.Write([]byte{0}) // field separator, so "ab"+"c" != "a"+"bc"
	}
	write(m.FromUserID)
	write(m.GroupID)
	for _, it := range m.ItemList {
		write(strconv.Itoa(it.Type))
		switch it.Type {
		case 0, itemTypeText:
			write(strings.TrimSpace(it.TextItem.Text))
		case itemTypeVoice:
			if it.VoiceItem != nil {
				write(strings.TrimSpace(it.VoiceItem.Text))
				write(it.VoiceItem.Media.EncryptQueryParam)
			}
		case itemTypeImage:
			if it.ImageItem != nil {
				write(it.ImageItem.Media.EncryptQueryParam)
			}
		case itemTypeFile:
			if it.FileItem != nil {
				write(it.FileItem.Media.EncryptQueryParam)
			}
		case itemTypeVideo:
			if it.VideoItem != nil {
				write(it.VideoItem.Media.EncryptQueryParam)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// seenRecently reports whether fp was seen within dedupWindow and, if not,
// records it at now. It prunes expired entries on each call so the map stays
// bounded by the message rate within one window. Safe for concurrent use.
func (c *Channel) seenRecently(fp string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	cutoff := now.Add(-dedupWindow)
	for k, t := range c.recent {
		if t.Before(cutoff) {
			delete(c.recent, k)
		}
	}
	if t, ok := c.recent[fp]; ok && t.After(cutoff) {
		return true
	}
	c.recent[fp] = now
	return false
}
