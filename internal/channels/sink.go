package channels

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/api"
)

// progressThrottle bounds how often a live progress edit is issued. Feishu caps
// per-message updates at 5 QPS; this stays comfortably under that and avoids
// spamming the conversation.
const progressThrottle = 1200 * time.Millisecond

const placeholderText = "🤔 正在处理…"

// streamSink consumes the stream events of a single IM-driven run and relays the
// result back to the origin conversation.
//
// On a channel that supports LiveChannel, it posts a "working…" placeholder up
// front, edits it in place with throttled progress (which tool is running), and
// finally rewrites it with the result — so the user sees activity throughout.
// On a plain channel it degrades to buffering text and sending one final reply
// (IM platforms rate-limit, so per-token relay is never done).
type streamSink struct {
	ch       Channel
	target   Target
	live     LiveChannel  // nil if ch can't edit messages
	media    MediaChannel // nil if ch can't send media
	outbound OutboundResolver
	now      func() time.Time

	mu           sync.Mutex
	buf          strings.Builder
	chatID       string // karsa chat id, set once the run starts (for outbound media)
	messageID    string // live placeholder id; "" when not live or send failed
	currentTool  string
	startedAt    time.Time
	lastEditAt   time.Time
	lastRendered string
	sent         bool // terminal reply delivered
}

func newStreamSink(ch Channel, target Target, outbound OutboundResolver) *streamSink {
	s := &streamSink{ch: ch, target: target, outbound: outbound, now: time.Now}
	if lc, ok := ch.(LiveChannel); ok {
		s.live = lc
	}
	if mc, ok := ch.(MediaChannel); ok {
		s.media = mc
	}
	return s
}

// setChatID records the karsa chat id once the run has started; outbound media
// resolution needs it to scope file paths to the session's working directory.
func (s *streamSink) setChatID(chatID string) {
	s.mu.Lock()
	s.chatID = chatID
	s.mu.Unlock()
}

// start posts the live placeholder, if the channel supports it. Called once
// before the run begins. On a non-live channel it is a no-op.
func (s *streamSink) start(ctx context.Context) {
	s.mu.Lock()
	s.startedAt = s.now()
	live := s.live
	s.mu.Unlock()
	if live == nil {
		return
	}
	id, err := live.SendLive(ctx, s.target, ReplyPayload{Text: placeholderText})
	if err != nil {
		// Degrade to the final-only path for this run.
		slog.Warn("failed to post IM placeholder; falling back to final-only reply", "channel", s.ch.ID(), "err", err)
		s.mu.Lock()
		s.live = nil
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	s.messageID = id
	s.mu.Unlock()
}

// onEvent consumes one stream event. It is safe to call from the run goroutine.
func (s *streamSink) onEvent(ctx context.Context, ev api.StreamEvent) {
	switch ev.Type {
	case api.StreamEventTextDelta:
		s.mu.Lock()
		s.buf.WriteString(ev.Content)
		s.mu.Unlock()
	case api.StreamEventToolCall:
		s.mu.Lock()
		if ev.ToolName != "" {
			s.currentTool = ev.ToolName
		}
		s.mu.Unlock()
		s.maybeProgress(ctx)
	case api.StreamEventDone:
		s.finalize(ctx, s.accumulated())
	case api.StreamEventError:
		text := s.accumulated()
		if ev.Error != "" {
			if text != "" {
				text += "\n\n"
			}
			text += "⚠️ " + ev.Error
		}
		s.finalize(ctx, text)
	case api.StreamEventAborted:
		text := s.accumulated()
		if text != "" {
			text += "\n\n"
		}
		text += "(已中止)"
		s.finalize(ctx, text)
	}
}

func (s *streamSink) accumulated() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.TrimSpace(s.buf.String())
}

// maybeProgress edits the live placeholder with a throttled status line. No-op
// when the channel isn't live or the throttle window hasn't elapsed.
func (s *streamSink) maybeProgress(ctx context.Context) {
	s.mu.Lock()
	if s.live == nil || s.messageID == "" || s.sent {
		s.mu.Unlock()
		return
	}
	now := s.now()
	if !s.lastEditAt.IsZero() && now.Sub(s.lastEditAt) < progressThrottle {
		s.mu.Unlock()
		return
	}
	text := s.renderProgressLocked(now)
	if text == s.lastRendered {
		s.mu.Unlock()
		return
	}
	s.lastEditAt = now
	s.lastRendered = text
	live, messageID := s.live, s.messageID
	s.mu.Unlock()

	if err := live.EditLive(ctx, s.target, messageID, ReplyPayload{Text: text}); err != nil {
		slog.Warn("failed to edit IM progress", "channel", s.ch.ID(), "err", err)
	}
}

// renderProgressLocked builds the progress status. Caller holds s.mu.
func (s *streamSink) renderProgressLocked(now time.Time) string {
	text := placeholderText
	if s.currentTool != "" {
		text += "（正在使用 " + s.currentTool + "）"
	}
	if !s.startedAt.IsZero() {
		if secs := int(now.Sub(s.startedAt).Seconds()); secs > 0 {
			text += "\n已用时 " + strconv.Itoa(secs) + "s"
		}
	}
	return text
}

// finalize delivers the terminal reply exactly once, then any media the agent
// produced. Order: resolve outbound media (stripping its markdown from the
// text), send/edit the text, then send each media file as its own message.
func (s *streamSink) finalize(ctx context.Context, text string) {
	s.mu.Lock()
	if s.sent {
		s.mu.Unlock()
		return
	}
	s.sent = true
	live, messageID, chatID := s.live, s.messageID, s.chatID
	s.mu.Unlock()

	text = strings.TrimSpace(text)

	// (1) Resolve local files the agent referenced into media to send, removing
	// their markdown from the text since the real artifact follows.
	var media []OutboundMedia
	if s.outbound != nil && chatID != "" {
		cleaned, m := s.outbound.ResolveOutbound(chatID, text)
		text = strings.TrimSpace(cleaned)
		media = m
	}

	// (2) Deliver the text (edit the live placeholder, or send fresh).
	if live != nil && messageID != "" {
		// Leave no dangling "working…" placeholder, even when the text is empty
		// but media follows.
		if text == "" {
			if len(media) > 0 {
				text = "📎"
			} else {
				text = "(完成)"
			}
		}
		if err := live.EditLive(ctx, s.target, messageID, ReplyPayload{Text: text}); err != nil {
			// The placeholder edit failed (e.g. the platform can't patch this
			// message). Fall back to a fresh message so the result is never lost.
			slog.Warn("failed to finalize IM reply in place; sending a new message", "channel", s.ch.ID(), "err", err)
			if err := s.ch.Send(ctx, s.target, ReplyPayload{Text: text}); err != nil {
				slog.Warn("failed to send IM reply fallback", "channel", s.ch.ID(), "err", err)
			}
		}
	} else if text != "" {
		if err := s.ch.Send(ctx, s.target, ReplyPayload{Text: text}); err != nil {
			slog.Warn("failed to send IM reply", "channel", s.ch.ID(), "err", err)
		}
	}

	// (3) Send media as separate messages (best-effort; never blocks the text).
	if s.media != nil {
		for _, m := range media {
			if err := s.media.SendMedia(ctx, s.target, m); err != nil {
				slog.Warn("failed to send IM media", "channel", s.ch.ID(), "name", m.Name, "err", err)
			}
		}
	}
}
