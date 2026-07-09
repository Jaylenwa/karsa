package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jaylen/karsa/internal/pathguard"
	"github.com/jaylen/karsa/internal/tools"
)

// FileDeleteTool deletes files or directories from the filesystem.
type FileDeleteTool struct {
	tools.ToolDefaults
}

func (t *FileDeleteTool) Name() string {
	return "Delete"
}

func (t *FileDeleteTool) Description(ctx context.Context) (string, error) {
	return `Deletes a file or directory from the local filesystem.

Usage:
- Use this tool for deleting files instead of shell commands like rm/rmdir.
- Set recursive to true only when deleting a directory and all of its contents is intentional.
- Deleting a non-empty directory fails unless recursive is true.`, nil
}

func (t *FileDeleteTool) Category() tools.ToolCategory {
	return tools.CategoryFile
}

func (t *FileDeleteTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}

	filePath, ok := stringInput(input, "file_path", "filePath")
	if !ok {
		return nil, fmt.Errorf("missing required parameter: file_path")
	}
	recursive := boolInput(input, "recursive")
	target := pathguard.ExpandPath(filePath, opts.WorkingDir)

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: "Deleting path", Percent: 10})
	}

	info, err := os.Stat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return tools.NewToolError(fmt.Sprintf("path not found: %s", target)), nil
		}
		return tools.NewToolError(fmt.Sprintf("error accessing path: %v", err)), nil
	}

	targetType := "file"
	if info.IsDir() {
		targetType = "directory"
	}
	itemCount, err := countDeleteItems(target)
	if err != nil {
		return tools.NewToolError(fmt.Sprintf("error counting delete target: %v", err)), nil
	}

	if info.IsDir() {
		entries, err := os.ReadDir(target)
		if err != nil {
			return tools.NewToolError(fmt.Sprintf("error reading directory: %v", err)), nil
		}
		if len(entries) > 0 && !recursive {
			return tools.NewToolError(fmt.Sprintf("directory is not empty: %s; set recursive to true to delete it and its contents", target)), nil
		}
		if recursive {
			err = os.RemoveAll(target)
		} else {
			err = os.Remove(target)
		}
	} else {
		err = os.Remove(target)
	}
	if err != nil {
		return tools.NewToolError(fmt.Sprintf("error deleting path: %v", err)), nil
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "Delete complete", Percent: 100})
	}

	result := map[string]interface{}{
		"success":       true,
		"file_path":     target,
		"target_type":   targetType,
		"recursive":     recursive,
		"deleted_items": itemCount,
		"result":        fmt.Sprintf("Deleted %s successfully", targetType),
	}
	return tools.NewToolResult(result), nil
}

func countDeleteItems(target string) (int, error) {
	info, err := os.Stat(target)
	if err != nil {
		return 0, err
	}
	if !info.IsDir() {
		return 1, nil
	}
	count := 0
	err = filepath.WalkDir(target, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}

func (t *FileDeleteTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"file_path": map[string]interface{}{
				"type":        "string",
				"description": "The path to the file or directory to delete",
			},
			"recursive": map[string]interface{}{
				"type":        "boolean",
				"description": "Delete directory contents recursively. Required for non-empty directories.",
				"default":     false,
			},
		},
		"required": []string{"file_path"},
	}
	return json.Marshal(schema)
}

func (t *FileDeleteTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return false
}

func (t *FileDeleteTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return filePermissionSpec(tools.PermissionClassBuiltinFileDelete, input, workingDir)
}
