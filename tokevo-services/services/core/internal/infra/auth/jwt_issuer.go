package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"tokevo/core/internal/domain/people/user"
)

// TokenIssuer signs the access token of an operator impersonation, which the
// gateway checks like any other session.
type TokenIssuer struct {
	signingKey []byte
	issuer     string
	accessTTL  time.Duration
}

// NewTokenIssuer creates a token issuer.
// signingKey must be at least 32 bytes.
func NewTokenIssuer(signingKey []byte, issuer string, accessTTL time.Duration) (*TokenIssuer, error) {
	if len(signingKey) < 32 {
		return nil, fmt.Errorf("signing key must be at least 32 bytes, got %d", len(signingKey))
	}
	if issuer == "" {
		issuer = "tokevo"
	}
	if accessTTL <= 0 {
		accessTTL = time.Hour
	}
	return &TokenIssuer{
		signingKey: signingKey,
		issuer:     issuer,
		accessTTL:  accessTTL,
	}, nil
}

// IssueImpersonationAccessToken creates a signed access token for the target user
// with additional claims identifying the admin who initiated the impersonation.
func (t *TokenIssuer) IssueImpersonationAccessToken(u *user.User, roles []string, impersonatorID, impersonatorEmail string) (string, error) {
	now := time.Now().UTC()
	jti, err := generateJTI()
	if err != nil {
		return "", fmt.Errorf("generate jti: %w", err)
	}

	claims := jwt.MapClaims{
		"sub":                      strconv.FormatUint(uint64(u.ID), 10),
		"iss":                      t.issuer,
		"iat":                      now.Unix(),
		"exp":                      now.Add(t.accessTTL).Unix(),
		"jti":                      jti,
		"type":                     "access",
		"tokevo.principal.type":    "user",
		"tokevo.token.lightweight": true,
		"attributes": map[string]any{
			"impersonated_by_id":    impersonatorID,
			"impersonated_by_email": impersonatorEmail,
		},
	}

	if u.Email != nil {
		claims["email"] = *u.Email
	}
	if u.Name != nil {
		claims["name"] = *u.Name
	}
	if u.Username != nil {
		claims["preferred_username"] = *u.Username
	}
	if u.Picture != nil {
		claims["picture"] = *u.Picture
	}
	if len(roles) > 0 {
		claims["roles"] = roles
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(t.signingKey)
}

// AccessTTL returns the configured access token TTL.
func (t *TokenIssuer) AccessTTL() time.Duration {
	return t.accessTTL
}

func generateJTI() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
