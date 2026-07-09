package subagent

import (
	"os"
	"strconv"
	"strings"
)

const (
	// SubAgentMaxTurnsEnv sets the default turn cap for sub-agents whose launch
	// request and definition do not specify one. Empty, invalid, zero, or
	// negative values mean unlimited.
	SubAgentMaxTurnsEnv = "KARSA_SUBAGENT_MAX_TURNS"
)

func ResolveMaxTurns(requested int, definition int) int {
	if requested > 0 {
		return requested
	}
	if definition > 0 {
		return definition
	}
	return EffectiveDefaultMaxTurns()
}

func EffectiveDefaultMaxTurns() int {
	raw := strings.TrimSpace(os.Getenv(SubAgentMaxTurnsEnv))
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
