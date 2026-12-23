package claudepool

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/hkdf"

	legacycrypto "tokevo/contract/utils/crypto"
	domain "tokevo/core/internal/domain/routing/claudepool"
)

type KeyConfig struct {
	Current              string
	CurrentID            string
	Previous             string
	PreviousID           string
	LegacySecret         string
	LegacySecretPrevious string
}

type Cipher struct {
	cfg KeyConfig
}

func NewCipher(cfg KeyConfig) (*Cipher, error) {
	if strings.TrimSpace(cfg.Current) == "" {
		return nil, errors.New("claude pool: encryption key is empty")
	}
	if strings.TrimSpace(cfg.CurrentID) == "" {
		return nil, errors.New("claude pool: encryption key id is empty")
	}
	if cfg.CurrentID == domain.LegacyKeyID {
		return nil, fmt.Errorf("claude pool: key id %q is reserved for migrated rows", domain.LegacyKeyID)
	}
	if cfg.Previous != "" && strings.TrimSpace(cfg.PreviousID) == "" {
		return nil, errors.New("claude pool: previous encryption key is set without an id")
	}
	if cfg.PreviousID != "" && cfg.PreviousID == cfg.CurrentID {
		return nil, errors.New("claude pool: previous key id equals the current key id; a rotation needs a NEW id or old ciphertext becomes undecryptable")
	}
	if cfg.PreviousID == domain.LegacyKeyID {
		return nil, fmt.Errorf("claude pool: previous key id %q is reserved for migrated rows", domain.LegacyKeyID)
	}
	return &Cipher{cfg: cfg}, nil
}

func (c *Cipher) CurrentKeyID() string { return c.cfg.CurrentID }

func (c *Cipher) Encrypt(plaintext, aad string) (string, string, error) {
	gcm, err := c.aead(c.cfg.Current, c.cfg.CurrentID)
	if err != nil {
		return "", "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return base64.StdEncoding.EncodeToString(sealed), c.cfg.CurrentID, nil
}

func (c *Cipher) Decrypt(keyID, ciphertext, aad string) (string, error) {
	switch keyID {
	case domain.LegacyKeyID:
		if c.cfg.LegacySecret == "" {
			return "", errors.New("claude pool: legacy row but MODEL_PROVIDER_SECRET is not configured")
		}
		return legacycrypto.DecryptWithPrevious(c.cfg.LegacySecret, c.cfg.LegacySecretPrevious, ciphertext)
	case c.cfg.CurrentID:
		return c.open(c.cfg.Current, keyID, ciphertext, aad)
	case c.cfg.PreviousID:
		if c.cfg.Previous == "" {
			return "", fmt.Errorf("claude pool: no key configured for id %q", keyID)
		}
		return c.open(c.cfg.Previous, keyID, ciphertext, aad)
	default:
		return "", fmt.Errorf("claude pool: unknown key id %q", keyID)
	}
}

func (c *Cipher) open(secret, keyID, ciphertext, aad string) (string, error) {
	gcm, err := c.aead(secret, keyID)
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("claude pool: ciphertext is not base64: %w", err)
	}
	if len(data) < gcm.NonceSize() {
		return "", errors.New("claude pool: ciphertext too short")
	}
	nonce, body := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, body, []byte(aad))
	if err != nil {
		return "", errors.New("claude pool: decryption failed (wrong key, tampered row, or moved between organizations)")
	}
	return string(plain), nil
}

func (c *Cipher) aead(secret, keyID string) (cipher.AEAD, error) {
	r := hkdf.New(sha256.New, []byte(secret), []byte("tokevo-claude-pool-v1"), []byte(keyID))
	key := make([]byte, 32)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (c *Cipher) DecryptableKeyIDs() []string {
	ids := []string{c.cfg.CurrentID}
	if c.cfg.Previous != "" && c.cfg.PreviousID != "" {
		ids = append(ids, c.cfg.PreviousID)
	}
	if c.cfg.LegacySecret != "" {
		ids = append(ids, domain.LegacyKeyID)
	}
	return ids
}
