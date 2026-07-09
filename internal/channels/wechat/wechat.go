// Package wechat implements channels.Channel for WeChat via Tencent's official
// iLink/ClawBot protocol: a pure HTTP/JSON API with outbound long-poll receive
// (getupdates) and a sendmessage reply endpoint — no public callback URL. It is
// a self-contained platform plug-in registering a factory in init, mirroring the
// feishu package. Auth is a long-lived bot token obtained via QR login (driven
// app-side); this package only consumes the token.
package wechat

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jaylen/karsa/internal/channels"
)

// Platform is the channel ID for WeChat (iLink/ClawBot).
const Platform = "wechat"

func init() {
	channels.RegisterFactory(Platform, New)
}

// convMeta remembers the per-conversation routing needed to address a reply:
// who to send back to and the most recent context_token threading the reply.
type convMeta struct {
	peerUserID   string
	groupID      string
	contextToken string
}

// Channel is the WeChat transport. It implements channels.Channel and the
// optional channels.StatusAware (connection-state reporting).
type Channel struct {
	botToken string
	botID    string
	baseURL  string
	client   *http.Client

	// reporter is set once by the manager before Start and read from the
	// getupdates loop thereafter.
	reporter channels.StatusReporter

	mu     sync.Mutex
	cursor string              // get_updates_buf long-poll cursor
	convs  map[string]convMeta // keyed by Target.ConvID, for reply addressing

	// recent fingerprints recently-delivered messages (content hash -> last seen)
	// to drop iLink redeliveries that arrive with a fresh message_id. The store's
	// rawID dedup cannot catch these because each redelivery mutates the id.
	recent map[string]time.Time
}

// SetStatusReporter implements channels.StatusAware. Called before Start.
func (c *Channel) SetStatusReporter(r channels.StatusReporter) { c.reporter = r }

// report fires the status reporter if one was injected.
func (c *Channel) report(state, detail string) {
	if c.reporter != nil {
		c.reporter(Platform, state, detail)
	}
}

// New builds a WeChat channel from config. Required setting: bot_token. The
// bot_id and base_url are derived/defaulted when absent.
func New(cfg channels.ChannelConfig) (channels.Channel, error) {
	botToken := cfg.Get("bot_token")
	if botToken == "" {
		return nil, fmt.Errorf("wechat: bot_token is required")
	}
	botID := cfg.Get("bot_id")
	if botID == "" {
		botID = botIDFromToken(botToken)
	}
	baseURL := cfg.Get("base_url")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Channel{
		botToken: botToken,
		botID:    botID,
		baseURL:  strings.TrimRight(baseURL, "/"),
		// Timeout must exceed the ~35s getupdates long-poll hold.
		client: &http.Client{Timeout: 60 * time.Second},
		convs:  map[string]convMeta{},
		recent: map[string]time.Time{},
	}, nil
}

func (c *Channel) ID() string { return Platform }

func (c *Channel) Capabilities() channels.Capabilities {
	return channels.Capabilities{Text: true, Media: true}
}

// botIDFromToken extracts the bot identity (the segment before ':') from a bot
// token like "d5329914129e@im.bot:0600...". Returns the whole string if no ':'.
func botIDFromToken(token string) string {
	if i := strings.IndexByte(token, ':'); i >= 0 {
		return token[:i]
	}
	return token
}

var _ channels.StatusAware = (*Channel)(nil)
