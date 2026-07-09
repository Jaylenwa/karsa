package channels

import "context"

// OutboundMedia is a file the agent produced that should be sent back to the
// conversation as a media message (image or generic file).
type OutboundMedia struct {
	Name     string
	MimeType string
	Data     []byte
	IsImage  bool
}

// OutboundResolver inspects a finished run's reply for local files the agent
// referenced (e.g. a chart written to disk and linked with markdown) and returns
// the media to send plus the text with those references removed. The app
// implements it; channels never imports app. chatID scopes path resolution to
// the session's working directory.
//
// Mirrors the inversion used by Runner / Store / CommandHandler.
type OutboundResolver interface {
	ResolveOutbound(chatID, finalText string) (cleanedText string, media []OutboundMedia)
}

// MediaChannel is an optional capability for channels that can deliver media
// messages. Like StatusAware / LiveChannel it is kept off the core Channel
// interface: a platform that can't (or doesn't yet) send media simply doesn't
// implement it, and the sink skips media delivery.
type MediaChannel interface {
	SendMedia(ctx context.Context, target Target, m OutboundMedia) error
}
