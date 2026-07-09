package filewatch

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/fsnotify/fsnotify"
)

// PreviewChangedEvent is the frontend event name emitted when the previewed
// file changes. The string is part of the frontend contract and must not
// change.
const PreviewChangedEvent = "file-preview:changed"

type previewChangeEvent struct {
	Path   string `json:"path"`
	Op     string `json:"op"`
	Exists bool   `json:"exists"`
}

// PreviewWatcher watches the parent directory of a single previewed file and
// emits PreviewChangedEvent when that file changes.
type PreviewWatcher struct {
	emit EventEmitter

	mu       sync.Mutex
	watcher  *fsnotify.Watcher
	done     chan struct{}
	filePath string
	dirPath  string
}

// NewPreviewWatcher creates a PreviewWatcher that publishes changes via emit.
func NewPreviewWatcher(emit EventEmitter) *PreviewWatcher {
	return &PreviewWatcher{emit: emit}
}

// Start begins watching the parent directory of filePath, replacing any
// previously watched file.
func (w *PreviewWatcher) Start(filePath string) error {
	if filePath == "" {
		return fmt.Errorf("file path is required")
	}

	absFilePath, err := filepath.Abs(filePath)
	if err != nil {
		return err
	}
	dirPath := filepath.Dir(absFilePath)
	info, err := os.Stat(dirPath)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("file preview parent is not a directory")
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if w.watcher != nil && w.filePath == absFilePath && w.dirPath == dirPath {
		return nil
	}

	w.closeLocked()

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	if err := watcher.Add(dirPath); err != nil {
		_ = watcher.Close()
		return err
	}

	w.watcher = watcher
	w.done = make(chan struct{})
	w.filePath = absFilePath
	w.dirPath = dirPath

	go w.loop(watcher, w.done)
	return nil
}

// Close stops the watcher and releases its resources.
func (w *PreviewWatcher) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closeLocked()
}

func (w *PreviewWatcher) closeLocked() {
	if w.done != nil {
		close(w.done)
		w.done = nil
	}
	if w.watcher != nil {
		if err := w.watcher.Close(); err != nil {
			slog.Debug("failed to close file preview watcher", "err", err)
		}
		w.watcher = nil
	}
	w.filePath = ""
	w.dirPath = ""
}

func (w *PreviewWatcher) loop(watcher *fsnotify.Watcher, done <-chan struct{}) {
	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			w.handleEvent(event)
		case err, ok := <-watcher.Errors:
			if ok && err != nil {
				slog.Debug("file preview watcher error", "err", err)
			}
		case <-done:
			return
		}
	}
}

func (w *PreviewWatcher) handleEvent(event fsnotify.Event) {
	if event.Name == "" {
		return
	}

	eventPath, err := filepath.Abs(event.Name)
	if err != nil {
		return
	}

	w.mu.Lock()
	filePath := w.filePath
	w.mu.Unlock()

	if filePath == "" || eventPath != filePath || w.emit == nil {
		return
	}

	_, statErr := os.Stat(filePath)
	w.emit(PreviewChangedEvent, previewChangeEvent{
		Path:   filePath,
		Op:     event.Op.String(),
		Exists: statErr == nil,
	})
}
