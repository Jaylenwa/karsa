package app

import (
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/compact"
	"github.com/jaylen/karsa/internal/message"
)

func TestCompactMarkerForAPIReturnsLatestVisibleBoundary(t *testing.T) {
	compactedAt := time.UnixMilli(123_456)
	marker := &message.CompactMarker{
		CompactedAt:                compactedAt,
		SummarizedThroughMessageID: "a1",
		RetainedFromMessageID:      "u2",
		OriginalTokens:             100,
		CompactedTokens:            40,
	}
	allMessages := []*message.AgentMessage{
		{ID: "u1", Type: "user"},
		{ID: "summary-old", Type: "user", Subtype: compact.CompactSummarySubtype, IsMeta: true, CompactMarker: &message.CompactMarker{RetainedFromMessageID: "u1"}},
		{ID: "summary-new", Type: "user", Subtype: compact.CompactSummarySubtype, IsMeta: true, CompactMarker: marker},
		{ID: "u2", Type: "user"},
	}
	visibleMessages := []*message.AgentMessage{
		{ID: "u1", Type: "user"},
		{ID: "u2", Type: "user"},
	}

	got := compactMarkerForAPI(allMessages, visibleMessages)
	want := &api.CompactMarker{
		CompactedAt:                compactedAt,
		SummarizedThroughMessageID: "a1",
		RetainedFromMessageID:      "u2",
		OriginalTokens:             100,
		CompactedTokens:            40,
	}
	if got == nil || *got != *want {
		t.Fatalf("marker = %#v, want %#v", got, want)
	}
}

func TestCompactMarkerForAPIDropsMarkerWhenRetainedMessageHidden(t *testing.T) {
	got := compactMarkerForAPI([]*message.AgentMessage{
		{
			ID:      "summary",
			Type:    "user",
			Subtype: compact.CompactSummarySubtype,
			IsMeta:  true,
			CompactMarker: &message.CompactMarker{
				RetainedFromMessageID: "missing",
			},
		},
	}, []*message.AgentMessage{{ID: "visible", Type: "user"}})
	if got != nil {
		t.Fatalf("marker = %#v, want nil", got)
	}
}
