package postgres

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/token"
)

func TestBearerRejectsNonAccessTokensBeforeLookup(t *testing.T) {
	store := &Store{jwtSecret: "test-signing-secret", jwtIssuer: "tokevo-auth", requireIssuer: true}
	for _, purpose := range []any{"refresh", "other", nil, []string{"access"}} {
		t.Run(fmtPurpose(purpose), func(t *testing.T) {
			claims := jwt.MapClaims{"sub": "7", "iss": "tokevo-auth", "exp": time.Now().Add(time.Hour).Unix()}
			if purpose != nil {
				claims["type"] = purpose
			}
			raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(store.jwtSecret))
			if err != nil {
				t.Fatal(err)
			}
			if _, accepted, err := store.IdentityFromBearer(context.Background(), raw); accepted || !errors.Is(err, ErrInvalidCredential) {
				t.Fatalf("accepted invalid purpose: %v", err)
			}
		})
	}
	for _, method := range []jwt.SigningMethod{jwt.SigningMethodHS256, jwt.SigningMethodHS384} {
		claims := jwt.MapClaims{"sub": "7", "iss": "tokevo-auth", "type": "access"}
		if method.Alg() == "HS384" {
			claims["exp"] = time.Now().Add(time.Hour).Unix()
		}
		raw, err := jwt.NewWithClaims(method, claims).SignedString([]byte(store.jwtSecret))
		if err != nil {
			t.Fatal(err)
		}
		if _, accepted, err := store.IdentityFromBearer(context.Background(), raw); accepted || !errors.Is(err, ErrInvalidCredential) {
			t.Fatal("accepted token without expiry or with wrong algorithm")
		}
	}
}

const sessionID = "6f1ab1a0-3f3c-4c7e-9d5b-0d1f6e0b7a11"

func fmtPurpose(purpose any) string {
	if value, ok := purpose.(string); ok {
		return value
	}
	return "missing-or-malformed"
}

func TestSessionIssuerBearerPurpose(t *testing.T) {
	store := openTestStore(t)
	store.jwtSecret = strings.Repeat("fixture-", 8)
	ctx := context.Background()
	user, err := store.UpsertUser(ctx, identity.ExternalIdentity{Provider: "email_code", Issuer: "tokevo-auth", Subject: "purpose-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := token.NewIssuer([]byte(store.jwtSecret), "tokevo-auth", "", time.Hour, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := issuer.IssuePair(user, nil, 1, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreRefreshToken(ctx, user.ID, sessionID, token.Hash(pair.RefreshToken), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, accepted, err := store.IdentityFromBearer(ctx, pair.AccessToken); err != nil || !accepted {
		t.Fatalf("access: %v", err)
	}
	for _, revoke := range []bool{false, true} {
		if revoke {
			if err := store.RevokeRefreshToken(ctx, token.Hash(pair.RefreshToken)); err != nil {
				t.Fatal(err)
			}
		}
		if _, accepted, err := store.IdentityFromBearer(ctx, pair.RefreshToken); accepted || !errors.Is(err, ErrInvalidCredential) {
			t.Fatalf("refresh: %v", err)
		}
	}
	legacy, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": strconv.FormatInt(user.ID, 10), "iss": "tokevo-auth", "exp": time.Now().Add(time.Minute).Unix(), "tokevo.token.lightweight": true}).SignedString([]byte(store.jwtSecret))
	if err != nil {
		t.Fatal(err)
	}
	if _, accepted, err := store.IdentityFromBearer(ctx, legacy); err != nil || !accepted {
		t.Fatalf("legacy access: %v", err)
	}
}

func TestRefreshRotationAtomic(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	user, err := store.UpsertUser(ctx, identity.ExternalIdentity{Provider: "email_code", Issuer: "tokevo-auth", Subject: "rotation-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	expires := time.Now().Add(time.Hour)
	if err := store.StoreRefreshToken(ctx, user.ID, sessionID, "old", expires); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, replacement := range []string{"new-one", "new-two"} {
		workers.Add(1)
		go func(hash string) {
			defer workers.Done()
			<-start
			results <- store.RotateRefreshToken(ctx, user.ID, sessionID, "old", hash, expires)
		}(replacement)
	}
	close(start)
	workers.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else if !errors.Is(err, ErrInvalidCredential) {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("winners = %d", winners)
	}
	if _, _, err := store.ValidateRefreshToken(ctx, "old"); !errors.Is(err, ErrInvalidCredential) {
		t.Fatal("old token still valid")
	}
	if err := store.StoreRefreshToken(ctx, user.ID, sessionID, "rollback-old", expires); err != nil {
		t.Fatal(err)
	}
	if err := store.RotateRefreshToken(ctx, user.ID, sessionID, "rollback-old", "old", expires); err == nil {
		t.Fatal("duplicate replacement succeeded")
	}
	if _, _, err := store.ValidateRefreshToken(ctx, "rollback-old"); err != nil {
		t.Fatalf("failed insert consumed old token: %v", err)
	}
	if err := store.StoreRefreshToken(ctx, user.ID, sessionID, "expired", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.RotateRefreshToken(ctx, user.ID, sessionID, "expired", "expired-new", expires); !errors.Is(err, ErrInvalidCredential) {
		t.Fatal("expired refresh rotated")
	}
	if _, err := store.db.ExecContext(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", user.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.RotateRefreshToken(ctx, user.ID, sessionID, "rollback-old", "disabled", expires); !errors.Is(err, ErrInvalidCredential) {
		t.Fatal("disabled user refreshed")
	}
}

func TestIssuedSessionsCarryTheConfiguredAudience(t *testing.T) {
	store := openTestStore(t)
	store.jwtSecret = strings.Repeat("fixture-", 8)
	store.jwtAudience = "tokevo-api"
	user := mustUser(t, store, "audience", "audience@example.com")
	for audience, want := range map[string]bool{"tokevo-api": true, "": false} {
		issuer, err := token.NewIssuer([]byte(store.jwtSecret), store.jwtIssuer, audience, time.Hour, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		pair, err := issuer.IssuePair(user, nil, 1, sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.StoreRefreshToken(ctx(), user.ID, sessionID, token.Hash(pair.RefreshToken), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := store.IdentityFromBearer(ctx(), pair.AccessToken); ok != want {
			t.Fatalf("audience %q accepted=%v, want %v (%v)", audience, ok, want, err)
		}
	}
}
