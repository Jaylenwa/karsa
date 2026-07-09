package compact

import (
	"errors"
	"strings"
)

var ErrNoCompactableHistory = errors.New("no compactable history")

func IsContextOverflowError(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	patterns := []string{
		"context overflow",
		"context length",
		"context window",
		"maximum context",
		"max context",
		"too many tokens",
		"input token count",
		"prompt too long",
		"exceeds the available context",
		"exceeds the context",
		"context_length_exceeded",
		"model_context_window_exceeded",
	}
	for _, pattern := range patterns {
		if strings.Contains(text, pattern) {
			return true
		}
	}
	return false
}
