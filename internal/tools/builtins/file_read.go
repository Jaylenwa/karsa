package builtins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jaylen/karsa/internal/pathguard"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/tools/filestate"
)

const (
	defaultReadLineLimit = 2000
	maxReadLineLimit     = 20000
	maxReadLineChars     = 2000
	maxReadOutputBytes   = 50 * 1024
	binarySniffBytes     = 8192
	readBufferSize       = 64 * 1024
)

// FileReadTool reads text files from the filesystem.
type FileReadTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *FileReadTool) Name() string {
	return "Read"
}

// Description returns a description of the tool.
func (t *FileReadTool) Description(ctx context.Context) (string, error) {
	return `Reads a UTF-8 text file from the local filesystem and returns a line-numbered window.

Usage:
- file_path may be absolute, relative to the session working directory, or use ~
- offset is a 1-based line number; limit is the maximum number of lines to return
- Default limit is 2000 lines. Use the returned next_offset to continue reading large files.
- Line number prefixes are references only; do not include them in old_string for Edit.
- This tool reads files only, not directories. Use Glob for file discovery.
- Binary files are rejected with a clear error.`, nil
}

// Category returns the tool category.
func (t *FileReadTool) Category() tools.ToolCategory {
	return tools.CategoryFile
}

// Call reads the file.
func (t *FileReadTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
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
	filePathStr = pathguard.ExpandPath(filePathStr, opts.WorkingDir)

	offset, err := numericInput(input, "offset", 1)
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}
	if offset < 1 {
		return tools.NewToolError("offset must be a 1-based line number"), nil
	}
	limit, err := numericInput(input, "limit", defaultReadLineLimit)
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}
	if limit <= 0 {
		return tools.NewToolError("limit must be greater than 0"), nil
	}
	if limit > maxReadLineLimit {
		limit = maxReadLineLimit
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: "Reading file", Percent: 10})
	}

	result, err := readLineWindow(filePathStr, offset, limit)
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}

	if state, ok := filestate.FromContext(opts.Context); ok {
		state.RecordRead(filePathStr, result.FileSize, result.ModTime, result.Hash, result.StartLine, result.EndLine, result.FullyRead)
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "File read complete", Percent: 100})
	}

	return tools.NewToolResult(result.Output()), nil
}

type fileReadResult struct {
	FilePath    string
	FileSize    int64
	ModTime     time.Time
	Hash        string
	Content     string
	StartLine   int
	EndLine     int
	TotalLines  int
	LinesRead   int
	HasMore     bool
	NextOffset  int
	Truncated   bool
	FullyRead   bool
	IsEmpty     bool
	BytesOutput int
}

func (r fileReadResult) Output() map[string]interface{} {
	content := r.Content
	if r.IsEmpty {
		content = "(file is empty)"
	} else if r.HasMore {
		content += fmt.Sprintf("\n\n[Read lines %d-%d of %d. Use offset=%d to continue.]", r.StartLine, r.EndLine, r.TotalLines, r.NextOffset)
	} else if r.Truncated {
		content += fmt.Sprintf("\n\n[Read lines %d-%d of %d. Output was truncated. Read a narrower line range for more detail.]", r.StartLine, r.EndLine, r.TotalLines)
	}
	output := map[string]interface{}{
		"content":      content,
		"file_path":    r.FilePath,
		"start_line":   r.StartLine,
		"end_line":     r.EndLine,
		"total_lines":  r.TotalLines,
		"lines_read":   r.LinesRead,
		"has_more":     r.HasMore,
		"next_offset":  r.NextOffset,
		"truncated":    r.Truncated,
		"bytes_output": r.BytesOutput,
		"file_hash":    r.Hash,
	}
	return output
}

func readLineWindow(filePath string, offset int, limit int) (fileReadResult, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return fileReadResult{}, fmt.Errorf("file not found: %s", filePath)
		}
		return fileReadResult{}, fmt.Errorf("error accessing file: %v", err)
	}
	if info.IsDir() {
		return fileReadResult{}, fmt.Errorf("path is a directory, not a file: %s", filePath)
	}

	if err := rejectBinaryFile(filePath); err != nil {
		return fileReadResult{}, err
	}

	hash, err := filestate.FileHash(filePath)
	if err != nil {
		return fileReadResult{}, fmt.Errorf("error hashing file: %v", err)
	}

	file, err := os.Open(filePath)
	if err != nil {
		return fileReadResult{}, fmt.Errorf("error opening file: %v", err)
	}
	defer file.Close()

	var builder strings.Builder
	lineNo := 0
	linesRead := 0
	startLine := 0
	endLine := 0
	hasMore := false
	truncated := false
	outputBytes := 0

	err = scanTextLines(file, func(currentLine int, line string, lineTruncated bool) (bool, error) {
		lineNo = currentLine
		if lineNo < offset {
			return false, nil
		}
		if linesRead >= limit {
			hasMore = true
			return true, nil
		}

		if lineTruncated {
			line += "… [line truncated]"
			truncated = true
		}
		numbered := fmt.Sprintf("%d: %s\n", lineNo, line)
		if outputBytes+len(numbered) > maxReadOutputBytes {
			hasMore = true
			truncated = true
			return true, nil
		}

		if startLine == 0 {
			startLine = lineNo
		}
		builder.WriteString(numbered)
		outputBytes += len(numbered)
		endLine = lineNo
		linesRead++
		return false, nil
	})
	if err != nil {
		return fileReadResult{}, fmt.Errorf("error reading file: %v", err)
	}

	totalLines := lineNo
	if hasMore {
		total, err := countLines(filePath)
		if err != nil {
			return fileReadResult{}, err
		}
		totalLines = total
	}
	if lineNo == 0 && info.Size() == 0 {
		totalLines = 0
	}
	if startLine == 0 {
		startLine = offset
		endLine = offset - 1
	}

	nextOffset := 0
	if hasMore {
		nextOffset = endLine + 1
	}
	fullyRead := offset == 1 && !hasMore && !truncated

	return fileReadResult{
		FilePath:    filePath,
		FileSize:    info.Size(),
		ModTime:     info.ModTime(),
		Hash:        hash,
		Content:     strings.TrimSuffix(builder.String(), "\n"),
		StartLine:   startLine,
		EndLine:     endLine,
		TotalLines:  totalLines,
		LinesRead:   linesRead,
		HasMore:     hasMore,
		NextOffset:  nextOffset,
		Truncated:   truncated,
		FullyRead:   fullyRead,
		IsEmpty:     info.Size() == 0,
		BytesOutput: outputBytes,
	}, nil
}

func rejectBinaryFile(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("error opening file: %v", err)
	}
	defer file.Close()

	buf := make([]byte, binarySniffBytes)
	n, err := file.Read(buf)
	if err != nil && err != io.EOF {
		return fmt.Errorf("error reading file: %v", err)
	}
	buf = buf[:n]
	if len(buf) == 0 {
		return nil
	}
	if bytes.Contains(buf, []byte{0}) {
		if isViewableImagePath(path) {
			return fmt.Errorf("this looks like an image; use the ViewImage tool to view it: %s", path)
		}
		return fmt.Errorf("binary file cannot be read as text: %s", path)
	}
	if !validUTF8Sniff(buf) {
		return fmt.Errorf("file is not valid UTF-8 text: %s", path)
	}
	return nil
}

// isViewableImagePath reports whether the path has an extension for an image
// type that the ViewImage tool can display.
func isViewableImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	default:
		return false
	}
}

func scanTextLines(file *os.File, fn func(lineNo int, line string, truncated bool) (bool, error)) error {
	reader := bufio.NewReaderSize(file, readBufferSize)
	lineNo := 0
	for {
		line, truncated, err := readLogicalLine(reader)
		if err == io.EOF && line == "" && !truncated {
			return nil
		}
		if err != nil && err != io.EOF {
			return err
		}
		lineNo++
		stop, fnErr := fn(lineNo, line, truncated)
		if fnErr != nil || stop {
			return fnErr
		}
		if err == io.EOF {
			return nil
		}
	}
}

func readLogicalLine(reader *bufio.Reader) (string, bool, error) {
	var builder strings.Builder
	runeCount := 0
	truncated := false
	for {
		fragment, err := reader.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull && err != io.EOF {
			return "", false, err
		}
		if len(fragment) == 0 && err == io.EOF {
			return builder.String(), truncated, io.EOF
		}

		hasNewline := len(fragment) > 0 && fragment[len(fragment)-1] == '\n'
		if hasNewline {
			fragment = fragment[:len(fragment)-1]
			if len(fragment) > 0 && fragment[len(fragment)-1] == '\r' {
				fragment = fragment[:len(fragment)-1]
			}
		}
		if len(fragment) > 0 {
			addLineFragment(&builder, string(fragment), &runeCount, &truncated)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF {
			return builder.String(), truncated, io.EOF
		}
		return builder.String(), truncated, nil
	}
}

func addLineFragment(builder *strings.Builder, fragment string, runeCount *int, truncated *bool) {
	remaining := maxReadLineChars - *runeCount
	if remaining <= 0 {
		*truncated = true
		return
	}
	runes := []rune(fragment)
	if len(runes) > remaining {
		builder.WriteString(string(runes[:remaining]))
		*runeCount += remaining
		*truncated = true
		return
	}
	builder.WriteString(fragment)
	*runeCount += len(runes)
}

func validUTF8Sniff(buf []byte) bool {
	if utf8.Valid(buf) {
		return true
	}
	for trim := 1; trim < utf8.UTFMax && trim < len(buf); trim++ {
		if utf8.Valid(buf[:len(buf)-trim]) {
			return true
		}
	}
	return false
}

func countLines(path string) (int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("error opening file: %v", err)
	}
	defer file.Close()

	count := 0
	if err := scanTextLines(file, func(_ int, _ string, _ bool) (bool, error) {
		count++
		return false, nil
	}); err != nil {
		return 0, fmt.Errorf("error counting lines: %v", err)
	}
	return count, nil
}

func numericInput(input map[string]interface{}, key string, defaultValue int) (int, error) {
	raw, ok := input[key]
	if !ok || raw == nil {
		return defaultValue, nil
	}
	switch v := raw.(type) {
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case float64:
		return int(v), nil
	case json.Number:
		n, err := strconv.Atoi(v.String())
		if err != nil {
			return 0, fmt.Errorf("parameter %q must be an integer", key)
		}
		return n, nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, fmt.Errorf("parameter %q must be an integer", key)
		}
		return n, nil
	default:
		return 0, fmt.Errorf("parameter %q must be an integer", key)
	}
}

// Schema returns the JSON schema for the tool's input.
func (t *FileReadTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"file_path": map[string]interface{}{
				"type":        "string",
				"description": "The path to the text file to read",
			},
			"offset": map[string]interface{}{
				"type":        "number",
				"description": "1-based line number to start reading from (default: 1)",
			},
			"limit": map[string]interface{}{
				"type":        "number",
				"description": "Maximum number of lines to read (default: 2000)",
			},
		},
		"required": []string{"file_path"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *FileReadTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *FileReadTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return filePermissionSpec(tools.PermissionClassReadOnly, input, workingDir)
}
