package app

import (
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/state"
	"github.com/jaylen/karsa/internal/state/sessions"
)

// SetSessionPermissionProfile sets the permission profile for a specific chat session.
func (a *App) SetSessionPermissionProfile(chatID string, profile string) map[string]interface{} {
	if chatID == "" {
		return map[string]interface{}{"success": false, "error": "chat ID is required"}
	}
	normalized, ok := normalizeRequestedPermissionProfile(profile)
	if !ok {
		return map[string]interface{}{"success": false, "error": "invalid permission profile"}
	}

	// Persist to session_rules.json
	if ss, ok := a.store.(*state.SessionStore); ok {
		rules := ss.GetSessionRules(chatID)
		if rules == nil {
			rules = &sessions.SessionRules{ChatID: chatID}
		}
		rules.PermissionProfile = normalized
		ss.SaveSessionRules(chatID, rules)
	}

	// Update in-memory session permCtx
	if engine, err := a.getEngine(); err == nil {
		engine.UpdateSessionPermissionProfile(chatID, normalized)
	}

	return map[string]interface{}{"success": true}
}

// GetSessionPermissionProfile returns the permission profile for a specific chat session.
// Returns the session-level profile if set, otherwise falls back to the global setting.
func (a *App) GetSessionPermissionProfile(chatID string) string {
	// Check session-level first
	if ss, ok := a.store.(*state.SessionStore); ok {
		rules := ss.GetSessionRules(chatID)
		if rules != nil && rules.PermissionProfile != "" {
			return rules.PermissionProfile
		}
	}
	// Fall back to global setting
	return string(a.configMgr.Get().PermissionProfile)
}

// SetSessionModel sets the model for a specific chat session.
func (a *App) SetSessionModel(chatID string, modelName string) map[string]interface{} {
	if chatID == "" {
		return map[string]interface{}{"success": false, "error": "chat ID is required"}
	}

	var newClient llm.Client
	var spec *llm.ModelSpec
	if modelName != "" {
		var err error
		newClient, spec, err = llm.NewClientFromCatalog(a.catalog, modelName)
		if err != nil {
			return map[string]interface{}{"success": false, "error": err.Error()}
		}
	}

	// Persist to session_rules.json
	if ss, ok := a.store.(*state.SessionStore); ok {
		rules := ss.GetSessionRules(chatID)
		if rules == nil {
			rules = &sessions.SessionRules{ChatID: chatID}
		}
		rules.ModelName = modelName
		if err := ss.SaveSessionRules(chatID, rules); err != nil {
			return map[string]interface{}{"success": false, "error": err.Error()}
		}
	}

	// Switch engine model
	if a.engine != nil {
		if modelName == "" {
			a.engine.ClearSessionModel(chatID)
		} else {
			a.engine.SetSessionModel(chatID, newClient, spec)
		}
	}

	return map[string]interface{}{"success": true}
}

// GetSessionModel returns the model for a specific chat session.
// Returns the session-level model if set, otherwise falls back to the global active model.
func (a *App) GetSessionModel(chatID string) string {
	if ss, ok := a.store.(*state.SessionStore); ok {
		rules := ss.GetSessionRules(chatID)
		if rules != nil && rules.ModelName != "" {
			if ref, ok := configuredModelRefFromString(a.catalog, rules.ModelName); ok {
				return ref.String()
			}
		}
	}
	if ref := configuredDefaultModelRef(a.catalog); !ref.IsZero() {
		return ref.String()
	}
	return ""
}
