package skills

import (
	"regexp"
	"strings"
)

// ParsedFrontmatter holds parsed key-value pairs from frontmatter
type ParsedFrontmatter map[string]string

var frontmatterRegex = regexp.MustCompile(`(?m)^([a-zA-Z][a-zA-Z_-]*):\s*(.+)$`)
var frontmatterDelimRegex = regexp.MustCompile(`(?s)^---\s*\n(.*?)\n---\s*\n?`)

// ParseFrontmatter extracts frontmatter from markdown content
// Returns frontmatter map and content body (without frontmatter delimiters)
func ParseFrontmatter(content string) (ParsedFrontmatter, string, error) {
	matches := frontmatterDelimRegex.FindStringSubmatch(content)
	if len(matches) < 2 {
		// No frontmatter found, return empty frontmatter and full content
		return ParsedFrontmatter{}, content, nil
	}

	frontmatterBlock := matches[1] // First (and only) capture group
	result := make(ParsedFrontmatter)

	lines := strings.Split(frontmatterBlock, "\n")
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			break
		}
		kv := frontmatterRegex.FindStringSubmatch(line)
		if kv == nil {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(kv[1]))
		value := strings.TrimSpace(kv[2])
		result[key] = value
	}

	// Find where frontmatter ends and content begins
	// The frontmatterDelimRegex already matched from first --- to second ---,
	// so we need to find the second --- to calculate content start
	firstIdx := strings.Index(content, "---\n")
	if firstIdx == -1 {
		firstIdx = strings.Index(content, "---\r\n")
	}
	if firstIdx == -1 {
		return result, "", nil
	}
	// Find the second --- (after the first one)
	afterFirst := firstIdx + 4
	secondIdx := strings.Index(content[afterFirst:], "---\n")
	if secondIdx == -1 {
		secondIdx = strings.Index(content[afterFirst:], "---\r\n")
	}
	if secondIdx == -1 {
		return result, "", nil
	}
	// Content starts after the second ---
	idx := afterFirst + secondIdx
	after := idx + 4
	for after < len(content) && (content[after] == '\n' || content[after] == '\r') {
		after++
	}
	return result, content[after:], nil
}

// ParseBoolean parses a boolean frontmatter value
func ParseBoolean(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return value == "true" || value == "yes" || value == "1"
}

// ParseCommaList parses a comma-separated list
func ParseCommaList(value string) []string {
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

// ParsePaths parses the paths field, removing /** suffix
func ParsePaths(value string) []string {
	patterns := ParseCommaList(value)
	if len(patterns) == 0 {
		return nil
	}

	// Filter out empty patterns and ** (match-all)
	filtered := make([]string, 0, len(patterns))
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" || p == "**" {
			continue
		}
		// Remove /** suffix
		p = strings.TrimSuffix(p, "/**")
		if p != "" {
			filtered = append(filtered, p)
		}
	}

	if len(filtered) == 0 {
		return nil
	}
	return filtered
}

// ParseAllowedTools parses the allowed-tools field
func ParseAllowedTools(value string) []string {
	return ParseCommaList(value)
}

// ParseArguments parses the arguments field
func ParseArguments(value string) []string {
	return ParseCommaList(value)
}
