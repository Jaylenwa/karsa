package agent

import (
	"strings"
	"unicode"
)

// abortTriggers is a set of phrases that trigger an abort.
var abortTriggers = map[string]bool{
	// English single words
	"stop":      true,
	"abort":     true,
	"cancel":    true,
	"interrupt": true,
	"wait":      true,
	"exit":      true,
	"halt":      true,
	"enough":    true,
	// English phrases
	"stop it":                 true,
	"stop that":               true,
	"stop what you're doing":  true,
	"stop what you are doing": true,
	"don't do that":           true,
	"dont do that":            true,
	"please stop":             true,
	"never mind":              true,
	"nevermind":               true,
	"cancel that":             true,
	"forget it":               true,
	"let me stop you":         true,
	"hold on":                 true,
	"wait a minute":           true,
	"hold up":                 true,
	// Chinese
	"中止": true,
	"停止": true,
	"停":  true,
	// Japanese
	"やめて": true,
	"止めて": true,
	// Russian
	"остановись": true,
	"останови":   true,
	"стоп":       true,
	"прекрати":   true,
	// German
	"anhalten": true,
	"aufhören": true,
	"stopp":    true,
	// Romanian
	"pare": true,
}

// commandTriggers maps command forms (starting with /) to true.
var commandTriggers = map[string]bool{
	"/stop":      true,
	"/abort":     true,
	"/cancel":    true,
	"/interrupt": true,
}

// normalizeText normalizes input for comparison.
func normalizeText(text string) string {
	return strings.ToLower(strings.TrimSpace(text))
}

// trimTrailingPunctuation removes trailing punctuation from text.
func trimTrailingPunctuation(text string) string {
	return strings.TrimRight(text, "!.?，,。;；:：\"'…")
}

// ExtractStopCommand extracts stop command components.
// Returns (isStop, targetChatID).
func ExtractStopCommand(text string) (isStop bool, targetChatID string) {
	if text == "" {
		return false, ""
	}

	normalized := normalizeText(text)
	trimmed := trimTrailingPunctuation(normalized)

	// Check direct triggers
	if abortTriggers[trimmed] {
		return true, ""
	}

	// Check command forms
	if commandTriggers[trimmed] {
		return true, ""
	}

	// Handle "/stop@chatid" style targeting
	if strings.HasPrefix(trimmed, "/stop@") {
		targetChatID = strings.TrimPrefix(trimmed, "/stop@")
		return true, targetChatID
	}

	// Handle "stop@chatid" (without leading slash)
	if strings.HasPrefix(trimmed, "stop@") {
		targetChatID = strings.TrimPrefix(trimmed, "stop@")
		// Remove any leading punctuation on target
		targetChatID = strings.TrimLeftFunc(targetChatID, unicode.IsPunct)
		targetChatID = strings.TrimSpace(targetChatID)
		return true, targetChatID
	}

	return false, ""
}
