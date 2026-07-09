package filehistory

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func setupTestDir(t *testing.T) (string, string, string) {
	t.Helper()
	baseDir := t.TempDir()
	chatID := "test-chat-001"
	root := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return baseDir, chatID, root
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file %s: %v", path, err)
	}
	return string(data)
}

func trackPath(t *testing.T, mgr *Manager, messageID, root, path string) *Snapshot {
	t.Helper()
	snap, changed, err := mgr.TrackPath(messageID, root, path)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatalf("expected %s to be tracked", path)
	}
	return snap
}

func TestWorkspaceJournal_SnapshotStartsEmptyAndOnlyTrackedFilesAreReported(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	writeTestFile(t, filepath.Join(root, "changed.txt"), "before\n")
	writeTestFile(t, filepath.Join(root, "untracked-existing.txt"), "before\n")
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, filepath.Join(root, "changed.txt"))

	writeTestFile(t, filepath.Join(root, "changed.txt"), "after\n")
	writeTestFile(t, filepath.Join(root, "untracked-existing.txt"), "after\n")
	writeTestFile(t, filepath.Join(root, "untracked-new.txt"), "new\n")

	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 1 || stats.FilesChanged[0].Path != "changed.txt" {
		t.Fatalf("tracked snapshot should only report tracked file: %+v", stats.FilesChanged)
	}

	result, err := mgr.Rewind("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 1 || result.Deleted != 0 {
		t.Fatalf("restore result = %+v", result)
	}
	if got := readTestFile(t, filepath.Join(root, "changed.txt")); got != "before\n" {
		t.Fatalf("changed.txt = %q", got)
	}
	if got := readTestFile(t, filepath.Join(root, "untracked-existing.txt")); got != "after\n" {
		t.Fatalf("untracked existing file should not be touched, got %q", got)
	}
	if got := readTestFile(t, filepath.Join(root, "untracked-new.txt")); got != "new\n" {
		t.Fatalf("untracked new file should not be touched, got %q", got)
	}
}

func TestWorkspaceJournal_FinalizeCapturesUntrackedWorkspaceChanges(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	modified := filepath.Join(root, "modified.txt")
	deleted := filepath.Join(root, "deleted.txt")
	writeTestFile(t, modified, "before\n")
	writeTestFile(t, deleted, "delete me\n")
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}

	writeTestFile(t, modified, "after\n")
	if err := os.Remove(deleted); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "created.txt"), "new\n")

	snap, changed, err := mgr.FinalizeSnapshot("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if changed != 3 {
		t.Fatalf("changed = %d, want 3; files = %+v", changed, snap.Files)
	}

	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string)
	for _, file := range stats.FilesChanged {
		got[file.Path] = file.ChangeType
	}
	want := map[string]string{
		"created.txt":  "create",
		"deleted.txt":  "delete",
		"modified.txt": "modify",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diff changes = %+v, want %+v", got, want)
	}

	result, err := mgr.Rewind("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 2 || result.Deleted != 1 {
		t.Fatalf("restore result = %+v", result)
	}
	if got := readTestFile(t, modified); got != "before\n" {
		t.Fatalf("modified.txt = %q", got)
	}
	if got := readTestFile(t, deleted); got != "delete me\n" {
		t.Fatalf("deleted.txt = %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "created.txt")); !os.IsNotExist(err) {
		t.Fatalf("created.txt should be removed, stat err = %v", err)
	}
}

func TestWorkspaceJournal_RewindFromRestoresToEarlierTimelinePoint(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	a := filepath.Join(root, "a.txt")
	b := filepath.Join(root, "b.txt")
	c := filepath.Join(root, "c.txt")
	writeTestFile(t, a, "A0\n")

	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, a, "A1\n")
	if _, _, err := mgr.FinalizeSnapshot("msg-001"); err != nil {
		t.Fatal(err)
	}

	if _, err := mgr.MakeSnapshot("msg-002", root); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, b, "B2\n")
	if _, _, err := mgr.FinalizeSnapshot("msg-002"); err != nil {
		t.Fatal(err)
	}

	if _, err := mgr.MakeSnapshot("msg-003", root); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, a, "A3\n")
	if _, _, err := mgr.FinalizeSnapshot("msg-003"); err != nil {
		t.Fatal(err)
	}

	if _, err := mgr.MakeSnapshot("msg-004", root); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, c, "C4\n")
	if _, _, err := mgr.FinalizeSnapshot("msg-004"); err != nil {
		t.Fatal(err)
	}

	if _, err := mgr.MakeSnapshot("msg-005", root); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mgr.FinalizeSnapshot("msg-005"); err != nil {
		t.Fatal(err)
	}

	stats, err := mgr.GetDiffStatsFrom("msg-002")
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string)
	for _, file := range stats.FilesChanged {
		got[file.Path] = file.ChangeType
	}
	want := map[string]string{
		"a.txt": "modify",
		"c.txt": "create",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("range diff changes = %+v, want %+v", got, want)
	}

	result, err := mgr.RewindFrom("msg-002")
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 1 || result.Deleted != 1 {
		t.Fatalf("restore result = %+v", result)
	}
	if got := readTestFile(t, a); got != "A1\n" {
		t.Fatalf("a.txt = %q", got)
	}
	if _, err := os.Stat(b); !os.IsNotExist(err) {
		t.Fatalf("b.txt should not exist, stat err = %v", err)
	}
	if _, err := os.Stat(c); !os.IsNotExist(err) {
		t.Fatalf("c.txt should be removed, stat err = %v", err)
	}
}

func TestWorkspaceJournal_FinalizeIncludesGitTrackedIgnoredFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	baseDir, chatID, root := setupTestDir(t)
	runGit(t, root, "init")
	writeTestFile(t, filepath.Join(root, ".gitignore"), "ignored.txt\n")
	writeTestFile(t, filepath.Join(root, "ignored.txt"), "before\n")
	runGit(t, root, "add", "-f", "ignored.txt")

	mgr := NewManager(NewState(), baseDir, chatID)
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "ignored.txt"), "after\n")

	snap, changed, err := mgr.FinalizeSnapshot("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if changed != 1 {
		t.Fatalf("changed = %d, want 1; files = %+v", changed, snap.Files)
	}
	if entry, ok := snap.Files["ignored.txt"]; !ok || !entry.Exists || entry.Skipped {
		t.Fatalf("ignored tracked file entry = %+v, ok=%v", entry, ok)
	}

	if _, err := mgr.Rewind("msg-001"); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(root, "ignored.txt")); got != "before\n" {
		t.Fatalf("ignored.txt = %q", got)
	}
}

func TestWorkspaceJournal_FinalizeGCRemovesUnchangedBaselineObjects(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	state := NewState()
	mgr := NewManager(state, baseDir, chatID)

	changed := filepath.Join(root, "changed.txt")
	unchanged := filepath.Join(root, "unchanged.txt")
	writeTestFile(t, changed, "before changed\n")
	writeTestFile(t, unchanged, "before unchanged\n")

	snap, err := mgr.MakeSnapshot("msg-001", root)
	if err != nil {
		t.Fatal(err)
	}
	changedHash := snap.Baseline["changed.txt"].BackupFileName
	unchangedHash := snap.Baseline["unchanged.txt"].BackupFileName
	if changedHash == "" || unchangedHash == "" || changedHash == unchangedHash {
		t.Fatalf("baseline hashes = changed:%q unchanged:%q", changedHash, unchangedHash)
	}

	writeTestFile(t, changed, "after changed\n")
	afterHash, err := HashFile(changed)
	if err != nil {
		t.Fatal(err)
	}
	if _, changedCount, err := mgr.FinalizeSnapshot("msg-001"); err != nil {
		t.Fatal(err)
	} else if changedCount != 1 {
		t.Fatalf("changedCount = %d, want 1", changedCount)
	}

	result, err := GarbageCollectObjects(baseDir, chatID, state)
	if err != nil {
		t.Fatal(err)
	}
	if result.Removed != 2 {
		t.Fatalf("gc result = %+v, want two removed", result)
	}
	if _, err := os.Stat(ObjectPath(baseDir, chatID, changedHash)); err != nil {
		t.Fatalf("changed baseline object should remain: %v", err)
	}
	if _, err := os.Stat(ObjectPath(baseDir, chatID, unchangedHash)); !os.IsNotExist(err) {
		t.Fatalf("unchanged baseline object should be removed, stat err = %v", err)
	}
	if _, err := os.Stat(ObjectPath(baseDir, chatID, afterHash)); !os.IsNotExist(err) {
		t.Fatalf("current scan object should be removed, stat err = %v", err)
	}
}

func TestWorkspaceJournal_TrackedNewFileIsDeletedOnRewind(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	newFile := filepath.Join(root, "new.txt")
	trackPath(t, mgr, "msg-001", root, newFile)
	writeTestFile(t, newFile, "new\n")

	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 1 || stats.FilesChanged[0].Path != "new.txt" || stats.FilesChanged[0].ChangeType != "create" {
		t.Fatalf("tracked new file diff = %+v", stats.FilesChanged)
	}

	result, err := mgr.Rewind("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Deleted != 1 || result.Restored != 0 {
		t.Fatalf("expected tracked new file to be deleted, result = %+v", result)
	}
	if _, err := os.Stat(newFile); !os.IsNotExist(err) {
		t.Fatal("expected tracked new file to be deleted")
	}
}

func TestWorkspaceJournal_TrackedDeletedFileIsRestored(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	file := filepath.Join(root, "delete-me.txt")
	writeTestFile(t, file, "before\n")
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, file)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	result, err := mgr.Rewind("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 1 {
		t.Fatalf("expected deleted tracked file to be restored, result = %+v", result)
	}
	if got := readTestFile(t, file); got != "before\n" {
		t.Fatalf("restored file = %q", got)
	}
}

func TestWorkspaceJournal_ReusesHashWhenMetadataUnchanged(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	state := NewState()
	mgr := NewManager(state, baseDir, chatID)

	file := filepath.Join(root, "a.txt")
	writeTestFile(t, file, "same\n")
	fixed := time.Unix(10, 0)
	if err := os.Chtimes(file, fixed, fixed); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	snap1 := trackPath(t, mgr, "msg-001", root, file)
	if _, err := mgr.MakeSnapshot("msg-002", root); err != nil {
		t.Fatal(err)
	}
	snap2 := trackPath(t, mgr, "msg-002", root, file)
	if snap1.Files["a.txt"].Hash != snap2.Files["a.txt"].Hash {
		t.Fatal("expected same hash")
	}
	if snap2.Stats.ReusedHashes < 1 || snap2.Stats.NewHashes != 0 {
		t.Fatalf("expected hash reuse, stats = %+v", snap2.Stats)
	}
}

func TestWorkspaceJournal_IgnoredAndLargeTrackedFilesAreSkipped(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)
	mgr.SetIgnorePatterns([]string{"*.tmp"})

	ignored := filepath.Join(root, "drop.tmp")
	largePath := filepath.Join(root, "large.bin")
	writeTestFile(t, ignored, "ignored\n")
	writeTestFile(t, largePath, strings.Repeat("x", int(MaxFileSize)+1))
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	snap := trackPath(t, mgr, "msg-001", root, ignored)
	trackPath(t, mgr, "msg-001", root, largePath)

	if entry := snap.Files["drop.tmp"]; !entry.Skipped || entry.SkipReason != "ignored" {
		t.Fatalf("ignored entry = %+v", entry)
	}
	if entry := snap.Files["large.bin"]; !entry.Skipped || entry.SkipReason != "too-large" {
		t.Fatalf("large entry = %+v", entry)
	}

	writeTestFile(t, ignored, "changed\n")
	writeTestFile(t, largePath, "changed\n")
	result, err := mgr.Rewind("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 0 || result.Deleted != 0 || len(result.Skipped) != 2 {
		t.Fatalf("expected skipped tracked files only, result = %+v", result)
	}
	if got := readTestFile(t, ignored); got != "changed\n" {
		t.Fatalf("ignored file should be untouched, got %q", got)
	}
	if got := readTestFile(t, largePath); got != "changed\n" {
		t.Fatalf("large file should be untouched, got %q", got)
	}
}

func TestWorkspaceJournal_UnchangedSkippedTrackedFileIsNotReported(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)
	mgr.SetIgnorePatterns([]string{"*.tmp"})

	ignored := filepath.Join(root, "drop.tmp")
	largePath := filepath.Join(root, "large.bin")
	writeTestFile(t, ignored, "ignored\n")
	writeTestFile(t, largePath, strings.Repeat("x", int(MaxFileSize)+1))
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, ignored)
	trackPath(t, mgr, "msg-001", root, largePath)

	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Skipped) != 0 || len(stats.FilesChanged) != 0 {
		t.Fatalf("unchanged skipped files should not be reported: %+v", stats)
	}

	result, err := mgr.Rewind("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 0 || result.Deleted != 0 || len(result.Skipped) != 0 {
		t.Fatalf("unchanged skipped files should not affect rewind: %+v", result)
	}
}

func TestWorkspaceJournal_SymlinkTrackedPathIsOnlySkippedWhenChanged(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	target := filepath.Join(root, "target.txt")
	link := filepath.Join(root, "link.txt")
	writeTestFile(t, target, "target\n")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	snap := trackPath(t, mgr, "msg-001", root, link)
	if entry := snap.Files["link.txt"]; !entry.Skipped || entry.SkipReason != "symlink" {
		t.Fatalf("symlink entry = %+v", entry)
	}

	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Skipped) != 0 || len(stats.FilesChanged) != 0 {
		t.Fatalf("unchanged symlink should not be reported: %+v", stats)
	}

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, link, "regular now\n")

	result, err := mgr.Rewind("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 0 || len(result.Skipped) != 1 {
		t.Fatalf("changed symlink should be skipped, result = %+v", result)
	}
}

func TestWorkspaceJournal_MissingBackupFailsBeforeChangingDisk(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	file := filepath.Join(root, "a.txt")
	writeTestFile(t, file, "original\n")
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	snap := trackPath(t, mgr, "msg-001", root, file)
	if err := os.Remove(ObjectPath(baseDir, chatID, snap.Files["a.txt"].BackupFileName)); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, file, "changed\n")

	if _, err := mgr.Rewind("msg-001"); err == nil {
		t.Fatal("expected missing backup error")
	}
	if got := readTestFile(t, file); got != "changed\n" {
		t.Fatalf("disk changed despite preflight failure: %q", got)
	}
}

func TestWorkspaceJournal_SymlinkParentFailsBeforeChangingDisk(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	file := filepath.Join(root, "dir", "a.txt")
	writeTestFile(t, file, "original\n")
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, file)
	if err := os.RemoveAll(filepath.Join(root, "dir")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "dir")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	if _, err := mgr.Rewind("msg-001"); err == nil {
		t.Fatal("expected symlink preflight error")
	}
	if _, err := os.Stat(filepath.Join(outside, "a.txt")); !os.IsNotExist(err) {
		t.Fatal("restore wrote through symlink outside root")
	}
}

func TestWorkspaceJournal_GarbageCollectObjectsRemovesUnreferencedBlobs(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	state := NewState()
	mgr := NewManager(state, baseDir, chatID)

	file := filepath.Join(root, "a.txt")
	writeTestFile(t, file, "one\n")
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	snap1 := trackPath(t, mgr, "msg-001", root, file)
	writeTestFile(t, file, "two\n")
	if _, err := mgr.MakeSnapshot("msg-002", root); err != nil {
		t.Fatal(err)
	}
	snap2 := trackPath(t, mgr, "msg-002", root, file)
	hash1 := snap1.Files["a.txt"].BackupFileName
	hash2 := snap2.Files["a.txt"].BackupFileName
	if hash1 == hash2 {
		t.Fatal("expected distinct object hashes")
	}

	state.Snapshots = []Snapshot{*snap1}
	result, err := GarbageCollectObjects(baseDir, chatID, state)
	if err != nil {
		t.Fatal(err)
	}
	if result.Referenced != 1 || result.Removed != 1 {
		t.Fatalf("gc result = %+v", result)
	}
	if _, err := os.Stat(ObjectPath(baseDir, chatID, hash1)); err != nil {
		t.Fatalf("referenced object removed: %v", err)
	}
	if _, err := os.Stat(ObjectPath(baseDir, chatID, hash2)); !os.IsNotExist(err) {
		t.Fatal("expected unreferenced object to be removed")
	}
}

func TestWorkspaceJournal_GarbageCollectObjectsAfterSnapshotPrune(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	state := NewState()
	mgr := NewManager(state, baseDir, chatID)

	var firstHash string
	var lastHash string
	file := filepath.Join(root, "a.txt")
	for i := 0; i < MaxSnapshots+1; i++ {
		writeTestFile(t, file, strings.Repeat("x", i+1))
		messageID := "msg-" + strings.Repeat("x", i+1)
		if _, err := mgr.MakeSnapshot(messageID, root); err != nil {
			t.Fatal(err)
		}
		snap := trackPath(t, mgr, messageID, root, file)
		hash := snap.Files["a.txt"].BackupFileName
		if i == 0 {
			firstHash = hash
		}
		lastHash = hash
	}
	if len(state.Snapshots) != MaxSnapshots {
		t.Fatalf("snapshots = %d", len(state.Snapshots))
	}
	result, err := GarbageCollectObjects(baseDir, chatID, state)
	if err != nil {
		t.Fatal(err)
	}
	if result.Removed != 1 {
		t.Fatalf("gc result = %+v", result)
	}
	if _, err := os.Stat(ObjectPath(baseDir, chatID, firstHash)); !os.IsNotExist(err) {
		t.Fatal("expected pruned snapshot object to be removed")
	}
	if _, err := os.Stat(ObjectPath(baseDir, chatID, lastHash)); err != nil {
		t.Fatalf("expected retained snapshot object to remain: %v", err)
	}
}

func TestWorkspaceJournal_DiffStatsForTrackedModifyAndCreate(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	a := filepath.Join(root, "a.txt")
	newFile := filepath.Join(root, "new.txt")
	writeTestFile(t, a, "one\ntwo\n")
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, a)
	trackPath(t, mgr, "msg-001", root, newFile)
	writeTestFile(t, a, "one\nthree\nfour\n")
	writeTestFile(t, newFile, "new\n")

	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 2 {
		t.Fatalf("files changed = %#v", stats.FilesChanged)
	}
	if stats.Insertions != 3 || stats.Deletions != 1 {
		t.Fatalf("expected +3 -1, got +%d -%d: %+v", stats.Insertions, stats.Deletions, stats.FilesChanged)
	}
	byPath := make(map[string]FileDiffStat)
	for _, change := range stats.FilesChanged {
		byPath[change.Path] = change
	}
	if change := byPath["a.txt"]; change.ChangeType != "modify" || change.Insertions != 2 || change.Deletions != 1 {
		t.Fatalf("a.txt diff direction = %+v", change)
	}
	if change := byPath["new.txt"]; change.ChangeType != "create" || change.Insertions != 1 || change.Deletions != 0 {
		t.Fatalf("new.txt diff direction = %+v", change)
	}
}

func TestWorkspaceJournal_BinaryDiffIsStructuredSkipped(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	file := filepath.Join(root, "bin.dat")
	if err := os.WriteFile(file, []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, file)
	if err := os.WriteFile(file, []byte{0, 1, 3}, 0o644); err != nil {
		t.Fatal(err)
	}
	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 1 || !stats.FilesChanged[0].Binary || stats.FilesChanged[0].SkipReason != "binary-diff" {
		t.Fatalf("binary diff stats = %+v", stats)
	}
}

func TestWorkspaceJournal_UnchangedTrackedFileIsNotReportedOrRestored(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	unchanged := filepath.Join(root, "unchanged.txt")
	changed := filepath.Join(root, "changed.txt")
	writeTestFile(t, unchanged, "same\n")
	writeTestFile(t, changed, "before\n")
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, unchanged)
	trackPath(t, mgr, "msg-001", root, changed)
	writeTestFile(t, changed, "after\n")

	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 1 || stats.FilesChanged[0].Path != "changed.txt" {
		t.Fatalf("unchanged files should be hidden from stats: %+v", stats.FilesChanged)
	}

	result, err := mgr.Rewind("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 1 {
		t.Fatalf("only changed.txt should be restored, result = %+v", result)
	}
}

func TestWorkspaceJournal_UnchangedBinaryFileIsNotReported(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	file := filepath.Join(root, "image.png")
	if err := os.WriteFile(file, []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, file)

	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 0 {
		t.Fatalf("unchanged binary should not be reported: %+v", stats.FilesChanged)
	}
}

func TestWorkspaceJournal_ModeOnlyChangeIsRestored(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	file := filepath.Join(root, "script.sh")
	writeTestFile(t, file, "echo hi\n")
	if err := os.Chmod(file, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, file)
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}

	stats, err := mgr.GetDiffStats("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.FilesChanged) != 0 {
		t.Fatalf("mode-only change should not create line diff stats: %+v", stats.FilesChanged)
	}
	result, err := mgr.Rewind("msg-001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Restored != 1 {
		t.Fatalf("mode-only change should be restored, result = %+v", result)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o755 {
		t.Fatalf("mode = %v", got)
	}
}

func TestWorkspaceJournal_TrackPathUsesRequestedMessageID(t *testing.T) {
	baseDir, chatID, root := setupTestDir(t)
	mgr := NewManager(NewState(), baseDir, chatID)

	file1 := filepath.Join(root, "one.txt")
	file2 := filepath.Join(root, "two.txt")
	writeTestFile(t, file1, "one\n")
	writeTestFile(t, file2, "two\n")
	if _, err := mgr.MakeSnapshot("msg-001", root); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.MakeSnapshot("msg-002", root); err != nil {
		t.Fatal(err)
	}
	trackPath(t, mgr, "msg-001", root, file1)
	trackPath(t, mgr, "msg-002", root, file2)

	snap1 := mgr.State().SnapshotByMessageID("msg-001")
	snap2 := mgr.State().SnapshotByMessageID("msg-002")
	if _, ok := snap1.Files["one.txt"]; !ok {
		t.Fatalf("msg-001 files = %+v", snap1.Files)
	}
	if _, ok := snap1.Files["two.txt"]; ok {
		t.Fatalf("msg-001 should not contain msg-002 file: %+v", snap1.Files)
	}
	if _, ok := snap2.Files["two.txt"]; !ok {
		t.Fatalf("msg-002 files = %+v", snap2.Files)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
