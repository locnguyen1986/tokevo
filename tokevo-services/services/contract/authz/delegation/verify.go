package delegation

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func Verify(rawToken string, opts VerifyOptions) (*Claims, error) {
	if opts.PublicKeys == nil {
		return nil, fmt.Errorf("delegation.Verify: PublicKeys resolver required")
	}
	if opts.AcceptedAudience == "" {
		return nil, fmt.Errorf("delegation.Verify: AcceptedAudience required")
	}

	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"EdDSA"}),
		jwt.WithoutClaimsValidation(),
	)

	claims := &Claims{}
	tok, err := parser.ParseWithClaims(rawToken, claims, func(t *jwt.Token) (interface{}, error) {
		kid, _ := t.Header["kid"].(string)
		key, kerr := opts.PublicKeys.PublicKey(kid)
		if kerr != nil {
			return nil, ErrUnknownKey
		}
		if _, ok := t.Method.(*jwt.SigningMethodEd25519); !ok {
			return nil, ErrSignatureInvalid
		}
		return ed25519.PublicKey(key), nil
	})
	if err != nil {
		if errors.Is(err, ErrUnknownKey) {
			return nil, ErrUnknownKey
		}
		return nil, ErrSignatureInvalid
	}
	if tok == nil || !tok.Valid {
		return nil, ErrSignatureInvalid
	}

	if claims.Issuer != Issuer {
		return nil, ErrIssuerMismatch
	}
	if !slices.Contains(claims.Audience, opts.AcceptedAudience) {
		return nil, ErrAudienceMismatch
	}
	if claims.TokevoDelegationPurpose == "" || !slices.Contains(opts.AllowedPurposes, claims.TokevoDelegationPurpose) {
		return nil, ErrPurposeNotAllowed
	}

	now := opts.Now
	if now == nil {
		now = func() int64 { return time.Now().Unix() }
	}
	nowSec := now()

	if claims.IssuedAt == nil || claims.ExpiresAt == nil || claims.NotBefore == nil {
		return nil, ErrMissingClaim
	}
	iat := claims.IssuedAt.Unix()
	exp := claims.ExpiresAt.Unix()
	nbf := claims.NotBefore.Unix()
	if exp-iat > MaxTTLSeconds {
		return nil, ErrTTLTooLong
	}
	if nowSec >= exp {
		return nil, ErrExpired
	}
	if nowSec < nbf {
		return nil, ErrNotYetValid
	}

	if claims.ID == "" {
		return nil, ErrMissingClaim
	}
	if claims.Subject == "" {
		return nil, ErrMissingClaim
	}
	if claims.TokevoPrincipalType == "" {
		return nil, ErrMissingClaim
	}
	if len(claims.TokevoDelegationPermissions) == 0 {
		return nil, ErrMissingClaim
	}
	if claims.TokevoRequestID == "" {
		return nil, ErrMissingClaim
	}

	if opts.Revocation == nil {
		return nil, ErrRevocationUnavailable
	}
	revoked, rerr := opts.Revocation.IsRevoked(claims.ID)
	if rerr != nil {
		return nil, ErrRevocationUnavailable
	}
	if revoked {
		return nil, ErrJTIRevoked
	}

	return claims, nil
}
