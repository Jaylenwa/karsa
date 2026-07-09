package token

import (
	"unicode/utf8"
)

// CharsPerToken is the default character-to-token ratio for Latin/ASCII text.
// Most LLM tokenizers encode Latin text as roughly 1 token per 4 characters.
const CharsPerToken = 4

// ToolResultCharsPerToken is the character-to-token ratio for tool result content.
// JSON, code, and command output in tool results tokenizes denser than natural
// language, so we use a more conservative ratio than CharsPerToken. The value 2
// proved too aggressive in practice — tool-heavy histories (many large Read/Grep
// results) over-estimated by ~50%, prematurely tripping compaction — so we use 3,
// which sits between dense tool output and the 4 used for natural language. This
// only governs the cold-start full estimate; once a real input_tokens anchor is
// available the estimate is corrected against it (see contextManager anchors).
const ToolResultCharsPerToken = 3

// SafetyMargin is the buffer applied at decision points (not in estimators)
// to account for estimation inaccuracy. The chars/X heuristic systematically
// underestimates multi-byte characters, special tokens, and code, so we
// compensate at the point where decisions are made.
const SafetyMargin = 1.2

// EstimateStringChars returns an adjusted character count that accounts for
// non-Latin (CJK, Hangul, etc.) characters. Each CJK character is inflated
// to count as CharsPerToken characters so that the downstream chars / CharsPerToken
// formula yields an accurate token estimate for any script.
//
// For pure ASCII/Latin text the return value equals the rune count (no inflation).
// For pure CJK text, each character counts as CharsPerToken chars, so
// EstimateStringChars("你好") returns 8, and EstimateTokens("你好") returns 2
// (≈1 token per CJK char, matching real tokenizer behavior).
func EstimateStringChars(text string) int {
	if text == "" {
		return 0
	}
	runeCount := utf8.RuneCountInString(text)
	if runeCount == 0 {
		return 0
	}
	cjkCount := 0
	for _, r := range text {
		if isCJK(r) {
			cjkCount++
		}
	}
	// Each CJK char already contributes 1 to runeCount;
	// add extra weight so CJK chars count as CharsPerToken each.
	return runeCount + cjkCount*(CharsPerToken-1)
}

// EstimateTokens estimates the token count from text using CJK-aware character
// counting. CJK characters count as ~1 token each; Latin/ASCII characters
// count as ~1 token per CharsPerToken characters.
func EstimateTokens(text string) int {
	return EstimateStringChars(text) / CharsPerToken
}

// EstimateToolResultTokens estimates tokens for tool result content.
// Tool results (JSON, code, command output) tokenize denser than natural
// language, so uses ToolResultCharsPerToken instead of CharsPerToken.
func EstimateToolResultTokens(text string) int {
	return EstimateStringChars(text) / ToolResultCharsPerToken
}

// isCJK reports whether a rune is a CJK ideograph, Hangul, Hiragana,
// Katakana, or other non-Latin script that typically uses ~1 token per character.
func isCJK(r rune) bool {
	return (r >= 0x2E80 && r <= 0x9FFF) || // CJK Unified Ideographs, CJK Extension A
		(r >= 0xA000 && r <= 0xA4FF) || // Yi Syllables
		(r >= 0xAC00 && r <= 0xD7AF) || // Hangul Syllables
		(r >= 0xF900 && r <= 0xFAFF) || // CJK Compatibility Ideographs
		(r >= 0x20000 && r <= 0x2FA1F) || // CJK Extension B-F
		(r >= 0x3040 && r <= 0x309F) || // Hiragana
		(r >= 0x30A0 && r <= 0x30FF) // Katakana
}
