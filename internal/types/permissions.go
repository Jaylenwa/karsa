package types

import "time"

// ============================================================================
// Permission Profiles
// ============================================================================

// PermissionProfile is the product-level permission profile.
type PermissionProfile string

const (
	PermissionProfileDefault    PermissionProfile = "default"
	PermissionProfileAutoReview PermissionProfile = "autoReview"
	PermissionProfileFullAccess PermissionProfile = "fullAccess"
)

type PermissionOutcome string

const (
	OutcomeAllow PermissionOutcome = "allow"
	OutcomeAsk   PermissionOutcome = "ask"
	OutcomeDeny  PermissionOutcome = "deny"
)

type ApprovalRoute string

const (
	RouteNone       ApprovalRoute = "none"
	RouteManual     ApprovalRoute = "manual"
	RouteAutoReview ApprovalRoute = "autoReview"
)

func NormalizePermissionProfile(profile PermissionProfile) PermissionProfile {
	switch profile {
	case PermissionProfileDefault:
		return PermissionProfileDefault
	case PermissionProfileAutoReview:
		return PermissionProfileAutoReview
	case PermissionProfileFullAccess:
		return PermissionProfileFullAccess
	default:
		return PermissionProfileDefault
	}
}

// ============================================================================
// Session Types
// ============================================================================

// SessionType represents the type of a session (project or chat)
type SessionType string

const (
	SessionTypeProject SessionType = "project"
	SessionTypeChat    SessionType = "chat"
)

// PermissionBehavior represents what a permission rule does
type PermissionBehavior string

const (
	PermissionBehaviorAllow PermissionBehavior = "allow"
	PermissionBehaviorDeny  PermissionBehavior = "deny"
	PermissionBehaviorAsk   PermissionBehavior = "ask"
)

// ============================================================================
// Permission Rules
// ============================================================================

// PermissionRuleSource represents where a permission rule originated
type PermissionRuleSource string

const (
	RuleSourceUserSettings    PermissionRuleSource = "userSettings"
	RuleSourceProjectSettings PermissionRuleSource = "projectSettings"
	RuleSourceLocalSettings   PermissionRuleSource = "localSettings"
	RuleSourceFlagSettings    PermissionRuleSource = "flagSettings"
	RuleSourcePolicySettings  PermissionRuleSource = "policySettings"
	RuleSourceCLIArg          PermissionRuleSource = "cliArg"
	RuleSourceCommand         PermissionRuleSource = "command"
	RuleSourceSession         PermissionRuleSource = "session"
)

// PermissionRuleValue specifies which tool and optional content a rule applies to
type PermissionRuleValue struct {
	ToolName    string `json:"toolName"`
	RuleContent string `json:"ruleContent,omitempty"`
}

// PermissionRule represents a permission rule with its source and behavior
type PermissionRule struct {
	Source       PermissionRuleSource `json:"source"`
	RuleBehavior PermissionBehavior   `json:"ruleBehavior"`
	RuleValue    PermissionRuleValue  `json:"ruleValue"`
}

type PermissionScopeRoot struct {
	Path   string               `json:"path"`
	Kind   PermissionScopeKind  `json:"kind"`
	Source PermissionRuleSource `json:"source,omitempty"`
}

type PermissionScopeKind string

const (
	PermissionScopeWorkspace PermissionScopeKind = "workspace"
	PermissionScopeScratch   PermissionScopeKind = "scratch"
	PermissionScopeAssets    PermissionScopeKind = "assets"
	PermissionScopeReadOnly  PermissionScopeKind = "read_only"
)

type PermissionScope struct {
	WorkspaceRoots     []PermissionScopeRoot `json:"workspaceRoots,omitempty"`
	ScratchRoots       []PermissionScopeRoot `json:"scratchRoots,omitempty"`
	AssetRoots         []PermissionScopeRoot `json:"assetRoots,omitempty"`
	ExplicitReadRoots  []PermissionScopeRoot `json:"explicitReadRoots,omitempty"`
	SessionScratchRoot string                `json:"sessionScratchRoot,omitempty"`
}

// ============================================================================
// Permission Context & Results
// ============================================================================

// ToolPermissionContext contains information used to determine tool permissions
type ToolPermissionContext struct {
	Profile          PermissionProfile           `json:"profile"`
	PlanModeActive   bool                        `json:"planModeActive,omitempty"`
	PlanFilePath     string                      `json:"planFilePath,omitempty"`
	SessionType      SessionType                 `json:"sessionType,omitempty"`
	ProjectPath      string                      `json:"projectPath,omitempty"`
	SandboxPath      string                      `json:"sandboxPath,omitempty"`
	Scope            PermissionScope             `json:"scope,omitempty"`
	AlwaysAllowRules map[string][]PermissionRule `json:"alwaysAllowRules"`
	AlwaysDenyRules  map[string][]PermissionRule `json:"alwaysDenyRules"`
	AlwaysAskRules   map[string][]PermissionRule `json:"alwaysAskRules"`
}

// Clone creates a deep copy of ToolPermissionContext.
func (c *ToolPermissionContext) Clone() *ToolPermissionContext {
	clone := *c

	clone.Scope = c.Scope.Clone()

	if c.AlwaysAllowRules != nil {
		clone.AlwaysAllowRules = make(map[string][]PermissionRule, len(c.AlwaysAllowRules))
		for k, rules := range c.AlwaysAllowRules {
			copiedRules := make([]PermissionRule, len(rules))
			copy(copiedRules, rules)
			clone.AlwaysAllowRules[k] = copiedRules
		}
	}

	if c.AlwaysDenyRules != nil {
		clone.AlwaysDenyRules = make(map[string][]PermissionRule, len(c.AlwaysDenyRules))
		for k, rules := range c.AlwaysDenyRules {
			copiedRules := make([]PermissionRule, len(rules))
			copy(copiedRules, rules)
			clone.AlwaysDenyRules[k] = copiedRules
		}
	}

	if c.AlwaysAskRules != nil {
		clone.AlwaysAskRules = make(map[string][]PermissionRule, len(c.AlwaysAskRules))
		for k, rules := range c.AlwaysAskRules {
			copiedRules := make([]PermissionRule, len(rules))
			copy(copiedRules, rules)
			clone.AlwaysAskRules[k] = copiedRules
		}
	}

	return &clone
}

func (s PermissionScope) Clone() PermissionScope {
	return PermissionScope{
		WorkspaceRoots:     cloneScopeRoots(s.WorkspaceRoots),
		ScratchRoots:       cloneScopeRoots(s.ScratchRoots),
		AssetRoots:         cloneScopeRoots(s.AssetRoots),
		ExplicitReadRoots:  cloneScopeRoots(s.ExplicitReadRoots),
		SessionScratchRoot: s.SessionScratchRoot,
	}
}

func cloneScopeRoots(roots []PermissionScopeRoot) []PermissionScopeRoot {
	if roots == nil {
		return nil
	}
	clone := make([]PermissionScopeRoot, len(roots))
	copy(clone, roots)
	return clone
}

// PermissionCheckResult represents the result of checking tool permissions
type PermissionCheckResult struct {
	Allowed          bool   `json:"allowed"`
	Reason           string `json:"reason"`
	RequiresApproval bool   `json:"requires_approval"`
	Source           string `json:"source"`
	Details          string `json:"details,omitempty"`
	Outcome          string `json:"outcome,omitempty"`
	ApprovalRoute    string `json:"approval_route,omitempty"`
}

// ============================================================================
// Permission Updates
// ============================================================================

// PermissionUpdateDestination represents where a permission update should be persisted
type PermissionUpdateDestination string

const (
	PermUpdateUserSettings    PermissionUpdateDestination = "userSettings"
	PermUpdateProjectSettings PermissionUpdateDestination = "projectSettings"
	PermUpdateLocalSettings   PermissionUpdateDestination = "localSettings"
	PermUpdateSession         PermissionUpdateDestination = "session"
	PermUpdateCLIArg          PermissionUpdateDestination = "cliArg"
)

// PermissionUpdate represents an update operation for permission configuration
type PermissionUpdate struct {
	Type        PermissionUpdateType        `json:"type"`
	Destination PermissionUpdateDestination `json:"destination"`
	Rules       []PermissionRuleValue       `json:"rules,omitempty"`
	Behavior    PermissionBehavior          `json:"behavior,omitempty"`
	Profile     PermissionProfile           `json:"profile,omitempty"`
	Roots       []PermissionScopeRoot       `json:"roots,omitempty"`
}

// PermissionUpdateType represents the type of permission update
type PermissionUpdateType string

const (
	PermUpdateAddRules     PermissionUpdateType = "addRules"
	PermUpdateReplaceRules PermissionUpdateType = "replaceRules"
	PermUpdateRemoveRules  PermissionUpdateType = "removeRules"
	PermUpdateSetProfile   PermissionUpdateType = "setProfile"
	PermUpdateAddRoots     PermissionUpdateType = "addRoots"
	PermUpdateRemoveRoots  PermissionUpdateType = "removeRoots"
)

// ============================================================================
// Denial Tracking
// ============================================================================

// DenialTrackingState tracks denied permissions for a session
type DenialTrackingState struct {
	Denials []Denial `json:"denials"`
}

// Denial represents a permission denial event
type Denial struct {
	ToolName   string    `json:"toolName"`
	Input      string    `json:"input"`
	DeniedAt   time.Time `json:"deniedAt"`
	Reason     string    `json:"reason"`
	RuleSource string    `json:"ruleSource,omitempty"`
}

// ============================================================================
// Match Strategy
// ============================================================================

// MatchStrategy determines how a permission rule pattern is matched against tool input.
type MatchStrategy int

const (
	MatchPrefix MatchStrategy = iota // Bash: prefix match ("go test *" matches "go test ./...")
	MatchGlob                        // File tools: glob match with ** support
	MatchExact                       // Default: exact string match
)
