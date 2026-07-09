package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jaylen/karsa/internal/pathguard"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/tools/filestate"
)

// FileWriteTool writes files to the filesystem.
type FileWriteTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *FileWriteTool) Name() string {
	return "Write"
}

// Description returns a description of the tool.
func (t *FileWriteTool) Description(ctx context.Context) (string, error) {
	return `Writes a file to the local filesystem.

Usage:
- This tool will overwrite the existing file if there is one at the provided path
- If this is an existing file, you MUST use the Read tool first to read the full file contents. This tool will fail if you did not read the file first or if the file changed after it was read.
- Prefer the Edit tool for modifying existing files — it only sends the diff. Only use this tool to create new files or for complete rewrites.
- NEVER create documentation files (*.md) or README files unless explicitly requested by the User.
- Only use emojis if the user explicitly requests it. Avoid writing emojis to files unless asked.`, nil
}

// Category returns the tool category.
func (t *FileWriteTool) Category() tools.ToolCategory {
	return tools.CategoryFile
}

// Call writes the file.
func (t *FileWriteTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}

	filePath, ok := input["file_path"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: file_path")
	}
	filePathStr, ok := filePath.(string)
	if !ok {
		return nil, fmt.Errorf("parameter 'file_path' must be a string")
	}

	content, ok := input["content"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: content")
	}
	contentStr, ok := content.(string)
	if !ok {
		return nil, fmt.Errorf("parameter 'content' must be a string")
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: "Writing file", Percent: 10})
	}

	filePathStr = pathguard.ExpandPath(filePathStr, opts.WorkingDir)

	// Ensure parent directory exists
	dir := filepath.Dir(filePathStr)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return tools.NewToolError(fmt.Sprintf("Error creating directory: %v", err)), nil
	}

	// Check if file exists
	exists := false
	if _, err := os.Stat(filePathStr); err == nil {
		exists = true
		if state, ok := filestate.FromContext(opts.Context); ok {
			if err := state.RequireObserved(filePathStr, true); err != nil {
				return tools.NewToolError(err.Error()), nil
			}
		}
	}

	// Write the file
	if err := os.WriteFile(filePathStr, []byte(contentStr), 0644); err != nil {
		return tools.NewToolError(fmt.Sprintf("Error writing file: %v", err)), nil
	}
	fileHash, err := recordFileWrite(opts, filePathStr)
	if err != nil {
		return tools.NewToolError(fmt.Sprintf("Error recording file state: %v", err)), nil
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "File written", Percent: 100})
	}

	verificationPending := filestate.ShouldRequireVerification(filePathStr)
	resultText := "File written successfully"
	if !exists {
		resultText = "File created successfully"
	}
	if verificationPending {
		resultText += "; verification is pending for this change"
	}
	result := map[string]interface{}{
		"success":              true,
		"file_path":            filePathStr,
		"bytes_written":        len(contentStr),
		"created":              !exists,
		"file_hash":            fileHash,
		"verification_pending": verificationPending,
		"result":               resultText,
	}

	return tools.NewToolResult(result), nil
}

// Schema returns the JSON schema for the tool's input.
func (t *FileWriteTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"file_path": map[string]interface{}{
				"type":        "string",
				"description": "The path to the file to write",
			},
			"content": map[string]interface{}{
				"type":        "string",
				"description": "The content to write to the file",
			},
		},
		"required": []string{"file_path", "content"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns false.
func (t *FileWriteTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return false
}

func (t *FileWriteTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return filePermissionSpec(tools.PermissionClassBuiltinFileWrite, input, workingDir)
}
