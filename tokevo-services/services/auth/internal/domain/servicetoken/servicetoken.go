package servicetoken

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

const Prefix = "svc"

const DefaultTTL = 30 * 24 * time.Hour

const MaxTTL = 365 * 24 * time.Hour

var (
	ErrInvalidServiceName = errors.New("service token: service_name is required")
	ErrInvalidAudience    = errors.New("service token: audience is required")
	ErrInvalidTTL         = errors.New("service token: ttl is invalid")
	ErrNotFound           = errors.New("service token: not found")
	ErrRevoked            = errors.New("service token: revoked")
	ErrExpired            = errors.New("service token: expired")
)

type Token struct {
	ID          string     `json:"id"`
	ServiceName string     `json:"service_name"`
	Audience    string     `json:"audience"`
	Scopes      []string   `json:"scopes,omitempty"`
	Prefix      string     `json:"prefix"`
	Suffix      string     `json:"suffix"`
	ExpiresAt   time.Time  `json:"expires_at"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type IssueInput struct {
	ServiceName string
	Audience    string
	Scopes      []string
	TTL         time.Duration
}

func Status(t Token, now time.Time) string {
	if t.RevokedAt != nil {
		return "revoked"
	}
	if !t.ExpiresAt.IsZero() && now.After(t.ExpiresAt) {
		return "expired"
	}
	return "active"
}

func (in *IssueInput) Validate() error {
	in.ServiceName = strings.TrimSpace(in.ServiceName)
	in.Audience = strings.TrimSpace(in.Audience)
	if in.ServiceName == "" {
		return ErrInvalidServiceName
	}
	if in.Audience == "" {
		return ErrInvalidAudience
	}
	if in.TTL <= 0 {
		in.TTL = DefaultTTL
	}
	if in.TTL > MaxTTL {
		return ErrInvalidTTL
	}
	cleaned := make([]string, 0, len(in.Scopes))
	for _, scope := range in.Scopes {
		scope = strings.TrimSpace(scope)
		if scope != "" {
			cleaned = append(cleaned, scope)
		}
	}
	in.Scopes = cleaned
	return nil
}

func GenerateSecret() (token string, hash string, err error) {
	body := make([]byte, 24)
	if _, err := rand.Read(body); err != nil {
		return "", "", err
	}
	suffix := hex.EncodeToString(body)
	token = Prefix + "_" + suffix
	sum := sha256.Sum256([]byte(token))
	hash = hex.EncodeToString(sum[:])
	return token, hash, nil
}

func HashToken(rawToken string) string {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func SuffixOf(rawToken string) string {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return ""
	}
	const n = 6
	if len(rawToken) <= n {
		return rawToken
	}
	return rawToken[len(rawToken)-n:]
}
