package token

import (
	"testing"
)

func TestEstimateStringChars_PureASCII(t *testing.T) {
	text := "hello world"
	got := EstimateStringChars(text)
	want := len([]rune(text)) // No inflation for ASCII
	if got != want {
		t.Errorf("EstimateStringChars(%q) = %d, want %d", text, got, want)
	}
}

func TestEstimateStringChars_PureCJK(t *testing.T) {
	text := "你好世界" // 4 CJK chars
	got := EstimateStringChars(text)
	// Each CJK char counts as CharsPerToken=4, so 4 * 4 = 16
	want := 4 * CharsPerToken
	if got != want {
		t.Errorf("EstimateStringChars(%q) = %d, want %d", text, got, want)
	}
}

func TestEstimateStringChars_Mixed(t *testing.T) {
	text := "hello你好" // 5 ASCII + 2 CJK
	got := EstimateStringChars(text)
	// 5 ASCII (no inflation) + 2 CJK * CharsPerToken = 5 + 8 = 13
	want := 5 + 2*CharsPerToken
	if got != want {
		t.Errorf("EstimateStringChars(%q) = %d, want %d", text, got, want)
	}
}

func TestEstimateStringChars_Empty(t *testing.T) {
	got := EstimateStringChars("")
	if got != 0 {
		t.Errorf("EstimateStringChars(\"\") = %d, want 0", got)
	}
}

func TestEstimateTokens_PureASCII(t *testing.T) {
	text := "hello"
	got := EstimateTokens(text)
	want := len([]rune(text)) / CharsPerToken
	if got != want {
		t.Errorf("EstimateTokens(%q) = %d, want %d", text, got, want)
	}
}

func TestEstimateTokens_PureCJK(t *testing.T) {
	text := "你好世界" // 4 CJK chars, each ≈ 1 token
	got := EstimateTokens(text)
	// EstimateStringChars = 16, / CharsPerToken = 4
	want := 4
	if got != want {
		t.Errorf("EstimateTokens(%q) = %d, want %d", text, got, want)
	}
}

func TestEstimateTokens_Mixed(t *testing.T) {
	text := "hello你好" // 5 ASCII + 2 CJK
	got := EstimateTokens(text)
	// EstimateStringChars = 13, / CharsPerToken = 3
	want := 13 / CharsPerToken
	if got != want {
		t.Errorf("EstimateTokens(%q) = %d, want %d", text, got, want)
	}
}

func TestEstimateTokens_Empty(t *testing.T) {
	got := EstimateTokens("")
	if got != 0 {
		t.Errorf("EstimateTokens(\"\") = %d, want 0", got)
	}
}

func TestEstimateToolResultTokens(t *testing.T) {
	text := "hello你好" // EstimateStringChars = 13
	got := EstimateToolResultTokens(text)
	// 13 / ToolResultCharsPerToken(3) = 4
	want := 13 / ToolResultCharsPerToken
	if got != want {
		t.Errorf("EstimateToolResultTokens(%q) = %d, want %d", text, got, want)
	}
}

func TestEstimateToolResultTokens_PureASCII(t *testing.T) {
	text := "hello world" // 11 chars
	got := EstimateToolResultTokens(text)
	// 11 / 3 = 3
	want := 11 / ToolResultCharsPerToken
	if got != want {
		t.Errorf("EstimateToolResultTokens(%q) = %d, want %d", text, got, want)
	}
}

func TestIsCJK(t *testing.T) {
	tests := []struct {
		r    rune
		want bool
	}{
		{'a', false},
		{'Z', false},
		{'0', false},
		{' ', false},
		{'你', true}, // CJK Unified Ideographs
		{'世', true}, // CJK Unified Ideographs
		{'가', true}, // Hangul Syllables (AC00)
		{'あ', true}, // Hiragana (3042)
		{'ア', true}, // Katakana (30A2)
		{'漢', true}, // CJK Unified Ideographs
	}

	for _, tt := range tests {
		got := isCJK(tt.r)
		if got != tt.want {
			t.Errorf("isCJK(%U) = %v, want %v", tt.r, got, tt.want)
		}
	}
}
