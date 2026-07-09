package compact

import (
	"github.com/jaylen/karsa/internal/message"
)

// ContextWindowSource indicates where the context window value came from.
type ContextWindowSource string

const (
	// ContextWindowSourceUser means the value came from user configuration.
	ContextWindowSourceUser ContextWindowSource = "user"
	// ContextWindowSourceModel means the value came from the model spec/catalog.
	ContextWindowSourceModel ContextWindowSource = "model"
	// ContextWindowSourceDefault means the fallback default was used.
	ContextWindowSourceDefault ContextWindowSource = "default"
)

// ContextWindowInfo contains resolved context window metadata.
type ContextWindowInfo struct {
	Tokens int
	Source ContextWindowSource
}

// ResolveContextWindow resolves the effective context window using the
// priority chain: user config override -> model spec -> default.
func ResolveContextWindow(userOverride, modelContextWindow, defaultTokens int) ContextWindowInfo {
	if userOverride > 0 {
		return ContextWindowInfo{Tokens: userOverride, Source: ContextWindowSourceUser}
	}
	if modelContextWindow > 0 {
		return ContextWindowInfo{Tokens: modelContextWindow, Source: ContextWindowSourceModel}
	}
	return ContextWindowInfo{Tokens: defaultTokens, Source: ContextWindowSourceDefault}
}

// GetVisibleMessagesForFrontend returns only non-meta messages for frontend display.
func GetVisibleMessagesForFrontend(messages []*message.AgentMessage) []*message.AgentMessage {
	result := make([]*message.AgentMessage, 0)
	for _, msg := range messages {
		if msg.IsMeta {
			continue
		}
		result = append(result, msg)
	}
	return result
}

// BuildLLMContext returns the active context to send to the LLM.
// If the transcript contains a compact summary, everything before the latest
// summary is historical source material and the active context is the summary
// plus the persisted compact tail and later messages.
func BuildLLMContext(messages []*message.AgentMessage) []*message.AgentMessage {
	if len(messages) == 0 {
		return messages
	}
	start := 0
	for i, msg := range messages {
		if msg != nil && msg.IsMeta && msg.Subtype == CompactSummarySubtype {
			start = i
		}
	}
	if start == 0 {
		return messages
	}
	return messages[start:]
}

func MergeCompactionState(existing, compacted []*message.AgentMessage) []*message.AgentMessage {
	if len(compacted) == 0 {
		return existing
	}

	result := make([]*message.AgentMessage, 0, len(existing)+len(compacted))
	for _, msg := range existing {
		if msg == nil || isCompactionStateMessage(msg) {
			continue
		}
		result = append(result, msg)
	}
	result = append(result, compacted...)
	return result
}

func isCompactionStateMessage(msg *message.AgentMessage) bool {
	return msg.IsMeta && (msg.Subtype == CompactSummarySubtype || msg.Subtype == CompactTailSubtype)
}
