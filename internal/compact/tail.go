package compact

import "github.com/jaylen/karsa/internal/message"

type TailSelection struct {
	Head []*message.AgentMessage
	Tail []*message.AgentMessage
}

func SelectCompactionTail(messages []*message.AgentMessage, cfg BudgetConfig) TailSelection {
	cfg = NormalizeBudgetConfig(cfg)
	if len(messages) == 0 {
		return TailSelection{}
	}

	messages = BuildLLMContext(messages)
	turns := userTurns(messages)
	if len(turns) == 0 || cfg.PreserveRecentTurns <= 0 {
		return TailSelection{Head: nil, Tail: messages}
	}

	budget := PreserveRecentBudget(cfg)
	latestTurn := len(turns) - 1
	latestStart := turns[latestTurn].start
	latestEnd := turns[latestTurn].end
	latestSize := EstimateMessagesTokens(messages[latestStart:latestEnd])

	var keepStart int
	if latestSize > budget {
		// Pathological case: a single user turn (typically a long run of
		// assistant + tool_result messages) is itself larger than the recent
		// budget. Keeping it whole would defeat compaction, so cut within the
		// turn at a safe message boundary instead of preserving all of it.
		keepStart = tailCutWithinTurn(messages, latestStart, latestEnd, budget)
	} else {
		// Common case: keep the whole latest turn, then extend backwards over
		// earlier turns while they fit within the recent budget.
		keepStart = latestStart
		total := latestSize
		keptTurns := 1
		for i := latestTurn - 1; i >= 0 && keptTurns < cfg.PreserveRecentTurns; i-- {
			turn := turns[i]
			size := EstimateMessagesTokens(messages[turn.start:turn.end])
			if total+size > budget {
				break
			}
			total += size
			keepStart = turn.start
			keptTurns++
		}
	}

	if keepStart <= 0 {
		return TailSelection{Head: nil, Tail: messages}
	}
	if keepStart >= len(messages) {
		return TailSelection{Head: messages, Tail: nil}
	}

	head := messages[:keepStart]
	if !hasCompactableHead(head) {
		return TailSelection{Head: nil, Tail: messages}
	}

	return TailSelection{
		Head: head,
		Tail: messages[keepStart:],
	}
}

func MarkCompactionTail(messages []*message.AgentMessage) []*message.AgentMessage {
	if len(messages) == 0 {
		return nil
	}
	result := make([]*message.AgentMessage, len(messages))
	for i, msg := range messages {
		if msg == nil {
			continue
		}
		cloned := *msg
		cloned.ID = generateUUID()
		cloned.OriginalMessageID = originalMessageID(msg)
		cloned.Subtype = CompactTailSubtype
		cloned.IsMeta = true
		result[i] = &cloned
	}
	return result
}

// tailCutWithinTurn selects a tail start index inside a single turn [start, end)
// so that the preserved tail stays close to budget. The most recent message is
// always kept (even if it alone exceeds budget). The chosen boundary is then
// snapped forward past any leading tool_result messages so the tail never begins
// with an orphaned tool_result (its tool_use is left in the summarized head).
// Returns start (i.e. keep the whole turn) when no safe in-turn cut is possible.
func tailCutWithinTurn(messages []*message.AgentMessage, start, end, budget int) int {
	if start >= end {
		return start
	}
	total := 0
	keepStart := end
	for i := end - 1; i >= start; i-- {
		size := EstimateMessageTokens(messages[i])
		if keepStart != end && total+size > budget {
			break
		}
		total += size
		keepStart = i
	}
	for keepStart < end && isToolResultMessage(messages[keepStart]) {
		keepStart++
	}
	if keepStart >= end {
		return start
	}
	return keepStart
}

func isToolResultMessage(msg *message.AgentMessage) bool {
	if msg == nil {
		return false
	}
	if msg.Type == "tool_result" {
		return true
	}
	for _, block := range msg.ContentBlocks {
		if block.Type == string(message.ContentBlockTypeToolResult) {
			return true
		}
	}
	return false
}

type turnRange struct {
	start int
	end   int
}

func userTurns(messages []*message.AgentMessage) []turnRange {
	var turns []turnRange
	for i, msg := range messages {
		if msg == nil || msg.Type != "user" {
			continue
		}
		if msg.IsMeta && msg.Subtype != CompactTailSubtype {
			continue
		}
		turns = append(turns, turnRange{start: i, end: len(messages)})
	}
	for i := 0; i < len(turns)-1; i++ {
		turns[i].end = turns[i+1].start
	}
	return turns
}

func hasCompactableHead(messages []*message.AgentMessage) bool {
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		if msg.IsMeta && msg.Subtype == CompactSummarySubtype {
			continue
		}
		return true
	}
	return false
}
