package app

import (
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// ReadLocalFile reads a local file and returns its content.
// This is used by the frontend to render plan files and other file previews.
func (a *App) ReadLocalFile(filePath string) map[string]interface{} {
	if filePath == "" {
		return map[string]interface{}{"success": false, "error": "file path is required"}
	}

	content, err := os.ReadFile(filePath)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}

	return map[string]interface{}{
		"success": true,
		"content": string(content),
	}
}

func localFileAttachmentMimeType(filePath string, content []byte) string {
	if mimeType := mime.TypeByExtension(filepath.Ext(filePath)); mimeType != "" {
		return mimeType
	}
	if len(content) > 0 {
		sample := content
		if len(sample) > 512 {
			sample = sample[:512]
		}
		return http.DetectContentType(sample)
	}
	return "application/octet-stream"
}

// ReadLocalFileAttachment reads a local file and returns attachment-ready data.
func (a *App) ReadLocalFileAttachment(filePath string) map[string]interface{} {
	if filePath == "" {
		return map[string]interface{}{"success": false, "error": "file path is required"}
	}
	info, err := os.Stat(filePath)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	if info.IsDir() {
		return map[string]interface{}{"success": false, "error": "directories cannot be added to chat"}
	}
	content, err := os.ReadFile(filePath)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{
		"success":    true,
		"name":       filepath.Base(filePath),
		"mimeType":   localFileAttachmentMimeType(filePath, content),
		"size":       info.Size(),
		"dataBase64": base64.StdEncoding.EncodeToString(content),
	}
}

// RevealLocalFile reveals a file in the platform file manager (Finder on macOS,
// Explorer on Windows, the default file manager on Linux).
func (a *App) RevealLocalFile(filePath string) map[string]interface{} {
	if filePath == "" {
		return map[string]interface{}{"success": false, "error": "file path is required"}
	}
	if _, err := os.Stat(filePath); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	if err := revealInFileManager(filePath); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

// RenameLocalFile renames a file within its current directory.
func (a *App) RenameLocalFile(filePath string, newName string) map[string]interface{} {
	if filePath == "" {
		return map[string]interface{}{"success": false, "error": "file path is required"}
	}
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return map[string]interface{}{"success": false, "error": "new name is required"}
	}
	if filepath.Base(newName) != newName || strings.ContainsAny(newName, `/\`) {
		return map[string]interface{}{"success": false, "error": "new name must not contain path separators"}
	}
	if _, err := os.Stat(filePath); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	target := filepath.Join(filepath.Dir(filePath), newName)
	if _, err := os.Stat(target); err == nil {
		return map[string]interface{}{"success": false, "error": "target already exists"}
	} else if !os.IsNotExist(err) {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	if err := os.Rename(filePath, target); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true, "path": target}
}

// TrashLocalFile moves a file to the OS trash/recycle bin.
func (a *App) TrashLocalFile(filePath string) map[string]interface{} {
	if filePath == "" {
		return map[string]interface{}{"success": false, "error": "file path is required"}
	}
	if _, err := os.Stat(filePath); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	if err := moveToTrash(filePath); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

// CreateLocalFile creates a new empty file at the specified path.
func (a *App) CreateLocalFile(filePath string) map[string]interface{} {
	if filePath == "" {
		return map[string]interface{}{"success": false, "error": "file path is required"}
	}
	// Validate that parent directory exists
	dir := filepath.Dir(filePath)
	if _, err := os.Stat(dir); err != nil {
		return map[string]interface{}{"success": false, "error": fmt.Sprintf("parent directory does not exist: %s", err.Error())}
	}
	if _, err := os.Stat(filePath); err == nil {
		return map[string]interface{}{"success": false, "error": "file already exists"}
	} else if !os.IsNotExist(err) {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	file, err := os.Create(filePath)
	if err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	file.Close()
	return map[string]interface{}{"success": true}
}

// CreateLocalDirectory creates a new directory at the specified path.
func (a *App) CreateLocalDirectory(dirPath string) map[string]interface{} {
	if dirPath == "" {
		return map[string]interface{}{"success": false, "error": "directory path is required"}
	}
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}
