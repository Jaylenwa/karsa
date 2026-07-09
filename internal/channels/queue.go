package channels

// QueueEventType identifies an IM actor-queue transition.
type QueueEventType string

const (
	QueueEventQueued   QueueEventType = "queued"
	QueueEventDequeued QueueEventType = "dequeued"
)

// QueueEvent describes an IM message entering or leaving the per-session actor
// queue. The desktop UI uses it as a read-only preview of phone-originated
// pending messages.
type QueueEvent struct {
	Type        QueueEventType
	ID          string
	Text        string
	Channel     string
	AccountID   string
	Sender      Identity
	Conv        Conversation
	Attachments []InboundAttachment
}

// QueueReporter receives IM actor-queue state changes.
type QueueReporter func(event QueueEvent)
