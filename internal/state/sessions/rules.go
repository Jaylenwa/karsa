package sessions

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/jaylen/karsa/internal/types"
)

// SessionRules represents the permission rules for a session
type SessionRules struct {
	ChatID            string                       `json:"chatId"`
	SessionType       string                       `json:"sessionType,omitempty"` // "project" or "chat"
	ProjectPath       string                       `json:"projectPath,omitempty"` // user-selected folder for project sessions
	SandboxPath       string                       `json:"sandboxPath,omitempty"` // auto-generated sandbox dir for chat sessions
	PermissionProfile string                       `json:"permissionProfile,omitempty"`
	ModelName         string                       `json:"modelName,omitempty"`
	AlwaysAllowRules  map[string][]json.RawMessage `json:"alwaysAllowRules,omitempty"`
	UpdatedAt         int64                        `json:"updatedAt"`

	// parsedRules caches the deserialized rules (not serialized to JSON)
	parsedRules map[string][]types.PermissionRule
}

// legacyRuleEntry matches the old flat JSON format for backward compatibility.
type legacyRuleEntry struct {
	Source       string `json:"source"`
	RuleBehavior string `json:"behavior"`
	ToolName     string `json:"toolName,omitempty"`
	RuleContent  string `json:"ruleContent,omitempty"`
}

// ParsedRules returns the deserialized permission rules, loading them from
// the raw JSON if not already cached.
func (r *SessionRules) ParsedRules() map[string][]types.PermissionRule {
	if r.parsedRules != nil {
		return r.parsedRules
	}
	r.parsedRules = make(map[string][]types.PermissionRule)
	if r.AlwaysAllowRules == nil {
		return r.parsedRules
	}
	for toolName, rawEntries := range r.AlwaysAllowRules {
		for _, raw := range rawEntries {
			rule, err := parseRuleEntry(raw)
			if err != nil || rule.Source != types.RuleSourceSession {
				continue
			}
			r.parsedRules[toolName] = append(r.parsedRules[toolName], rule)
		}
	}
	return r.parsedRules
}

// parseRuleEntry deserializes a JSON rule entry, trying the new PermissionRule
// format first and falling back to the legacy flat format.
func parseRuleEntry(raw json.RawMessage) (types.PermissionRule, error) {
	// Try new format first (nested ruleValue)
	var rule types.PermissionRule
	if err := json.Unmarshal(raw, &rule); err == nil && rule.RuleValue.ToolName != "" {
		return rule, nil
	}

	// Fall back to legacy flat format
	var legacy legacyRuleEntry
	if err := json.Unmarshal(raw, &legacy); err != nil {
		return types.PermissionRule{}, fmt.Errorf("cannot parse rule entry: %w", err)
	}

	return types.PermissionRule{
		Source:       types.PermissionRuleSource(legacy.Source),
		RuleBehavior: types.PermissionBehavior(legacy.RuleBehavior),
		RuleValue: types.PermissionRuleValue{
			ToolName:    legacy.ToolName,
			RuleContent: legacy.RuleContent,
		},
	}, nil
}

// AddRule adds a permission rule to session rules.
func (r *SessionRules) AddRule(toolName string, rule types.PermissionRule) {
	if r.AlwaysAllowRules == nil {
		r.AlwaysAllowRules = make(map[string][]json.RawMessage)
	}
	raw, err := json.Marshal(rule)
	if err != nil {
		return
	}
	r.AlwaysAllowRules[toolName] = append(r.AlwaysAllowRules[toolName], raw)

	// Update parsed cache
	if r.parsedRules == nil {
		r.parsedRules = make(map[string][]types.PermissionRule)
	}
	r.parsedRules[toolName] = append(r.parsedRules[toolName], rule)
}

// LoadSessionRules loads session rules from disk
func LoadSessionRules(dataDir, chatID string) (*SessionRules, error) {
	rulesPath := resolveSessionRulesPath(dataDir, lookupEntry(dataDir, chatID), chatID)
	data, err := os.ReadFile(rulesPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read rules: %w", err)
	}

	var rules SessionRules
	if err := json.Unmarshal(data, &rules); err != nil {
		return nil, fmt.Errorf("failed to parse rules: %w", err)
	}

	return &rules, nil
}

// SaveSessionRules saves session rules to disk atomically.
// Always writes the new PermissionRule format.
func SaveSessionRules(dataDir string, rules *SessionRules) error {
	if rules == nil {
		return nil
	}

	entry := lookupEntry(dataDir, rules.ChatID)
	sessionDir := resolveSessionDir(dataDir, entry, rules.ChatID)
	if err := os.MkdirAll(sessionDir, 0755); err != nil {
		return fmt.Errorf("failed to create session dir: %w", err)
	}

	rulesPath := resolveSessionRulesPath(dataDir, entry, rules.ChatID)
	rules.UpdatedAt = time.Now().UnixMilli()

	tmpPath := rulesPath + ".tmp"
	data, err := json.MarshalIndent(rules, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal rules: %w", err)
	}

	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write rules temp: %w", err)
	}

	return os.Rename(tmpPath, rulesPath)
}
