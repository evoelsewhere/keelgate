// Package secretbox seals the credentials the platform stores, with
// AES-256-GCM under the one key of the install. Each sealed value is bound to
// the place it belongs to, so a value copied elsewhere does not open.
//
// See docs/adr/2026-12-23-console-setup.md, section 1.
package secretbox

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

// EnvKey is the environment variable that holds the key of the install.
const EnvKey = "KEELGATE_SECRETS_ENCRYPTION_KEY"

// prefix marks a sealed value and names its format.
const prefix = "keelgate-sealed:v1:"

// keySize is the AES-256 key length.
const keySize = 32

var (
	// ErrKey reports a missing or malformed encryption key.
	ErrKey = errors.New("invalid secrets encryption key")
	// ErrOpen reports a value that does not open: it is not sealed, it was
	// changed, or it was sealed under another key or for another place.
	ErrOpen = errors.New("sealed value cannot be opened")
)

// Box seals credentials with the key of the install.
type Box struct{ aead cipher.AEAD }

// New returns a Box on a 32 byte key.
func New(key []byte) (*Box, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("%w: it must be %d bytes", ErrKey, keySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("new aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("new gcm: %w", err)
	}
	return &Box{aead: aead}, nil
}

// Load reads the key from EnvKey: base64, 32 bytes. There is no fallback, so
// a process without the key refuses to start. No error carries the value.
func Load() (*Box, error) {
	raw := os.Getenv(EnvKey)
	if raw == "" {
		return nil, fmt.Errorf("%w: %s is required (base64 of %d bytes)", ErrKey, EnvKey, keySize)
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %s is not valid base64", ErrKey, EnvKey)
	}
	if len(key) != keySize {
		return nil, fmt.Errorf("%w: %s must decode to %d bytes", ErrKey, EnvKey, keySize)
	}
	return New(key)
}

// Seal encrypts plaintext for one place.
func (b *Box) Seal(place string, plaintext []byte) (string, error) {
	if place == "" {
		return "", errors.New("seal: no place")
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("seal: nonce: %w", err)
	}
	sealed := b.aead.Seal(nonce, nonce, plaintext, []byte(place))
	return prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Open decrypts a value Seal made for place.
func (b *Box) Open(place, sealed string) ([]byte, error) {
	encoded, ok := strings.CutPrefix(sealed, prefix)
	if !ok {
		return nil, ErrOpen
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	n := b.aead.NonceSize()
	if err != nil || len(raw) < n {
		return nil, ErrOpen
	}
	plaintext, err := b.aead.Open(nil, raw[:n], raw[n:], []byte(place))
	if err != nil {
		return nil, ErrOpen
	}
	return plaintext, nil
}

// Sealed reports whether data is a sealed value.
func Sealed(data []byte) bool { return bytes.HasPrefix(data, []byte(prefix)) }
