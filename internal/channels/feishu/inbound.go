package feishu

import (
	"encoding/json"
	"strings"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/jaylen/karsa/internal/channels"
)

// toInbound normalizes a Feishu message-receive event into a platform-neutral
// InboundMessage. It returns ok=false for events we don't handle (non-text
// messages, malformed or empty payloads), which the caller silently drops.
func (c *Channel) toInbound(event *larkim.P2MessageReceiveV1) (channels.InboundMessage, bool) {
	if event == nil || event.Event == nil || event.Event.Message == nil {
		return channels.InboundMessage{}, false
	}
	m := event.Event.Message

	// Text, image, and rich-text (post) messages are handled. Post messages mix
	// text and images, so they yield both a caption and media refs. Other types
	// (file, audio, ...) are dropped; richer handling is future work.
	var (
		text  string
		media []channels.MediaRef
	)
	switch deref(m.MessageType) {
	case larkim.MsgTypeText:
		text = extractText(deref(m.Content), m.Mentions)
	case larkim.MsgTypeImage:
		if key := extractImageKey(deref(m.Content)); key != "" {
			media = append(media, channels.MediaRef{Kind: "image", URL: key})
		}
	case larkim.MsgTypePost:
		var keys []string
		text, keys = extractPost(deref(m.Content))
		for _, key := range keys {
			media = append(media, channels.MediaRef{Kind: "image", URL: key})
		}
	default:
		return channels.InboundMessage{}, false
	}
	if strings.TrimSpace(text) == "" && len(media) == 0 {
		return channels.InboundMessage{}, false
	}

	var sender channels.Identity
	if s := event.Event.Sender; s != nil && s.SenderId != nil {
		sender.IMUserID = deref(s.SenderId.OpenId)
	}

	return channels.InboundMessage{
		Channel:   Platform,
		AccountID: c.appID,
		Sender:    sender,
		Conv: channels.Conversation{
			IMChatID: deref(m.ChatId),
			Kind:     convKind(deref(m.ChatType)),
		},
		Text:      text,
		Media:     media,
		RawID:     deref(m.MessageId),
		Mentioned: c.mentionsBot(m.Mentions),
	}, true
}

// extractImageKey pulls the image_key from a Feishu image message Content
// payload ({"image_key":"..."}).
func extractImageKey(content string) string {
	var parsed struct {
		ImageKey string `json:"image_key"`
	}
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return ""
	}
	return parsed.ImageKey
}

// postElement is one node of a Feishu rich-text (post) paragraph. Only the tags
// we care about are decoded: text/a carry text, img/media carry image keys.
type postElement struct {
	Tag      string `json:"tag"`
	Text     string `json:"text"`
	ImageKey string `json:"image_key"`
}

type postBody struct {
	Title   string          `json:"title"`
	Content [][]postElement `json:"content"`
}

// extractPost flattens a Feishu post (rich-text) Content payload into plain text
// plus the image keys it embeds. Received posts are usually unwrapped
// ({"title","content"}); some are language-wrapped ({"zh_cn":{...}}). Both are
// handled.
func extractPost(content string) (string, []string) {
	body, ok := decodePostBody(content)
	if !ok {
		return "", nil
	}

	var lines []string
	if t := strings.TrimSpace(body.Title); t != "" {
		lines = append(lines, t)
	}
	var imageKeys []string
	for _, paragraph := range body.Content {
		var parts []string
		for _, el := range paragraph {
			switch el.Tag {
			case "text", "a":
				if el.Text != "" {
					parts = append(parts, el.Text)
				}
			case "img", "media":
				if el.ImageKey != "" {
					imageKeys = append(imageKeys, el.ImageKey)
				}
			}
		}
		if line := strings.TrimSpace(strings.Join(parts, "")); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n")), imageKeys
}

// decodePostBody parses post content, accepting both the unwrapped shape and the
// language-wrapped shape (returning the first language with content).
func decodePostBody(content string) (postBody, bool) {
	var direct postBody
	if err := json.Unmarshal([]byte(content), &direct); err == nil && (len(direct.Content) > 0 || direct.Title != "") {
		return direct, true
	}
	var wrapped map[string]postBody
	if err := json.Unmarshal([]byte(content), &wrapped); err == nil {
		for _, lang := range []string{"zh_cn", "en_us", "ja_jp"} {
			if b, ok := wrapped[lang]; ok && (len(b.Content) > 0 || b.Title != "") {
				return b, true
			}
		}
		for _, b := range wrapped {
			if len(b.Content) > 0 || b.Title != "" {
				return b, true
			}
		}
	}
	return postBody{}, false
}

// mentionsBot reports whether the bot itself was @-mentioned. When the bot's
// own open_id is known it matches exactly; otherwise it falls back to "any
// mention present" (self-built bots in groups generally only receive messages
// that already mention them, so this is a safe-enough proxy).
func (c *Channel) mentionsBot(mentions []*larkim.MentionEvent) bool {
	if c.botOpenID == "" {
		return len(mentions) > 0
	}
	for _, mention := range mentions {
		if mention != nil && mention.Id != nil && deref(mention.Id.OpenId) == c.botOpenID {
			return true
		}
	}
	return false
}

func convKind(chatType string) channels.ConversationKind {
	switch chatType {
	case "p2p":
		return channels.ConversationDM
	default: // "group", "topic_group"
		return channels.ConversationGroup
	}
}

// extractText pulls the plain text from a Feishu text message Content payload
// ({"text":"..."}) and strips @-mention placeholder tokens (e.g. "@_user_1").
func extractText(content string, mentions []*larkim.MentionEvent) string {
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return ""
	}
	text := parsed.Text
	for _, mention := range mentions {
		if mention != nil && mention.Key != nil {
			text = strings.ReplaceAll(text, *mention.Key, "")
		}
	}
	return strings.TrimSpace(text)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
