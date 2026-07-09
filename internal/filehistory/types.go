package filehistory

import "time"

const (
	MaxSnapshots = 100
	MaxFileSize  = int64(10 * 1024 * 1024)
	MaxDiffLines = 400
)

const TranscriptEntryType = "file-history-snapshot"

type State struct {
	Snapshots   []Snapshot                `json:"snapshots"`
	SnapshotSeq int                       `json:"snapshotSeq"`
	ScanCache   map[string]ScanCacheEntry `json:"scanCache,omitempty"`
}

type Snapshot struct {
	MessageID string               `json:"messageId"`
	RootPath  string               `json:"rootPath"`
	Files     map[string]FileEntry `json:"files"`
	Baseline  map[string]FileEntry `json:"-"`
	Stats     SnapshotStats        `json:"stats,omitempty"`
	Timestamp time.Time            `json:"timestamp"`
	SeqNum    int                  `json:"seqNum"`
}

type FileEntry struct {
	Exists          bool   `json:"exists"`
	BackupFileName  string `json:"backupFileName,omitempty"`
	Hash            string `json:"hash,omitempty"`
	Size            int64  `json:"size,omitempty"`
	Mode            uint32 `json:"mode,omitempty"`
	ModTimeUnixNano int64  `json:"modTimeUnixNano,omitempty"`
	Skipped         bool   `json:"skipped,omitempty"`
	SkipReason      string `json:"skipReason,omitempty"`
}

type ScanCacheEntry struct {
	Size            int64  `json:"size"`
	Mode            uint32 `json:"mode"`
	ModTimeUnixNano int64  `json:"modTimeUnixNano"`
	Hash            string `json:"hash"`
	BackupFileName  string `json:"backupFileName"`
}

type SnapshotStats struct {
	FilesScanned int   `json:"filesScanned"`
	Skipped      int   `json:"skipped"`
	ReusedHashes int   `json:"reusedHashes"`
	NewHashes    int   `json:"newHashes"`
	DurationMs   int64 `json:"durationMs"`
}

type SkippedItem struct {
	Path    string `json:"path"`
	Type    string `json:"type"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type RestorePlan struct {
	ToRestore []string      `json:"toRestore"`
	ToDelete  []string      `json:"toDelete"`
	Skipped   []SkippedItem `json:"skipped"`
}

type RestoreResult struct {
	Restored      int           `json:"restored"`
	Deleted       int           `json:"deleted"`
	Skipped       []SkippedItem `json:"skipped"`
	TransactionID string        `json:"transactionId,omitempty"`
	RolledBack    bool          `json:"rolledBack,omitempty"`
}

type GCResult struct {
	Referenced int `json:"referenced"`
	Removed    int `json:"removed"`
}

type FileDiffStat struct {
	Path       string     `json:"path"`
	FullPath   string     `json:"fullPath,omitempty"`
	Type       string     `json:"type"`
	ChangeType string     `json:"changeType"`
	Insertions int        `json:"insertions"`
	Deletions  int        `json:"deletions"`
	Binary     bool       `json:"binary,omitempty"`
	Skipped    bool       `json:"skipped,omitempty"`
	SkipReason string     `json:"skipReason,omitempty"`
	Lines      []DiffLine `json:"lines,omitempty"`
	Truncated  bool       `json:"truncated,omitempty"`
}

type DiffLine struct {
	Type    string `json:"type"`
	OldLine int    `json:"oldLine,omitempty"`
	NewLine int    `json:"newLine,omitempty"`
	Content string `json:"content"`
}

type DiffStats struct {
	FilesChanged []FileDiffStat `json:"filesChanged"`
	Insertions   int            `json:"insertions"`
	Deletions    int            `json:"deletions"`
	Skipped      []SkippedItem  `json:"skipped"`
}

func NewState() *State {
	return &State{
		Snapshots: make([]Snapshot, 0),
		ScanCache: make(map[string]ScanCacheEntry),
	}
}

func (s *State) SnapshotByMessageID(messageID string) *Snapshot {
	for i := len(s.Snapshots) - 1; i >= 0; i-- {
		if s.Snapshots[i].MessageID == messageID {
			return &s.Snapshots[i]
		}
	}
	return nil
}

func (s *State) AddSnapshot(snapshot Snapshot) {
	if s.ScanCache == nil {
		s.ScanCache = make(map[string]ScanCacheEntry)
	}
	s.Snapshots = append(s.Snapshots, snapshot)
	s.SnapshotSeq++
	if len(s.Snapshots) > MaxSnapshots {
		s.Snapshots = s.Snapshots[len(s.Snapshots)-MaxSnapshots:]
	}
}
