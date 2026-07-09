package permission

import (
	"context"
	"fmt"
	"time"

	"github.com/jaylen/karsa/internal/types"
)

// ruleMatcher checks if tool input matches a permission rule pattern.
type ruleMatcher func(pattern string, input map[string]interface{}) bool

// ruleChecker handles explicit permission rules.
type ruleChecker struct {
	context     *types.ToolPermissionContext
	denialTrack *DenialTracker
	policy      modePolicy
}

// DenialTracker tracks denied permissions.
type DenialTracker struct {
	denials []types.Denial
}

func newRuleChecker(ctx *types.ToolPermissionContext) *ruleChecker {
	return &ruleChecker{
		context:     ctx,
		denialTrack: &DenialTracker{},
		policy:      newModePolicy(),
	}
}

// Check checks if a tool call is permitted based on explicit rules only.
// Mode-based defaults are handled by Engine.
func (c *ruleChecker) Check(ctx context.Context, toolName string, matcher ruleMatcher, input map[string]interface{}) (*Decision, error) {
	if c.context == nil {
		return noRule(), nil
	}

	if denyRules, ok := c.context.AlwaysDenyRules[toolName]; ok {
		for _, rule := range denyRules {
			if matcher(rule.RuleValue.RuleContent, input) {
				c.trackDenial(toolName, input, rule)
				return deny(fmt.Sprintf("denied by %s rule", rule.Source), string(rule.Source), rule.RuleValue.RuleContent), nil
			}
		}
	}

	if allowRules, ok := c.context.AlwaysAllowRules[toolName]; ok {
		for _, rule := range allowRules {
			if matcher(rule.RuleValue.RuleContent, input) {
				return allow(fmt.Sprintf("allowed by %s rule", rule.Source), decisionSource(rule.Source)), nil
			}
		}
	}

	if askRules, ok := c.context.AlwaysAskRules[toolName]; ok {
		for _, rule := range askRules {
			if matcher(rule.RuleValue.RuleContent, input) {
				profile := types.NormalizePermissionProfile(c.context.Profile)
				return ask(reasonRequiresApproval, string(sourceExplicitAsk), c.policy.ApprovalRoute(profile, sourceExplicitAsk)), nil
			}
		}
	}

	return noRule(), nil
}

func (c *ruleChecker) trackDenial(toolName string, input map[string]interface{}, rule types.PermissionRule) {
	inputStr := fmt.Sprintf("%v", input)
	c.denialTrack.denials = append(c.denialTrack.denials, types.Denial{
		ToolName:   toolName,
		Input:      inputStr,
		DeniedAt:   time.Now(),
		Reason:     fmt.Sprintf("denied by %s rule", rule.Source),
		RuleSource: string(rule.Source),
	})
}
