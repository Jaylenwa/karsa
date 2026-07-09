package builtins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/processutil"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

const (
	grepDefaultHeadLimit = 250
	grepMaxColumns       = 500
)

var grepVCSDirectoriesToExclude = []string{".git", ".svn", ".hg", ".bzr", ".jj", ".sl"}

// GrepTool searches file contents using regular expressions.
type GrepTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *GrepTool) Name() string {
	return "Grep"
}

// Description returns a description of the tool.
func (t *GrepTool) Description(ctx context.Context) (string, error) {
	return "A powerful search tool built on ripgrep\n" +
		"\n" +
		"Usage:\n" +
		"- ALWAYS use Grep for search tasks. NEVER invoke `grep` or `rg` as a Bash command. The Grep tool has been optimized for correct permissions and access.\n" +
		"- Supports full regex syntax (e.g., \"log.*Error\", \"function\\\\s+\\\\w+\")\n" +
		"- Filter files with glob parameter (e.g., \"*.js\", \"**/*.tsx\") or type parameter (e.g., \"js\", \"py\", \"rust\")\n" +
		"- Output modes: \"content\" shows matching lines, \"files_with_matches\" shows only file paths (default), \"count\" shows match counts\n" +
		"- Use Agent tool for open-ended searches requiring multiple rounds\n" +
		"- Pattern syntax: Uses ripgrep (not grep) - literal braces need escaping (use `interface\\\\{}` to find `interface{}` in Go code)\n" +
		"- Multiline matching: By default patterns match within single lines only. For cross-line patterns like `struct \\\\{[\\\\s\\\\S]*?field}`, use `multiline: true`", nil
}

// Category returns the tool category.
func (t *GrepTool) Category() tools.ToolCategory {
	return tools.CategoryText
}

// Call searches for the pattern in files.
func (t *GrepTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}
	if ctx == nil {
		ctx = context.Background()
	}

	spec, err := parseGrepInput(input, opts)
	if err != nil {
		return nil, err
	}
	if err := validateGrepPath(spec.searchPath); err != nil {
		return tools.NewToolError(err.Error()), nil
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: "Searching files", Percent: 10})
	}

	startTime := time.Now()
	output, err := findGrepMatches(ctx, spec, grepSearchOptions{
		workingDir:    expandPath(".", opts.WorkingDir),
		permissionCtx: grepPermissionContext(opts),
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return tools.NewToolError("Search canceled"), nil
		}
		return tools.NewToolError(fmt.Sprintf("Error searching files: %v", err)), nil
	}
	output.durationMs = time.Since(startTime).Milliseconds()

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "Search complete", Percent: 100})
	}

	return tools.NewToolResult(output.toMap()), nil
}

// Schema returns the JSON schema for the tool's input.
func (t *GrepTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"pattern": map[string]interface{}{
				"type":        "string",
				"description": "The regular expression pattern to search for in file contents",
			},
			"path": map[string]interface{}{
				"type":        "string",
				"description": "File or directory to search in (rg PATH). Defaults to current working directory.",
			},
			"glob": map[string]interface{}{
				"type":        "string",
				"description": `Glob pattern to filter files (e.g. "*.js", "*.{ts,tsx}") - maps to rg --glob`,
			},
			"output_mode": map[string]interface{}{
				"type":        "string",
				"description": `Output mode: "content" shows matching lines (supports -A/-B/-C context, -n line numbers, head_limit), "files_with_matches" shows file paths (supports head_limit), "count" shows match counts (supports head_limit). Defaults to "files_with_matches".`,
				"enum":        []string{"content", "files_with_matches", "count"},
			},
			"-B": map[string]interface{}{
				"type":        "number",
				"description": `Number of lines to show before each match (rg -B). Requires output_mode: "content", ignored otherwise.`,
			},
			"-A": map[string]interface{}{
				"type":        "number",
				"description": `Number of lines to show after each match (rg -A). Requires output_mode: "content", ignored otherwise.`,
			},
			"-C": map[string]interface{}{
				"type":        "number",
				"description": `Alias for context.`,
			},
			"context": map[string]interface{}{
				"type":        "number",
				"description": `Number of lines to show before and after each match (rg -C). Requires output_mode: "content", ignored otherwise.`,
			},
			"-i": map[string]interface{}{
				"type":        "boolean",
				"description": "Case insensitive search (rg -i)",
			},
			"-n": map[string]interface{}{
				"type":        "boolean",
				"description": `Show line numbers in output (rg -n). Requires output_mode: "content", ignored otherwise. Defaults to true.`,
			},
			"type": map[string]interface{}{
				"type":        "string",
				"description": "File type to search (rg --type). Common types: js, py, rust, go, java, etc. More efficient than include for standard file types.",
			},
			"head_limit": map[string]interface{}{
				"type":        "number",
				"description": `Limit output to first N lines/entries, equivalent to "| head -N". Works across all output modes: content (limits output lines), files_with_matches (limits file paths), count (limits count entries). Defaults to 250 when unspecified. Pass 0 for unlimited (use sparingly — large result sets waste context).`,
			},
			"offset": map[string]interface{}{
				"type":        "number",
				"description": `Skip first N lines/entries before applying head_limit, equivalent to "| tail -n +N | head -N". Works across all output modes. Defaults to 0.`,
			},
			"multiline": map[string]interface{}{
				"type":        "boolean",
				"description": "Enable multiline mode where . matches newlines and patterns can span lines (rg -U --multiline-dotall). Default: false.",
			},
		},
		"required": []string{"pattern"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *GrepTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *GrepTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return searchPermissionSpec(input, workingDir)
}

type grepSearchSpec struct {
	pattern         string
	searchPath      string
	outputMode      string
	globPatterns    []string
	fileType        string
	contextBefore   *int
	contextAfter    *int
	contextBoth     *int
	lineNumbers     bool
	caseInsensitive bool
	headLimit       *int
	offset          int
	multiline       bool
}

type grepSearchOptions struct {
	workingDir    string
	permissionCtx *types.ToolPermissionContext
}

type grepOutput struct {
	mode          string
	durationMs    int64
	numFiles      int
	filenames     []string
	content       string
	numLines      int
	numMatches    int
	appliedLimit  *int
	appliedOffset int
}

func (o grepOutput) toMap() map[string]interface{} {
	result := map[string]interface{}{
		"durationMs": o.durationMs,
		"mode":       o.mode,
		"numFiles":   o.numFiles,
		"filenames":  o.filenames,
	}
	if o.content != "" || o.mode == "content" || o.mode == "count" {
		result["content"] = o.content
	}
	if o.mode == "content" {
		result["numLines"] = o.numLines
		result["matches"] = o.numLines
	}
	if o.mode == "count" {
		result["numMatches"] = o.numMatches
		result["matches"] = o.numMatches
		result["count"] = o.numMatches
	}
	if o.appliedLimit != nil {
		result["appliedLimit"] = *o.appliedLimit
		result["truncated"] = true
	} else {
		result["truncated"] = false
	}
	if o.appliedOffset > 0 {
		result["appliedOffset"] = o.appliedOffset
	}
	if o.mode == "files_with_matches" {
		result["numFiles"] = len(o.filenames)
	}
	return result
}

type grepCountEntry struct {
	file  string
	count int
}

type grepFileMatch struct {
	path    string
	modTime time.Time
}

func parseGrepInput(input map[string]interface{}, opts *tools.CallOptions) (grepSearchSpec, error) {
	rawPattern, ok := input["pattern"]
	if !ok {
		return grepSearchSpec{}, fmt.Errorf("missing required parameter: pattern")
	}
	pattern, ok := rawPattern.(string)
	if !ok {
		return grepSearchSpec{}, fmt.Errorf("parameter 'pattern' must be a string")
	}

	spec := grepSearchSpec{
		pattern:     pattern,
		searchPath:  expandPath(".", opts.WorkingDir),
		outputMode:  "files_with_matches",
		lineNumbers: true,
	}
	if path, ok := input["path"].(string); ok && path != "" {
		spec.searchPath = expandPath(path, opts.WorkingDir)
	}
	if mode, ok := input["output_mode"].(string); ok && mode != "" {
		switch mode {
		case "content", "files_with_matches", "count":
			spec.outputMode = mode
		default:
			return grepSearchSpec{}, fmt.Errorf("invalid output_mode: %s", mode)
		}
	}
	if glob, ok := input["glob"].(string); ok && glob != "" {
		spec.globPatterns = splitGrepGlobPatterns(glob)
	}
	if fileType, ok := input["type"].(string); ok && fileType != "" {
		spec.fileType = fileType
	}
	spec.contextBoth = optionalInt(input, "context")
	if c := optionalInt(input, "-C"); c != nil {
		spec.contextBoth = c
	}
	spec.contextBefore = optionalInt(input, "-B")
	spec.contextAfter = optionalInt(input, "-A")
	spec.caseInsensitive = grepBoolInput(input, "-i", false)
	spec.lineNumbers = grepBoolInput(input, "-n", true)
	spec.headLimit = optionalInt(input, "head_limit")
	if offset := optionalInt(input, "offset"); offset != nil && *offset > 0 {
		spec.offset = *offset
	}
	spec.multiline = grepBoolInput(input, "multiline", false)
	return spec, nil
}

func validateGrepPath(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("path does not exist: %s", path)
		}
		return fmt.Errorf("error accessing path: %v", err)
	}
	if info.IsDir() || info.Mode().IsRegular() {
		return nil
	}
	return fmt.Errorf("path is not a regular file or directory: %s", path)
}

func optionalInt(input map[string]interface{}, key string) *int {
	value, ok := input[key]
	if !ok {
		return nil
	}
	switch v := value.(type) {
	case int:
		return intPtr(v)
	case int64:
		return intPtr(int(v))
	case float64:
		return intPtr(int(v))
	case float32:
		return intPtr(int(v))
	case json.Number:
		if n, err := strconv.Atoi(v.String()); err == nil {
			return intPtr(n)
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return intPtr(n)
		}
	}
	return nil
}

func intPtr(value int) *int {
	return &value
}

func grepBoolInput(input map[string]interface{}, key string, defaultValue bool) bool {
	value, ok := input[key]
	if !ok {
		return defaultValue
	}
	switch v := value.(type) {
	case bool:
		return v
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return defaultValue
}

func splitGrepGlobPatterns(glob string) []string {
	var patterns []string
	for _, raw := range strings.Fields(glob) {
		if strings.Contains(raw, "{") && strings.Contains(raw, "}") {
			patterns = append(patterns, raw)
			continue
		}
		for _, part := range strings.Split(raw, ",") {
			if part != "" {
				patterns = append(patterns, part)
			}
		}
	}
	return patterns
}

func grepPermissionContext(opts *tools.CallOptions) *types.ToolPermissionContext {
	if opts == nil || opts.Context == nil {
		return nil
	}
	permCtx, _ := opts.Context["permission_context"].(*types.ToolPermissionContext)
	return permCtx
}

func findGrepMatches(ctx context.Context, spec grepSearchSpec, options grepSearchOptions) (grepOutput, error) {
	output, err := findGrepMatchesWithRipgrep(ctx, spec, options)
	if err == nil {
		return output, nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return grepOutput{}, err
	}
	return findGrepMatchesWithWalk(ctx, spec, options)
}

func findGrepMatchesWithRipgrep(ctx context.Context, spec grepSearchSpec, options grepSearchOptions) (grepOutput, error) {
	rgPath, err := resolveRipgrep()
	if err != nil {
		return grepOutput{}, err
	}

	args := grepRipgrepArgs(spec, options)
	args = append(args, "--", ".")
	targetDir := spec.searchPath
	if info, err := os.Stat(spec.searchPath); err == nil && !info.IsDir() {
		targetDir = filepath.Dir(spec.searchPath)
		args[len(args)-1] = filepath.Base(spec.searchPath)
	}

	output, stderr, err := runGrepRipgrepOnce(ctx, rgPath, args, targetDir, spec, options)
	if err == nil {
		return output, nil
	}
	// On EAGAIN, retry with single-threaded mode.
	if stderr != "" && isEAGAINError(stderr) {
		log.Printf("[karsa] rg EAGAIN detected, retrying with -j 1")
		retryArgs := append([]string{"-j", "1"}, args...)
		output, _, err = runGrepRipgrepOnce(ctx, rgPath, retryArgs, targetDir, spec, options)
		return output, err
	}
	return output, err
}

func runGrepRipgrepOnce(ctx context.Context, rgPath string, args []string, targetDir string, spec grepSearchSpec, options grepSearchOptions) (grepOutput, string, error) {
	timeout := ripgrepTimeoutDuration()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, rgPath, args...)
	cmd.Dir = targetDir
	processutil.ConfigureBackgroundProcess(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return grepOutput{}, "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return grepOutput{}, stderr.String(), err
	}

	lines, stoppedEarly, err := readRipgrepLines(stdout, spec, cancel)
	waitErr := cmd.Wait()
	if err != nil {
		if !(stoppedEarly && runCtx.Err() != nil) {
			return grepOutput{}, stderr.String(), err
		}
	}
	if waitErr != nil {
		if stoppedEarly && runCtx.Err() != nil {
			return buildGrepOutput(spec, options, absolutizeRipgrepLines(lines, targetDir, spec.outputMode)), stderr.String(), nil
		}
		// Timeout with partial results: return them.
		if runCtx.Err() != nil && len(lines) > 0 {
			return buildGrepOutput(spec, options, absolutizeRipgrepLines(lines, targetDir, spec.outputMode)), stderr.String(), nil
		}
		if ctx.Err() != nil {
			return grepOutput{}, stderr.String(), ctx.Err()
		}
		if exitErr, ok := waitErr.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return buildGrepOutput(spec, options, nil), stderr.String(), nil
		}
		errText := strings.TrimSpace(stderr.String())
		if errText != "" {
			return grepOutput{}, stderr.String(), fmt.Errorf("ripgrep failed: %w: %s", waitErr, errText)
		}
		return grepOutput{}, stderr.String(), waitErr
	}

	return buildGrepOutput(spec, options, absolutizeRipgrepLines(lines, targetDir, spec.outputMode)), stderr.String(), nil
}

func absolutizeRipgrepLines(lines []string, targetDir, outputMode string) []string {
	absoluteLines := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		absoluteLines = append(absoluteLines, absolutizeRipgrepLine(line, targetDir, outputMode))
	}
	return absoluteLines
}

func grepRipgrepArgs(spec grepSearchSpec, options grepSearchOptions) []string {
	args := []string{"--hidden", "--no-messages", "--no-config"}
	for _, dir := range grepVCSDirectoriesToExclude {
		args = append(args, "--glob", "!"+dir, "--glob", "!"+dir+"/**", "--glob", "!**/"+dir+"/**")
	}
	args = append(args, "--max-columns", strconv.Itoa(grepMaxColumns))
	if spec.multiline {
		args = append(args, "-U", "--multiline-dotall")
	}
	if spec.caseInsensitive {
		args = append(args, "-i")
	}
	switch spec.outputMode {
	case "files_with_matches":
		args = append(args, "-l", "--sortr=modified")
	case "count":
		args = append(args, "-c")
	}
	if spec.outputMode == "content" && spec.lineNumbers {
		args = append(args, "-n")
	}
	if spec.outputMode == "content" {
		args = append(args, "--field-context-separator", ":", "--context-separator", "")
		if spec.contextBoth != nil {
			args = append(args, "-C", strconv.Itoa(*spec.contextBoth))
		} else {
			if spec.contextBefore != nil {
				args = append(args, "-B", strconv.Itoa(*spec.contextBefore))
			}
			if spec.contextAfter != nil {
				args = append(args, "-A", strconv.Itoa(*spec.contextAfter))
			}
		}
	}
	if strings.HasPrefix(spec.pattern, "-") {
		args = append(args, "-e", spec.pattern)
	} else {
		args = append(args, spec.pattern)
	}
	if spec.fileType != "" {
		args = append(args, "--type", spec.fileType)
	}
	for _, glob := range spec.globPatterns {
		args = append(args, "--glob", filepath.ToSlash(glob))
	}
	for _, ignore := range readDenyIgnorePatterns(options.permissionCtx, options.workingDir, spec.searchPath) {
		args = append(args, "--glob", "!"+ignore)
	}
	return args
}

func readRipgrepLines(reader io.Reader, spec grepSearchSpec, stop func()) ([]string, bool, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
	var lines []string
	maxLines, bounded := grepReadLimit(spec)
	stoppedEarly := false
	for scanner.Scan() {
		lines = append(lines, strings.TrimRight(scanner.Text(), "\r"))
		if bounded && len(lines) >= maxLines {
			stoppedEarly = true
			stop()
			break
		}
	}
	return lines, stoppedEarly, scanner.Err()
}

func grepReadLimit(spec grepSearchSpec) (int, bool) {
	if spec.headLimit != nil && *spec.headLimit == 0 {
		return 0, false
	}
	limit := grepDefaultHeadLimit
	if spec.headLimit != nil {
		limit = *spec.headLimit
	}
	if limit < 0 {
		limit = 0
	}
	return spec.offset + limit + 1, true
}

func absolutizeRipgrepLine(line, root, mode string) string {
	if mode == "files_with_matches" {
		if filepath.IsAbs(line) {
			return filepath.Clean(line)
		}
		return filepath.Clean(filepath.Join(root, filepath.FromSlash(line)))
	}
	idx := strings.Index(line, ":")
	if idx <= 0 {
		return line
	}
	filePart := line[:idx]
	if filepath.IsAbs(filePart) {
		return filepath.Clean(filePart) + line[idx:]
	}
	return filepath.Clean(filepath.Join(root, filepath.FromSlash(filePart))) + line[idx:]
}

func buildGrepOutput(spec grepSearchSpec, options grepSearchOptions, rawLines []string) grepOutput {
	switch spec.outputMode {
	case "content":
		return buildGrepContentOutput(spec, options, rawLines)
	case "count":
		return buildGrepCountOutput(spec, options, rawLines)
	default:
		return buildGrepFilesOutput(spec, options, rawLines)
	}
}

func buildGrepContentOutput(spec grepSearchSpec, options grepSearchOptions, rawLines []string) grepOutput {
	limited, appliedLimit := applyGrepLimit(rawLines, spec.headLimit, spec.offset)
	finalLines := make([]string, 0, len(limited))
	for _, line := range limited {
		finalLines = append(finalLines, grepLineToRelative(line, options.workingDir))
	}
	return grepOutput{
		mode:          "content",
		filenames:     []string{},
		content:       strings.Join(finalLines, "\n"),
		numLines:      len(finalLines),
		appliedLimit:  appliedLimit,
		appliedOffset: spec.offset,
	}
}

func buildGrepCountOutput(spec grepSearchSpec, options grepSearchOptions, rawLines []string) grepOutput {
	limited, appliedLimit := applyGrepLimit(rawLines, spec.headLimit, spec.offset)
	finalLines := make([]string, 0, len(limited))
	total := 0
	fileCount := 0
	for _, line := range limited {
		entry, ok := parseGrepCountLine(line)
		if !ok {
			continue
		}
		total += entry.count
		fileCount++
		finalLines = append(finalLines, grepOutputPath(entry.file, options.workingDir)+":"+strconv.Itoa(entry.count))
	}
	return grepOutput{
		mode:          "count",
		numFiles:      fileCount,
		filenames:     []string{},
		content:       strings.Join(finalLines, "\n"),
		numMatches:    total,
		appliedLimit:  appliedLimit,
		appliedOffset: spec.offset,
	}
}

func buildGrepFilesOutput(spec grepSearchSpec, options grepSearchOptions, rawLines []string) grepOutput {
	seen := make(map[string]struct{}, len(rawLines))
	matches := make([]grepFileMatch, 0, len(rawLines))
	for _, line := range rawLines {
		path := strings.TrimSpace(line)
		if path == "" {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		modTime := time.Time{}
		if info, err := os.Stat(path); err == nil {
			modTime = info.ModTime()
		}
		matches = append(matches, grepFileMatch{path: path, modTime: modTime})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].modTime.Equal(matches[j].modTime) {
			return matches[i].path < matches[j].path
		}
		return matches[i].modTime.After(matches[j].modTime)
	})
	paths := make([]string, len(matches))
	for i, match := range matches {
		paths[i] = match.path
	}
	limited, appliedLimit := applyGrepLimit(paths, spec.headLimit, spec.offset)
	filenames := make([]string, 0, len(limited))
	for _, path := range limited {
		filenames = append(filenames, grepOutputPath(path, options.workingDir))
	}
	return grepOutput{
		mode:          "files_with_matches",
		numFiles:      len(filenames),
		filenames:     filenames,
		appliedLimit:  appliedLimit,
		appliedOffset: spec.offset,
	}
}

func applyGrepLimit[T any](items []T, limit *int, offset int) ([]T, *int) {
	if offset < 0 {
		offset = 0
	}
	if offset > len(items) {
		offset = len(items)
	}
	if limit != nil && *limit == 0 {
		return items[offset:], nil
	}
	effectiveLimit := grepDefaultHeadLimit
	if limit != nil {
		effectiveLimit = *limit
	}
	if effectiveLimit < 0 {
		effectiveLimit = 0
	}
	end := offset + effectiveLimit
	if end > len(items) {
		end = len(items)
	}
	var applied *int
	if len(items)-offset > effectiveLimit {
		applied = intPtr(effectiveLimit)
	}
	return items[offset:end], applied
}

func grepLineToRelative(line, workingDir string) string {
	idx := strings.Index(line, ":")
	if idx <= 0 {
		return line
	}
	filePart := line[:idx]
	return grepOutputPath(filePart, workingDir) + line[idx:]
}

func grepOutputPath(absPath, workingDir string) string {
	return globOutputPath(absPath, workingDir)
}

func parseGrepCountLine(line string) (grepCountEntry, bool) {
	idx := strings.LastIndex(line, ":")
	if idx <= 0 {
		return grepCountEntry{}, false
	}
	count, err := strconv.Atoi(strings.TrimSpace(line[idx+1:]))
	if err != nil {
		return grepCountEntry{}, false
	}
	return grepCountEntry{file: line[:idx], count: count}, true
}

func findGrepMatchesWithWalk(ctx context.Context, spec grepSearchSpec, options grepSearchOptions) (grepOutput, error) {
	if spec.fileType != "" {
		return grepOutput{}, fmt.Errorf("ripgrep unavailable and fallback does not support type filter %q", spec.fileType)
	}
	compiled, err := regexp.Compile(grepRegexpPattern(spec))
	if err != nil {
		return grepOutput{}, fmt.Errorf("invalid regex pattern: %v", err)
	}
	var rawLines []string
	var countEntries []grepCountEntry
	var files []string
	seenFiles := map[string]struct{}{}

	err = walkGrepFiles(ctx, spec, options, func(path string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if spec.multiline {
			matches := compiled.FindAllIndex(data, -1)
			if len(matches) == 0 {
				return nil
			}
			if spec.outputMode == "files_with_matches" {
				if _, ok := seenFiles[path]; !ok {
					seenFiles[path] = struct{}{}
					files = append(files, path)
				}
				return nil
			}
			if spec.outputMode == "count" {
				countEntries = append(countEntries, grepCountEntry{file: path, count: len(matches)})
				return nil
			}
			content := string(data)
			for _, match := range matches {
				lineNo := 1 + strings.Count(content[:match[0]], "\n")
				snippet := strings.ReplaceAll(content[match[0]:match[1]], "\n", "\\n")
				snippet = truncateColumns(snippet, grepMaxColumns)
				if spec.lineNumbers {
					rawLines = append(rawLines, fmt.Sprintf("%s:%d:%s", path, lineNo, snippet))
				} else {
					rawLines = append(rawLines, fmt.Sprintf("%s:%s", path, snippet))
				}
			}
			return nil
		}
		split := strings.SplitAfter(string(data), "\n")
		fileLines := make([]string, 0, len(split))
		for i, line := range split {
			line = strings.TrimRight(line, "\r\n")
			if line == "" && i == len(split)-1 {
				continue
			}
			fileLines = append(fileLines, line)
		}
		matchCount := 0
		var matchedIdx []int
		for i, line := range fileLines {
			if !compiled.MatchString(line) {
				continue
			}
			matchCount++
			if spec.outputMode == "content" {
				matchedIdx = append(matchedIdx, i)
			}
		}
		if matchCount == 0 {
			return nil
		}
		if spec.outputMode == "content" {
			before, after := fallbackContextWindow(spec)
			if before == 0 && after == 0 {
				for _, idx := range matchedIdx {
					rawLines = append(rawLines, formatFallbackContentLine(path, idx+1, fileLines[idx], spec.lineNumbers))
				}
			} else {
				prev := -2
				for _, idx := range selectContextLineIndices(matchedIdx, len(fileLines), before, after) {
					if len(rawLines) > 0 && idx != prev+1 {
						rawLines = append(rawLines, "")
					}
					rawLines = append(rawLines, formatFallbackContentLine(path, idx+1, fileLines[idx], spec.lineNumbers))
					prev = idx
				}
			}
		}
		if spec.outputMode == "files_with_matches" {
			if _, ok := seenFiles[path]; !ok {
				seenFiles[path] = struct{}{}
				files = append(files, path)
			}
		}
		if spec.outputMode == "count" {
			countEntries = append(countEntries, grepCountEntry{file: path, count: matchCount})
		}
		return nil
	})
	if err != nil {
		return grepOutput{}, err
	}

	switch spec.outputMode {
	case "files_with_matches":
		return buildGrepOutput(spec, options, files), nil
	case "count":
		lines := make([]string, 0, len(countEntries))
		for _, entry := range countEntries {
			lines = append(lines, entry.file+":"+strconv.Itoa(entry.count))
		}
		return buildGrepOutput(spec, options, lines), nil
	default:
		return buildGrepOutput(spec, options, rawLines), nil
	}
}

func grepRegexpPattern(spec grepSearchSpec) string {
	pattern := spec.pattern
	if spec.caseInsensitive {
		pattern = "(?i)" + pattern
	}
	if spec.multiline {
		pattern = "(?s)" + pattern
	}
	return pattern
}

func walkGrepFiles(ctx context.Context, spec grepSearchSpec, options grepSearchOptions, visit func(path string) error) error {
	info, err := os.Stat(spec.searchPath)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		if shouldSearchGrepFile(spec, options, spec.searchPath) {
			return visit(spec.searchPath)
		}
		return nil
	}
	return filepath.WalkDir(spec.searchPath, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if entry.IsDir() {
			if shouldSkipGrepDir(entry.Name()) && path != spec.searchPath {
				return filepath.SkipDir
			}
			return nil
		}
		if !shouldSearchGrepFile(spec, options, path) {
			return nil
		}
		return visit(path)
	})
}

func shouldSkipGrepDir(name string) bool {
	for _, dir := range grepVCSDirectoriesToExclude {
		if name == dir {
			return true
		}
	}
	return false
}

func shouldSearchGrepFile(spec grepSearchSpec, options grepSearchOptions, filePath string) bool {
	rel, err := filepath.Rel(spec.searchPath, filePath)
	if err != nil || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		rel, _ = filepath.Rel(filepath.Dir(filePath), filePath)
	}
	rel = filepath.ToSlash(rel)
	if rel == "." {
		rel = filepath.Base(filePath)
	}
	if len(spec.globPatterns) > 0 {
		matched := false
		for _, pattern := range spec.globPatterns {
			if globPatternMatches(pattern, rel) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	for _, pattern := range readDenyIgnorePatterns(options.permissionCtx, options.workingDir, spec.searchPath) {
		if globPatternMatches(pattern, rel) || globPatternMatches(pattern, filepath.ToSlash(filePath)) {
			return false
		}
	}
	return true
}

// fallbackContextWindow derives the effective before/after context line counts
// for the pure-Go walk fallback, mirroring ripgrep's precedence where -C
// (contextBoth) overrides -B/-A.
func fallbackContextWindow(spec grepSearchSpec) (int, int) {
	if spec.contextBoth != nil {
		n := *spec.contextBoth
		return n, n
	}
	before, after := 0, 0
	if spec.contextBefore != nil {
		before = *spec.contextBefore
	}
	if spec.contextAfter != nil {
		after = *spec.contextAfter
	}
	return before, after
}

// selectContextLineIndices expands matched line indices into the full set of
// line indices to emit, including up to `before` lines preceding and `after`
// lines following each match. Overlapping windows are merged and the result is
// returned in ascending order without duplicates.
func selectContextLineIndices(matched []int, total, before, after int) []int {
	include := make([]bool, total)
	for _, m := range matched {
		lo := m - before
		if lo < 0 {
			lo = 0
		}
		hi := m + after
		if hi >= total {
			hi = total - 1
		}
		for j := lo; j <= hi; j++ {
			include[j] = true
		}
	}
	var out []int
	for j := 0; j < total; j++ {
		if include[j] {
			out = append(out, j)
		}
	}
	return out
}

func formatFallbackContentLine(path string, lineNo int, line string, lineNumbers bool) string {
	line = truncateColumns(line, grepMaxColumns)
	if lineNumbers {
		return fmt.Sprintf("%s:%d:%s", path, lineNo, line)
	}
	return fmt.Sprintf("%s:%s", path, line)
}

func truncateColumns(line string, max int) string {
	if len(line) <= max {
		return line
	}
	return line[:max]
}

func readDenyIgnorePatterns(permCtx *types.ToolPermissionContext, workingDir, searchPath string) []string {
	if permCtx == nil || len(permCtx.AlwaysDenyRules) == 0 {
		return nil
	}
	rules := permCtx.AlwaysDenyRules["Read"]
	if len(rules) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	var patterns []string
	for _, rule := range rules {
		pattern := strings.TrimSpace(rule.RuleValue.RuleContent)
		if pattern == "" {
			continue
		}
		for _, normalized := range normalizeReadDenyPattern(pattern, workingDir, searchPath) {
			if normalized == "" {
				continue
			}
			if _, ok := seen[normalized]; ok {
				continue
			}
			seen[normalized] = struct{}{}
			patterns = append(patterns, normalized)
		}
	}
	return patterns
}

func normalizeReadDenyPattern(pattern, workingDir, searchPath string) []string {
	pattern = filepath.ToSlash(pattern)
	if strings.HasPrefix(pattern, "regex:") {
		return nil
	}
	if strings.HasPrefix(pattern, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			pattern = filepath.ToSlash(filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(pattern, "~/"))))
		}
	}
	if filepath.IsAbs(filepath.FromSlash(pattern)) {
		return normalizeAbsoluteReadDenyPattern(pattern, searchPath)
	}
	pattern = strings.TrimPrefix(pattern, "./")
	if workingDir != "" {
		if rel, ok := relativeGlobFromSearchRoot(filepath.Join(workingDir, filepath.FromSlash(pattern)), searchPath); ok {
			return []string{rel}
		}
	}
	return []string{pattern, "**/" + pattern}
}

func normalizeAbsoluteReadDenyPattern(pattern, searchPath string) []string {
	baseDir, relativePattern := extractGlobBaseDirectory(filepath.FromSlash(pattern))
	if baseDir == "" {
		baseDir = filepath.Dir(filepath.FromSlash(pattern))
		relativePattern = filepath.Base(filepath.FromSlash(pattern))
	}
	searchRoot := searchPath
	if info, err := os.Stat(searchRoot); err == nil && !info.IsDir() {
		searchRoot = filepath.Dir(searchRoot)
	}
	if isPathPrefix(baseDir, searchRoot) {
		return []string{filepath.ToSlash(filepath.Join(mustRel(searchRoot, baseDir), filepath.FromSlash(relativePattern)))}
	}
	if isPathPrefix(searchRoot, baseDir) {
		return []string{filepath.ToSlash(relativePattern)}
	}
	if rel, ok := relativeGlobFromSearchRoot(filepath.FromSlash(pattern), searchPath); ok {
		return []string{rel}
	}
	return nil
}

func relativeGlobFromSearchRoot(pattern, searchPath string) (string, bool) {
	searchRoot := searchPath
	if info, err := os.Stat(searchRoot); err == nil && !info.IsDir() {
		searchRoot = filepath.Dir(searchRoot)
	}
	rel, err := filepath.Rel(searchRoot, pattern)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func mustRel(base, target string) string {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." {
		return ""
	}
	return rel
}

func isPathPrefix(path, prefix string) bool {
	rel, err := filepath.Rel(prefix, path)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)))
}
