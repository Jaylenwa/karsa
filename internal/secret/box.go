// Package secret provides at-rest encryption for small sensitive values (e.g.
// an IM app secret stored in the 0644 config.json). It uses AES-256-GCM with a
// random 32-byte key kept in a 0600 file beside the data dir.
//
// Threat model: this raises the bar against accidental disclosure of config.json
// (0644 mode, backups, screen-shares, support bundles) and other-user reads on a
// shared machine. It does NOT defend against an attacker who can already read the
// user's files as the user — they can read the key file too. OS-keychain-backed
// keys are a future option.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const keyLen = 32 // AES-256

// Box encrypts/decrypts values under a key persisted at keyPath. The key is
// created once on first use and reused thereafter.
type Box struct {
	keyPath string

	mu  sync.Mutex
	key []byte // loaded lazily
}

// New returns a Box backed by the key file at keyPath. The key file is created
// on first Encrypt/Decrypt if absent.
func New(keyPath string) *Box {
	return &Box{keyPath: keyPath}
}

// loadKey loads or creates the key. Create-once via O_EXCL: if two processes
// race, the loser falls back to reading the winner's key, so a single key is
// ever used (otherwise prior ciphertext would become undecryptable).
func (b *Box) loadKey() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.key != nil {
		return b.key, nil
	}

	if data, err := os.ReadFile(b.keyPath); err == nil {
		if len(data) != keyLen {
			return nil, fmt.Errorf("secret: key file %s has wrong size %d", b.keyPath, len(data))
		}
		b.key = data
		return b.key, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(b.keyPath), 0700); err != nil {
		return nil, err
	}
	key := make([]byte, keyLen)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(b.keyPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		if os.IsExist(err) {
			// Lost the create race; read the winner's key.
			data, rerr := os.ReadFile(b.keyPath)
			if rerr != nil {
				return nil, rerr
			}
			if len(data) != keyLen {
				return nil, fmt.Errorf("secret: key file %s has wrong size %d", b.keyPath, len(data))
			}
			b.key = data
			return b.key, nil
		}
		return nil, err
	}
	defer f.Close()
	if _, err := f.Write(key); err != nil {
		return nil, err
	}
	b.key = key
	return b.key, nil
}

func (b *Box) aead() (cipher.AEAD, error) {
	key, err := b.loadKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Encrypt seals plaintext, binding it to aad (decryption fails if aad differs).
// The nonce is prepended to the ciphertext; the result is base64 (std encoding).
func (b *Box) Encrypt(plaintext, aad string) (string, error) {
	gcm, err := b.aead()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a value produced by Encrypt with the same aad.
func (b *Box) Decrypt(encoded, aad string) (string, error) {
	gcm, err := b.aead()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return "", errors.New("secret: ciphertext too short")
	}
	nonce, ct := raw[:ns], raw[ns:]
	plain, err := gcm.Open(nil, nonce, ct, []byte(aad))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
