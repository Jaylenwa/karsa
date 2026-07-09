package feishu

import (
	"strings"
	"testing"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/jaylen/karsa/internal/channels"
)

func ptr(s string) *string { return &s }

func textEvent(chatType, content string, mentions []*larkim.MentionEvent) *larkim.P2MessageReceiveV1 {
	return &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Sender: &larkim.EventSender{SenderId: &larkim.UserId{OpenId: ptr("ou_sender")}},
			Message: &larkim.EventMessage{
				MessageId:   ptr("om_1"),
				ChatId:      ptr("oc_1"),
				ChatType:    ptr(chatType),
				MessageType: ptr(larkim.MsgTypeText),
				Content:     ptr(content),
				Mentions:    mentions,
			},
		},
	}
}

func TestToInbound_DMTextNormalized(t *testing.T) {
	c := &Channel{appID: "cli_app"}
	msg, ok := c.toInbound(textEvent("p2p", `{"text":"hello world"}`, nil))
	if !ok {
		t.Fatalf("expected a normalized message")
	}
	if msg.Text != "hello world" {
		t.Fatalf("Text = %q, want %q", msg.Text, "hello world")
	}
	if msg.Channel != Platform || msg.AccountID != "cli_app" {
		t.Fatalf("channel/account wrong: %+v", msg)
	}
	if msg.Conv.Kind != channels.ConversationDM {
		t.Fatalf("p2p should map to DM, got %q", msg.Conv.Kind)
	}
	if msg.Conv.IMChatID != "oc_1" || msg.RawID != "om_1" {
		t.Fatalf("conv/raw ids wrong: %+v", msg)
	}
	if msg.Sender.IMUserID != "ou_sender" {
		t.Fatalf("sender open id wrong: %q", msg.Sender.IMUserID)
	}
	if msg.Mentioned {
		t.Fatalf("DM without mentions should not be Mentioned")
	}
}

func TestToInbound_GroupMentionStrippedAndFlagged(t *testing.T) {
	c := &Channel{appID: "cli_app"}
	mentions := []*larkim.MentionEvent{{Key: ptr("@_user_1"), Name: ptr("Bot")}}
	msg, ok := c.toInbound(textEvent("group", `{"text":"@_user_1 build the thing"}`, mentions))
	if !ok {
		t.Fatalf("expected a normalized message")
	}
	if msg.Text != "build the thing" {
		t.Fatalf("mention token should be stripped, got %q", msg.Text)
	}
	if msg.Conv.Kind != channels.ConversationGroup {
		t.Fatalf("group should map to group kind, got %q", msg.Conv.Kind)
	}
	if !msg.Mentioned {
		t.Fatalf("group message with a mention should be Mentioned")
	}
}

func TestToInbound_GroupMentionMatchesBotExactly(t *testing.T) {
	c := &Channel{appID: "cli_app", botOpenID: "ou_bot"}
	mentions := []*larkim.MentionEvent{
		{Key: ptr("@_user_1"), Id: &larkim.UserId{OpenId: ptr("ou_bot")}},
	}
	msg, ok := c.toInbound(textEvent("group", `{"text":"@_user_1 do it"}`, mentions))
	if !ok || !msg.Mentioned {
		t.Fatalf("mention of the bot's own open_id should set Mentioned, got ok=%v mentioned=%v", ok, msg.Mentioned)
	}
}

func TestToInbound_GroupMentionOfSomeoneElseNotFlagged(t *testing.T) {
	c := &Channel{appID: "cli_app", botOpenID: "ou_bot"}
	mentions := []*larkim.MentionEvent{
		{Key: ptr("@_user_1"), Id: &larkim.UserId{OpenId: ptr("ou_someone_else")}},
	}
	msg, ok := c.toInbound(textEvent("group", `{"text":"@_user_1 hey"}`, mentions))
	if !ok {
		t.Fatalf("expected a normalized message")
	}
	if msg.Mentioned {
		t.Fatalf("mention of another user must not flag the bot as mentioned")
	}
}

func TestToInbound_ImageAcceptedWithMediaRef(t *testing.T) {
	c := &Channel{appID: "cli_app"}
	event := textEvent("p2p", `{"image_key":"img_x"}`, nil)
	event.Event.Message.MessageType = ptr("image")
	msg, ok := c.toInbound(event)
	if !ok {
		t.Fatalf("image message should be accepted")
	}
	if msg.Text != "" {
		t.Fatalf("image message should have empty text, got %q", msg.Text)
	}
	if len(msg.Media) != 1 || msg.Media[0].Kind != "image" || msg.Media[0].URL != "img_x" {
		t.Fatalf("image message should carry the image_key as a media ref, got %+v", msg.Media)
	}
}

func TestToInbound_PostMixedTextAndImages(t *testing.T) {
	c := &Channel{appID: "cli_app"}
	content := `{"title":"Bug report","content":[` +
		`[{"tag":"text","text":"看下这个报错 "},{"tag":"a","text":"文档","href":"http://x"}],` +
		`[{"tag":"img","image_key":"img_1"}],` +
		`[{"tag":"text","text":"和这张"},{"tag":"img","image_key":"img_2"}]` +
		`]}`
	event := textEvent("p2p", content, nil)
	event.Event.Message.MessageType = ptr("post")

	msg, ok := c.toInbound(event)
	if !ok {
		t.Fatalf("post message should be accepted")
	}
	for _, want := range []string{"Bug report", "看下这个报错", "文档", "和这张"} {
		if !strings.Contains(msg.Text, want) {
			t.Fatalf("post text should contain %q, got %q", want, msg.Text)
		}
	}
	if len(msg.Media) != 2 || msg.Media[0].URL != "img_1" || msg.Media[1].URL != "img_2" {
		t.Fatalf("post should carry both image keys as media, got %+v", msg.Media)
	}
}

func TestToInbound_PostLanguageWrapped(t *testing.T) {
	c := &Channel{appID: "cli_app"}
	content := `{"zh_cn":{"title":"","content":[[{"tag":"text","text":"hi there"}]]}}`
	event := textEvent("p2p", content, nil)
	event.Event.Message.MessageType = ptr("post")
	msg, ok := c.toInbound(event)
	if !ok || msg.Text != "hi there" {
		t.Fatalf("language-wrapped post should be parsed, got ok=%v text=%q", ok, msg.Text)
	}
}

func TestToInbound_UnsupportedTypeDropped(t *testing.T) {
	c := &Channel{appID: "cli_app"}
	event := textEvent("p2p", `{"file_key":"f_x"}`, nil)
	event.Event.Message.MessageType = ptr("file")
	if _, ok := c.toInbound(event); ok {
		t.Fatalf("file message should be dropped this round")
	}
}

func TestToInbound_EmptyTextDropped(t *testing.T) {
	c := &Channel{appID: "cli_app"}
	if _, ok := c.toInbound(textEvent("p2p", `{"text":"   "}`, nil)); ok {
		t.Fatalf("whitespace-only text should be dropped")
	}
}

func TestToInbound_MalformedDropped(t *testing.T) {
	c := &Channel{appID: "cli_app"}
	if _, ok := c.toInbound(textEvent("p2p", `not json`, nil)); ok {
		t.Fatalf("malformed content should be dropped")
	}
	if _, ok := c.toInbound(&larkim.P2MessageReceiveV1{}); ok {
		t.Fatalf("nil event data should be dropped")
	}
}
