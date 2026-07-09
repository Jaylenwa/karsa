package wechat

import (
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/channels"
)

func newTestChannel() *Channel {
	return &Channel{botID: "d5329914129e@im.bot", convs: map[string]convMeta{}, recent: map[string]time.Time{}}
}

func textMsg() ilinkMessage {
	return ilinkMessage{
		MessageID:    "msg-1",
		FromUserID:   "o9cq80ylm015@im.wechat",
		ToUserID:     "d5329914129e@im.bot",
		MessageType:  1,
		ContextToken: "ctx-abc",
		ItemList:     []ilinkItem{{Type: 1, TextItem: ilinkTextItem{Text: "hi there"}}},
	}
}

func TestToInbound_DMText(t *testing.T) {
	c := newTestChannel()
	msg, ok := c.toInbound(textMsg())
	if !ok {
		t.Fatal("expected DM text message to be accepted")
	}
	if msg.Text != "hi there" {
		t.Errorf("text = %q, want %q", msg.Text, "hi there")
	}
	if msg.Conv.Kind != channels.ConversationDM {
		t.Errorf("kind = %q, want dm", msg.Conv.Kind)
	}
	if msg.Conv.IMChatID != "o9cq80ylm015@im.wechat" {
		t.Errorf("convID = %q, want sender id", msg.Conv.IMChatID)
	}
	if msg.AccountID != "d5329914129e@im.bot" {
		t.Errorf("accountID = %q, want botID", msg.AccountID)
	}
	if msg.RawID != "msg-1" {
		t.Errorf("rawID = %q, want msg-1", msg.RawID)
	}
	// Reply routing must be recorded for a later Send.
	meta, ok := c.convs["o9cq80ylm015@im.wechat"]
	if !ok {
		t.Fatal("expected conv routing to be recorded")
	}
	if meta.peerUserID != "o9cq80ylm015@im.wechat" || meta.contextToken != "ctx-abc" {
		t.Errorf("meta = %+v, want peer+ctx recorded", meta)
	}
}

func TestToInbound_GroupNotMentioned(t *testing.T) {
	c := newTestChannel()
	m := textMsg()
	m.GroupID = "group-42@im.wechat"
	msg, ok := c.toInbound(m)
	if !ok {
		t.Fatal("expected group text message to normalize")
	}
	if msg.Conv.Kind != channels.ConversationGroup {
		t.Errorf("kind = %q, want group", msg.Conv.Kind)
	}
	if msg.Conv.IMChatID != "group-42@im.wechat" {
		t.Errorf("convID = %q, want group id", msg.Conv.IMChatID)
	}
	if msg.Mentioned {
		t.Error("v1 must report Mentioned=false so the manager ignores group spam")
	}
}

func TestToInbound_BotEchoIgnored(t *testing.T) {
	c := newTestChannel()
	m := textMsg()
	m.MessageType = 2 // bot's own message
	if _, ok := c.toInbound(m); ok {
		t.Error("expected bot echo (message_type 2) to be ignored")
	}
}

func TestToInbound_ImageOnlyAccepted(t *testing.T) {
	c := newTestChannel()
	m := ilinkMessage{
		MessageID:   "img-1",
		FromUserID:  "o9cq80ylm015@im.wechat",
		MessageType: 1,
		ItemList: []ilinkItem{{
			Type:      itemTypeImage,
			ImageItem: &ilinkImageItem{Media: ilinkCdnMedia{EncryptQueryParam: "enc-1"}},
		}},
	}
	msg, ok := c.toInbound(m)
	if !ok {
		t.Fatal("expected image-only message to be accepted now that media is supported")
	}
	if msg.Text != "" {
		t.Errorf("text = %q, want empty for image-only message", msg.Text)
	}
}

func TestToInbound_VoiceASRFoldedIntoText(t *testing.T) {
	c := newTestChannel()
	m := ilinkMessage{
		MessageID:   "voice-1",
		FromUserID:  "o9cq80ylm015@im.wechat",
		MessageType: 1,
		ItemList: []ilinkItem{{
			Type:      itemTypeVoice,
			VoiceItem: &ilinkVoiceItem{Text: "hello from voice"},
		}},
	}
	msg, ok := c.toInbound(m)
	if !ok {
		t.Fatal("expected voice message with ASR text to be accepted")
	}
	if msg.Text != "hello from voice" {
		t.Errorf("text = %q, want folded ASR transcript", msg.Text)
	}
}

// TestSeenRecently_DropsRedeliveryWithFreshID reproduces the iLink redelivery
// bug: the same logical message arrives twice with different volatile ids. The
// content fingerprint is identical, so the second delivery must be dropped even
// though its message_id (hence store rawID) differs.
func TestSeenRecently_DropsRedeliveryWithFreshID(t *testing.T) {
	c := newTestChannel()
	now := time.Now()

	first := textMsg()
	first.MessageID = "msg-1"
	if c.seenRecently(fingerprint(first), now) {
		t.Fatal("first delivery must not be treated as a duplicate")
	}

	// iLink redelivers ~5s later with a fresh message_id but identical content.
	redelivery := textMsg()
	redelivery.MessageID = "msg-2-different-id"
	redelivery.ContextToken = "ctx-different"
	if !c.seenRecently(fingerprint(redelivery), now.Add(5*time.Second)) {
		t.Error("redelivery with same content but fresh id must be dropped")
	}
}

// TestSeenRecently_DistinctMessagesPass ensures different content is not
// suppressed, and that an identical message after the window is allowed again.
func TestSeenRecently_DistinctMessagesPass(t *testing.T) {
	c := newTestChannel()
	now := time.Now()

	a := textMsg()
	if c.seenRecently(fingerprint(a), now) {
		t.Fatal("first message must pass")
	}

	b := textMsg()
	b.ItemList = []ilinkItem{{Type: itemTypeText, TextItem: ilinkTextItem{Text: "a different message"}}}
	if c.seenRecently(fingerprint(b), now.Add(time.Second)) {
		t.Error("distinct content must not be deduped")
	}

	// Same content well past the window is a deliberate re-send: allow it.
	if c.seenRecently(fingerprint(a), now.Add(dedupWindow+time.Second)) {
		t.Error("identical message after the window must be allowed")
	}
}

func TestToInbound_EmptyNoMediaDropped(t *testing.T) {
	c := newTestChannel()
	m := ilinkMessage{
		MessageID:   "empty-1",
		FromUserID:  "o9cq80ylm015@im.wechat",
		MessageType: 1,
		ItemList: []ilinkItem{
			{Type: itemTypeText, TextItem: ilinkTextItem{Text: "   "}},
			{Type: itemTypeVoice, VoiceItem: &ilinkVoiceItem{Text: ""}},
		},
	}
	if _, ok := c.toInbound(m); ok {
		t.Error("expected message with no text and no media to be dropped")
	}
}
