package wechat

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// defaultBaseURL is the iLink/ClawBot API host.
const defaultBaseURL = "https://ilinkai.weixin.qq.com"

// uin builds a fresh X-WECHAT-UIN header value: base64(decimal(random uint32)).
// iLink expects a new value per request.
func uin() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	n := binary.BigEndian.Uint32(b[:])
	return base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(n), 10)))
}

// clientID builds a per-message idempotency id for sendmessage. iLink requires a
// unique client_id on every outbound message for server-side dedup.
func clientID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "karsa-" + hex.EncodeToString(b[:])
}

// doJSON performs an iLink HTTP request with the required headers. token may be
// empty (the QR-login endpoints are unauthenticated). On a non-2xx status the
// body is still returned so callers can inspect error payloads.
func doJSON(ctx context.Context, client *http.Client, method, url, token string, body any) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("wechat: marshal request: %w", err)
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("AuthorizationType", "ilink_bot_token")
	req.Header.Set("X-WECHAT-UIN", uin())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}
