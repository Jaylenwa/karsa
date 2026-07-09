package compact

import (
	"encoding/json"
	"math"
	"sync"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/token"
)

const (
	DefaultTriggerRatio           = 0.93
	DefaultTargetRatio            = 0.70
	DefaultPreserveTurns          = 2
	DefaultOutputTokenReservation = 8_192
	MinPreserveRecentTokens       = 2_000
	MaxPreserveRecentTokens       = 8_000
	defaultCalibrationFactor      = 1.2
	minCalibrationFactor          = 1.0
	maxCalibrationFactor          = 1.6
	calibrationSmoothingAlpha     = 0.25
)

type BudgetRoute string

const (
	RouteFits                BudgetRoute = "fit"
	RouteTruncateTools       BudgetRoute = "truncate_tools"
	RouteCompact             BudgetRoute = "compact"
	RouteCompactThenTruncate BudgetRoute = "compact_then_truncate"
)

type BudgetConfig struct {
	ContextWindow          int
	OutputTokenReservation int
	TriggerRatio           float64
	TargetRatio            float64
	PreserveRecentTurns    int
	Auto                   bool
}

type BudgetInput struct {
	EstimatedTokens          int
	TruncatedEstimatedTokens int
	HasOversizedToolResults  bool
	Model                    string
	ForceCompact             bool
}

type BudgetDecision struct {
	Route            BudgetRoute
	EstimatedTokens  int
	CalibratedTokens int
	TriggerTokens    int
	TargetTokens     int
	OverflowTokens   int
	Reason           string
}

type ContextBudgetPlanner struct {
	mu          sync.RWMutex
	calibration map[string]float64
}

func NewContextBudgetPlanner() *ContextBudgetPlanner {
	return &ContextBudgetPlanner{
		calibration: make(map[string]float64),
	}
}

func NormalizeBudgetConfig(cfg BudgetConfig) BudgetConfig {
	if cfg.ContextWindow <= 0 {
		cfg.ContextWindow = DefaultContextWindowSize
	}
	if cfg.OutputTokenReservation <= 0 {
		cfg.OutputTokenReservation = DefaultOutputTokenReservation
	}
	if cfg.OutputTokenReservation >= cfg.ContextWindow {
		cfg.OutputTokenReservation = fallbackOutputReservation(cfg.ContextWindow)
	}
	if cfg.TriggerRatio <= 0 || cfg.TriggerRatio >= 1 {
		cfg.TriggerRatio = DefaultTriggerRatio
	}
	if cfg.TargetRatio <= 0 || cfg.TargetRatio >= cfg.TriggerRatio {
		cfg.TargetRatio = DefaultTargetRatio
	}
	if cfg.PreserveRecentTurns <= 0 {
		cfg.PreserveRecentTurns = DefaultPreserveTurns
	}
	return cfg
}

func fallbackOutputReservation(contextWindow int) int {
	if contextWindow <= 1 {
		return 0
	}
	halfWindow := contextWindow / 2
	if halfWindow < 1 {
		return 1
	}
	if DefaultOutputTokenReservation > halfWindow {
		return halfWindow
	}
	return DefaultOutputTokenReservation
}

func UsablePromptBudget(cfg BudgetConfig) int {
	cfg = NormalizeBudgetConfig(cfg)
	budget := cfg.ContextWindow - cfg.OutputTokenReservation
	if budget < 1 {
		return 1
	}
	return budget
}

func TriggerTokens(cfg BudgetConfig) int {
	return int(math.Floor(float64(UsablePromptBudget(cfg)) * NormalizeBudgetConfig(cfg).TriggerRatio))
}

func TargetTokens(cfg BudgetConfig) int {
	return int(math.Floor(float64(UsablePromptBudget(cfg)) * NormalizeBudgetConfig(cfg).TargetRatio))
}

func PreserveRecentBudget(cfg BudgetConfig) int {
	target := TargetTokens(cfg)
	budget := int(math.Floor(float64(target) * 0.25))
	if budget < MinPreserveRecentTokens {
		return MinPreserveRecentTokens
	}
	if budget > MaxPreserveRecentTokens {
		return MaxPreserveRecentTokens
	}
	return budget
}

func (p *ContextBudgetPlanner) Decide(input BudgetInput, cfg BudgetConfig) *BudgetDecision {
	if p == nil {
		p = NewContextBudgetPlanner()
	}
	cfg = NormalizeBudgetConfig(cfg)
	estimated := input.EstimatedTokens
	calibrated := p.applyCalibration(input.Model, estimated)
	trigger := TriggerTokens(cfg)
	target := TargetTokens(cfg)

	decision := &BudgetDecision{
		Route:            RouteFits,
		EstimatedTokens:  estimated,
		CalibratedTokens: calibrated,
		TriggerTokens:    trigger,
		TargetTokens:     target,
		Reason:           "under_trigger",
	}

	if input.ForceCompact {
		decision.Route = RouteCompact
		decision.Reason = "forced"
		return decision
	}

	if !cfg.Auto || calibrated < trigger {
		return decision
	}

	decision.OverflowTokens = calibrated - target
	if decision.OverflowTokens < 1 {
		decision.OverflowTokens = calibrated - trigger
	}

	if input.HasOversizedToolResults {
		truncatedEstimate := input.TruncatedEstimatedTokens
		if truncatedEstimate <= 0 {
			truncatedEstimate = estimated
		}
		truncatedCalibrated := p.applyCalibration(input.Model, truncatedEstimate)
		if truncatedCalibrated < trigger {
			decision.Route = RouteTruncateTools
			decision.Reason = "tool_truncation_sufficient"
			decision.OverflowTokens = calibrated - trigger
			return decision
		}
		decision.Route = RouteCompactThenTruncate
		decision.Reason = "tool_truncation_insufficient"
		return decision
	}

	decision.Route = RouteCompact
	decision.Reason = "over_trigger"
	return decision
}

func (p *ContextBudgetPlanner) RecordUsage(model string, estimatedTokens int, usage *llm.Usage) {
	if p == nil || usage == nil || estimatedTokens <= 0 {
		return
	}
	actual := usage.InputTokens + usage.CacheReadTokens + usage.CacheCreateTokens
	if actual <= 0 {
		return
	}
	observed := clampCalibration(float64(actual) / float64(estimatedTokens))

	p.mu.Lock()
	defer p.mu.Unlock()
	current := p.calibration[model]
	if current <= 0 {
		current = defaultCalibrationFactor
	}
	next := current*(1-calibrationSmoothingAlpha) + observed*calibrationSmoothingAlpha
	p.calibration[model] = clampCalibration(next)
}

func (p *ContextBudgetPlanner) CalibrationFactor(model string) float64 {
	if p == nil {
		return defaultCalibrationFactor
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if value := p.calibration[model]; value > 0 {
		return value
	}
	return defaultCalibrationFactor
}

func (p *ContextBudgetPlanner) applyCalibration(model string, estimated int) int {
	if estimated <= 0 {
		return 0
	}
	return int(math.Ceil(float64(estimated) * p.CalibrationFactor(model)))
}

func clampCalibration(value float64) float64 {
	if value < minCalibrationFactor {
		return minCalibrationFactor
	}
	if value > maxCalibrationFactor {
		return maxCalibrationFactor
	}
	return value
}

func EstimateLLMMessagesTokens(messages []llm.Message, systemPrompt string, tools []llm.ToolDefinition) int {
	total := token.EstimateTokens(systemPrompt)
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		total += token.EstimateTokens(string(msg.Role()))
		if rich, ok := msg.(llm.RichMessage); ok {
			if blocks := rich.Blocks(); len(blocks) > 0 {
				for _, block := range blocks {
					switch b := block.(type) {
					case *llm.TextBlock:
						total += token.EstimateTokens(b.Text)
					case *llm.ThinkingBlock:
						total += token.EstimateTokens(b.Thinking)
					case *llm.ToolUseBlock:
						total += token.EstimateTokens(b.ToolName)
						if data, err := json.Marshal(b.Input); err == nil {
							total += token.EstimateToolResultTokens(string(data))
						}
					case *llm.ToolResultBlock:
						total += token.EstimateToolResultTokens(b.Content)
					case *llm.ImageBlock:
						total += EstimateImageTokens(len(b.Data))
					}
				}
				continue
			}
		}
		total += token.EstimateTokens(msg.Content())
	}
	for _, toolDef := range tools {
		total += token.EstimateTokens(toolDef.Name)
		total += token.EstimateTokens(toolDef.Description)
		total += token.EstimateToolResultTokens(string(toolDef.InputSchema))
	}
	return total
}

func EstimateImageTokens(sizeBytes int) int {
	if sizeBytes <= 0 {
		return 0
	}
	const bytesPerToken = 256
	tokens := sizeBytes / bytesPerToken
	if sizeBytes%bytesPerToken != 0 {
		tokens++
	}
	if tokens < 85 {
		return 85
	}
	return tokens
}
