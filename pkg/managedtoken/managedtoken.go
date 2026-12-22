// Package managedtoken keeps a replacement for the GitHub token that a gateway
// (remote-mcp-manager) sends with every request, so that the token can be
// renewed without touching the gateway.
//
// The stored token is encrypted with a key derived from the gateway's token, and
// is only used for requests that carry that token. Changing the gateway's token
// therefore discards the stored one.
package managedtoken

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	// FileEnv is the path where the replacement token is stored.
	FileEnv = "GITHUB_TOKEN_FILE"
	// BaseEnv is the token the gateway sends.
	BaseEnv = "MCP_AUTH_TOKEN"
	// OwnerEnv, when set, is the only login a replacement token may belong to.
	OwnerEnv = "GITHUB_TOKEN_OWNER"
)

// Store reads and writes the replacement token.
type Store struct {
	path string
	base string
}

// FromEnv returns the configured store, or nil when the feature is off.
func FromEnv() *Store {
	path, base := os.Getenv(FileEnv), os.Getenv(BaseEnv)
	if path == "" || base == "" {
		return nil
	}
	return &Store{path: path, base: base}
}

// Matches reports whether token is the gateway's token.
func (s *Store) Matches(token string) bool {
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.base)) == 1
}

func (s *Store) aead() (cipher.AEAD, error) {
	key := sha256.Sum256([]byte("managedtoken\x00" + s.base))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Load returns the stored token. It returns false when there is none, or when it
// was stored for a different gateway token.
func (s *Store) Load() (string, bool, error) {
	sealed, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to read the stored token: %w", err)
	}
	aead, err := s.aead()
	if err != nil {
		return "", false, err
	}
	token, err := aead.Open(nil, nil, sealed, nil)
	if err != nil {
		return "", false, nil //nolint:nilerr // stale file: the gateway token changed
	}
	return string(token), true, nil
}

// Save stores token, replacing the previous one atomically.
func (s *Store) Save(token string) error {
	aead, err := s.aead()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".token-*") // created with mode 0600
	if err != nil {
		return fmt.Errorf("failed to store the token: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(aead.Seal(nil, nil, []byte(token), nil))
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("failed to store the token: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("failed to store the token: %w", err)
	}
	return nil
}

type ctxKey struct{}

// WithGateway marks a request as sent by the gateway.
func WithGateway(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxKey{}, true)
}

// FromGateway reports whether the request was sent by the gateway.
func FromGateway(ctx context.Context) bool {
	ok, _ := ctx.Value(ctxKey{}).(bool)
	return ok
}
