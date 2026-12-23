package application

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"tokevo/auth/internal/domain/appaccess"
	"tokevo/auth/internal/domain/sso"
	"tokevo/auth/internal/infrastructure/oidc"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

type eligibilityStore struct {
	AppAccessStore
	err error
}

func (s eligibilityStore) FeedPosition(context.Context) (appaccess.Cursor, error) {
	return appaccess.Cursor{TxID: 1}, nil
}

func (s eligibilityStore) IdentityFromOIDCClaims(context.Context, oidc.Claims) (authpostgres.Identity, error) {
	return authpostgres.Identity{}, s.err
}

type fixedValidator struct {
	claims oidc.Claims
	err    error
}

func (v fixedValidator) Validate(context.Context, string) (oidc.Claims, error) {
	return v.claims, v.err
}

// A sign-in rule that refuses the person is an answer; only a failure to find
// out is an outage.
func TestEligibilitySeparatesRefusalsFromOutages(t *testing.T) {
	registry, err := appaccess.ParseRegistry("example-app=example-client=Example")
	if err != nil {
		t.Fatal(err)
	}
	claims := oidc.Claims{Audience: []string{"example-client"}, AuthorizedParty: "example-client", ExpiresAt: time.Now().Add(time.Hour)}
	for name, tc := range map[string]struct {
		identityErr, tokenErr error
		reason                string
		want                  error
	}{
		"sso required":     {identityErr: fmt.Errorf("check: %w", sso.ErrRequired), reason: "sso_required"},
		"domain mismatch":  {identityErr: sso.ErrDomainMismatch, reason: "sso_domain_mismatch"},
		"database down":    {identityErr: errors.New("connection refused"), want: ErrAppUnavailable},
		"realm keys down":  {tokenErr: oidc.ErrKeysUnavailable, want: ErrAppUnavailable},
		"token is invalid": {tokenErr: errors.New("bad signature"), want: ErrAppToken},
	} {
		t.Run(name, func(t *testing.T) {
			svc := NewAppAccessService(eligibilityStore{err: tc.identityErr}, fixedValidator{claims, tc.tokenErr}, AppAccessConfig{Registry: registry})
			got, err := svc.Eligibility(context.Background(), "token", "")
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.want == nil && (got.Decision.Result != appaccess.ResultDeny || got.Decision.Reason != tc.reason || len(got.Organizations) != 0) {
				t.Fatalf("answer = %+v, want deny %s", got, tc.reason)
			}
		})
	}
}
