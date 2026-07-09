package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/jaylen/karsa/internal/pathguard"
	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/tools/filestate"
)

const (
	utf8BOM = "\ufeff"
	maxInt  = int(^uint(0) >> 1)
)

var editFileLocks sync.Map

// FileEditTool edits files with string replacements.
type FileEditTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *FileEditTool) Name() string {
	return "Edit"
}

// Description returns a description of the tool.
func (t *FileEditTool) Description(ctx context.Context) (string, error) {
	return `Performs string replacements in files.

Usage:
- Use Read first when editing existing files so old_string is copied from the current file contents.
- In normal chat execution, editing an existing file fails if the file was not read first or changed after it was read.
- old_string is matched against the file contents. Exact matches are tried first; if that fails, the tool tries conservative whitespace, indentation, escaping, and context-anchor fallbacks.
- ALWAYS prefer editing existing files in the codebase. NEVER write new files unless explicitly required.
- Only use emojis if the user explicitly requests it. Avoid adding emojis to files unless asked.
- The edit will FAIL if old_string matches multiple locations and replace_all is false. Provide more surrounding context to make it unique, or use replace_all to change every matching instance.
- Use replace_all for replacing or renaming strings across the file.
- To create a new file, set old_string to an empty string and new_string to the desired file contents.`, nil
}

// Category returns the tool category.
func (t *FileEditTool) Category() tools.ToolCategory {
	return tools.CategoryFile
}

// Call performs the file edit.
func (t *FileEditTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}

	filePath, ok := stringInput(input, "file_path", "filePath")
	if !ok {
		return nil, fmt.Errorf("missing required parameter: file_path")
	}

	filePathStr := pathguard.ExpandPath(filePath, opts.WorkingDir)

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "status", Message: "Editing file", Percent: 10})
	}

	result, err := t.applyReplace(filePathStr, input, opts)
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}

	if opts.OnProgress != nil {
		opts.OnProgress(&tools.ProgressEvent{Type: "progress", Message: "Edit complete", Percent: 100})
	}

	return result, nil
}

func (t *FileEditTool) applyReplace(filePath string, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	oldString, ok := stringInput(input, "old_string", "oldString")
	if !ok {
		return nil, fmt.Errorf("missing required parameter: old_string")
	}
	newString, ok := stringInput(input, "new_string", "newString")
	if !ok {
		return nil, fmt.Errorf("missing required parameter: new_string")
	}
	replaceAll := boolInput(input, "replace_all", "replaceAll")

	if oldString == newString {
		return nil, fmt.Errorf("no changes to apply: old_string and new_string are identical")
	}

	mu := lockForEditFile(filePath)
	mu.Lock()
	defer mu.Unlock()

	info, statErr := os.Stat(filePath)
	if statErr == nil && info.IsDir() {
		return nil, fmt.Errorf("path is a directory, not a file: %s", filePath)
	}
	if statErr != nil && !os.IsNotExist(statErr) {
		return nil, fmt.Errorf("error accessing file: %v", statErr)
	}

	existed := statErr == nil
	mode := os.FileMode(0644)
	contentOld := ""
	hadBOM := false
	if existed {
		mode = info.Mode().Perm()
		contentBytes, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("error reading file: %v", err)
		}
		contentOld, hadBOM = splitBOM(string(contentBytes))
	}
	if existed && oldString != "" {
		if state, ok := filestate.FromContext(opts.Context); ok {
			if err := state.RequireObservedText(filePath, contentOld, stringWithExistingLineEnding(contentOld, oldString), replaceAll); err != nil {
				return nil, err
			}
		}
	}

	var contentNew string
	replacements := 1
	strategy := "create"
	if oldString == "" {
		nextContent, newHasBOM := splitBOM(newString)
		hadBOM = hadBOM || newHasBOM
		contentNew = nextContent
	} else {
		if !existed {
			return nil, fmt.Errorf("file not found: %s", filePath)
		}
		ending := detectLineEnding(contentOld)
		oldNormalized := convertToLineEnding(normalizeLineEndings(oldString), ending)
		newNormalized := convertToLineEnding(normalizeLineEndings(newString), ending)
		if oldNormalized == newNormalized {
			return nil, fmt.Errorf("no changes to apply: old_string and new_string normalize to the same text")
		}
		var err error
		contentNew, replacements, strategy, err = replaceContent(contentOld, oldNormalized, newNormalized, replaceAll)
		if err != nil {
			return nil, err
		}
		contentNew, hadBOM = splitBOMWithExisting(contentNew, hadBOM)
	}

	if contentNew == contentOld {
		return nil, fmt.Errorf("no changes to apply: edited file would match the original exactly")
	}

	if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
		return nil, fmt.Errorf("error creating directory: %v", err)
	}

	writeContent := contentNew
	if hadBOM {
		writeContent = utf8BOM + writeContent
	}
	if err := os.WriteFile(filePath, []byte(writeContent), mode); err != nil {
		return nil, fmt.Errorf("error writing file: %v", err)
	}
	fileHash, err := recordFileWrite(opts, filePath)
	if err != nil {
		return nil, fmt.Errorf("error recording file state: %v", err)
	}

	action := "edited"
	if !existed {
		action = "created"
	}
	verificationPending := filestate.ShouldRequireVerification(filePath)
	resultText := fmt.Sprintf("File %s successfully", action)
	if verificationPending {
		resultText += "; verification is pending for this change"
	}
	output := map[string]interface{}{
		"success":              true,
		"file_path":            filePath,
		"action":               action,
		"created":              !existed,
		"replace_all":          replaceAll,
		"replacements":         replacements,
		"strategy":             strategy,
		"file_hash":            fileHash,
		"verification_pending": verificationPending,
		"result":               resultText,
	}
	return tools.NewToolResult(output), nil
}

// Schema returns the JSON schema for the tool's input.
func (t *FileEditTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"file_path": map[string]interface{}{
				"type":        "string",
				"description": "The path to the file to edit",
			},
			"old_string": map[string]interface{}{
				"type":        "string",
				"description": "The text to replace. Use an empty string to create a new file or replace the whole file contents.",
			},
			"new_string": map[string]interface{}{
				"type":        "string",
				"description": "The text to replace old_string with",
			},
			"replace_all": map[string]interface{}{
				"type":        "boolean",
				"description": "Replace all occurrences of old_string. Defaults to false.",
				"default":     false,
			},
		},
		"required": []string{"file_path", "old_string", "new_string"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns false.
func (t *FileEditTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return false
}

func (t *FileEditTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return filePermissionSpec(tools.PermissionClassBuiltinFileEdit, input, workingDir)
}

func stringInput(input map[string]interface{}, keys ...string) (string, bool) {
	for _, key := range keys {
		if v, ok := input[key].(string); ok {
			return v, true
		}
	}
	return "", false
}

func boolInput(input map[string]interface{}, keys ...string) bool {
	for _, key := range keys {
		switch v := input[key].(type) {
		case bool:
			return v
		case string:
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "true", "1", "yes", "y":
				return true
			}
		}
	}
	return false
}

func lockForEditFile(filePath string) *sync.Mutex {
	key := filepath.Clean(filePath)
	actual, _ := editFileLocks.LoadOrStore(key, &sync.Mutex{})
	return actual.(*sync.Mutex)
}

func splitBOM(content string) (string, bool) {
	if strings.HasPrefix(content, utf8BOM) {
		return strings.TrimPrefix(content, utf8BOM), true
	}
	return content, false
}

func splitBOMWithExisting(content string, hadBOM bool) (string, bool) {
	withoutBOM, newHasBOM := splitBOM(content)
	return withoutBOM, hadBOM || newHasBOM
}

func normalizeLineEndings(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

func detectLineEnding(text string) string {
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func convertToLineEnding(text string, ending string) string {
	if ending != "\r\n" {
		return text
	}
	return strings.ReplaceAll(text, "\n", "\r\n")
}

func stringWithExistingLineEnding(content string, text string) string {
	return convertToLineEnding(normalizeLineEndings(text), detectLineEnding(content))
}

type editReplacer func(content string, find string) []string

func replaceContent(content string, oldString string, newString string, replaceAll bool) (string, int, string, error) {
	if oldString == newString {
		return "", 0, "", fmt.Errorf("no changes to apply: old_string and new_string are identical")
	}
	notFound := true
	replacers := []struct {
		name string
		fn   editReplacer
	}{
		{"exact", simpleReplacer},
		{"line_trimmed", lineTrimmedReplacer},
		{"block_anchor", blockAnchorReplacer},
		{"whitespace_normalized", whitespaceNormalizedReplacer},
		{"indentation_flexible", indentationFlexibleReplacer},
		{"escape_normalized", escapeNormalizedReplacer},
		{"trimmed_boundary", trimmedBoundaryReplacer},
		{"context_aware", contextAwareReplacer},
	}

	for _, replacer := range replacers {
		seen := make(map[string]struct{})
		for _, search := range replacer.fn(content, oldString) {
			if search == "" {
				continue
			}
			if _, ok := seen[search]; ok {
				continue
			}
			seen[search] = struct{}{}
			count := strings.Count(content, search)
			if count == 0 {
				continue
			}
			notFound = false
			if replaceAll {
				return strings.ReplaceAll(content, search, newString), count, replacer.name, nil
			}
			if count > 1 {
				continue
			}
			return strings.Replace(content, search, newString, 1), 1, replacer.name, nil
		}
	}

	if notFound {
		return "", 0, "", fmt.Errorf("could not find old_string in the file. It must match the file contents, including whitespace and indentation")
	}
	return "", 0, "", fmt.Errorf("found multiple matches for old_string. Provide more surrounding context to make the match unique, or set replace_all to true")
}

func simpleReplacer(_ string, find string) []string {
	return []string{find}
}

func lineTrimmedReplacer(content string, find string) []string {
	originalLines := strings.Split(content, "\n")
	searchLines := strings.Split(find, "\n")
	searchLines = dropFinalEmptyLine(searchLines)
	if len(searchLines) == 0 || len(searchLines) > len(originalLines) {
		return nil
	}
	var matches []string
	for i := 0; i <= len(originalLines)-len(searchLines); i++ {
		match := true
		for j := range searchLines {
			if strings.TrimSpace(originalLines[i+j]) != strings.TrimSpace(searchLines[j]) {
				match = false
				break
			}
		}
		if match {
			matches = append(matches, strings.Join(originalLines[i:i+len(searchLines)], "\n"))
		}
	}
	return matches
}

func blockAnchorReplacer(content string, find string) []string {
	originalLines := strings.Split(content, "\n")
	searchLines := dropFinalEmptyLine(strings.Split(find, "\n"))
	if len(searchLines) < 3 {
		return nil
	}

	firstLine := strings.TrimSpace(searchLines[0])
	lastLine := strings.TrimSpace(searchLines[len(searchLines)-1])
	type candidate struct {
		start int
		end   int
		score float64
	}
	var candidates []candidate
	for i := 0; i < len(originalLines); i++ {
		if strings.TrimSpace(originalLines[i]) != firstLine {
			continue
		}
		for j := i + 2; j < len(originalLines); j++ {
			if strings.TrimSpace(originalLines[j]) == lastLine {
				candidates = append(candidates, candidate{
					start: i,
					end:   j,
					score: middleLineSimilarity(originalLines[i:j+1], searchLines),
				})
				break
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	if len(candidates) == 1 && candidates[0].score >= 0 {
		c := candidates[0]
		return []string{strings.Join(originalLines[c.start:c.end+1], "\n")}
	}
	best := candidate{score: -1}
	for _, c := range candidates {
		if c.score > best.score {
			best = c
		}
	}
	if best.score >= 0.3 {
		return []string{strings.Join(originalLines[best.start:best.end+1], "\n")}
	}
	return nil
}

func whitespaceNormalizedReplacer(content string, find string) []string {
	normalize := func(text string) string {
		return strings.Join(strings.Fields(text), " ")
	}
	normalizedFind := normalize(find)
	if normalizedFind == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	var matches []string
	for _, line := range lines {
		normalizedLine := normalize(line)
		if normalizedLine == normalizedFind {
			matches = append(matches, line)
			continue
		}
		if strings.Contains(normalizedLine, normalizedFind) {
			if match := whitespaceFlexibleSubstring(line, find); match != "" {
				matches = append(matches, match)
			}
		}
	}

	findLines := strings.Split(find, "\n")
	if len(findLines) > 1 {
		for i := 0; i <= len(lines)-len(findLines); i++ {
			block := strings.Join(lines[i:i+len(findLines)], "\n")
			if normalize(block) == normalizedFind {
				matches = append(matches, block)
			}
		}
	}
	return matches
}

func indentationFlexibleReplacer(content string, find string) []string {
	removeIndentation := func(text string) string {
		lines := strings.Split(text, "\n")
		minIndent := maxInt
		for _, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			indent := leadingWhitespaceLen(line)
			if indent < minIndent {
				minIndent = indent
			}
		}
		if minIndent == maxInt || minIndent == 0 {
			return text
		}
		out := make([]string, len(lines))
		for i, line := range lines {
			if strings.TrimSpace(line) == "" {
				out[i] = line
				continue
			}
			if len(line) >= minIndent {
				out[i] = line[minIndent:]
			} else {
				out[i] = strings.TrimLeft(line, " \t")
			}
		}
		return strings.Join(out, "\n")
	}
	normalizedFind := removeIndentation(find)
	contentLines := strings.Split(content, "\n")
	findLines := strings.Split(find, "\n")
	if len(findLines) == 0 || len(findLines) > len(contentLines) {
		return nil
	}
	var matches []string
	for i := 0; i <= len(contentLines)-len(findLines); i++ {
		block := strings.Join(contentLines[i:i+len(findLines)], "\n")
		if removeIndentation(block) == normalizedFind {
			matches = append(matches, block)
		}
	}
	return matches
}

func escapeNormalizedReplacer(content string, find string) []string {
	unescapedFind := unescapeEditString(find)
	var matches []string
	if strings.Contains(content, unescapedFind) {
		matches = append(matches, unescapedFind)
	}
	lines := strings.Split(content, "\n")
	findLines := strings.Split(unescapedFind, "\n")
	if len(findLines) == 0 || len(findLines) > len(lines) {
		return matches
	}
	for i := 0; i <= len(lines)-len(findLines); i++ {
		block := strings.Join(lines[i:i+len(findLines)], "\n")
		if unescapeEditString(block) == unescapedFind {
			matches = append(matches, block)
		}
	}
	return matches
}

func trimmedBoundaryReplacer(content string, find string) []string {
	trimmedFind := strings.TrimSpace(find)
	if trimmedFind == "" || trimmedFind == find {
		return nil
	}
	var matches []string
	if strings.Contains(content, trimmedFind) {
		matches = append(matches, trimmedFind)
	}
	lines := strings.Split(content, "\n")
	findLines := strings.Split(find, "\n")
	for i := 0; i <= len(lines)-len(findLines); i++ {
		block := strings.Join(lines[i:i+len(findLines)], "\n")
		if strings.TrimSpace(block) == trimmedFind {
			matches = append(matches, block)
		}
	}
	return matches
}

func contextAwareReplacer(content string, find string) []string {
	findLines := dropFinalEmptyLine(strings.Split(find, "\n"))
	if len(findLines) < 3 {
		return nil
	}
	contentLines := strings.Split(content, "\n")
	firstLine := strings.TrimSpace(findLines[0])
	lastLine := strings.TrimSpace(findLines[len(findLines)-1])
	var matches []string
	for i := 0; i < len(contentLines); i++ {
		if strings.TrimSpace(contentLines[i]) != firstLine {
			continue
		}
		for j := i + 2; j < len(contentLines); j++ {
			if strings.TrimSpace(contentLines[j]) != lastLine {
				continue
			}
			blockLines := contentLines[i : j+1]
			if len(blockLines) == len(findLines) && trimmedLineRatio(blockLines, findLines) >= 0.5 {
				matches = append(matches, strings.Join(blockLines, "\n"))
			}
			break
		}
	}
	return matches
}

func dropFinalEmptyLine(lines []string) []string {
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		return lines[:len(lines)-1]
	}
	return lines
}

func middleLineSimilarity(actual []string, search []string) float64 {
	actualMiddle := len(actual) - 2
	searchMiddle := len(search) - 2
	linesToCheck := actualMiddle
	if searchMiddle < linesToCheck {
		linesToCheck = searchMiddle
	}
	if linesToCheck <= 0 {
		return 1
	}
	var score float64
	for i := 1; i <= linesToCheck; i++ {
		a := strings.TrimSpace(actual[i])
		b := strings.TrimSpace(search[i])
		maxLen := len(a)
		if len(b) > maxLen {
			maxLen = len(b)
		}
		if maxLen == 0 {
			continue
		}
		score += 1 - float64(levenshtein(a, b))/float64(maxLen)
	}
	return score / float64(linesToCheck)
}

func trimmedLineRatio(actual []string, search []string) float64 {
	total := 0
	matched := 0
	for i := 1; i < len(actual)-1 && i < len(search)-1; i++ {
		a := strings.TrimSpace(actual[i])
		b := strings.TrimSpace(search[i])
		if a == "" && b == "" {
			continue
		}
		total++
		if a == b {
			matched++
		}
	}
	if total == 0 {
		return 1
	}
	return float64(matched) / float64(total)
}

func levenshtein(a string, b string) int {
	ar := []rune(a)
	br := []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	prev := make([]int, len(br)+1)
	curr := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		curr[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 0
			if ar[i-1] != br[j-1] {
				cost = 1
			}
			curr[j] = minInt(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(br)]
}

func minInt(values ...int) int {
	if len(values) == 0 {
		return 0
	}
	min := values[0]
	for _, v := range values[1:] {
		if v < min {
			min = v
		}
	}
	return min
}

func leadingWhitespaceLen(s string) int {
	count := 0
	for _, r := range s {
		if r != ' ' && r != '\t' {
			break
		}
		count += utf8.RuneLen(r)
	}
	return count
}

func whitespaceFlexibleSubstring(line string, find string) string {
	words := strings.Fields(find)
	if len(words) == 0 {
		return ""
	}
	parts := make([]string, 0, len(words))
	for _, word := range words {
		parts = append(parts, regexp.QuoteMeta(word))
	}
	re, err := regexp.Compile(strings.Join(parts, `\s+`))
	if err != nil {
		return ""
	}
	return re.FindString(line)
}

func unescapeEditString(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			out.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			out.WriteByte('\n')
		case 't':
			out.WriteByte('\t')
		case 'r':
			out.WriteByte('\r')
		case '\n':
			out.WriteByte('\n')
		case '\'', '"', '`', '\\', '$':
			out.WriteByte(s[i])
		default:
			out.WriteByte('\\')
			out.WriteByte(s[i])
		}
	}
	return out.String()
}
