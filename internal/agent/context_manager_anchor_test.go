package agent

import (
	"testing"

	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
)

func TestAnchoredEstimateUsesRealTokensPlusDelta(t *testing.T) {
	cm := &contextManager{anchors: make(map[string]*callAnchor)}

	sent := []*message.AgentMessage{
		{ID: "m1", Type: "user", Content: "hello"},
		{ID: "m2", Type: "assistant", Content: "hi"},
	}
	cm.RecordCallAnchor("c", "", sent, &llm.Usage{InputTokens: 50_000})

	// Prefix-extended: same two messages plus one new small assistant message.
	extended := append([]*message.AgentMessage{}, sent...)
	extended = append(extended, &message.AgentMessage{ID: "m3", Type: "assistant", Content: "a short follow-up"})

	const fullEstimate = 999_999 // deliberately huge to prove we did NOT use it
	got, source, delta := cm.anchoredEstimate("c", extended, fullEstimate)
	wantDelta := compact.EstimateMessagesTokens(extended[2:])
	want := 50_000 + wantDelta
	if got != want {
		t.Fatalf("anchored estimate = %d, want %d (anchor+delta)", got, want)
	}
	if source != "anchored" || delta != wantDelta {
		t.Fatalf("source/delta = %q/%d, want anchored/%d", source, delta, wantDelta)
	}
	if got >= fullEstimate {
		t.Fatalf("anchored estimate %d should be far below full estimate %d", got, fullEstimate)
	}
}

func TestAnchoredEstimateFallsBackOnPrefixMismatch(t *testing.T) {
	cm := &contextManager{anchors: make(map[string]*callAnchor)}
	cm.RecordCallAnchor("c", "", []*message.AgentMessage{
		{ID: "m1", Type: "user", Content: "hello"},
		{ID: "m2", Type: "assistant", Content: "hi"},
	}, &llm.Usage{InputTokens: 50_000})

	// History was rewritten (e.g. by compaction): IDs no longer match the prefix.
	rewritten := []*message.AgentMessage{
		{ID: "x1", Type: "user", Content: "summary"},
		{ID: "x2", Type: "assistant", Content: "after"},
		{ID: "x3", Type: "user", Content: "next"},
	}
	const fullEstimate = 12_345
	if got, source, _ := cm.anchoredEstimate("c", rewritten, fullEstimate); got != fullEstimate || source != "full" {
		t.Fatalf("expected fallback to full estimate %d (full), got %d (%s)", fullEstimate, got, source)
	}
}

func TestAnchoredEstimateFallsBackWithoutAnchor(t *testing.T) {
	cm := &contextManager{anchors: make(map[string]*callAnchor)}
	msgs := []*message.AgentMessage{{ID: "m1", Type: "user", Content: "hello"}}
	const fullEstimate = 7_777
	if got, source, _ := cm.anchoredEstimate("unknown", msgs, fullEstimate); got != fullEstimate || source != "full" {
		t.Fatalf("expected fallback %d (full) without anchor, got %d (%s)", fullEstimate, got, source)
	}
}

// TestAnchorSurvivesRestart proves the anchor persists to disk and a brand-new
// contextManager (simulating a process restart) seeds it from working_state.json,
// so the very first decision after reload uses the real token count.
func TestAnchorSurvivesRestart(t *testing.T) {
	dataDir := t.TempDir()
	const chatID = "chat-restart"

	sent := []*message.AgentMessage{
		{ID: "m1", Type: "user", Content: "hello"},
		{ID: "m2", Type: "assistant", Content: "hi"},
	}

	// Process A records (and persists) an anchor.
	cmA := &contextManager{anchors: make(map[string]*callAnchor), anchorLoaded: make(map[string]bool)}
	cmA.RecordCallAnchor(chatID, dataDir, sent, &llm.Usage{InputTokens: 50_000})

	// Process B starts cold — empty maps, no in-memory anchor.
	cmB := &contextManager{anchors: make(map[string]*callAnchor), anchorLoaded: make(map[string]bool)}
	cmB.ensureAnchorLoaded(chatID, dataDir)

	extended := append(append([]*message.AgentMessage{}, sent...),
		&message.AgentMessage{ID: "m3", Type: "assistant", Content: "a short follow-up"})

	const fullEstimate = 999_999
	got, source, _ := cmB.anchoredEstimate(chatID, extended, fullEstimate)
	want := 50_000 + compact.EstimateMessagesTokens(extended[2:])
	if source != "anchored" || got != want {
		t.Fatalf("after restart: got %d (%s), want %d (anchored) from persisted anchor", got, source, want)
	}
}
