// Package filewatch provides fsnotify-backed watchers for the file-browser and
// file-preview features. The watchers are decoupled from the Wails app: change
// notifications are delivered through an injected emit callback rather than a
// back-reference to the application.
package filewatch

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
)

// EventEmitter delivers a watcher event (and its payload) to the frontend.
type EventEmitter func(event string, payload interface{})

// TreeChangedEvent is the frontend event name emitted when a watched file-tree
// directory changes. The string is part of the frontend contract and must not
// change.
const TreeChangedEvent = "file-tree:changed"

type treeChangeEvent struct {
	RootType    string `json:"rootType"`
	RootID      string `json:"rootId"`
	RelativeDir string `json:"relativeDir"`
	Path        string `json:"path"`
	Op          string `json:"op"`
}

// TreeWatcher watches a single file-browser root and emits TreeChangedEvent as
// its directory tree changes.
type TreeWatcher struct {
	emit EventEmitter

	mu       sync.Mutex
	watcher  *fsnotify.Watcher
	done     chan struct{}
	watched  map[string]struct{}
	rootType string
	rootID   string
	rootPath string
}

// NewTreeWatcher creates a TreeWatcher that publishes changes via emit.
func NewTreeWatcher(emit EventEmitter) *TreeWatcher {
	return &TreeWatcher{emit: emit}
}

// Start begins watching rootPath for the given root identity, replacing any
// previously watched root.
func (w *TreeWatcher) Start(rootType, rootID, rootPath string) error {
	absRoot, err := filepath.Abs(rootPath)
	if err != nil {
		return err
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("file tree root is not a directory")
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if w.watcher != nil && w.rootType == rootType && w.rootID == rootID && w.rootPath == absRoot {
		return w.addDirLocked(absRoot)
	}

	w.closeLocked()

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}

	w.watcher = watcher
	w.done = make(chan struct{})
	w.watched = make(map[string]struct{})
	w.rootType = rootType
	w.rootID = rootID
	w.rootPath = absRoot

	if err := w.addDirLocked(absRoot); err != nil {
		w.closeLocked()
		return err
	}

	go w.loop(watcher, w.done)
	return nil
}

// EnsureDir adds an additional directory (relative to the active root) to the
// watch set, if the root identity matches.
func (w *TreeWatcher) EnsureDir(rootType, rootID, relativePath string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.watcher == nil || w.rootType != rootType || w.rootID != rootID {
		return
	}

	dirPath, err := ResolveChildPath(w.rootPath, relativePath)
	if err != nil {
		return
	}
	info, err := os.Stat(dirPath)
	if err != nil || !info.IsDir() {
		return
	}
	if err := w.addDirLocked(dirPath); err != nil {
		slog.Debug("failed to watch file tree directory", "path", dirPath, "err", err)
	}
}

// Close stops the watcher and releases its resources.
func (w *TreeWatcher) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closeLocked()
}

func (w *TreeWatcher) closeLocked() {
	if w.done != nil {
		close(w.done)
		w.done = nil
	}
	if w.watcher != nil {
		if err := w.watcher.Close(); err != nil {
			slog.Debug("failed to close file tree watcher", "err", err)
		}
		w.watcher = nil
	}
	w.watched = nil
	w.rootType = ""
	w.rootID = ""
	w.rootPath = ""
}

func (w *TreeWatcher) addDirLocked(dirPath string) error {
	if w.watcher == nil {
		return nil
	}
	absDir, err := filepath.Abs(dirPath)
	if err != nil {
		return err
	}
	if _, ok := w.watched[absDir]; ok {
		return nil
	}
	if err := w.watcher.Add(absDir); err != nil {
		return err
	}
	w.watched[absDir] = struct{}{}
	return nil
}

func (w *TreeWatcher) loop(watcher *fsnotify.Watcher, done <-chan struct{}) {
	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			w.handleEvent(event)
		case err, ok := <-watcher.Errors:
			if ok && err != nil {
				slog.Debug("file tree watcher error", "err", err)
			}
		case <-done:
			return
		}
	}
}

func (w *TreeWatcher) handleEvent(event fsnotify.Event) {
	if event.Name == "" {
		return
	}

	if event.Op&fsnotify.Create == fsnotify.Create {
		if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
			w.mu.Lock()
			if w.watcher != nil {
				if err := w.addDirLocked(event.Name); err != nil {
					slog.Debug("failed to watch new file tree directory", "path", event.Name, "err", err)
				}
			}
			w.mu.Unlock()
		}
	}

	w.mu.Lock()
	rootType := w.rootType
	rootID := w.rootID
	rootPath := w.rootPath
	w.mu.Unlock()

	if rootType == "" || rootID == "" || rootPath == "" || w.emit == nil {
		return
	}

	relativeDir := relativeParentDir(rootPath, event.Name)
	w.emit(TreeChangedEvent, treeChangeEvent{
		RootType:    rootType,
		RootID:      rootID,
		RelativeDir: relativeDir,
		Path:        event.Name,
		Op:          event.Op.String(),
	})
}

func relativeParentDir(rootPath, changedPath string) string {
	parent := filepath.Dir(changedPath)
	rel, err := filepath.Rel(rootPath, parent)
	if err != nil || rel == "." {
		return ""
	}
	rel = filepath.Clean(rel)
	if rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}

// ResolveChildPath resolves relativePath against root, rejecting any path that
// escapes root. It is shared by file listing and the tree watcher so both apply
// the same containment rules.
func ResolveChildPath(root string, relativePath string) (string, error) {
	if root == "" {
		return "", fmt.Errorf("root path is empty")
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}

	rel := filepath.Clean(strings.TrimSpace(relativePath))
	if rel == "." || rel == string(filepath.Separator) {
		return absRoot, nil
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("absolute paths are not allowed")
	}

	absTarget, err := filepath.Abs(filepath.Join(absRoot, rel))
	if err != nil {
		return "", err
	}

	backRel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return "", err
	}
	if backRel == ".." || strings.HasPrefix(backRel, ".."+string(filepath.Separator)) || filepath.IsAbs(backRel) {
		return "", fmt.Errorf("path escapes root")
	}

	return absTarget, nil
}
