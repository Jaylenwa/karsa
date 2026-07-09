package wechat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// QRCode is a freshly minted login QR challenge.
type QRCode struct {
	Code     string // qrcode id, passed back to PollLoginStatus
	ImageURL string // url to a scannable QR image
}

// LoginResult is the outcome of one poll of the QR login status.
type LoginResult struct {
	Status   string // "wait" | "confirmed" | "expired"
	BotToken string // set when confirmed
	BaseURL  string // set when confirmed
}

// loginClient is used for the unauthenticated QR-login endpoints. Its timeout
// must exceed the get_qrcode_status long-poll hold.
func loginClient() *http.Client { return &http.Client{Timeout: 45 * time.Second} }

// FetchQRCode requests a new bot login QR. bot_type=3 selects the ClawBot type.
func FetchQRCode(ctx context.Context, baseURL string) (QRCode, error) {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	u := strings.TrimRight(baseURL, "/") + "/ilink/bot/get_bot_qrcode?bot_type=3"
	status, raw, err := doJSON(ctx, loginClient(), http.MethodGet, u, "", nil)
	if err != nil {
		return QRCode{}, err
	}
	if status < 200 || status >= 300 {
		return QRCode{}, fmt.Errorf("wechat: get_bot_qrcode HTTP %d: %s", status, truncate(string(raw), 200))
	}
	var resp struct {
		QRCode           string `json:"qrcode"`
		QRCodeImgContent string `json:"qrcode_img_content"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return QRCode{}, fmt.Errorf("wechat: decode get_bot_qrcode: %w", err)
	}
	if resp.QRCode == "" {
		return QRCode{}, fmt.Errorf("wechat: get_bot_qrcode returned no qrcode")
	}
	return QRCode{Code: resp.QRCode, ImageURL: resp.QRCodeImgContent}, nil
}

// PollLoginStatus does one long-poll of the QR status. On confirmation it
// returns the bot token and base url; otherwise Status is "wait"/"expired".
func PollLoginStatus(ctx context.Context, baseURL, qrcode string) (LoginResult, error) {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	u := strings.TrimRight(baseURL, "/") + "/ilink/bot/get_qrcode_status?qrcode=" + url.QueryEscape(qrcode)
	status, raw, err := doJSON(ctx, loginClient(), http.MethodGet, u, "", nil)
	if err != nil {
		return LoginResult{}, err
	}
	if status < 200 || status >= 300 {
		return LoginResult{}, fmt.Errorf("wechat: get_qrcode_status HTTP %d: %s", status, truncate(string(raw), 200))
	}
	var resp struct {
		Status   string `json:"status"`
		BotToken string `json:"bot_token"`
		BaseURL  string `json:"baseurl"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return LoginResult{}, fmt.Errorf("wechat: decode get_qrcode_status: %w", err)
	}
	res := LoginResult{Status: resp.Status, BotToken: resp.BotToken, BaseURL: resp.BaseURL}
	// The status field may be omitted on success; treat a returned token as the
	// authoritative confirmation signal.
	if res.BotToken != "" && res.Status == "" {
		res.Status = "confirmed"
	}
	return res, nil
}

// BotIDFromToken exposes the bot-identity extraction for the app to derive the
// stored AccountID / encryption AAD.
func BotIDFromToken(token string) string { return botIDFromToken(token) }
