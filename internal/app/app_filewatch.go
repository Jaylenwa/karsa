package app

import (
	"fmt"

	"github.com/jaylen/karsa/internal/filewatch"
	"github.com/jaylen/karsa/internal/types"
)

func (a *App) resolveFileTreeRoot(rootType, rootID string) (string, error) {
	appState, err := a.store.GetState()
	if err != nil {
		return "", err
	}

	switch rootType {
	case "project":
		project, ok := appState.Projects[rootID]
		if !ok || project == nil {
			return "", fmt.Errorf("project not found")
		}
		return project.Path, nil
	case "session":
		chat, ok := appState.Chats[rootID]
		if !ok || chat == nil {
			return "", fmt.Errorf("chat not found")
		}
		root := chat.SandboxPath
		if chat.SessionType == string(types.SessionTypeProject) {
			root = chat.ProjectPath
		}
		if root == "" {
			return "", fmt.Errorf("session root not found")
		}
		return root, nil
	default:
		return "", fmt.Errorf("unknown file tree root type")
	}
}

func (a *App) ensureFileTreeWatchDir(rootType, rootID, relativePath string) {
	if a.fileWatcher != nil {
		a.fileWatcher.EnsureDir(rootType, rootID, relativePath)
	}
}

// StartFileTreeWatch starts watching the currently visible file manager root.
func (a *App) StartFileTreeWatch(rootType string, rootID string) map[string]interface{} {
	rootPath, err := a.resolveFileTreeRoot(rootType, rootID)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	if a.fileWatcher == nil {
		a.fileWatcher = filewatch.NewTreeWatcher(a.emitEvent)
	}
	if err := a.fileWatcher.Start(rootType, rootID, rootPath); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

// StopFileTreeWatch stops the active file manager watcher.
func (a *App) StopFileTreeWatch() map[string]interface{} {
	if a.fileWatcher != nil {
		a.fileWatcher.Close()
	}
	return map[string]interface{}{"success": true}
}

// StartFilePreviewWatch starts watching the parent directory of the previewed file.
func (a *App) StartFilePreviewWatch(filePath string) map[string]interface{} {
	if a.previewWatcher == nil {
		a.previewWatcher = filewatch.NewPreviewWatcher(a.emitEvent)
	}
	if err := a.previewWatcher.Start(filePath); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

// StopFilePreviewWatch stops the active file preview watcher.
func (a *App) StopFilePreviewWatch() map[string]interface{} {
	if a.previewWatcher != nil {
		a.previewWatcher.Close()
	}
	return map[string]interface{}{"success": true}
}
