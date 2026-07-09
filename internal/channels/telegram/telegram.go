// Package telegram implements channels.Channel for Telegram Bot API via
// getUpdates long polling and sendMessage replies. It needs only a bot token, so
// it fits the desktop/self-hosted IM model without a public webhook URL.
package telegram

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/channels"
)

// Platform is the channel ID for Telegram.
const Platform = "telegram"

func init() {
	channels.RegisterFactory(Platform, New)
}

// Channel is the Telegram transport. It implements channels.Channel and the
// optional channels.StatusAware connection-state reporting.
type Channel struct {
	botToken string
	botID    string
	username string
	baseURL  string
	client   *http.Client

	reporter channels.StatusReporter

	mu     sync.Mutex
	offset int64
}

// SetStatusReporter implements channels.StatusAware. Called before Start.
func (c *Channel) SetStatusReporter(r channels.StatusReporter) { c.reporter = r }

func (c *Channel) report(state, detail string) {
	if c.reporter != nil {
		c.reporter(Platform, state, detail)
	}
}

// New builds a Telegram channel from config. Required setting: bot_token.
func New(cfg channels.ChannelConfig) (channels.Channel, error) {
	botToken := strings.TrimSpace(cfg.Get("bot_token"))
	if botToken == "" {
		return nil, fmt.Errorf("telegram: bot_token is required")
	}
	baseURL := strings.TrimRight(cfg.Get("base_url"), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Channel{
		botToken: botToken,
		botID:    firstNonEmpty(cfg.Get("bot_id"), botIDFromToken(botToken)),
		username: cfg.Get("username"),
		baseURL:  baseURL,
		// Timeout must exceed getUpdates timeout=35.
		client: &http.Client{Timeout: 45 * time.Second},
	}, nil
}

func (c *Channel) ID() string { return Platform }

func (c *Channel) Capabilities() channels.Capabilities {
	return channels.Capabilities{Text: true, Media: true}
}

// botIDFromToken extracts the numeric bot id from a Bot API token like
// "123456789:ABC...". Returns the whole token if it is malformed.
func botIDFromToken(token string) string {
	if i := strings.IndexByte(token, ':'); i >= 0 {
		return token[:i]
	}
	return token
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

var _ channels.StatusAware = (*Channel)(nil)
