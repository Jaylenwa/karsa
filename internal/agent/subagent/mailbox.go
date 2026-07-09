package subagent

import (
	"encoding/json"
	"errors"
	"time"
)

// MessageKind distinguishes a free-text message from a structured one.
type MessageKind string

const (
	MessageKindText       MessageKind = "text"
	MessageKindStructured MessageKind = "structured"
)

// mailboxBufferSize is the per-agent inbox capacity. Sends past this fail fast
// with ErrMailboxFull rather than blocking the sender; the sender (an LLM agent
// or the App binding) sees the failure as a tool error and can react.
const mailboxBufferSize = 64

// ErrMailboxFull is returned by Send when the recipient's inbox is at capacity.
var ErrMailboxFull = errors.New("mailbox is full")

// Message is a single piece of mail delivered to a running sub-agent. It flows
// agent→agent (via the SendAgentMessage tool) or human→agent (via the App
// binding). The recipient drains it at the top of its next agent-loop turn.
type Message struct {
	ID         string          `json:"id"`
	FromID     string          `json:"from_id"`
	FromName   string          `json:"from_name"`
	ToID       string          `json:"to_id"`
	Kind       MessageKind     `json:"kind"`
	Text       string          `json:"text,omitempty"`
	Structured json.RawMessage `json:"structured,omitempty"`
	Timestamp  time.Time       `json:"timestamp"`
}

// Mailbox is an in-memory, buffered inbox for one running sub-agent. Senders
// write with Send (non-blocking) and the owning engine goroutine drains with
// Drain (non-blocking) at its turn checkpoint. Safe for concurrent use via the
// underlying channel.
type Mailbox struct {
	agentID string
	ch      chan *Message
}

// NewMailbox creates a buffered mailbox for the given agent.
func NewMailbox(agentID string) *Mailbox {
	return &Mailbox{
		agentID: agentID,
		ch:      make(chan *Message, mailboxBufferSize),
	}
}

// Send enqueues a message without blocking. It returns ErrMailboxFull if the
// inbox is at capacity, so the sender never stalls on a slow recipient.
func (m *Mailbox) Send(msg *Message) error {
	select {
	case m.ch <- msg:
		return nil
	default:
		return ErrMailboxFull
	}
}

// Drain removes and returns all currently queued messages, in arrival order. It
// never blocks: an empty inbox yields nil, which is why agents with no mailbox
// traffic incur zero behavior change.
func (m *Mailbox) Drain() []*Message {
	var out []*Message
	for {
		select {
		case msg := <-m.ch:
			out = append(out, msg)
		default:
			return out
		}
	}
}
