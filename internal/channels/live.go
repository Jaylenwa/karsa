package channels

import "context"

// LiveChannel is an optional capability for channels whose platform supports
// editing an already-sent message in place. The sink uses it to show a live
// "working…" placeholder that updates with progress and finally becomes the
// result — instead of the user staring at silence until the run finishes.
//
// Like StatusAware, this is deliberately OFF the core Channel interface: a
// platform that can't edit messages simply doesn't implement it, and the sink
// degrades to a single final Send. Adding a new platform never requires it.
type LiveChannel interface {
	// SendLive posts a message and returns a handle (message ID) for later edits.
	SendLive(ctx context.Context, target Target, reply ReplyPayload) (messageID string, err error)
	// EditLive replaces the content of a previously sent message.
	EditLive(ctx context.Context, target Target, messageID string, reply ReplyPayload) error
}
