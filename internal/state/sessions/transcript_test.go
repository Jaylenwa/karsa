package sessions

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jaylen/karsa/internal/filehistory"
)

func TestTranscriptRoundTripsFileHistorySnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	snapshot := &filehistory.Snapshot{
		MessageID: "msg-1",
		RootPath:  t.TempDir(),
		Files: map[string]filehistory.FileEntry{
			"a.txt": {Exists: true, BackupFileName: "hash", Hash: "hash", Size: 3, Mode: 0o644},
		},
		Timestamp: time.Unix(1, 0),
		SeqNum:    0,
	}
	msgs := []*TranscriptMessage{
		{ID: "msg-1", Type: "user", Role: "user", Content: "hello", Timestamp: time.Now().UnixMilli()},
		{ID: "msg-1:file-history", Type: filehistory.TranscriptEntryType, Role: "system", IsMeta: true, FileHistorySnapshot: snapshot},
	}
	if err := WriteTranscript(path, msgs); err != nil {
		t.Fatal(err)
	}
	got, err := ReadTranscript(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 transcript entries, got %d", len(got))
	}
	if got[0].Type != "user" {
		t.Fatalf("first entry type = %q", got[0].Type)
	}
	if got[1].Type != filehistory.TranscriptEntryType || got[1].FileHistorySnapshot == nil {
		t.Fatalf("snapshot entry not restored: %+v", got[1])
	}
	if got[1].FileHistorySnapshot.Files["a.txt"].BackupFileName != "hash" {
		t.Fatalf("snapshot content = %+v", got[1].FileHistorySnapshot)
	}
}
