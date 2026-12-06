// Package secretbox encrypts small secrets (API upstream credentials and
// tokens) at rest with AES-256-GCM.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Box struct {
	aead cipher.AEAD
}

// OpenOrCreate loads a 32-byte key from SUBHUB_SECRET_KEY (base64) or from the
// given file, creating the file with 0600 permissions when absent.
func OpenOrCreate(path string) (*Box, error) {
	var key []byte
	if raw := strings.TrimSpace(os.Getenv("SUBHUB_SECRET_KEY")); raw != "" {
		var err error
		key, err = decodeKey(raw)
		if err != nil {
			return nil, fmt.Errorf("SUBHUB_SECRET_KEY: %w", err)
		}
	} else {
		if path == "" {
			return nil, errors.New("secret key path is empty")
		}
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			key, err = decodeKey(strings.TrimSpace(string(data)))
			if err != nil {
				return nil, fmt.Errorf("read secret key: %w", err)
			}
		case errors.Is(err, os.ErrNotExist):
			key = make([]byte, 32)
			if _, err := rand.Read(key); err != nil {
				return nil, err
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return nil, err
			}
			enc := base64.StdEncoding.EncodeToString(key)
			if err := os.WriteFile(path, []byte(enc+"\n"), 0o600); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("read secret key: %w", err)
		}
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("secret key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

func decodeKey(raw string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	// Also accept a raw 32-byte string for convenience in tests/env.
	if len(raw) == 32 {
		return []byte(raw), nil
	}
	return nil, errors.New("key must be base64 or 32 raw bytes")
}

func (b *Box) Seal(plaintext []byte) (string, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := b.aead.Seal(nonce, nonce, plaintext, nil)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

func (b *Box) Open(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode secret: %w", err)
	}
	nonceSize := b.aead.NonceSize()
	if len(raw) < nonceSize {
		return nil, errors.New("secret is truncated")
	}
	plain, err := b.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return nil, errors.New("secret key does not match this database")
	}
	return plain, nil
}
