package passwordauth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type LinkPurpose string

const (
	PurposeVerifyEmail   LinkPurpose = "verify_email"
	PurposePasswordReset LinkPurpose = "password_reset"

	PurposeSecondFactor      LinkPurpose = "second_factor"
	PurposeSecondFactorSetup LinkPurpose = "second_factor_setup"
)

const (
	linkVersion   = "v1"
	keyLabel      = "tokevo-auth/password-links/v1"
	maxLinkLength = 2048
)

type LinkClaims struct {
	Purpose     LinkPurpose `json:"p"`
	UserID      string      `json:"sub"`
	Email       string      `json:"em"`
	ExpiresAt   int64       `json:"exp"`
	Fingerprint string      `json:"fp,omitempty"`
	Nonce       string      `json:"n"`
}

type LinkSigner struct {
	key []byte
	now func() time.Time
}

func NewLinkSigner(secret string) (*LinkSigner, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("password links need an encryption secret")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(keyLabel))
	return &LinkSigner{key: mac.Sum(nil), now: time.Now}, nil
}

func (s *LinkSigner) Issue(purpose LinkPurpose, userID, email, fingerprint string, ttl time.Duration) (string, error) {
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	claims := LinkClaims{
		Purpose:     purpose,
		UserID:      userID,
		Email:       strings.ToLower(strings.TrimSpace(email)),
		ExpiresAt:   s.now().Add(ttl).Unix(),
		Fingerprint: fingerprint,
		Nonce:       base64.RawURLEncoding.EncodeToString(nonce),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	body := linkVersion + "." + base64.RawURLEncoding.EncodeToString(payload)
	return body + "." + base64.RawURLEncoding.EncodeToString(s.sign(body)), nil
}

func (s *LinkSigner) Verify(raw string, purpose LinkPurpose) (LinkClaims, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxLinkLength {
		return LinkClaims{}, ErrInvalidLink
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || parts[0] != linkVersion {
		return LinkClaims{}, ErrInvalidLink
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, s.sign(parts[0]+"."+parts[1])) {
		return LinkClaims{}, ErrInvalidLink
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return LinkClaims{}, ErrInvalidLink
	}
	var claims LinkClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return LinkClaims{}, ErrInvalidLink
	}
	if claims.Purpose != purpose || claims.UserID == "" || claims.Email == "" {
		return LinkClaims{}, ErrInvalidLink
	}
	if s.now().Unix() > claims.ExpiresAt {
		return LinkClaims{}, ErrInvalidLink
	}
	return claims, nil
}

func (s *LinkSigner) sign(body string) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(body))
	return mac.Sum(nil)
}

func CredentialFingerprint(credentialID string, createdAt int64) string {
	if credentialID == "" {
		return "none"
	}
	sum := sha256.Sum256([]byte(credentialID + "|" + time.UnixMilli(createdAt).UTC().Format(time.RFC3339Nano)))
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}
