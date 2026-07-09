package wechat

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// cdnBaseURL is the WeChat C2C media CDN. All media bytes are AES-128-ECB
// encrypted before upload and after download.
const cdnBaseURL = "https://novac2c.cdn.weixin.qq.com/c2c"

// maxWeChatMediaBytes caps a single media download/upload to avoid unbounded
// memory use on a hostile or buggy CDN response.
const maxWeChatMediaBytes = 100 << 20 // 100 MiB

var hex32RE = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// aesECBPaddedSize returns the AES-128-ECB (PKCS#7) ciphertext length for a
// plaintext of the given size. iLink's getuploadurl wants this as filesize.
func aesECBPaddedSize(plaintextLen int) int {
	if plaintextLen < 0 {
		return 0
	}
	return ((plaintextLen + aes.BlockSize) / aes.BlockSize) * aes.BlockSize
}

func pkcs7Pad(b []byte, blockSize int) []byte {
	n := blockSize - (len(b) % blockSize)
	return append(b, bytes.Repeat([]byte{byte(n)}, n)...)
}

func pkcs7Unpad(b []byte, blockSize int) ([]byte, error) {
	if len(b) == 0 || len(b)%blockSize != 0 {
		return nil, fmt.Errorf("invalid padded length %d", len(b))
	}
	n := int(b[len(b)-1])
	if n == 0 || n > blockSize || n > len(b) {
		return nil, fmt.Errorf("invalid pkcs7 padding")
	}
	for i := len(b) - n; i < len(b); i++ {
		if b[i] != byte(n) {
			return nil, fmt.Errorf("invalid pkcs7 padding")
		}
	}
	return b[:len(b)-n], nil
}

func encryptAESECB(plaintext, key []byte) ([]byte, error) {
	if len(key) != 16 {
		return nil, fmt.Errorf("aes key must be 16 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	padded := pkcs7Pad(plaintext, aes.BlockSize)
	out := make([]byte, len(padded))
	for i := 0; i < len(padded); i += aes.BlockSize {
		block.Encrypt(out[i:i+aes.BlockSize], padded[i:i+aes.BlockSize])
	}
	return out, nil
}

func decryptAESECB(ciphertext, key []byte) ([]byte, error) {
	if len(key) != 16 {
		return nil, fmt.Errorf("aes key must be 16 bytes, got %d", len(key))
	}
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("ciphertext length %d not aligned to block", len(ciphertext))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(ciphertext))
	for i := 0; i < len(ciphertext); i += aes.BlockSize {
		block.Decrypt(out[i:i+aes.BlockSize], ciphertext[i:i+aes.BlockSize])
	}
	return pkcs7Unpad(out, aes.BlockSize)
}

// parseAesKey decodes an iLink AES key into a raw 16-byte key. Two shapes occur:
//   - item-level image aeskey: a plain 32-char hex string (NOT base64-wrapped)
//   - media.aes_key: base64(16 raw bytes) or base64(32-char hex ASCII)
func parseAesKey(aesKeyBase64, label string) ([]byte, error) {
	trimmed := strings.TrimSpace(aesKeyBase64)
	// A bare 32-char hex string is the item-level image key. (base64 of a 16-byte
	// key is 24 chars and of a 32-char hex string is 44 chars, so a 32-char
	// all-hex value is unambiguous.)
	if hex32RE.MatchString(trimmed) {
		k, err := hex.DecodeString(trimmed)
		if err != nil {
			return nil, fmt.Errorf("%s: aes_key hex: %w", label, err)
		}
		return k, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%s: aes_key base64: %w", label, err)
	}
	switch len(decoded) {
	case 16:
		return decoded, nil
	case 32:
		if hex32RE.Match(decoded) {
			k, err := hex.DecodeString(string(decoded))
			if err != nil {
				return nil, fmt.Errorf("%s: aes_key hex inside base64: %w", label, err)
			}
			return k, nil
		}
	}
	return nil, fmt.Errorf("%s: aes_key must be 16 raw bytes or 32-char hex (base64-wrapped), got %d", label, len(decoded))
}

// formatAesKeyForAPI encodes a raw 16-byte key as base64(hex_string), the shape
// iLink's sendmessage expects in an outbound CDNMedia.aes_key.
func formatAesKeyForAPI(key []byte) string {
	return base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(key)))
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func md5Hex(b []byte) string {
	h := md5.Sum(b)
	return hex.EncodeToString(h[:])
}

// detectImageMime sniffs the common image formats from magic bytes, defaulting
// to JPEG (the dominant WeChat image format).
func detectImageMime(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image/jpeg"
	case len(b) >= 8 && string(b[0:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	case len(b) >= 6 && (string(b[0:6]) == "GIF87a" || string(b[0:6]) == "GIF89a"):
		return "image/gif"
	case len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	default:
		return "image/jpeg"
	}
}

func buildCdnDownloadURL(encParam string) string {
	return fmt.Sprintf("%s/download?encrypted_query_param=%s", cdnBaseURL, url.QueryEscape(encParam))
}

func buildCdnUploadURL(uploadParam, filekey string) string {
	return fmt.Sprintf("%s/upload?encrypted_query_param=%s&filekey=%s",
		cdnBaseURL, url.QueryEscape(uploadParam), url.QueryEscape(filekey))
}

// fetchCdnBytes GETs raw (still-encrypted) bytes from the CDN, bounded by
// maxWeChatMediaBytes.
func fetchCdnBytes(ctx context.Context, client *http.Client, fullURL, label string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: new request: %w", label, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: get: %w", label, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWeChatMediaBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: read: %w", label, err)
	}
	if len(body) > maxWeChatMediaBytes {
		return nil, fmt.Errorf("%s: CDN body exceeds %d bytes", label, maxWeChatMediaBytes)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: CDN HTTP %d: %s", label, resp.StatusCode, truncate(string(body), 256))
	}
	return body, nil
}

// downloadAndDecryptCDN fetches an encrypted media blob and AES-128-ECB decrypts
// it with the key carried in the inbound message.
func downloadAndDecryptCDN(ctx context.Context, client *http.Client, encParam, aesKeyBase64, label string) ([]byte, error) {
	key, err := parseAesKey(aesKeyBase64, label)
	if err != nil {
		return nil, err
	}
	enc, err := fetchCdnBytes(ctx, client, buildCdnDownloadURL(encParam), label)
	if err != nil {
		return nil, err
	}
	plain, err := decryptAESECB(enc, key)
	if err != nil {
		return nil, fmt.Errorf("%s: decrypt: %w", label, err)
	}
	return plain, nil
}

const cdnUploadMaxRetries = 3

// uploadBufferToCDN AES-128-ECB encrypts plaintext and POSTs the ciphertext to
// the CDN. On success the CDN returns the download reference in the
// x-encrypted-param response header.
func uploadBufferToCDN(ctx context.Context, client *http.Client, cdnURL string, plaintext, aesKey []byte, label string) (downloadParam string, err error) {
	ciphertext, err := encryptAESECB(plaintext, aesKey)
	if err != nil {
		return "", fmt.Errorf("%s: encrypt: %w", label, err)
	}
	var lastErr error
	for attempt := 1; attempt <= cdnUploadMaxRetries; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cdnURL, bytes.NewReader(ciphertext))
		if err != nil {
			return "", fmt.Errorf("%s: new request: %w", label, err)
		}
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			slog.Warn("wechat: CDN upload request failed", "label", label, "attempt", attempt, "err", err)
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			msg := resp.Header.Get("x-error-message")
			if msg == "" {
				msg = resp.Status
			}
			return "", fmt.Errorf("%s: CDN upload client error %d: %s", label, resp.StatusCode, msg)
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("%s: CDN upload server error %d", label, resp.StatusCode)
			slog.Warn("wechat: CDN upload server error", "label", label, "attempt", attempt, "status", resp.StatusCode)
			continue
		}
		dl := resp.Header.Get("x-encrypted-param")
		if dl == "" {
			lastErr = fmt.Errorf("%s: CDN response missing x-encrypted-param", label)
			slog.Warn("wechat: CDN upload bad response", "label", label, "attempt", attempt)
			continue
		}
		return dl, nil
	}
	return "", fmt.Errorf("%s: CDN upload failed after %d attempts: %w", label, cdnUploadMaxRetries, lastErr)
}
