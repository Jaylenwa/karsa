package filehistory

import (
	"bufio"
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Manager struct {
	state          *State
	baseDir        string
	chatID         string
	ignorePatterns []string
}

func NewManager(state *State, baseDir, chatID string) *Manager {
	if state == nil {
		state = NewState()
	}
	if state.ScanCache == nil {
		state.ScanCache = make(map[string]ScanCacheEntry)
	}
	return &Manager{state: state, baseDir: baseDir, chatID: chatID}
}

func (m *Manager) SetIgnorePatterns(patterns []string) {
	m.ignorePatterns = normalizePatterns(patterns)
}

func (m *Manager) State() *State {
	return m.state
}

func (m *Manager) MakeSnapshot(messageID, rootPath string) (*Snapshot, error) {
	start := time.Now()
	root, err := cleanRoot(rootPath)
	if err != nil {
		return nil, err
	}
	files := make(map[string]FileEntry)
	stats := SnapshotStats{}
	matcher := newIgnoreMatcher(root, m.ignorePatterns)
	baseline, err := m.scanWorkspace(root, matcher, &stats)
	if err != nil {
		return nil, err
	}

	stats.DurationMs = time.Since(start).Milliseconds()
	snap := Snapshot{
		MessageID: messageID,
		RootPath:  root,
		Files:     files,
		Baseline:  baseline,
		Stats:     stats,
		Timestamp: time.Now(),
		SeqNum:    m.state.SnapshotSeq,
	}
	m.state.AddSnapshot(snap)
	slog.Debug("filehistory: snapshot checkpoint complete", "chatID", m.chatID, "messageID", messageID, "durationMs", stats.DurationMs)
	return &snap, nil
}

func (m *Manager) TrackPath(messageID, rootPath, path string) (*Snapshot, bool, error) {
	if messageID == "" {
		return nil, false, fmt.Errorf("message ID is empty")
	}
	root, err := cleanRoot(rootPath)
	if err != nil {
		return nil, false, err
	}
	absPath := path
	if absPath == "" {
		return nil, false, fmt.Errorf("path is empty")
	}
	if !filepath.IsAbs(absPath) {
		absPath = filepath.Join(root, absPath)
	}
	absPath = filepath.Clean(absPath)
	if !safeAbsPath(root, absPath) {
		return nil, false, fmt.Errorf("path escapes root: %s", path)
	}
	rel, ok := relativePath(root, absPath)
	if !ok {
		return nil, false, fmt.Errorf("path escapes root: %s", path)
	}
	snap := m.state.SnapshotByMessageID(messageID)
	if snap == nil {
		return nil, false, ErrSnapshotNotFound
	}
	if clean, err := cleanRoot(snap.RootPath); err == nil && clean != root {
		return nil, false, fmt.Errorf("snapshot root does not match tracked path root")
	}
	if _, tracked := snap.Files[rel]; tracked {
		return nil, false, nil
	}
	matcher := newIgnoreMatcher(root, m.ignorePatterns)
	stats := snap.Stats
	entry, ok := m.snapshotFileEntry(root, rel, matcher, &stats)
	if !ok {
		entry = FileEntry{Skipped: true, SkipReason: "ignored"}
		stats.Skipped++
	}
	if snap.Files == nil {
		snap.Files = make(map[string]FileEntry)
	}
	snap.Files[rel] = entry
	snap.Stats = stats
	slog.Debug("filehistory: tracked path", "chatID", m.chatID, "messageID", snap.MessageID, "path", rel)
	return snap, true, nil
}

func (m *Manager) FinalizeSnapshot(messageID string) (*Snapshot, int, error) {
	snap := m.state.SnapshotByMessageID(messageID)
	if snap == nil {
		return nil, 0, ErrSnapshotNotFound
	}
	if len(snap.Baseline) == 0 {
		return snap, 0, nil
	}
	root, err := cleanRoot(snap.RootPath)
	if err != nil {
		return nil, 0, err
	}
	matcher := newIgnoreMatcher(root, m.ignorePatterns)
	stats := snap.Stats
	current, err := m.scanWorkspace(root, matcher, &stats)
	if err != nil {
		return nil, 0, err
	}
	if snap.Files == nil {
		snap.Files = make(map[string]FileEntry)
	}

	changed := 0
	for rel, before := range snap.Baseline {
		if _, tracked := snap.Files[rel]; tracked {
			continue
		}
		after, existsNow := current[rel]
		if !fileEntryChanged(before, after, existsNow) {
			continue
		}
		snap.Files[rel] = before
		changed++
	}
	for rel := range current {
		if _, hadBaseline := snap.Baseline[rel]; hadBaseline {
			continue
		}
		if _, tracked := snap.Files[rel]; tracked {
			continue
		}
		snap.Files[rel] = FileEntry{Exists: false}
		changed++
	}
	snap.Baseline = nil
	snap.Stats = stats
	if changed > 0 {
		slog.Debug("filehistory: finalized workspace scan", "chatID", m.chatID, "messageID", snap.MessageID, "changed", changed)
	}
	return snap, changed, nil
}

func (m *Manager) BuildRestorePlan(messageID string) (*RestorePlan, *Snapshot, error) {
	snap := m.state.SnapshotByMessageID(messageID)
	if snap == nil {
		return nil, nil, ErrSnapshotNotFound
	}
	return m.buildRestorePlanForSnapshot(snap)
}

func (m *Manager) BuildRestorePlanFrom(messageID string) (*RestorePlan, *Snapshot, error) {
	snap, err := m.snapshotForRangeFrom(messageID)
	if err != nil {
		return nil, nil, err
	}
	return m.buildRestorePlanForSnapshot(snap)
}

func (m *Manager) snapshotForRangeFrom(messageID string) (*Snapshot, error) {
	start := -1
	for i := range m.state.Snapshots {
		if m.state.Snapshots[i].MessageID == messageID {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, ErrSnapshotNotFound
	}
	base := m.state.Snapshots[start]
	merged := Snapshot{
		MessageID: base.MessageID,
		RootPath:  base.RootPath,
		Files:     make(map[string]FileEntry),
		Stats:     base.Stats,
		Timestamp: base.Timestamp,
		SeqNum:    base.SeqNum,
	}
	for i := start; i < len(m.state.Snapshots); i++ {
		snap := m.state.Snapshots[i]
		if snap.RootPath != base.RootPath {
			return nil, fmt.Errorf("snapshot root mismatch in rewind range")
		}
		for rel, entry := range snap.Files {
			if _, exists := merged.Files[rel]; exists {
				continue
			}
			merged.Files[rel] = entry
		}
	}
	return &merged, nil
}

func (m *Manager) buildRestorePlanForSnapshot(snap *Snapshot) (*RestorePlan, *Snapshot, error) {
	root, err := cleanRoot(snap.RootPath)
	if err != nil {
		return nil, nil, err
	}
	matcher := newIgnoreMatcher(root, m.ignorePatterns)
	gitTracked, _ := gitTrackedPaths(root)
	plan := &RestorePlan{}
	rels := make([]string, 0, len(snap.Files))
	for rel := range snap.Files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)

	for _, rel := range rels {
		entry := snap.Files[rel]
		if entry.Skipped {
			if skippedSnapshotFileChanged(root, rel, entry) {
				plan.Skipped = append(plan.Skipped, skippedItem(rel, "file", entry.SkipReason))
			}
			continue
		}
		if matcher.ignored(rel, false) && !gitTracked[rel] {
			plan.Skipped = append(plan.Skipped, skippedItem(rel, "file", "ignored"))
			continue
		}
		if !safeJoin(root, rel) {
			return nil, nil, fmt.Errorf("snapshot path escapes root: %s", rel)
		}
		if pathHasSymlink(root, rel) {
			return nil, nil, fmt.Errorf("snapshot path contains symlink: %s", rel)
		}
		if !entry.Exists {
			path := filepath.Join(root, filepath.FromSlash(rel))
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, nil, err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, nil, fmt.Errorf("current path contains symlink: %s", rel)
			}
			if !info.Mode().IsRegular() {
				plan.Skipped = append(plan.Skipped, skippedItem(rel, "file", "non-regular"))
				continue
			}
			plan.ToDelete = append(plan.ToDelete, rel)
			continue
		}
		needsRestore, err := trackedSnapshotFileNeedsRestore(root, rel, entry)
		if err != nil {
			return nil, nil, err
		}
		if !needsRestore {
			continue
		}
		if entry.BackupFileName == "" {
			return nil, nil, fmt.Errorf("missing backup for %s", rel)
		}
		if _, err := os.Stat(ObjectPath(m.baseDir, m.chatID, entry.BackupFileName)); err != nil {
			return nil, nil, fmt.Errorf("missing backup for %s: %w", rel, err)
		}
		plan.ToRestore = append(plan.ToRestore, rel)
	}

	sort.Strings(plan.ToRestore)
	sort.Strings(plan.ToDelete)
	sortSkipped(plan.Skipped)
	return plan, snap, nil
}

func (m *Manager) Rewind(messageID string) (*RestoreResult, error) {
	plan, snap, err := m.BuildRestorePlan(messageID)
	if err != nil {
		return nil, err
	}
	tx := newRestoreTransaction(m.baseDir, m.chatID, snap.RootPath)
	if err := tx.prepare(plan, snap); err != nil {
		return nil, err
	}
	result, err := tx.commit(plan, snap)
	if err != nil {
		return result, err
	}
	return result, nil
}

func (m *Manager) RewindFrom(messageID string) (*RestoreResult, error) {
	plan, snap, err := m.BuildRestorePlanFrom(messageID)
	if err != nil {
		return nil, err
	}
	tx := newRestoreTransaction(m.baseDir, m.chatID, snap.RootPath)
	if err := tx.prepare(plan, snap); err != nil {
		return nil, err
	}
	result, err := tx.commit(plan, snap)
	if err != nil {
		return result, err
	}
	return result, nil
}

func (m *Manager) GetDiffStats(messageID string) (*DiffStats, error) {
	plan, snap, err := m.BuildRestorePlan(messageID)
	if err != nil {
		return nil, err
	}
	return m.diffStatsForPlan(plan, snap), nil
}

func (m *Manager) GetDiffStatsFrom(messageID string) (*DiffStats, error) {
	plan, snap, err := m.BuildRestorePlanFrom(messageID)
	if err != nil {
		return nil, err
	}
	return m.diffStatsForPlan(plan, snap), nil
}

func (m *Manager) diffStatsForPlan(plan *RestorePlan, snap *Snapshot) *DiffStats {
	stats := &DiffStats{Skipped: plan.Skipped}
	root := snap.RootPath
	for _, rel := range plan.ToRestore {
		entry := snap.Files[rel]
		path := filepath.Join(root, filepath.FromSlash(rel))
		backup := ObjectPath(m.baseDir, m.chatID, entry.BackupFileName)
		stat := diffFile(backup, path)
		stat.Path = rel
		stat.FullPath = path
		stat.Type = "file"
		if stat.ChangeType != "unchanged" {
			stats.FilesChanged = append(stats.FilesChanged, stat)
			stats.Insertions += stat.Insertions
			stats.Deletions += stat.Deletions
		}
	}
	for _, rel := range plan.ToDelete {
		path := filepath.Join(root, filepath.FromSlash(rel))
		stat := diffFile("", path)
		stat.Path = rel
		stat.FullPath = path
		stat.Type = "file"
		if stat.ChangeType != "unchanged" {
			stats.FilesChanged = append(stats.FilesChanged, stat)
			stats.Insertions += stat.Insertions
			stats.Deletions += stat.Deletions
		}
	}
	sort.Slice(stats.FilesChanged, func(i, j int) bool {
		return stats.FilesChanged[i].Path < stats.FilesChanged[j].Path
	})
	return stats
}

func cleanRoot(rootPath string) (string, error) {
	if rootPath == "" {
		return "", fmt.Errorf("workspace root is empty")
	}
	root, err := filepath.Abs(rootPath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace root is not a directory")
	}
	return filepath.Clean(root), nil
}

func relativePath(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func safeJoin(root, rel string) bool {
	path := filepath.Join(root, filepath.FromSlash(rel))
	clean := filepath.Clean(path)
	return clean == root || strings.HasPrefix(clean, root+string(os.PathSeparator))
}

func pathHasSymlink(root, rel string) bool {
	cur := root
	for _, part := range strings.Split(filepath.FromSlash(rel), string(os.PathSeparator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return false
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

func trackedSnapshotFileNeedsRestore(root, rel string, entry FileEntry) (bool, error) {
	path := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(path)
	if err != nil {
		return true, nil
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return true, nil
	}
	if uint32(info.Mode().Perm()) != entry.Mode {
		return true, nil
	}
	if entry.Hash == "" {
		return true, nil
	}
	hash, err := HashFile(path)
	if err != nil {
		return false, err
	}
	return hash != entry.Hash, nil
}

func skippedSnapshotFileChanged(root, rel string, entry FileEntry) bool {
	path := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return entry.Exists
	}
	if err != nil {
		return true
	}
	if !entry.Exists {
		return true
	}
	if entry.ModTimeUnixNano == 0 && entry.Size == 0 && entry.Mode == 0 {
		return true
	}
	if info.Size() != entry.Size ||
		uint32(info.Mode().Perm()) != entry.Mode ||
		info.ModTime().UnixNano() != entry.ModTimeUnixNano {
		return true
	}
	switch entry.SkipReason {
	case "symlink":
		return info.Mode()&os.ModeSymlink == 0
	case "non-regular":
		return info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0
	case "too-large":
		return !info.Mode().IsRegular() || info.Size() <= MaxFileSize
	default:
		return false
	}
}

func (m *Manager) snapshotFileEntry(root, rel string, matcher *ignoreMatcher, stats *SnapshotStats) (FileEntry, bool) {
	return m.snapshotFileEntryWithOptions(root, rel, matcher, stats, false)
}

func (m *Manager) snapshotFileEntryWithOptions(root, rel string, matcher *ignoreMatcher, stats *SnapshotStats, includeIgnored bool) (FileEntry, bool) {
	if rel == "" || !safeJoin(root, rel) {
		return FileEntry{Skipped: true, SkipReason: "ignored"}, true
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	if !includeIgnored && matcher.ignored(rel, false) {
		return skippedFileEntry(path, "ignored"), true
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return FileEntry{Exists: false}, true
	}
	if err != nil {
		return FileEntry{Exists: true, Skipped: true, SkipReason: "hash-failed"}, true
	}
	stats.FilesScanned++
	if info.Mode()&os.ModeSymlink != 0 {
		stats.Skipped++
		return skippedFileEntryFromInfo(info, "symlink"), true
	}
	if !info.Mode().IsRegular() {
		stats.Skipped++
		return skippedFileEntryFromInfo(info, "non-regular"), true
	}
	if info.Size() > MaxFileSize {
		stats.Skipped++
		return skippedFileEntryFromInfo(info, "too-large"), true
	}
	cacheKey := scanCacheKey(root, rel)
	if cached, ok := m.state.ScanCache[cacheKey]; ok &&
		cached.Size == info.Size() &&
		cached.Mode == uint32(info.Mode().Perm()) &&
		cached.ModTimeUnixNano == info.ModTime().UnixNano() &&
		cached.Hash != "" &&
		objectExists(m.baseDir, m.chatID, cached.BackupFileName) {
		stats.ReusedHashes++
		return FileEntry{Exists: true, BackupFileName: cached.BackupFileName, Hash: cached.Hash, Size: cached.Size, Mode: cached.Mode, ModTimeUnixNano: cached.ModTimeUnixNano}, true
	}
	entry := FileEntry{
		Exists:          true,
		Size:            info.Size(),
		Mode:            uint32(info.Mode().Perm()),
		ModTimeUnixNano: info.ModTime().UnixNano(),
	}
	hash, err := HashFile(path)
	if err != nil {
		entry.Skipped = true
		entry.SkipReason = "hash-failed"
		stats.Skipped++
		return entry, true
	}
	entry.Hash = hash
	entry.BackupFileName = hash
	if err := EnsureObject(m.baseDir, m.chatID, path, hash); err != nil {
		entry.Skipped = true
		entry.SkipReason = "backup-failed"
		stats.Skipped++
		return entry, true
	}
	m.state.ScanCache[cacheKey] = ScanCacheEntry{
		Size:            entry.Size,
		Mode:            entry.Mode,
		ModTimeUnixNano: entry.ModTimeUnixNano,
		Hash:            hash,
		BackupFileName:  hash,
	}
	stats.NewHashes++
	return entry, true
}

func (m *Manager) scanWorkspace(root string, matcher *ignoreMatcher, stats *SnapshotStats) (map[string]FileEntry, error) {
	out := make(map[string]FileEntry)
	gitTracked, gitTrackedDirs := gitTrackedPaths(root)
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == root {
			return nil
		}
		rel, ok := relativePath(root, path)
		if !ok {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		isDir := d.IsDir()
		gitTrackedPath := gitTracked[rel]
		if matcher.ignored(rel, isDir) && !gitTrackedPath {
			if isDir {
				if gitTrackedDirs[rel] {
					return nil
				}
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if isDir {
				return filepath.SkipDir
			}
			entry := skippedFileEntryFromInfo(info, "symlink")
			if stats != nil {
				stats.Skipped++
			}
			out[rel] = entry
			return nil
		}
		if isDir {
			return nil
		}
		entry, ok := m.snapshotFileEntryWithOptions(root, rel, matcher, stats, gitTrackedPath)
		if ok {
			out[rel] = entry
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func gitTrackedPaths(root string) (map[string]bool, map[string]bool) {
	tracked := make(map[string]bool)
	trackedDirs := make(map[string]bool)
	cmd := exec.Command("git", "-C", root, "ls-files", "-z", "--", ".")
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return tracked, trackedDirs
	}
	for _, raw := range bytes.Split(out, []byte{0}) {
		if len(raw) == 0 {
			continue
		}
		rel := filepath.ToSlash(string(raw))
		rel = strings.TrimPrefix(rel, "./")
		if rel == "" || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
			continue
		}
		tracked[rel] = true
		dir := filepath.ToSlash(filepath.Dir(rel))
		for dir != "." && dir != "" {
			trackedDirs[dir] = true
			next := filepath.ToSlash(filepath.Dir(dir))
			if next == dir {
				break
			}
			dir = next
		}
	}
	return tracked, trackedDirs
}

func fileEntryChanged(before FileEntry, after FileEntry, existsNow bool) bool {
	if !existsNow {
		return before.Exists
	}
	if before.Exists != after.Exists {
		return true
	}
	if before.Skipped || after.Skipped {
		return before.Skipped != after.Skipped ||
			before.SkipReason != after.SkipReason ||
			before.Size != after.Size ||
			before.Mode != after.Mode ||
			before.ModTimeUnixNano != after.ModTimeUnixNano
	}
	if before.Hash != "" && after.Hash != "" {
		return before.Hash != after.Hash || before.Mode != after.Mode
	}
	return before.Size != after.Size ||
		before.Mode != after.Mode ||
		before.ModTimeUnixNano != after.ModTimeUnixNano
}

func skippedFileEntry(path, reason string) FileEntry {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return FileEntry{Exists: false, Skipped: true, SkipReason: reason}
	}
	if err != nil {
		return FileEntry{Exists: true, Skipped: true, SkipReason: reason}
	}
	return skippedFileEntryFromInfo(info, reason)
}

func skippedFileEntryFromInfo(info os.FileInfo, reason string) FileEntry {
	return FileEntry{
		Exists:          true,
		Size:            info.Size(),
		Mode:            uint32(info.Mode().Perm()),
		ModTimeUnixNano: info.ModTime().UnixNano(),
		Skipped:         true,
		SkipReason:      reason,
	}
}

func objectExists(baseDir, chatID, name string) bool {
	if name == "" {
		return false
	}
	_, err := os.Stat(ObjectPath(baseDir, chatID, name))
	return err == nil
}

func scanCacheKey(root, rel string) string {
	return root + "\x00" + rel
}

func safeAbsPath(root, path string) bool {
	clean := filepath.Clean(path)
	return clean == root || strings.HasPrefix(clean, root+string(os.PathSeparator))
}

func diffFile(currentPath, targetPath string) FileDiffStat {
	curBytes, curBytesOK := readBytes(currentPath)
	targetBytes, targetBytesOK := readBytes(targetPath)
	if curBytesOK && targetBytesOK && bytes.Equal(curBytes, targetBytes) {
		return FileDiffStat{ChangeType: "unchanged"}
	}
	cur, curOK, curBinary := readText(currentPath)
	var target []string
	var targetOK, targetBinary bool
	if targetPath != "" {
		target, targetOK, targetBinary = readText(targetPath)
	}
	if curBinary || targetBinary {
		return FileDiffStat{ChangeType: "modify", Binary: true, Skipped: true, SkipReason: "binary-diff"}
	}
	if !curOK && !targetOK {
		return FileDiffStat{ChangeType: "unchanged"}
	}
	if !targetOK {
		lines, truncated := diffLines(cur, nil)
		return FileDiffStat{ChangeType: "delete", Deletions: len(cur), Lines: lines, Truncated: truncated}
	}
	if !curOK {
		lines, truncated := diffLines(nil, target)
		return FileDiffStat{ChangeType: "create", Insertions: len(target), Lines: lines, Truncated: truncated}
	}
	if bytes.Equal([]byte(strings.Join(cur, "\n")), []byte(strings.Join(target, "\n"))) {
		return FileDiffStat{ChangeType: "unchanged"}
	}
	ins, del := lineDiff(cur, target)
	lines, truncated := diffLines(cur, target)
	return FileDiffStat{ChangeType: "modify", Insertions: ins, Deletions: del, Lines: lines, Truncated: truncated}
}

func readBytes(path string) ([]byte, bool) {
	if path == "" {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return data, true
}

func readText(path string) ([]string, bool, bool) {
	if path == "" {
		return nil, false, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, false
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, true, true
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 1024), int(MaxFileSize))
	lines := make([]string, 0)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if scanner.Err() != nil {
		return nil, false, false
	}
	return lines, true, false
}

func lineDiff(a, b []string) (insertions, deletions int) {
	n, m := len(a), len(b)
	if n == 0 {
		return m, 0
	}
	if m == 0 {
		return 0, n
	}
	dp := make([]int, m+1)
	for i := n - 1; i >= 0; i-- {
		prev := 0
		for j := m - 1; j >= 0; j-- {
			tmp := dp[j]
			if a[i] == b[j] {
				dp[j] = prev + 1
			} else if dp[j] < dp[j+1] {
				dp[j] = dp[j+1]
			}
			prev = tmp
		}
	}
	lcs := dp[0]
	return m - lcs, n - lcs
}

func diffLines(a, b []string) ([]DiffLine, bool) {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil, false
	}
	if n == 0 {
		return cappedDiffLines(func(add func(DiffLine)) {
			for i, line := range b {
				add(DiffLine{Type: "add", NewLine: i + 1, Content: line})
			}
		})
	}
	if m == 0 {
		return cappedDiffLines(func(add func(DiffLine)) {
			for i, line := range a {
				add(DiffLine{Type: "delete", OldLine: i + 1, Content: line})
			}
		})
	}
	if n*m > 200000 {
		return nil, true
	}
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	return cappedDiffLines(func(add func(DiffLine)) {
		i, j := 0, 0
		for i < n && j < m {
			switch {
			case a[i] == b[j]:
				add(DiffLine{Type: "context", OldLine: i + 1, NewLine: j + 1, Content: a[i]})
				i++
				j++
			case dp[i+1][j] >= dp[i][j+1]:
				add(DiffLine{Type: "delete", OldLine: i + 1, Content: a[i]})
				i++
			default:
				add(DiffLine{Type: "add", NewLine: j + 1, Content: b[j]})
				j++
			}
		}
		for i < n {
			add(DiffLine{Type: "delete", OldLine: i + 1, Content: a[i]})
			i++
		}
		for j < m {
			add(DiffLine{Type: "add", NewLine: j + 1, Content: b[j]})
			j++
		}
	})
}

func cappedDiffLines(emit func(add func(DiffLine))) ([]DiffLine, bool) {
	lines := make([]DiffLine, 0)
	truncated := false
	emit(func(line DiffLine) {
		if len(lines) >= MaxDiffLines {
			truncated = true
			return
		}
		lines = append(lines, line)
	})
	return lines, truncated
}

func sortSkipped(items []SkippedItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Path == items[j].Path {
			return items[i].Reason < items[j].Reason
		}
		return items[i].Path < items[j].Path
	})
}

func skippedItem(path, typ, reason string) SkippedItem {
	return SkippedItem{Path: path, Type: typ, Reason: reason, Message: skipMessage(reason)}
}

func skipMessage(reason string) string {
	switch reason {
	case "too-large":
		return "File is larger than the workspace journal size limit and was left untouched."
	case "symlink":
		return "Symbolic links are not restored for safety."
	case "non-regular":
		return "Special files are not supported by workspace journal."
	case "ignored":
		return "Path is ignored by workspace journal rules."
	case "binary-diff":
		return "Binary file changed; line statistics are not available."
	case "hash-failed":
		return "File could not be hashed during snapshot."
	case "backup-failed":
		return "File backup failed during snapshot."
	case "non-empty-dir":
		return "Directory was not removed because it is not empty."
	case "path-unsafe":
		return "Path failed workspace safety checks."
	default:
		return "Path was skipped."
	}
}

type ignorePattern struct {
	raw     string
	pattern string
	negate  bool
	dirOnly bool
}

type ignoreMatcher struct {
	patterns []ignorePattern
}

func newIgnoreMatcher(root string, userPatterns []string) *ignoreMatcher {
	lines := append([]string{}, defaultIgnorePatterns()...)
	if data, err := os.ReadFile(filepath.Join(root, ".gitignore")); err == nil {
		lines = append(lines, strings.Split(string(data), "\n")...)
	}
	lines = append(lines, userPatterns...)
	patterns := make([]ignorePattern, 0, len(lines))
	for _, line := range normalizePatterns(lines) {
		p := ignorePattern{raw: line}
		if strings.HasPrefix(p.raw, "!") {
			p.negate = true
			p.raw = strings.TrimPrefix(p.raw, "!")
		}
		if strings.HasSuffix(p.raw, "/") {
			p.dirOnly = true
			p.raw = strings.TrimSuffix(p.raw, "/")
		}
		p.pattern = filepath.ToSlash(strings.Trim(p.raw, "/"))
		if p.pattern == "" {
			continue
		}
		patterns = append(patterns, p)
	}
	return &ignoreMatcher{patterns: patterns}
}

func defaultIgnorePatterns() []string {
	return []string{".git/", "node_modules/", "vendor/", "dist/", "build/", ".next/", "coverage/", ".cache/", "tmp/", "temp/", ".DS_Store", "Thumbs.db"}
}

func normalizePatterns(patterns []string) []string {
	out := make([]string, 0, len(patterns))
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" || strings.HasPrefix(p, "#") {
			continue
		}
		out = append(out, filepath.ToSlash(p))
	}
	return out
}

func (m *ignoreMatcher) ignored(rel string, isDir bool) bool {
	rel = filepath.ToSlash(rel)
	ignored := false
	for _, p := range m.patterns {
		if p.dirOnly && !isDir && !strings.HasPrefix(rel, p.pattern+"/") {
			continue
		}
		if matchIgnorePattern(p.pattern, rel) {
			ignored = !p.negate
		}
	}
	return ignored
}

func matchIgnorePattern(pattern, rel string) bool {
	if pattern == rel || strings.HasPrefix(rel, pattern+"/") {
		return true
	}
	if !strings.Contains(pattern, "/") {
		for _, part := range strings.Split(rel, "/") {
			if ok, _ := filepath.Match(pattern, part); ok {
				return true
			}
			if part == pattern {
				return true
			}
		}
		return false
	}
	if ok, _ := filepath.Match(pattern, rel); ok {
		return true
	}
	return false
}

type restoreTransaction struct {
	id      string
	baseDir string
	chatID  string
	root    string
	dir     string
	undos   []undoAction
	applied []undoAction
}

type undoAction struct {
	kind string
	path string
	undo string
	mode os.FileMode
}

func newRestoreTransaction(baseDir, chatID, root string) *restoreTransaction {
	id := uuid.NewString()
	return &restoreTransaction{
		id:      id,
		baseDir: baseDir,
		chatID:  chatID,
		root:    root,
		dir:     filepath.Join(BackupDir(baseDir, chatID), "transactions", id),
	}
}

func (tx *restoreTransaction) prepare(plan *RestorePlan, snap *Snapshot) error {
	if err := os.MkdirAll(tx.dir, 0o755); err != nil {
		return err
	}
	for _, rel := range plan.ToRestore {
		dst := filepath.Join(tx.root, filepath.FromSlash(rel))
		if err := tx.backupPath(dst); err != nil {
			return err
		}
		entry := snap.Files[rel]
		src := ObjectPath(tx.baseDir, tx.chatID, entry.BackupFileName)
		if _, err := os.Stat(src); err != nil {
			return err
		}
	}
	for _, rel := range plan.ToDelete {
		if err := tx.backupPath(filepath.Join(tx.root, filepath.FromSlash(rel))); err != nil {
			return err
		}
	}
	return nil
}

func (tx *restoreTransaction) backupPath(path string) error {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		tx.undos = append(tx.undos, undoAction{kind: "remove", path: path})
		return nil
	} else if err != nil {
		return err
	}
	rel, err := filepath.Rel(tx.root, path)
	if err != nil {
		return err
	}
	backup := filepath.Join(tx.dir, "undo", rel)
	if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(backup, data, info.Mode().Perm()); err != nil {
		return err
	}
	tx.undos = append(tx.undos, undoAction{kind: "restore", path: path, undo: backup, mode: info.Mode().Perm()})
	return nil
}

func (tx *restoreTransaction) commit(plan *RestorePlan, snap *Snapshot) (*RestoreResult, error) {
	result := &RestoreResult{Skipped: append([]SkippedItem{}, plan.Skipped...), TransactionID: tx.id}
	rollbackOnErr := func(err error) (*RestoreResult, error) {
		result.RolledBack = tx.rollback()
		return result, err
	}
	for _, rel := range plan.ToRestore {
		entry := snap.Files[rel]
		dst := filepath.Join(tx.root, filepath.FromSlash(rel))
		src := ObjectPath(tx.baseDir, tx.chatID, entry.BackupFileName)
		if err := restoreObject(src, dst, os.FileMode(entry.Mode)); err != nil {
			return rollbackOnErr(err)
		}
		tx.applied = append(tx.applied, undoForPath(tx.undos, dst))
		result.Restored++
	}
	for _, rel := range plan.ToDelete {
		path := filepath.Join(tx.root, filepath.FromSlash(rel))
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return rollbackOnErr(err)
		}
		tx.applied = append(tx.applied, undoForPath(tx.undos, path))
		result.Deleted++
	}
	if err := os.RemoveAll(tx.dir); err != nil {
		slog.Warn("filehistory: failed to cleanup restore transaction", "transactionId", tx.id, "error", err)
	}
	return result, nil
}

func (tx *restoreTransaction) rollback() bool {
	ok := true
	for i := len(tx.applied) - 1; i >= 0; i-- {
		action := tx.applied[i]
		switch action.kind {
		case "restore":
			data, err := os.ReadFile(action.undo)
			if err != nil {
				ok = false
				continue
			}
			if err := os.MkdirAll(filepath.Dir(action.path), 0o755); err != nil {
				ok = false
				continue
			}
			if err := os.WriteFile(action.path, data, action.mode); err != nil {
				ok = false
			}
		case "remove":
			if err := os.Remove(action.path); err != nil && !os.IsNotExist(err) {
				ok = false
			}
		}
	}
	return ok
}

func undoForPath(actions []undoAction, path string) undoAction {
	for _, action := range actions {
		if action.path == path {
			return action
		}
	}
	return undoAction{kind: "remove", path: path}
}

func restoreObject(src, dst string, mode os.FileMode) error {
	if mode == 0 {
		mode = 0o644
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".restore.tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
