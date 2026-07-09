// Package feishu implements the channels.Channel interface for Feishu/Lark via a
// larkws long connection (inbound events) and the Lark OpenAPI client (outbound
// messages). It is a self-contained platform plug-in: it registers a factory
// with the channels registry in init, and nothing platform-specific here leaks
// back into the shared channels layer. Adding another platform (Telegram, ...)
// means writing a sibling package the same way — the manager is unchanged.
package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"

	"github.com/jaylen/karsa/internal/channels"
)

// Platform is the channel ID for Feishu/Lark.
const Platform = "feishu"

func init() {
	channels.RegisterFactory(Platform, New)
}

// Channel is the Feishu transport. It implements channels.Channel and the
// optional channels.StatusAware (connection-state reporting).
type Channel struct {
	appID     string
	appSecret string
	api       *lark.Client // outbound OpenAPI client

	// reporter is set once by the manager before Start and only read from the
	// larkws connection callbacks thereafter, so it needs no lock.
	reporter channels.StatusReporter

	// botOpenID is this bot's own open_id, fetched once at Start. Used to detect
	// whether a group message actually @-mentioned the bot. Empty if the fetch
	// failed (callers fall back to the "any mention" proxy). Written once before
	// the event loop, read-only after.
	botOpenID string

	mu sync.Mutex
	ws *larkws.Client // inbound long connection
}

// SetStatusReporter implements channels.StatusAware. Called before Start.
func (c *Channel) SetStatusReporter(r channels.StatusReporter) { c.reporter = r }

// report fires the status reporter if one was injected. The channelID arg is
// overridden by the manager's wrapper, so we pass the platform ID for clarity.
func (c *Channel) report(state, detail string) {
	if c.reporter != nil {
		c.reporter(Platform, state, detail)
	}
}

// New builds a Feishu channel from config. Required settings: app_id, app_secret.
func New(cfg channels.ChannelConfig) (channels.Channel, error) {
	appID := cfg.Get("app_id")
	appSecret := cfg.Get("app_secret")
	if appID == "" || appSecret == "" {
		return nil, fmt.Errorf("feishu: app_id and app_secret are required")
	}
	return &Channel{
		appID:     appID,
		appSecret: appSecret,
		api:       lark.NewClient(appID, appSecret),
	}, nil
}

func (c *Channel) ID() string { return Platform }

func (c *Channel) Capabilities() channels.Capabilities {
	return channels.Capabilities{Text: true}
}

// Start opens the long connection and pumps normalized inbound messages to sink.
// It blocks until ctx is cancelled.
//
// Note: larkws Client.Start ends in an unconditional `select{}` and does not
// return on ctx cancellation (it only honors ctx inside its internal loops). We
// therefore run it in a child goroutine and own the ctx wait here, calling Close
// on cancellation so the manager's Stop returns promptly. The SDK's parked
// goroutine is reclaimed at process exit.
func (c *Channel) Start(ctx context.Context, sink channels.InboundSink) error {
	handler := dispatcher.NewEventDispatcher("", "").
		OnP2MessageReceiveV1(func(eventCtx context.Context, event *larkim.P2MessageReceiveV1) error {
			if msg, ok := c.toInbound(event); ok {
				if len(msg.Media) > 0 && event.Event != nil && event.Event.Message != nil {
					c.hydrateAttachments(eventCtx, deref(event.Event.Message.MessageId), &msg)
				}
				sink(eventCtx, msg)
			}
			return nil
		})

	// Resolve our own bot open_id once so group @-mention detection can match the
	// exact bot (not just "any mention"). Best-effort: on failure we log and leave
	// botOpenID empty, and toInbound falls back to the "any mention" proxy.
	c.botOpenID = c.fetchBotOpenID(ctx)

	c.report(channels.StatusConnecting, "")
	ws := larkws.NewClient(c.appID, c.appSecret,
		larkws.WithEventHandler(handler),
		larkws.WithAutoReconnect(true),
		larkws.WithLogLevel(larkcore.LogLevelInfo),
		larkws.WithOnReady(func() { c.report(channels.StatusConnected, "") }),
		larkws.WithOnReconnecting(func() { c.report(channels.StatusReconnecting, "") }),
		larkws.WithOnReconnected(func() { c.report(channels.StatusConnected, "") }),
		larkws.WithOnDisconnected(func() { c.report(channels.StatusDisconnected, "") }),
		larkws.WithOnError(func(err error) {
			detail := ""
			if err != nil {
				detail = err.Error()
			}
			c.report(channels.StatusError, detail)
		}),
	)
	c.mu.Lock()
	c.ws = ws
	c.mu.Unlock()

	errCh := make(chan error, 1)
	go func() { errCh <- ws.Start(ctx) }()

	select {
	case <-ctx.Done():
		ws.Close()
		return ctx.Err()
	case err := <-errCh:
		// Terminal connect failure (e.g. bad credentials) with no reconnect.
		return err
	}
}

// fetchBotOpenID resolves this bot's own open_id via the bot info endpoint
// (not in the generated SDK services, so called as a raw tenant-token request).
// Returns "" on any failure; the caller treats that as "unknown" and degrades.
func (c *Channel) fetchBotOpenID(ctx context.Context) string {
	resp, err := c.api.Get(ctx, "/open-apis/bot/v3/info", nil, larkcore.AccessTokenTypeTenant)
	if err != nil || resp == nil || resp.StatusCode != 200 {
		slog.Warn("feishu: could not fetch bot identity; group @-mention will use the any-mention fallback", "err", err)
		return ""
	}
	var result struct {
		Code int `json:"code"`
		Bot  struct {
			OpenID string `json:"open_id"`
		} `json:"bot"`
	}
	if err := json.Unmarshal(resp.RawBody, &result); err != nil || result.Code != 0 {
		slog.Warn("feishu: could not parse bot identity", "err", err, "code", result.Code)
		return ""
	}
	return result.Bot.OpenID
}

// Stop closes the long connection.
func (c *Channel) Stop(ctx context.Context) error {
	c.mu.Lock()
	ws := c.ws
	c.mu.Unlock()
	if ws != nil {
		ws.Close()
	}
	return nil
}
