package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jaylen/karsa/internal/types"
)

// ============================================================================
// Configuration Manager
// ============================================================================

// Manager handles application configuration
type Manager struct {
	mu         sync.RWMutex
	settings   *types.SettingsJSON
	configPath string
	dataDir    string
	loaded     bool
}

// NewManager creates a new configuration manager
func NewManager(dataDir string) (*Manager, error) {
	m := &Manager{
		settings:   &types.SettingsJSON{},
		dataDir:    dataDir,
		configPath: filepath.Join(dataDir, "config.json"),
	}

	// Ensure data directory exists
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	// Load existing configuration
	if err := m.load(); err != nil {
		// Don't fail on load error, just use defaults
		_ = err
	}

	return m, nil
}

// load loads configuration from disk
func (m *Manager) load() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	data, err := os.ReadFile(m.configPath)
	if err != nil {
		if os.IsNotExist(err) {
			m.settings = m.getDefaults()
			m.loaded = true
			return nil
		}
		return fmt.Errorf("read config: %w", err)
	}

	if err := json.Unmarshal(data, m.settings); err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	m.settings.PermissionProfile = types.NormalizePermissionProfile(m.settings.PermissionProfile)

	m.loaded = true
	return nil
}

// saveLocked saves configuration to disk.
// Caller must hold m.mu (read or write lock).
func (m *Manager) saveLocked() error {
	data, err := json.MarshalIndent(m.settings, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	if err := os.WriteFile(m.configPath, data, 0644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}

	return nil
}

// getDefaults returns default configuration
func (m *Manager) getDefaults() *types.SettingsJSON {
	return &types.SettingsJSON{
		Model:             "",
		PermissionProfile: types.PermissionProfileDefault,
		DataDir:           m.dataDir,
		Language:          "auto",
		OutputTokens: types.OutputTokenSettings{
			Mode: "auto",
		},
	}
}

// Get returns the current settings
func (m *Manager) Get() *types.SettingsJSON {
	m.mu.RLock()
	defer m.mu.RUnlock()

	// Return a copy to prevent external mutation
	settings := *m.settings
	settings.PermissionProfile = types.NormalizePermissionProfile(settings.PermissionProfile)
	settings.WorkspaceJournal.IgnorePatterns = append([]string{}, m.settings.WorkspaceJournal.IgnorePatterns...)
	return &settings
}

// Update updates the settings
func (m *Manager) Update(settings *types.SettingsJSON) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.settings = settings
	return m.saveLocked()
}

// Set sets a specific setting value
func (m *Manager) Set(key string, value interface{}) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	switch key {
	case "model":
		if v, ok := value.(string); ok {
			m.settings.Model = v
		}
	case "permissionProfile":
		if v, ok := value.(string); ok {
			m.settings.PermissionProfile = types.NormalizePermissionProfile(types.PermissionProfile(v))
		}
	case "language":
		if v, ok := value.(string); ok {
			m.settings.Language = v
		}
	case "data_dir":
		if v, ok := value.(string); ok {
			m.settings.DataDir = v
		}
	case "workspace_journal_ignore_patterns":
		switch v := value.(type) {
		case string:
			m.settings.WorkspaceJournal.IgnorePatterns = splitPatternLines(v)
		case []string:
			m.settings.WorkspaceJournal.IgnorePatterns = splitPatternLines(strings.Join(v, "\n"))
		}
	case "output_token_mode":
		if v, ok := value.(string); ok {
			m.settings.OutputTokens.Mode = v
		}
	case "output_token_fixed_budget":
		if parsed, ok := intSetting(value); ok {
			m.settings.OutputTokens.FixedBudget = parsed
		}
	case "output_token_user_cap":
		if parsed, ok := intSetting(value); ok {
			m.settings.OutputTokens.UserCap = parsed
		}
	case "memory_auto_extract":
		if parsed, ok := boolSetting(value); ok {
			m.settings.Memory.AutoExtract = parsed
		}
	case "image_summary_auto_generate":
		if parsed, ok := boolSetting(value); ok {
			m.settings.ImageSummary.AutoGenerate = parsed
		}
	default:
		// Unknown settings are silently ignored
		_ = key
		_ = value
	}

	return m.saveLocked()
}

// GetString gets a string setting
func (m *Manager) GetString(key string, defaultVal string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	switch key {
	case "model":
		if m.settings.Model != "" {
			return m.settings.Model
		}
	case "permissionProfile":
		return string(types.NormalizePermissionProfile(m.settings.PermissionProfile))
	case "data_dir":
		return m.settings.DataDir
	case "language":
		if m.settings.Language != "" {
			return m.settings.Language
		}
	}
	return defaultVal
}

func (m *Manager) GetStringSlice(key string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	switch key {
	case "workspace_journal_ignore_patterns":
		return append([]string{}, m.settings.WorkspaceJournal.IgnorePatterns...)
	case "disabled_skills":
		return append([]string{}, m.settings.DisabledSkills...)
	default:
		return nil
	}
}

// SetSkillEnabled adds or removes a skill name from the disabled list and
// persists the change. Enabling a skill removes it from the list; disabling
// adds it (deduplicated).
func (m *Manager) SetSkillEnabled(name string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	filtered := m.settings.DisabledSkills[:0:0]
	for _, n := range m.settings.DisabledSkills {
		if n != name {
			filtered = append(filtered, n)
		}
	}
	if !enabled {
		filtered = append(filtered, name)
	}
	m.settings.DisabledSkills = filtered

	return m.saveLocked()
}

func (m *Manager) GetBool(key string, defaultVal bool) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	switch key {
	case "memory_auto_extract":
		return m.settings.Memory.AutoExtract
	case "image_summary_auto_generate":
		return m.settings.ImageSummary.AutoGenerate
	}
	return defaultVal
}

func splitPatternLines(value string) []string {
	lines := strings.Split(value, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

func intSetting(value interface{}) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		v = strings.TrimSpace(v)
		if v == "" {
			return 0, true
		}
		var parsed int
		if _, err := fmt.Sscanf(v, "%d", &parsed); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func boolSetting(value interface{}) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "1", "yes", "on", "enabled":
			return true, true
		case "false", "0", "no", "off", "disabled", "":
			return false, true
		}
	}
	return false, false
}

// ============================================================================
// Configuration Path Resolution
// ============================================================================

// GetConfigDir returns the configuration directory
func GetConfigDir() string {
	if configDir := os.Getenv("KARSA_CONFIG_DIR"); configDir != "" {
		return configDir
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ".karsa"
	}

	return filepath.Join(home, ".karsa")
}

// GetDataDir returns the data directory
func GetDataDir() string {
	if dataDir := os.Getenv("KARSA_DATA_DIR"); dataDir != "" {
		return dataDir
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ".karsa"
	}

	return filepath.Join(home, ".karsa")
}
