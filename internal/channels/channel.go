// Package channels provides a platform-independent abstraction for driving
// karsa from instant-messaging platforms (Feishu first, Telegram/WeChat later).
//
// Dependency direction is strictly app -> channels: this package never imports
// internal/app. The app injects a Runner (see runner.go) so channels can start
// agent turns and stream output back, while channels stays unit-testable in
// isolation (see fake.go). Concrete transports (e.g. internal/channels/feishu)
// implement the Channel interface defined here.
package channels

import "context"

// Channel is a single IM transport (one platform account). Implementations own
// the inbound connection and outbound message API for their platform.
type Channel interface {
	// ID is a stable platform identifier, e.g. "feishu".
	ID() string
	// Start opens the inbound connection and delivers normalized messages to
	// sink until the context is cancelled or Stop is called.
	Start(ctx context.Context, sink InboundSink) error
	// Stop closes the connection and releases resources.
	Stop(ctx context.Context) error
	// Send delivers a reply to the given target conversation.
	Send(ctx context.Context, target Target, reply ReplyPayload) error
	// Capabilities reports what payload kinds the channel supports.
	Capabilities() Capabilities
}

// InboundSink receives normalized inbound messages from a Channel.
type InboundSink func(ctx context.Context, msg InboundMessage)

// InboundMessage is a platform-neutral inbound message.
type InboundMessage struct {
	Channel     string              // originating channel ID, e.g. "feishu"
	AccountID   string              // bot/app account identity within the platform
	Sender      Identity            // who sent it
	Conv        Conversation        // where it was sent
	Text        string              // plain-text body
	Media       []MediaRef          // unresolved media references (platform keys)
	Attachments []InboundAttachment // resolved media bytes, fed to the agent
	RawID       string              // platform message ID, used for dedup
	Mentioned   bool                // in a group: whether the bot was @-mentioned
}

// InboundAttachment is a downloaded media payload to feed into the agent run
// (e.g. a photo the user sent). Bytes are resolved by the channel before the
// message reaches the router.
type InboundAttachment struct {
	Name     string
	MimeType string
	Data     []byte
}

// Identity identifies a sender within a platform.
type Identity struct {
	IMUserID    string
	DisplayName string
}

// Conversation identifies where a message lives within a platform.
type Conversation struct {
	IMChatID string
	Kind     ConversationKind
	Title    string
}

// ConversationKind distinguishes direct messages from group chats.
type ConversationKind string

const (
	ConversationDM    ConversationKind = "dm"
	ConversationGroup ConversationKind = "group"
)

// MediaRef is a reference to an inbound or outbound media attachment.
type MediaRef struct {
	Kind string // "image", "file", ...
	URL  string // platform resource locator or key
	Name string
}

// Target identifies a conversation to send a reply to.
type Target struct {
	Channel   string
	AccountID string
	ConvID    string
	ThreadID  string
}

// ReplyPayload is a platform-neutral outbound message.
type ReplyPayload struct {
	Text  string
	Media []MediaRef
	Card  any // platform-specific rich card, optional
}

// Capabilities reports which payload kinds a Channel supports.
type Capabilities struct {
	Text      bool
	Media     bool
	Card      bool
	Threading bool
}
