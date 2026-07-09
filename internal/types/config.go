package types

import (
	"time"
)

// ============================================================================
// Settings / Configuration Types
// ============================================================================

// SettingsJSON represents the settings structure
type SettingsJSON struct {
	// Model (active model name, runtime resolution uses models.json)
	Model string `json:"model,omitempty"`

	// Permission settings
	PermissionProfile PermissionProfile `json:"permissionProfile,omitempty"`

	// Paths
	DataDir string `json:"data_dir,omitempty"`

	// UI settings
	Language string `json:"language,omitempty"`

	// WorkspaceJournal stores workspace checkpoint settings.
	WorkspaceJournal WorkspaceJournalSettings `json:"workspaceJournal,omitempty"`

	// OutputTokens controls the per-request model output budget.
	OutputTokens OutputTokenSettings `json:"outputTokens,omitempty"`

	// Memory controls long-term memory behavior.
	Memory MemorySettings `json:"memory,omitempty"`

	// ImageSummary controls optional background summaries for image attachments.
	ImageSummary ImageSummarySettings `json:"imageSummary,omitempty"`

	// MCP stores Karsa-native MCP host/client configuration.
	MCP McpSettings `json:"mcp,omitempty"`

	// WebSearch controls the WebSearch tool's provider and credentials.
	WebSearch WebSearchSettings `json:"webSearch,omitempty"`

	// Feishu configures the Feishu (Lark) IM channel. The app secret is stored
	// encrypted (AppSecretEnc), never in plaintext.
	Feishu FeishuSettings `json:"feishu,omitempty"`

	// WeChat configures the WeChat (iLink/ClawBot) IM channel. The bot token is
	// obtained via QR login and stored encrypted (BotTokenEnc), never in plaintext.
	WeChat WeChatSettings `json:"wechat,omitempty"`

	// Telegram configures the Telegram Bot API IM channel. The bot token is
	// provided by the user from @BotFather and stored encrypted.
	Telegram TelegramSettings `json:"telegram,omitempty"`

	// DisabledSkills lists skill names the user has turned off. Disabled skills
	// are still loaded and shown in the UI, but are hidden from the model's
	// system prompt and cannot be invoked (Skill tool or /mention).
	DisabledSkills []string `json:"disabledSkills,omitempty"`
}

// FeishuSettings configures the Feishu (Lark) IM channel for the "connect
// phone" feature. Credentials come from a user-built Feishu app (appId +
// appSecret). The secret is encrypted at rest (see internal/secret); only the
// ciphertext is persisted in config.json.
type FeishuSettings struct {
	// Enabled turns the Feishu channel on. With it off (or credentials
	// missing), no channel is built and the IM surface is simply off.
	Enabled bool `json:"enabled,omitempty"`

	// AppID is the Feishu self-built app's App ID (not sensitive).
	AppID string `json:"appId,omitempty"`

	// AppSecretEnc is the encrypted App Secret (base64 AES-256-GCM, AAD=AppID).
	// Never the plaintext secret.
	AppSecretEnc string `json:"appSecretEnc,omitempty"`
}

// WeChatSettings configures the WeChat (iLink/ClawBot) IM channel for the
// "connect phone" feature. Unlike Feishu there is no static AppID/Secret: the
// user scans a QR code with WeChat to obtain a long-lived bot token, which is
// encrypted at rest (see internal/secret); only the ciphertext is persisted.
type WeChatSettings struct {
	// Enabled turns the WeChat channel on. With it off (or no token), no channel
	// is built and the WeChat surface is simply off.
	Enabled bool `json:"enabled,omitempty"`

	// BotID is the bot identity (the segment of the bot token before ':', e.g.
	// "d5329914129e@im.bot"). Not sensitive. Used as the channel AccountID and as
	// the AAD binding the encrypted token.
	BotID string `json:"botId,omitempty"`

	// BotTokenEnc is the encrypted bot token (base64 AES-256-GCM, AAD=BotID).
	// Never the plaintext token.
	BotTokenEnc string `json:"botTokenEnc,omitempty"`

	// BaseURL is the iLink API base (returned at login confirmation; defaults to
	// https://ilinkai.weixin.qq.com).
	BaseURL string `json:"baseUrl,omitempty"`
}

// TelegramSettings configures the Telegram Bot API channel for the "connect
// phone" feature. The user creates a bot with @BotFather, pastes the bot token,
// and karsa stores only encrypted token ciphertext.
type TelegramSettings struct {
	// Enabled turns the Telegram channel on. With it off (or no token), no
	// channel is built.
	Enabled bool `json:"enabled,omitempty"`

	// BotID is the numeric bot id (the segment before ':' in the token). It is
	// not sensitive and is used as the channel AccountID and encryption AAD.
	BotID string `json:"botId,omitempty"`

	// Username is the bot username returned by getMe.
	Username string `json:"username,omitempty"`

	// BotTokenEnc is the encrypted bot token (base64 AES-256-GCM, AAD=BotID).
	// Never the plaintext token.
	BotTokenEnc string `json:"botTokenEnc,omitempty"`
}

// WebSearchSettings configures the WebSearch tool.
// Empty values fall back to the default of calling the public MCP endpoints
// without credentials. Environment variables override these fields.
type WebSearchSettings struct {
	// Provider forces a specific search provider: "exa" or "parallel".
	// Empty means auto-select (stable per-session hash between providers).
	Provider string `json:"provider,omitempty"`

	// ExaAPIKey is an optional Exa credential. When set it is appended to the
	// Exa MCP endpoint URL. Overridden by the EXA_API_KEY env var.
	ExaAPIKey string `json:"exaApiKey,omitempty"`

	// ParallelAPIKey is an optional Parallel credential, sent as a Bearer
	// token. Overridden by the PARALLEL_API_KEY env var.
	ParallelAPIKey string `json:"parallelApiKey,omitempty"`

	// EnableExa forces Exa selection when Provider is empty.
	EnableExa bool `json:"enableExa,omitempty"`

	// EnableParallel forces Parallel selection when Provider is empty.
	// Takes precedence over EnableExa.
	EnableParallel bool `json:"enableParallel,omitempty"`
}

type WorkspaceJournalSettings struct {
	IgnorePatterns []string `json:"ignorePatterns,omitempty"`
}

type OutputTokenSettings struct {
	Mode        string `json:"mode,omitempty"`
	FixedBudget int    `json:"fixedBudget,omitempty"`
	UserCap     int    `json:"userCap,omitempty"`
}

type MemorySettings struct {
	AutoExtract bool `json:"autoExtract,omitempty"`
}

type ImageSummarySettings struct {
	AutoGenerate bool `json:"autoGenerate,omitempty"`
}

// ============================================================================
// Session Types
// ============================================================================

type Session struct {
	ID        string          `json:"id"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	Messages  []*Message      `json:"messages"`
	Settings  *SettingsJSON   `json:"settings"`
	Metadata  SessionMetadata `json:"metadata"`
}

// SessionMetadata contains session metadata
type SessionMetadata struct {
	CWD         string     `json:"cwd"`
	Model       string     `json:"model"`
	TurnCount   int        `json:"turn_count"`
	TotalTokens int        `json:"total_tokens"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
}

// ============================================================================
// History Types
// ============================================================================

// HistoryEntry represents an entry in session history
type HistoryEntry struct {
	ChatID       string    `json:"chatId"`
	Timestamp    time.Time `json:"timestamp"`
	Summary      string    `json:"summary"`
	MessageCount int       `json:"message_count"`
	TokenCount   int       `json:"token_count"`
}

// HistoryFilter represents filters for searching history
type HistoryFilter struct {
	ChatID string    `json:"chatId,omitempty"`
	Search string    `json:"search,omitempty"`
	After  time.Time `json:"after,omitempty"`
	Before time.Time `json:"before,omitempty"`
	Limit  int       `json:"limit,omitempty"`
}
