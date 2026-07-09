package llm

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
)

type StreamEventType int

const (
	EventTextDelta StreamEventType = iota + 1
	EventThinkingDelta
	EventToolCallStart
	EventToolCallDelta
	EventToolCallEnd
	EventUsage
	EventDone
	EventError
)

// StreamEvent is the sidecar-normalized streaming event shape. Provider-specific
// wire protocols live in the JS sidecar; Go only consumes this small event model.
type StreamEvent struct {
	Type  StreamEventType
	Index int

	Text      string
	Signature string

	ToolID    string
	ToolName  string
	ToolInput string

	ToolCallID    string
	ToolCallName  string
	ToolCallInput json.RawMessage

	InputTokens       int
	OutputTokens      int
	CacheReadTokens   int
	CacheCreateTokens int

	StopReason string
	Error      error
}

type eventMessageStream struct {
	events <-chan StreamEvent

	mu     sync.Mutex
	blocks []ContentBlock
	usage  Usage
	stop   StopReason
	err    error

	pendingToolCalls map[int]*pendingToolCall
	blockCh          chan ContentBlock
}

type pendingToolCall struct {
	id        string
	name      string
	inputJSON string
}

func newEventMessageStream(events <-chan StreamEvent) *eventMessageStream {
	s := &eventMessageStream{
		events:           events,
		pendingToolCalls: make(map[int]*pendingToolCall),
		blockCh:          make(chan ContentBlock, 64),
	}
	slog.Debug("llm stream created")
	go s.consume()
	return s
}

func (s *eventMessageStream) consume() {
	defer close(s.blockCh)

	for ev := range s.events {
		switch ev.Type {
		case EventTextDelta:
			if ev.Text != "" {
				s.blockCh <- &TextBlock{Text: ev.Text}
			}

		case EventThinkingDelta:
			if ev.Text != "" {
				s.blockCh <- &ThinkingBlock{Thinking: ev.Text, Signature: ev.Signature}
			}

		case EventToolCallStart:
			s.pendingToolCalls[ev.Index] = &pendingToolCall{
				id:   ev.ToolID,
				name: ev.ToolName,
			}

		case EventToolCallDelta:
			if tc, ok := s.pendingToolCalls[ev.Index]; ok {
				tc.inputJSON += ev.ToolInput
			}

		case EventToolCallEnd:
			var id, name string
			var input map[string]interface{}
			if ev.ToolCallID != "" {
				id = ev.ToolCallID
				name = ev.ToolCallName
				if len(ev.ToolCallInput) > 0 {
					_ = json.Unmarshal(ev.ToolCallInput, &input)
				}
			} else if tc, ok := s.pendingToolCalls[ev.Index]; ok {
				id = tc.id
				name = tc.name
				input = parseToolCallInput(tc.inputJSON)
			}
			if id != "" {
				if input == nil {
					input = make(map[string]interface{})
				}
				s.blockCh <- &ToolUseBlock{ID: id, ToolName: name, Input: input}
			}
			delete(s.pendingToolCalls, ev.Index)

		case EventUsage:
			s.mu.Lock()
			s.usage = Usage{
				InputTokens:       ev.InputTokens,
				OutputTokens:      ev.OutputTokens,
				CacheReadTokens:   ev.CacheReadTokens,
				CacheCreateTokens: ev.CacheCreateTokens,
			}
			s.mu.Unlock()

		case EventDone:
			s.mu.Lock()
			s.usage = Usage{
				InputTokens:       ev.InputTokens,
				OutputTokens:      ev.OutputTokens,
				CacheReadTokens:   ev.CacheReadTokens,
				CacheCreateTokens: ev.CacheCreateTokens,
			}
			s.stop = StopReason(ev.StopReason)
			s.mu.Unlock()
			return

		case EventError:
			s.mu.Lock()
			s.err = ev.Error
			s.mu.Unlock()
			return
		}
	}

	slog.Warn("llm stream channel closed without done event")
}

func (s *eventMessageStream) Next(ctx context.Context) (ContentBlock, error) {
	select {
	case block, ok := <-s.blockCh:
		if !ok {
			s.mu.Lock()
			err := s.err
			s.mu.Unlock()
			if err != nil {
				return nil, err
			}
			return nil, io.EOF
		}
		s.mu.Lock()
		s.blocks = append(s.blocks, block)
		s.mu.Unlock()
		return block, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *eventMessageStream) Usage() *Usage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &s.usage
}

func (s *eventMessageStream) Stop() StopReason {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stop
}

func (s *eventMessageStream) ContentBlocks() []ContentBlock {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]ContentBlock, len(s.blocks))
	copy(result, s.blocks)
	return result
}

func parseToolCallInput(raw string) map[string]interface{} {
	if raw == "" {
		return nil
	}
	var result map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil
	}
	return result
}
