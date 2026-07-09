package state

import (
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/message"
)

func TestSessionStoreReplaceMessagesPreservesFileHistorySnapshots(t *testing.T) {
	store, err := NewSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-replace"
	msg := &message.AgentMessage{
		ID:        "m1",
		Type:      "user",
		Role:      "user",
		Content:   "hello",
		Timestamp: time.Now(),
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{msg}); err != nil {
		t.Fatal(err)
	}

	replacement := &message.AgentMessage{
		ID:        "m2",
		Type:      "user",
		Role:      "user",
		Content:   "after compact",
		Timestamp: time.Now(),
	}
	if err := store.ReplaceMessages(chatID, []*message.AgentMessage{replacement}); err != nil {
		t.Fatal(err)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].ID != "m2" {
		t.Fatalf("messages = %#v, want only replacement", ids(msgs))
	}
}

func TestSessionStorePreservesImageSummary(t *testing.T) {
	store, err := NewSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-image-summary"
	msg := &message.AgentMessage{
		ID:        "m1",
		Type:      "user",
		Role:      "user",
		Timestamp: time.Now(),
		ContentBlocks: []message.ContentBlock{{
			Type: string(message.ContentBlockTypeImage),
			Image: &message.ImageBlockData{
				AttachmentID: "att-1",
				Name:         "error.png",
				MimeType:     "image/png",
				SizeBytes:    123,
				AssetRelPath: "assets/error.png",
				Summary:      "截图显示 HTTP 400 image_url 报错。",
			},
		}},
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{msg}); err != nil {
		t.Fatal(err)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || len(msgs[0].ContentBlocks) != 1 || msgs[0].ContentBlocks[0].Image == nil {
		t.Fatalf("messages = %#v, want one image block", msgs)
	}
	if got := msgs[0].ContentBlocks[0].Image.Summary; got != "截图显示 HTTP 400 image_url 报错。" {
		t.Fatalf("summary = %q, want preserved summary", got)
	}
}

func TestSessionStoreFileHistorySnapshotUpdateReplacesBaseline(t *testing.T) {
	store, err := NewSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-file-history-update"
	root := t.TempDir()
	msg := &message.AgentMessage{
		ID:        "m1",
		Type:      "user",
		Role:      "user",
		Content:   "change file",
		Timestamp: time.Now(),
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{msg}); err != nil {
		t.Fatal(err)
	}

	baseline := &filehistory.Snapshot{
		MessageID: msg.ID,
		RootPath:  root,
		Files:     map[string]filehistory.FileEntry{},
		Timestamp: time.Now(),
	}
	updated := &filehistory.Snapshot{
		MessageID: msg.ID,
		RootPath:  root,
		Files: map[string]filehistory.FileEntry{
			"a.txt": {Exists: true, BackupFileName: "hash", Hash: "hash", Size: 1, Mode: 0o644},
		},
		Timestamp: time.Now(),
	}
	if err := store.RecordFileHistorySnapshot(chatID, baseline); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordFileHistorySnapshot(chatID, updated); err != nil {
		t.Fatal(err)
	}

	msgs, err := store.sessions.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	var updateSeen bool
	for _, msg := range msgs {
		if msg.Type == filehistory.TranscriptEntryType && msg.IsSnapshotUpdate {
			updateSeen = true
		}
	}
	if !updateSeen {
		t.Fatal("expected snapshot update transcript entry")
	}

	reloaded, err := NewSessionStore(store.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	state, err := reloaded.GetState()
	if err != nil {
		t.Fatal(err)
	}
	fh := state.FileHistory[chatID]
	if fh == nil || len(fh.Snapshots) != 1 {
		t.Fatalf("file history snapshots = %+v", fh)
	}
	if _, ok := fh.Snapshots[0].Files["a.txt"]; !ok {
		t.Fatalf("snapshot update was not applied: %+v", fh.Snapshots[0].Files)
	}
}

func TestSessionStoreRemoveFileHistorySnapshots(t *testing.T) {
	store, err := NewSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-file-history-remove"
	root := t.TempDir()
	m1 := &message.AgentMessage{
		ID:        "m1",
		Type:      "user",
		Role:      "user",
		Content:   "first",
		Timestamp: time.Now(),
	}
	m2 := &message.AgentMessage{
		ID:        "m2",
		Type:      "user",
		Role:      "user",
		Content:   "second",
		Timestamp: time.Now(),
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{m1, m2}); err != nil {
		t.Fatal(err)
	}

	snap1 := &filehistory.Snapshot{
		MessageID: m1.ID,
		RootPath:  root,
		Files: map[string]filehistory.FileEntry{
			"a.txt": {Exists: true, BackupFileName: "hash-a"},
		},
		Timestamp: time.Now(),
	}
	snap2 := &filehistory.Snapshot{
		MessageID: m2.ID,
		RootPath:  root,
		Files: map[string]filehistory.FileEntry{
			"b.txt": {Exists: true, BackupFileName: "hash-b"},
		},
		Timestamp: time.Now(),
	}
	if err := store.RecordFileHistorySnapshot(chatID, snap1); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordFileHistorySnapshot(chatID, snap2); err != nil {
		t.Fatal(err)
	}

	if err := store.RemoveFileHistorySnapshots(chatID, []string{m1.ID}); err != nil {
		t.Fatal(err)
	}

	transcript, err := store.sessions.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range transcript {
		if msg.Type == filehistory.TranscriptEntryType && msg.FileHistorySnapshot.MessageID == m1.ID {
			t.Fatal("expected m1 file-history snapshot to be removed from transcript")
		}
	}

	reloaded, err := NewSessionStore(store.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	state, err := reloaded.GetState()
	if err != nil {
		t.Fatal(err)
	}
	fh := state.FileHistory[chatID]
	if fh == nil || len(fh.Snapshots) != 1 || fh.Snapshots[0].MessageID != m2.ID {
		t.Fatalf("file history snapshots after reload = %+v", fh)
	}
	msgs, err := reloaded.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].ID != m1.ID || msgs[1].ID != m2.ID {
		t.Fatalf("messages after snapshot removal = %#v", ids(msgs))
	}
}

func TestSessionStorePreservesUsageOnAppendAndReplace(t *testing.T) {
	store, err := NewSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-usage"
	first := &message.AgentMessage{
		ID:        "a1",
		Type:      "assistant",
		Role:      "assistant",
		Content:   "hello",
		Timestamp: time.Now(),
		Usage: &message.TokenUsage{
			InputTokens:       10,
			OutputTokens:      2,
			CacheReadTokens:   3,
			CacheCreateTokens: 4,
		},
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{first}); err != nil {
		t.Fatal(err)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	assertUsage(t, msgs[0].Usage, 10, 2, 3, 4)

	replacement := &message.AgentMessage{
		ID:        "a2",
		Type:      "assistant",
		Role:      "assistant",
		Content:   "after compact",
		Timestamp: time.Now(),
		Usage: &message.TokenUsage{
			InputTokens:       20,
			OutputTokens:      5,
			CacheReadTokens:   6,
			CacheCreateTokens: 7,
		},
	}
	if err := store.ReplaceMessages(chatID, []*message.AgentMessage{replacement}); err != nil {
		t.Fatal(err)
	}

	msgs, err = store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].ID != "a2" {
		t.Fatalf("messages = %#v, want replacement only", ids(msgs))
	}
	assertUsage(t, msgs[0].Usage, 20, 5, 6, 7)
}

func TestSessionStorePreservesCompactionMetadataOnAppendAndReplace(t *testing.T) {
	store, err := NewSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	chatID := "chat-compact-marker"
	compactedAt := time.UnixMilli(123_456)
	first := &message.AgentMessage{
		ID:                "tail-copy-1",
		Type:              "user",
		Role:              "user",
		Content:           "recent",
		OriginalMessageID: "u1",
		Timestamp:         time.Now(),
	}
	summary := &message.AgentMessage{
		ID:        "summary-1",
		Type:      "user",
		Role:      "user",
		Subtype:   "compact_summary",
		Content:   "summary",
		Timestamp: time.Now(),
		IsMeta:    true,
		CompactMarker: &message.CompactMarker{
			CompactedAt:                compactedAt,
			SummarizedThroughMessageID: "a0",
			RetainedFromMessageID:      "u1",
			OriginalTokens:             100,
			CompactedTokens:            40,
		},
	}
	if err := store.AppendMessages(chatID, []*message.AgentMessage{summary, first}); err != nil {
		t.Fatal(err)
	}

	msgs, err := store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("message len = %d, want 2", len(msgs))
	}
	assertCompactMarker(t, msgs[0].CompactMarker, compactedAt, "a0", "u1", 100, 40)
	if msgs[1].OriginalMessageID != "u1" {
		t.Fatalf("original message id = %q, want u1", msgs[1].OriginalMessageID)
	}

	replacement := &message.AgentMessage{
		ID:        "summary-2",
		Type:      "user",
		Role:      "user",
		Subtype:   "compact_summary",
		Content:   "summary 2",
		Timestamp: time.Now(),
		IsMeta:    true,
		CompactMarker: &message.CompactMarker{
			CompactedAt:                compactedAt.Add(time.Second),
			SummarizedThroughMessageID: "a1",
			RetainedFromMessageID:      "u2",
			OriginalTokens:             200,
			CompactedTokens:            50,
		},
	}
	if err := store.ReplaceMessages(chatID, []*message.AgentMessage{replacement}); err != nil {
		t.Fatal(err)
	}

	msgs, err = store.GetMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].ID != "summary-2" {
		t.Fatalf("messages = %#v, want replacement summary", ids(msgs))
	}
	assertCompactMarker(t, msgs[0].CompactMarker, compactedAt.Add(time.Second), "a1", "u2", 200, 50)
}

func assertUsage(t *testing.T, usage *message.TokenUsage, input, output, cacheRead, cacheCreate int) {
	t.Helper()
	if usage == nil {
		t.Fatal("usage is nil")
	}
	if usage.InputTokens != input ||
		usage.OutputTokens != output ||
		usage.CacheReadTokens != cacheRead ||
		usage.CacheCreateTokens != cacheCreate {
		t.Fatalf("usage = %#v, want input=%d output=%d cacheRead=%d cacheCreate=%d", usage, input, output, cacheRead, cacheCreate)
	}
}

func assertCompactMarker(t *testing.T, marker *message.CompactMarker, compactedAt time.Time, summarizedThroughID, retainedFromID string, originalTokens, compactedTokens int) {
	t.Helper()
	if marker == nil {
		t.Fatal("compact marker is nil")
	}
	if !marker.CompactedAt.Equal(compactedAt) {
		t.Fatalf("compactedAt = %s, want %s", marker.CompactedAt, compactedAt)
	}
	if marker.SummarizedThroughMessageID != summarizedThroughID ||
		marker.RetainedFromMessageID != retainedFromID ||
		marker.OriginalTokens != originalTokens ||
		marker.CompactedTokens != compactedTokens {
		t.Fatalf("marker = %#v, want summarized=%q retained=%q original=%d compacted=%d", marker, summarizedThroughID, retainedFromID, originalTokens, compactedTokens)
	}
}

func ids(messages []*message.AgentMessage) []string {
	out := make([]string, len(messages))
	for i, msg := range messages {
		out[i] = msg.ID
	}
	return out
}
