package wechat

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func TestAESECBRoundTrip(t *testing.T) {
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	for _, plaintext := range [][]byte{
		[]byte(""),
		[]byte("hi"),
		[]byte("exactly-16-bytes"),
		bytes.Repeat([]byte("abc"), 1000),
	} {
		ct, err := encryptAESECB(plaintext, key)
		if err != nil {
			t.Fatalf("encrypt: %v", err)
		}
		if len(ct)%16 != 0 {
			t.Errorf("ciphertext length %d not block-aligned", len(ct))
		}
		pt, err := decryptAESECB(ct, key)
		if err != nil {
			t.Fatalf("decrypt: %v", err)
		}
		if !bytes.Equal(pt, plaintext) {
			t.Errorf("round trip mismatch: got %q want %q", pt, plaintext)
		}
	}
}

func TestEncryptAESECBRejectsBadKey(t *testing.T) {
	if _, err := encryptAESECB([]byte("x"), []byte("short")); err == nil {
		t.Error("expected error for non-16-byte key")
	}
}

func TestParseAesKey(t *testing.T) {
	raw := make([]byte, 16)
	for i := range raw {
		raw[i] = byte(i)
	}

	// Case 1: base64 of 16 raw bytes.
	rawB64 := base64.StdEncoding.EncodeToString(raw)
	if got, err := parseAesKey(rawB64, "raw"); err != nil || !bytes.Equal(got, raw) {
		t.Errorf("raw key: got %x err %v, want %x", got, err, raw)
	}

	// Case 2: base64 of 32-char hex ASCII.
	hexB64 := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(raw)))
	if got, err := parseAesKey(hexB64, "hex"); err != nil || !bytes.Equal(got, raw) {
		t.Errorf("hex key: got %x err %v, want %x", got, err, raw)
	}

	// Case 3: bare 32-char hex string (item-level image aeskey, not base64-wrapped).
	bareHex := hex.EncodeToString(raw)
	if got, err := parseAesKey(bareHex, "barehex"); err != nil || !bytes.Equal(got, raw) {
		t.Errorf("bare hex key: got %x err %v, want %x", got, err, raw)
	}

	// Case 4: garbage.
	if _, err := parseAesKey("!!!not-base64!!!", "bad"); err == nil {
		t.Error("expected error for invalid base64")
	}
}

func TestFormatAesKeyForAPIRoundTrip(t *testing.T) {
	raw := make([]byte, 16)
	for i := range raw {
		raw[i] = byte(i * 7)
	}
	got, err := parseAesKey(formatAesKeyForAPI(raw), "fmt")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Errorf("format/parse round trip: got %x want %x", got, raw)
	}
}

func TestDetectImageMime(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"jpeg", []byte{0xFF, 0xD8, 0xFF, 0x00}, "image/jpeg"},
		{"png", []byte("\x89PNG\r\n\x1a\n\x00"), "image/png"},
		{"gif", []byte("GIF89a..."), "image/gif"},
		{"webp", append([]byte("RIFF\x00\x00\x00\x00WEBP"), 0x00), "image/webp"},
		{"default", []byte("plain text"), "image/jpeg"},
	}
	for _, tc := range cases {
		if got := detectImageMime(tc.data); got != tc.want {
			t.Errorf("%s: detectImageMime = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestAesECBPaddedSize(t *testing.T) {
	cases := map[int]int{0: 16, 1: 16, 15: 16, 16: 32, 17: 32, 31: 32, 32: 48}
	for in, want := range cases {
		if got := aesECBPaddedSize(in); got != want {
			t.Errorf("aesECBPaddedSize(%d) = %d, want %d", in, got, want)
		}
	}
}
