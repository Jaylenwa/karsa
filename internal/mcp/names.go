package mcp

import (
	"fmt"
	"strings"
	"unicode"
)

const maxToolNameLen = 64

func safeToolName(serverName, toolName string, used map[string]int) string {
	server := safeSegment(serverName)
	tool := safeSegment(toolName)
	base := "mcp__" + server + "__" + tool
	if len(base) > maxToolNameLen {
		limit := maxToolNameLen - len("mcp____") - len(server)
		if limit < 8 {
			serverLimit := maxToolNameLen - len("mcp____") - 8
			if serverLimit < 1 {
				serverLimit = 1
			}
			server = trimASCII(server, serverLimit)
			limit = maxToolNameLen - len("mcp____") - len(server)
		}
		tool = trimASCII(tool, limit)
		base = "mcp__" + server + "__" + tool
	}
	if used == nil {
		return base
	}
	count := used[base]
	used[base] = count + 1
	if count == 0 {
		return base
	}
	suffix := fmt.Sprintf("_%d", count+1)
	head := base
	if len(head)+len(suffix) > maxToolNameLen {
		head = trimASCII(head, maxToolNameLen-len(suffix))
	}
	return head + suffix
}

func safeSegment(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "unnamed"
	}
	var b strings.Builder
	lastSep := false
	for _, r := range value {
		ok := r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r)
		if ok && r <= unicode.MaxASCII {
			b.WriteRune(r)
			lastSep = false
			continue
		}
		if !lastSep {
			b.WriteByte('_')
			lastSep = true
		}
	}
	out := strings.Trim(b.String(), "_-")
	if out == "" {
		return "unnamed"
	}
	return out
}

func trimASCII(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(value) <= limit {
		return value
	}
	return strings.TrimRight(value[:limit], "_-")
}
