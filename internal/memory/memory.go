// Package memory implements Karsa's long-term, file-based memory system.
//
// Memory persists across sessions so that future conversations have context
// about who the user is, how they prefer to work, and the project's background.
// It stores individual markdown memory files (each with frontmatter) plus a
// MEMORY.md index that is injected into the system prompt at the start of every
// session.
//
// Memories are scoped by working directory:
//   - Project sessions get an isolated store at
//     <dataDir>/projects/<encoded-path>/memory/
//   - Chat (sandbox) sessions share a single global store at
//     <dataDir>/memory/
package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/jaylen/karsa/internal/projectpaths"
)

// Type enumerates the supported kinds of memory.
type Type string

const (
	// TypeUser captures the user's role, goals, preferences, and knowledge.
	TypeUser Type = "user"
	// TypeFeedback captures guidance about how to approach work.
	TypeFeedback Type = "feedback"
	// TypeProject captures ongoing work, goals, and context for the project.
	TypeProject Type = "project"
	// TypeReference points to where information lives in external systems.
	TypeReference Type = "reference"
)

// ValidTypes lists every recognized memory type.
var ValidTypes = []Type{TypeUser, TypeFeedback, TypeProject, TypeReference}

// IsValidType reports whether t is a recognized memory type.
func IsValidType(t string) bool {
	for _, v := range ValidTypes {
		if string(v) == t {
			return true
		}
	}
	return false
}

const (
	// IndexFile is the name of the always-loaded memory index.
	IndexFile = "MEMORY.md"
	// MaxContextChars caps how much of the index is injected into the prompt.
	MaxContextChars = 12000
)

// Memory is a single stored memory backed by one markdown file.
type Memory struct {
	// Filename is the base name of the file on disk, e.g. "user_role.md".
	Filename string
	// Name is a short human-readable title.
	Name string
	// Description is a one-line hook used for relevance matching in the index.
	Description string
	// Type is one of the recognized memory types.
	Type Type
	// Body is the memory content (everything after the frontmatter).
	Body string
}

var filenameSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

// EncodeKey turns an absolute path into a flat directory key. It delegates to
// projectpaths so the memory and sessions stores agree on the per-project
// directory name.
func EncodeKey(path string) string {
	return projectpaths.EncodeKey(path)
}

// GlobalDir returns the shared memory directory used by chat sandbox sessions.
func GlobalDir(dataDir string) string {
	return filepath.Join(dataDir, "memory")
}

// ResolveDir picks the right memory directory for a working directory.
//
// Working directories that live inside the Karsa data directory (chat
// sandboxes) resolve to the global store; everything else is treated as a
// project path and gets an isolated store.
func ResolveDir(dataDir, workingDir string) string {
	if isGlobalWorkingDir(dataDir, workingDir) {
		return GlobalDir(dataDir)
	}
	return filepath.Join(dataDir, "projects", EncodeKey(filepath.Clean(workingDir)), "memory")
}

// isGlobalWorkingDir reports whether a working directory should resolve to the
// shared global store rather than an isolated project store.
func isGlobalWorkingDir(dataDir, workingDir string) bool {
	if strings.TrimSpace(workingDir) == "" {
		return true
	}
	cleanWorking := filepath.Clean(workingDir)
	cleanData := filepath.Clean(dataDir)
	return cleanWorking == cleanData || strings.HasPrefix(cleanWorking, cleanData+string(filepath.Separator))
}

// Scope identifies one of the two layers a memory can live in.
type Scope string

const (
	// ScopeGlobal is the shared, cross-project personal store. It holds the
	// user's own profile and working preferences so they follow the user
	// everywhere.
	ScopeGlobal Scope = "global"
	// ScopeProject is an isolated per-project store. It holds project-specific
	// context that must not leak between unrelated projects.
	ScopeProject Scope = "project"
)

// IsValidScope reports whether s is a recognized scope.
func IsValidScope(s string) bool {
	return Scope(s) == ScopeGlobal || Scope(s) == ScopeProject
}

// DefaultScopeForType maps a memory type to the layer it belongs in by default.
// Personal types (user, feedback) follow the user globally; project context
// (project, reference) is isolated per project.
func DefaultScopeForType(t Type) Scope {
	switch t {
	case TypeUser, TypeFeedback:
		return ScopeGlobal
	default:
		return ScopeProject
	}
}

// Store bundles the memory layers visible to one session: always the global
// store, plus an isolated project store when the session is rooted in a project
// directory. Chat (sandbox) sessions have no project layer and route everything
// to the global store.
type Store struct {
	dataDir    string
	globalDir  string
	projectDir string // empty for chat/global-only sessions
}

// NewStore builds the layered store for a working directory. When workingDir is
// a real project path (outside the data dir), the project layer is enabled;
// otherwise the store is global-only.
func NewStore(dataDir, workingDir string) *Store {
	s := &Store{
		dataDir:   dataDir,
		globalDir: GlobalDir(dataDir),
	}
	if !isGlobalWorkingDir(dataDir, workingDir) {
		s.projectDir = filepath.Join(dataDir, "projects", EncodeKey(filepath.Clean(workingDir)), "memory")
	}
	return s
}

// HasProject reports whether this store has a project layer in addition to the
// global one.
func (s *Store) HasProject() bool {
	return s.projectDir != ""
}

// GlobalDir returns the global layer's directory.
func (s *Store) GlobalDir() string {
	return s.globalDir
}

// ProjectDir returns the project layer's directory, or "" when global-only.
func (s *Store) ProjectDir() string {
	return s.projectDir
}

// DirForScope returns the on-disk directory for a scope. Requesting the project
// scope on a global-only store falls back to the global directory so writes are
// never lost.
func (s *Store) DirForScope(scope Scope) string {
	if scope == ScopeProject && s.projectDir != "" {
		return s.projectDir
	}
	return s.globalDir
}

// ResolveScope normalizes a possibly-empty or invalid scope hint against the
// memory type, returning the layer a write should land in. An explicit, valid
// scope wins; otherwise the type's default applies. The project scope collapses
// to global when no project layer exists.
func (s *Store) ResolveScope(scopeHint string, t Type) Scope {
	scope := DefaultScopeForType(t)
	if IsValidScope(scopeHint) {
		scope = Scope(scopeHint)
	}
	if scope == ScopeProject && s.projectDir == "" {
		return ScopeGlobal
	}
	return scope
}

// sanitizeFilename normalizes a requested filename into a safe "*.md" base name.
func sanitizeFilename(name string) (string, error) {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == "/" {
		return "", fmt.Errorf("invalid memory filename %q", name)
	}
	if !strings.HasSuffix(strings.ToLower(base), ".md") {
		base += ".md"
	}
	if strings.EqualFold(base, IndexFile) {
		return "", fmt.Errorf("%s is reserved for the memory index", IndexFile)
	}
	base = filenameSanitizer.ReplaceAllString(base, "_")
	if base == ".md" {
		return "", fmt.Errorf("invalid memory filename %q", name)
	}
	return base, nil
}

// Write persists a memory file and regenerates the MEMORY.md index. The
// frontmatter (name, description, type) is derived from the Memory fields.
func Write(dir string, m Memory) (string, error) {
	filename, err := sanitizeFilename(m.Filename)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(m.Name) == "" {
		return "", fmt.Errorf("memory name is required")
	}
	if !IsValidType(string(m.Type)) {
		return "", fmt.Errorf("invalid memory type %q (must be one of user, feedback, project, reference)", m.Type)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create memory dir: %w", err)
	}
	m.Filename = filename
	content := serialize(m)
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("write memory file: %w", err)
	}
	if err := RebuildIndex(dir); err != nil {
		return "", err
	}
	return filename, nil
}

// ScopedMemory is a memory annotated with the layer it was found in.
type ScopedMemory struct {
	Memory
	Scope Scope
}

// Write persists a memory into the layer chosen for its type and the optional
// scope hint, returning the filename and the scope it landed in.
func (s *Store) Write(scopeHint string, m Memory) (string, Scope, error) {
	scope := s.ResolveScope(scopeHint, m.Type)
	filename, err := Write(s.DirForScope(scope), m)
	if err != nil {
		return "", "", err
	}
	return filename, scope, nil
}

// Read finds a memory by filename, searching the project layer first (when
// present) and then the global layer.
func (s *Store) Read(filename string) (*ScopedMemory, error) {
	for _, scope := range s.searchScopes() {
		m, err := Read(s.DirForScope(scope), filename)
		if err == nil {
			return &ScopedMemory{Memory: *m, Scope: scope}, nil
		}
	}
	return nil, fmt.Errorf("memory %q not found", filename)
}

// Delete removes a memory by filename from whichever layer holds it.
func (s *Store) Delete(filename string) (Scope, error) {
	for _, scope := range s.searchScopes() {
		if err := Delete(s.DirForScope(scope), filename); err == nil {
			return scope, nil
		}
	}
	return "", fmt.Errorf("memory %q not found", filename)
}

// List returns every memory across both layers, annotated with its scope.
func (s *Store) List() ([]ScopedMemory, error) {
	var out []ScopedMemory
	for _, scope := range s.searchScopes() {
		mems, err := List(s.DirForScope(scope))
		if err != nil {
			return nil, err
		}
		for _, m := range mems {
			out = append(out, ScopedMemory{Memory: m, Scope: scope})
		}
	}
	return out, nil
}

// searchScopes returns the layers to search, project first so project-specific
// memories shadow same-named global ones.
func (s *Store) searchScopes() []Scope {
	if s.projectDir != "" {
		return []Scope{ScopeProject, ScopeGlobal}
	}
	return []Scope{ScopeGlobal}
}

// Read loads a single memory file.
func Read(dir, filename string) (*Memory, error) {
	base, err := sanitizeFilename(filename)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, base))
	if err != nil {
		return nil, err
	}
	m := parse(string(data))
	m.Filename = base
	return &m, nil
}

// Delete removes a memory file and regenerates the index.
func Delete(dir, filename string) error {
	base, err := sanitizeFilename(filename)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, base)
	if err := os.Remove(path); err != nil {
		return err
	}
	return RebuildIndex(dir)
}

// List returns all memory files in dir (excluding the index), sorted by name.
func List(dir string) ([]Memory, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var mems []Memory
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.EqualFold(name, IndexFile) || !strings.HasSuffix(strings.ToLower(name), ".md") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		m := parse(string(data))
		m.Filename = name
		mems = append(mems, m)
	}
	sort.Slice(mems, func(i, j int) bool { return mems[i].Filename < mems[j].Filename })
	return mems, nil
}

// ReadIndex returns the raw contents of MEMORY.md, or an empty string when no
// memories have been recorded yet.
func ReadIndex(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, IndexFile))
	if err != nil {
		return ""
	}
	return string(data)
}

// RebuildIndex regenerates MEMORY.md from the frontmatter of every memory file.
// The index is a deterministic, one-line-per-memory pointer list.
func RebuildIndex(dir string) error {
	mems, err := List(dir)
	if err != nil {
		return err
	}
	if len(mems) == 0 {
		// Nothing left to index; remove a stale index if present.
		_ = os.Remove(filepath.Join(dir, IndexFile))
		return nil
	}
	var sb strings.Builder
	sb.WriteString("# Memory Index\n\n")
	for _, m := range mems {
		title := m.Name
		if title == "" {
			title = m.Filename
		}
		hook := strings.TrimSpace(m.Description)
		if hook != "" {
			sb.WriteString(fmt.Sprintf("- [%s](%s) — %s\n", title, m.Filename, hook))
		} else {
			sb.WriteString(fmt.Sprintf("- [%s](%s)\n", title, m.Filename))
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, IndexFile), []byte(sb.String()), 0o644)
}

// serialize renders a Memory into markdown with frontmatter.
func serialize(m Memory) string {
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString(fmt.Sprintf("name: %s\n", oneLine(m.Name)))
	sb.WriteString(fmt.Sprintf("description: %s\n", oneLine(m.Description)))
	sb.WriteString(fmt.Sprintf("type: %s\n", m.Type))
	sb.WriteString("---\n\n")
	sb.WriteString(strings.TrimRight(m.Body, "\n"))
	sb.WriteString("\n")
	return sb.String()
}

var frontmatterDelim = regexp.MustCompile(`(?s)^---\s*\n(.*?)\n---\s*\n?`)
var frontmatterLine = regexp.MustCompile(`^([a-zA-Z][a-zA-Z_-]*):\s*(.*)$`)

// parse extracts frontmatter and body from a memory file's contents.
func parse(content string) Memory {
	var m Memory
	matches := frontmatterDelim.FindStringSubmatch(content)
	if len(matches) < 2 {
		m.Body = content
		return m
	}
	for _, line := range strings.Split(matches[1], "\n") {
		line = strings.TrimRight(line, "\r")
		kv := frontmatterLine.FindStringSubmatch(line)
		if kv == nil {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(kv[1]))
		val := strings.TrimSpace(kv[2])
		switch key {
		case "name":
			m.Name = val
		case "description":
			m.Description = val
		case "type":
			m.Type = Type(val)
		}
	}
	m.Body = strings.TrimLeft(content[len(matches[0]):], "\n")
	return m
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
