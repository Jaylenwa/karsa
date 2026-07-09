package compact

import (
	"time"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/message"
)

const (
	CompactSummarySubtype = "compact_summary"
	CompactTailSubtype    = "compact_tail"
)

// CompactionResult contains the result of a compaction operation.
type CompactionResult struct {
	OriginalMessages  []*message.AgentMessage
	CompactedMessages []*message.AgentMessage
	SummaryMessage    *message.AgentMessage
	OriginalTokens    int
	CompactedTokens   int
	MessagesRemoved   int
	Strategy          string
}

func (r *CompactionResult) Applied() bool {
	return r != nil && r.SummaryMessage != nil && len(r.CompactedMessages) > 0
}

func generateUUID() string {
	return uuid.New().String()
}

func now() time.Time {
	return time.Now()
}
