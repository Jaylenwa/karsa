package filestate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const ContextKey = "file_state"

var (
	ErrNoObservation    = errors.New("file has not been read in this conversation")
	ErrStaleObservation = errors.New("file has changed since it was read")
	ErrPartialRead      = errors.New("file was only partially read")
)

type Observation struct {
	Path         string
	Size         int64
	ModTime      time.Time
	Hash         string
	Ranges       []LineRange
	FullyRead    bool
	LastObserved time.Time
}

type LineRange struct {
	Start int
	End   int
}

type VerificationState struct {
	PendingPaths []string
	LastCommand  string
	LastSuccess  time.Time
}

type State struct {
	mu           sync.RWMutex
	observations map[string]Observation
	pending      map[string]struct{}
	lastCommand  string
	lastSuccess  time.Time
}

func New() *State {
	return &State{
		observations: make(map[string]Observation),
		pending:      make(map[string]struct{}),
	}
}

func FromContext(ctx map[string]interface{}) (*State, bool) {
	if ctx == nil {
		return nil, false
	}
	state, ok := ctx[ContextKey].(*State)
	return state, ok && state != nil
}

func CanonicalPath(path string) string {
	if path == "" {
		return ""
	}
	clean := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = resolved
	}
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	return filepath.Clean(clean)
}

func FileHash(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func Snapshot(path string) (size int64, modTime time.Time, hash string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, time.Time{}, "", err
	}
	if info.IsDir() {
		return 0, time.Time{}, "", fmt.Errorf("path is a directory, not a file: %s", path)
	}
	hash, err = FileHash(path)
	if err != nil {
		return 0, time.Time{}, "", err
	}
	return info.Size(), info.ModTime(), hash, nil
}

func (s *State) RecordRead(path string, size int64, modTime time.Time, hash string, startLine, endLine int, fullyRead bool) {
	if s == nil || path == "" {
		return
	}
	key := CanonicalPath(path)
	s.mu.Lock()
	defer s.mu.Unlock()

	obs := s.observations[key]
	if obs.Path == "" || obs.Size != size || !obs.ModTime.Equal(modTime) || obs.Hash != hash {
		obs = Observation{
			Path:    key,
			Size:    size,
			ModTime: modTime,
			Hash:    hash,
		}
	}
	if startLine > 0 && endLine >= startLine {
		obs.Ranges = mergeRanges(append(obs.Ranges, LineRange{Start: startLine, End: endLine}))
	}
	obs.FullyRead = obs.FullyRead || fullyRead
	obs.LastObserved = time.Now()
	s.observations[key] = obs
}

func (s *State) RecordWrite(path string, markPending bool) (string, error) {
	if s == nil || path == "" {
		if path == "" {
			return "", nil
		}
		return FileHash(path)
	}
	key := CanonicalPath(path)
	size, modTime, hash, err := Snapshot(key)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observations[key] = Observation{
		Path:         key,
		Size:         size,
		ModTime:      modTime,
		Hash:         hash,
		Ranges:       []LineRange{{Start: 1, End: max(1, lineCountAfterWrite(key))}},
		FullyRead:    true,
		LastObserved: time.Now(),
	}
	if markPending && ShouldRequireVerification(key) {
		s.pending[key] = struct{}{}
	}
	return hash, nil
}

func (s *State) RequireObserved(path string, requireFull bool) error {
	if s == nil || path == "" {
		return nil
	}
	key := CanonicalPath(path)
	obs, err := s.currentObservation(key)
	if err != nil {
		return err
	}
	if requireFull && !obs.FullyRead {
		return fmt.Errorf("%w: use Read without a restrictive line window before overwriting %s", ErrPartialRead, key)
	}
	return nil
}

func (s *State) RequireObservedText(path string, content string, oldString string, requireAll bool) error {
	if s == nil || path == "" || oldString == "" {
		return nil
	}
	key := CanonicalPath(path)
	obs, err := s.currentObservation(key)
	if err != nil {
		return err
	}
	if obs.FullyRead {
		return nil
	}

	spans := textLineSpans(content, oldString)
	if len(spans) == 0 {
		return fmt.Errorf("%w: read the relevant lines or full file before editing %s", ErrPartialRead, key)
	}
	covered := 0
	for _, span := range spans {
		if rangesCover(obs.Ranges, span) {
			covered++
		}
	}
	if requireAll {
		if covered == len(spans) {
			return nil
		}
		return fmt.Errorf("%w: replace_all requires all matching lines to be read first for %s", ErrPartialRead, key)
	}
	if covered > 0 {
		return nil
	}
	return fmt.Errorf("%w: read the relevant lines or full file before editing %s", ErrPartialRead, key)
}

func (s *State) currentObservation(key string) (Observation, error) {
	size, modTime, hash, err := Snapshot(key)
	if err != nil {
		return Observation{}, err
	}

	s.mu.RLock()
	obs, ok := s.observations[key]
	s.mu.RUnlock()
	if !ok {
		return Observation{}, fmt.Errorf("%w: use Read on %s before editing or overwriting it", ErrNoObservation, key)
	}
	if obs.Size != size || !obs.ModTime.Equal(modTime) || obs.Hash != hash {
		return Observation{}, fmt.Errorf("%w: use Read again before editing or overwriting %s", ErrStaleObservation, key)
	}
	return obs, nil
}

func (s *State) RecordVerificationCommand(command string, success bool) {
	if s == nil || !success {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastCommand = strings.TrimSpace(command)
	s.lastSuccess = time.Now()
	s.pending = make(map[string]struct{})
}

func (s *State) Verification() VerificationState {
	if s == nil {
		return VerificationState{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	paths := make([]string, 0, len(s.pending))
	for path := range s.pending {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return VerificationState{
		PendingPaths: paths,
		LastCommand:  s.lastCommand,
		LastSuccess:  s.lastSuccess,
	}
}

func ShouldRequireVerification(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		base := strings.ToLower(filepath.Base(path))
		switch base {
		case "makefile", "dockerfile", "rakefile", "gemfile", "procfile":
			return true
		}
		return false
	}
	switch ext {
	case ".go", ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".py", ".rb", ".rs", ".java", ".kt", ".kts", ".swift", ".c", ".h", ".cc", ".cpp", ".hpp", ".cs", ".php", ".scala", ".sh", ".bash", ".zsh", ".fish", ".sql", ".html", ".css", ".scss", ".sass", ".less", ".vue", ".svelte", ".json", ".yaml", ".yml", ".toml", ".xml", ".gradle", ".mod", ".sum", ".lock":
		return true
	default:
		return false
	}
}

func mergeRanges(ranges []LineRange) []LineRange {
	filtered := ranges[:0]
	for _, r := range ranges {
		if r.Start <= 0 || r.End < r.Start {
			continue
		}
		filtered = append(filtered, r)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Start == filtered[j].Start {
			return filtered[i].End < filtered[j].End
		}
		return filtered[i].Start < filtered[j].Start
	})
	merged := make([]LineRange, 0, len(filtered))
	for _, r := range filtered {
		if len(merged) == 0 || r.Start > merged[len(merged)-1].End+1 {
			merged = append(merged, r)
			continue
		}
		if r.End > merged[len(merged)-1].End {
			merged[len(merged)-1].End = r.End
		}
	}
	return merged
}

func textLineSpans(content string, needle string) []LineRange {
	if needle == "" {
		return nil
	}
	var spans []LineRange
	start := 0
	for {
		idx := strings.Index(content[start:], needle)
		if idx < 0 {
			break
		}
		byteStart := start + idx
		startLine := strings.Count(content[:byteStart], "\n") + 1
		lineCount := strings.Count(needle, "\n")
		endLine := startLine + lineCount
		if strings.HasSuffix(needle, "\n") && endLine > startLine {
			endLine--
		}
		spans = append(spans, LineRange{Start: startLine, End: endLine})
		start = byteStart + len(needle)
	}
	return spans
}

func rangesCover(ranges []LineRange, span LineRange) bool {
	for _, r := range ranges {
		if r.Start <= span.Start && r.End >= span.End {
			return true
		}
	}
	return false
}

func lineCountAfterWrite(path string) int {
	file, err := os.Open(path)
	if err != nil {
		return 1
	}
	defer file.Close()
	buf := make([]byte, 32*1024)
	lines := 0
	any := false
	for {
		n, err := file.Read(buf)
		if n > 0 {
			any = true
			lines += strings.Count(string(buf[:n]), "\n")
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return 1
		}
	}
	if !any {
		return 1
	}
	return lines + 1
}
