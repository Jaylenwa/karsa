package builtins

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

// ConfigStore is the minimal view of the configuration manager that the Config
// tool needs. *config.Manager satisfies this interface.
type ConfigStore interface {
	Get() *types.SettingsJSON
	Set(key string, value interface{}) error
}

// ConfigApplyFunc propagates a persisted configuration change to live runtime
// state (e.g. resetting the engine on output-token changes). It is invoked
// after a successful Set. It may be nil.
type ConfigApplyFunc func(key string, value interface{})

// settableKeys are the configuration keys the Config tool is allowed to write.
// permissionProfile is intentionally excluded so the agent cannot escalate its
// own permissions mid-session; it remains readable.
var settableKeys = map[string]bool{
	"model":                             true,
	"language":                          true,
	"output_token_mode":                 true,
	"output_token_fixed_budget":         true,
	"output_token_user_cap":             true,
	"memory_auto_extract":               true,
	"workspace_journal_ignore_patterns": true,
}

// readableKeys are the keys the Config tool can read via get. This is the
// settable set plus read-only keys.
var readableKeys = func() map[string]bool {
	m := map[string]bool{"permissionProfile": true}
	for k := range settableKeys {
		m[k] = true
	}
	return m
}()

// ConfigTool manages configuration settings backed by the real config manager.
type ConfigTool struct {
	tools.ToolDefaults

	store ConfigStore
	apply ConfigApplyFunc
}

// NewConfigTool constructs a Config tool wired to the given configuration
// store. apply may be nil when no runtime propagation is required.
func NewConfigTool(store ConfigStore, apply ConfigApplyFunc) *ConfigTool {
	return &ConfigTool{store: store, apply: apply}
}

// Name returns the unique name of the tool.
func (t *ConfigTool) Name() string {
	return "Config"
}

// Description returns a description of the tool.
func (t *ConfigTool) Description(ctx context.Context) (string, error) {
	return "Get or set Karsa configuration settings.\n" +
		"\n" +
		"View or change Karsa settings. Use when the user requests configuration changes, asks about current settings, or when adjusting a setting would benefit them.\n" +
		"\n" +
		"## Usage\n" +
		"- List all settings: { \"action\": \"list\" }\n" +
		"- Get one value: { \"action\": \"get\", \"key\": \"model\" }\n" +
		"- Set a value: { \"action\": \"set\", \"key\": \"language\", \"value\": \"en\" }\n" +
		"\n" +
		"## Readable settings\n" +
		"- model: Active model name\n" +
		"- language: UI language (e.g. \"auto\", \"en\")\n" +
		"- permissionProfile: Permission profile (read-only here)\n" +
		"- output_token_mode: Output token budgeting mode (\"auto\", \"fixed\")\n" +
		"- output_token_fixed_budget: Fixed output token budget\n" +
		"- output_token_user_cap: User cap on output tokens\n" +
		"- memory_auto_extract: Whether long-term memory auto-extraction is enabled\n" +
		"- workspace_journal_ignore_patterns: Glob patterns excluded from workspace checkpoints\n" +
		"\n" +
		"## Settable settings\n" +
		"All readable settings except permissionProfile (change that from the UI).\n" +
		"\n" +
		"## Examples\n" +
		"- Get model: { \"action\": \"get\", \"key\": \"model\" }\n" +
		"- Set language: { \"action\": \"set\", \"key\": \"language\", \"value\": \"en\" }\n" +
		"- Enable memory auto-extract: { \"action\": \"set\", \"key\": \"memory_auto_extract\", \"value\": true }", nil
}

// Category returns the tool category.
func (t *ConfigTool) Category() tools.ToolCategory {
	return tools.CategoryCustom
}

// Call gets or sets a config value.
func (t *ConfigTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if t.store == nil {
		return tools.NewToolError("config manager unavailable"), nil
	}
	if input == nil {
		input = map[string]interface{}{}
	}

	action, ok := input["action"].(string)
	if !ok || action == "" {
		action = "get"
	}

	switch action {
	case "list":
		return tools.NewToolResult(map[string]interface{}{
			"action":   "list",
			"settings": t.settingsMap(),
		}), nil

	case "get":
		key, _ := input["key"].(string)
		if key == "" {
			return tools.NewToolError("'key' is required for action 'get'"), nil
		}
		if !readableKeys[key] {
			return tools.NewToolError(fmt.Sprintf("unknown config key: %s (readable keys: %s)", key, joinKeys(readableKeys))), nil
		}
		return tools.NewToolResult(map[string]interface{}{
			"action": "get",
			"key":    key,
			"value":  t.valueFor(key),
		}), nil

	case "set":
		key, _ := input["key"].(string)
		if key == "" {
			return tools.NewToolError("'key' is required for action 'set'"), nil
		}
		if _, exists := input["value"]; !exists {
			return tools.NewToolError("'value' is required for action 'set'"), nil
		}
		if !settableKeys[key] {
			if readableKeys[key] {
				return tools.NewToolError(fmt.Sprintf("config key %q is read-only and cannot be set via this tool", key)), nil
			}
			return tools.NewToolError(fmt.Sprintf("unknown config key: %s (settable keys: %s)", key, joinKeys(settableKeys))), nil
		}
		value := input["value"]
		if err := t.store.Set(key, value); err != nil {
			return tools.NewToolError(fmt.Sprintf("failed to set %q: %v", key, err)), nil
		}
		if t.apply != nil {
			t.apply(key, value)
		}
		return tools.NewToolResult(map[string]interface{}{
			"action": "set",
			"key":    key,
			"value":  t.valueFor(key),
			"status": "updated",
		}), nil

	default:
		return tools.NewToolError(fmt.Sprintf("Unknown action: %s", action)), nil
	}
}

// settingsMap returns all readable settings as a map.
func (t *ConfigTool) settingsMap() map[string]interface{} {
	s := t.store.Get()
	return map[string]interface{}{
		"model":                             s.Model,
		"language":                          s.Language,
		"permissionProfile":                 string(s.PermissionProfile),
		"output_token_mode":                 s.OutputTokens.Mode,
		"output_token_fixed_budget":         s.OutputTokens.FixedBudget,
		"output_token_user_cap":             s.OutputTokens.UserCap,
		"memory_auto_extract":               s.Memory.AutoExtract,
		"workspace_journal_ignore_patterns": s.WorkspaceJournal.IgnorePatterns,
	}
}

// valueFor reads a single key's current value from the store.
func (t *ConfigTool) valueFor(key string) interface{} {
	s := t.store.Get()
	switch key {
	case "model":
		return s.Model
	case "language":
		return s.Language
	case "permissionProfile":
		return string(s.PermissionProfile)
	case "output_token_mode":
		return s.OutputTokens.Mode
	case "output_token_fixed_budget":
		return s.OutputTokens.FixedBudget
	case "output_token_user_cap":
		return s.OutputTokens.UserCap
	case "memory_auto_extract":
		return s.Memory.AutoExtract
	case "workspace_journal_ignore_patterns":
		return s.WorkspaceJournal.IgnorePatterns
	default:
		return nil
	}
}

func joinKeys(m map[string]bool) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ", ")
}

// Schema returns the JSON schema for the tool's input.
func (t *ConfigTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"action": map[string]interface{}{
				"type":        "string",
				"description": "Action: get, set, or list",
				"enum":        []string{"get", "set", "list"},
			},
			"key": map[string]interface{}{
				"type":        "string",
				"description": "Configuration key to get or set",
			},
			"value": map[string]interface{}{
				"description": "Value to set (for set action)",
				"type":        []string{"string", "number", "integer", "boolean", "object", "array", "null"},
			},
		},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *ConfigTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *ConfigTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	action, _ := input["action"].(string)
	if action != "set" {
		return tools.ReadOnlyPermissionSpec()
	}
	return tools.StateMutationPermissionSpec()
}
