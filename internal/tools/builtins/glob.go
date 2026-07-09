package builtins

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/processutil"
	"github.com/jaylen/karsa/internal/tools"
)

// GlobTool finds files by glob patterns.
type GlobTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *GlobTool) Name() string {
	return "Glob"
}

// Description returns a description of the tool.
func (t *GlobTool) Description(ctx context.Context) (string, error) {
	return `- Fast file pattern matching tool that works with any codebase size
- Supports glob patterns like "**/*.js" or "src/**/*.ts"
- Returns matching file paths sorted by modification time
- Use this tool when you need to find files by name patterns
- When you are doing an open ended search that may require multiple rounds of globbing and grepping, use the Agent tool instead`, nil
}

// Category returns the tool category.
func (t *GlobTool) Category() tools.ToolCategory {
	return tools.CategoryFile
}

// Call finds files matching the pattern.
func (t *GlobTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}
	if ctx == nil {
		ctx = context.Background()
	}

	pattern, ok := input["pattern"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: pattern")
	}
	patternStr, ok := pattern.(string)
	if !ok {
		return nil, fmt.Errorf("parameter 'pattern' must be a string")
	}

	workingDir := expandPath(".", opts.WorkingDir)

	// Optional path parameter (default: current working directory)
	pathStr := workingDir
	if path, ok := input["path"].(string); ok && path != "" {
		pathStr = expandPath(path, opts.WorkingDir)
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: "Searching for files", Percent: 10})
	}

	startTime := time.Now()

	spec := prepareGlobSearch(patternStr, pathStr)

	// Validate the provided path even when an absolute glob pattern supplies
	// its own search root; this matches the input contract for path.
	info, err := os.Stat(pathStr)
	if err != nil {
		if os.IsNotExist(err) {
			return tools.NewToolError(fmt.Sprintf("Directory not found: %s", pathStr)), nil
		}
		return tools.NewToolError(fmt.Sprintf("Error accessing path: %v", err)), nil
	}
	if !info.IsDir() {
		return tools.NewToolError(fmt.Sprintf("Path is not a directory: %s", pathStr)), nil
	}

	if spec.searchDir != pathStr {
		info, err := os.Stat(spec.searchDir)
		if err != nil {
			if os.IsNotExist(err) {
				return tools.NewToolError(fmt.Sprintf("Directory not found: %s", spec.searchDir)), nil
			}
			return tools.NewToolError(fmt.Sprintf("Error accessing path: %v", err)), nil
		}
		if !info.IsDir() {
			return tools.NewToolError(fmt.Sprintf("Path is not a directory: %s", spec.searchDir)), nil
		}
	}

	const maxResults = 100
	matches, truncated, err := findGlobMatches(ctx, spec, workingDir, maxResults, globSearchOptionsFromEnv())
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return tools.NewToolError("Search canceled"), nil
		}
		return tools.NewToolError(fmt.Sprintf("Error searching for files: %v", err)), nil
	}

	duration := time.Since(startTime)

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "Search complete", Percent: 100})
	}

	result := map[string]interface{}{
		"durationMs": duration.Milliseconds(),
		"numFiles":   len(matches),
		"filenames":  matches,
		"path":       spec.searchDir,
		"truncated":  truncated,
	}

	return tools.NewToolResult(result), nil
}

// Schema returns the JSON schema for the tool's input.
func (t *GlobTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"pattern": map[string]interface{}{
				"type":        "string",
				"description": "The glob pattern to match files against",
			},
			"path": map[string]interface{}{
				"type":        "string",
				"description": `The directory to search in. If not specified, the current working directory will be used. IMPORTANT: Omit this field to use the default directory. DO NOT enter "undefined" or "null" - simply omit it for the default behavior. Must be a valid directory path if provided.`,
			},
		},
		"required": []string{"pattern"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *GlobTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *GlobTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return searchPermissionSpec(input, workingDir)
}

type globSearchSpec struct {
	searchDir string
	pattern   string
}

type globSearchOptions struct {
	hidden   bool
	noIgnore bool
}

type globFileMatch struct {
	outputPath string
	modTime    time.Time
}

func prepareGlobSearch(pattern, cwd string) globSearchSpec {
	spec := globSearchSpec{
		searchDir: cwd,
		pattern:   filepath.ToSlash(pattern),
	}
	if filepath.IsAbs(pattern) {
		baseDir, relativePattern := extractGlobBaseDirectory(pattern)
		if baseDir != "" {
			spec.searchDir = filepath.Clean(baseDir)
			spec.pattern = filepath.ToSlash(relativePattern)
		}
	}
	return spec
}

func extractGlobBaseDirectory(pattern string) (string, string) {
	firstGlob := strings.IndexAny(pattern, "*?[{")
	if firstGlob == -1 {
		return filepath.Dir(pattern), filepath.Base(pattern)
	}

	staticPrefix := pattern[:firstGlob]
	lastSep := strings.LastIndexAny(staticPrefix, `/\`)
	if lastSep == -1 {
		return "", pattern
	}

	baseDir := staticPrefix[:lastSep]
	relativePattern := pattern[lastSep+1:]
	if baseDir == "" && lastSep == 0 {
		baseDir = string(filepath.Separator)
	}
	if len(baseDir) == 2 && baseDir[1] == ':' {
		baseDir += string(filepath.Separator)
	}
	return baseDir, relativePattern
}

func globSearchOptionsFromEnv() globSearchOptions {
	return globSearchOptions{
		hidden:   envTruthyDefaultTrue("KARSA_GLOB_HIDDEN"),
		noIgnore: envTruthyDefaultTrue("KARSA_GLOB_NO_IGNORE"),
	}
}

func envTruthyDefaultTrue(name string) bool {
	value, ok := os.LookupEnv(name)
	if !ok || strings.TrimSpace(value) == "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

func findGlobMatches(ctx context.Context, spec globSearchSpec, workingDir string, limit int, options globSearchOptions) ([]string, bool, error) {
	matches, truncated, err := findGlobMatchesWithRipgrep(ctx, spec, workingDir, limit, options)
	if err == nil {
		return matches, truncated, nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, false, err
	}
	return findGlobMatchesWithWalk(ctx, spec, workingDir, limit, options)
}

func findGlobMatchesWithRipgrep(ctx context.Context, spec globSearchSpec, workingDir string, limit int, options globSearchOptions) ([]string, bool, error) {
	rgPath, err := resolveRipgrep()
	if err != nil {
		return nil, false, err
	}

	args := []string{
		"--files",
		"--glob", spec.pattern,
		"--sort=modified",
		"--no-messages",
		"--no-config",
	}
	if options.noIgnore {
		args = append(args, "--no-ignore")
	}
	if options.hidden {
		args = append(args, "--hidden")
	} else {
		args = append(args, "--glob", "!**/.*")
	}
	args = append(args, "--", ".")

	matches, truncated, stderr, err := runGlobRipgrepOnce(ctx, rgPath, args, spec.searchDir, workingDir, limit, options)
	if err == nil {
		return matches, truncated, nil
	}
	// On EAGAIN, retry with single-threaded mode.
	if stderr != "" && isEAGAINError(stderr) {
		log.Printf("[karsa] rg EAGAIN detected, retrying with -j 1")
		retryArgs := append([]string{"-j", "1"}, args...)
		matches, truncated, _, err = runGlobRipgrepOnce(ctx, rgPath, retryArgs, spec.searchDir, workingDir, limit, options)
		return matches, truncated, err
	}
	return matches, truncated, err
}

func runGlobRipgrepOnce(ctx context.Context, rgPath string, args []string, searchDir, workingDir string, limit int, options globSearchOptions) ([]string, bool, string, error) {
	timeout := ripgrepTimeoutDuration()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, rgPath, args...)
	cmd.Dir = searchDir
	processutil.ConfigureBackgroundProcess(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return nil, false, stderr.String(), err
	}

	var matches []string
	truncated := false
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		absPath := line
		if !filepath.IsAbs(absPath) {
			absPath = filepath.Join(searchDir, filepath.FromSlash(line))
		}
		if !options.hidden {
			relPath, err := filepath.Rel(searchDir, absPath)
			if err == nil && globPathHasHiddenSegment(filepath.ToSlash(relPath)) {
				continue
			}
		}
		matches = append(matches, globOutputPath(absPath, workingDir))
		if len(matches) > limit {
			truncated = true
			cancel()
			break
		}
	}

	scanErr := scanner.Err()
	waitErr := cmd.Wait()
	if scanErr != nil && !(truncated && runCtx.Err() != nil) {
		return nil, false, stderr.String(), scanErr
	}
	if waitErr != nil {
		if truncated && runCtx.Err() != nil {
			return matches[:limit], true, stderr.String(), nil
		}
		// Timeout with partial results: return them.
		if runCtx.Err() != nil && len(matches) > 0 {
			return matches, true, stderr.String(), nil
		}
		if ctx.Err() != nil {
			return nil, false, stderr.String(), ctx.Err()
		}
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			switch exitErr.ExitCode() {
			case 1:
				if len(matches) > limit {
					return matches[:limit], true, stderr.String(), nil
				}
				return matches, false, stderr.String(), nil
			}
		}
		errText := strings.TrimSpace(stderr.String())
		if errText != "" {
			return nil, false, stderr.String(), fmt.Errorf("ripgrep failed: %w: %s", waitErr, errText)
		}
		return nil, false, stderr.String(), waitErr
	}
	if len(matches) > limit {
		return matches[:limit], true, stderr.String(), nil
	}
	return matches, truncated, stderr.String(), nil
}

func findGlobMatchesWithWalk(ctx context.Context, spec globSearchSpec, workingDir string, limit int, options globSearchOptions) ([]string, bool, error) {
	var matches []globFileMatch
	err := filepath.WalkDir(spec.searchDir, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil // Skip inaccessible files
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		relPath, err := filepath.Rel(spec.searchDir, filePath)
		if err != nil {
			return nil
		}
		relPath = filepath.ToSlash(relPath)

		if relPath != "." && !options.hidden && globPathHasHiddenSegment(relPath) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if entry.IsDir() {
			return nil
		}

		if !globPatternMatches(spec.pattern, relPath) {
			return nil
		}

		info, err := entry.Info()
		if err != nil {
			return nil
		}
		matches = append(matches, globFileMatch{
			outputPath: globOutputPath(filePath, workingDir),
			modTime:    info.ModTime(),
		})
		return nil
	})
	if err != nil {
		return nil, false, err
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].modTime.Equal(matches[j].modTime) {
			return matches[i].outputPath < matches[j].outputPath
		}
		return matches[i].modTime.Before(matches[j].modTime)
	})

	truncated := len(matches) > limit
	if truncated {
		matches = matches[:limit]
	}
	filenames := make([]string, len(matches))
	for i, match := range matches {
		filenames[i] = match.outputPath
	}
	return filenames, truncated, nil
}

func globOutputPath(absPath, workingDir string) string {
	absPath = filepath.Clean(absPath)
	if workingDir != "" {
		if rel, err := filepath.Rel(workingDir, absPath); err == nil && rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".." && !filepath.IsAbs(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(absPath)
}

func globPathHasHiddenSegment(path string) bool {
	for _, part := range strings.Split(path, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

func globPatternMatches(pattern, relPath string) bool {
	pattern = normalizeGlobPattern(pattern)
	relPath = normalizeGlobPattern(relPath)

	if pattern == relPath {
		return true
	}

	if !strings.Contains(pattern, "/") {
		matched, err := pathpkg.Match(pattern, pathpkg.Base(relPath))
		return err == nil && matched
	}

	patternParts := splitGlobPath(pattern)
	pathParts := splitGlobPath(relPath)
	return matchGlobParts(patternParts, pathParts)
}

func normalizeGlobPattern(value string) string {
	value = filepath.ToSlash(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "./")
	if value == "." {
		return ""
	}
	return value
}

func splitGlobPath(value string) []string {
	value = strings.Trim(value, "/")
	if value == "" {
		return nil
	}
	return strings.Split(value, "/")
}

func matchGlobParts(patternParts, pathParts []string) bool {
	if len(patternParts) == 0 {
		return len(pathParts) == 0
	}

	if patternParts[0] == "**" {
		if len(patternParts) == 1 {
			return true
		}
		for i := 0; i <= len(pathParts); i++ {
			if matchGlobParts(patternParts[1:], pathParts[i:]) {
				return true
			}
		}
		return false
	}

	if len(pathParts) == 0 {
		return false
	}

	matched, err := pathpkg.Match(patternParts[0], pathParts[0])
	if err != nil || !matched {
		return false
	}
	return matchGlobParts(patternParts[1:], pathParts[1:])
}
