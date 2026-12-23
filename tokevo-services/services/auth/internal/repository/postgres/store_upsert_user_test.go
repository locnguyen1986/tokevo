package postgres

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"tokevo/auth/internal/domain/identity"
)

func TestUpsertUserRebindOnIssuerSwitch(t *testing.T) {
	store := openTestStore(t)
	store.SetRebindIssuers([]string{"https://idp.example.com/realms/old"})
	ctx := context.Background()

	original, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/old", Subject: "uuid-old-1",
		Email: "carol@example.com", EmailVerified: true, Name: "Carol", Username: "carol",
	})
	if err != nil {
		t.Fatalf("provision carol on old realm: %v", err)
	}

	rebound, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/new", Subject: "uuid-new-1",
		Email: "Carol@Example.com", EmailVerified: true, Name: "Carol N", Username: "carol",
	})
	if err != nil {
		t.Fatalf("login carol on new realm: %v", err)
	}

	if rebound.ID != original.ID {
		t.Fatalf("rebound id = %d, want original %d (a new row means orgs/RBAC/API keys were orphaned)", rebound.ID, original.ID)
	}
	if rebound.Issuer != "https://idp.example.com/realms/new" || rebound.Subject != "uuid-new-1" {
		t.Fatalf("row not re-keyed: issuer=%q subject=%q", rebound.Issuer, rebound.Subject)
	}
	var n int
	if err := store.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE lower(email) = 'carol@example.com'`).Scan(&n); err != nil {
		t.Fatalf("count carol rows: %v", err)
	}
	if n != 1 {
		t.Fatalf("carol rows = %d, want 1", n)
	}

	again, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/new", Subject: "uuid-new-1",
		Email: "carol@example.com", EmailVerified: true, Name: "Carol Renamed",
	})
	if err != nil {
		t.Fatalf("second login on new realm: %v", err)
	}
	if again.ID != original.ID || again.Name != "Carol Renamed" {
		t.Fatalf("fast path after rebind: id=%d name=%q, want id=%d name=Carol Renamed", again.ID, again.Name, original.ID)
	}
}

func TestUpsertUserNoRebindUnverifiedEmail(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	original, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/old", Subject: "uuid-old-2",
		Email: "dave@example.com", EmailVerified: true,
	})
	if err != nil {
		t.Fatalf("provision dave: %v", err)
	}

	imposter, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/new", Subject: "uuid-new-2",
		Email: "dave@example.com", EmailVerified: false,
	})
	if err != nil {
		t.Fatalf("unverified login: %v", err)
	}
	if imposter.ID == original.ID {
		t.Fatalf("unverified email rebound onto existing user %d", original.ID)
	}
}

func TestUpsertUserNoRebindAmbiguousEmail(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	for _, sub := range []string{"uuid-old-3a", "uuid-old-3b"} {
		if _, err := store.UpsertUser(ctx, identity.ExternalIdentity{
			Provider: "keycloak", Issuer: "https://idp.example.com/realms/old", Subject: sub,
			Email: "erin@example.com", EmailVerified: true,
		}); err != nil {
			t.Fatalf("provision %s: %v", sub, err)
		}
	}

	fresh, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/new", Subject: "uuid-new-3",
		Email: "erin@example.com", EmailVerified: true,
	})
	if err != nil {
		t.Fatalf("ambiguous login: %v", err)
	}
	if fresh.Issuer != "https://idp.example.com/realms/new" || fresh.Subject != "uuid-new-3" {
		t.Fatalf("expected fresh row for ambiguous email, got issuer=%q subject=%q", fresh.Issuer, fresh.Subject)
	}
	var n int
	if err := store.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE lower(email) = 'erin@example.com'`).Scan(&n); err != nil {
		t.Fatalf("count erin rows: %v", err)
	}
	if n != 3 {
		t.Fatalf("erin rows = %d, want 3 (two old + one fresh)", n)
	}
}

func TestUpsertUserNoRebindWithinSameIssuer(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	original, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/old", Subject: "uuid-old-4",
		Email: "frank@example.com", EmailVerified: true,
	})
	if err != nil {
		t.Fatalf("provision frank: %v", err)
	}

	second, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/old", Subject: "uuid-old-4-reissued",
		Email: "frank@example.com", EmailVerified: true,
	})
	if err != nil {
		t.Fatalf("same-issuer second subject: %v", err)
	}
	if second.ID == original.ID {
		t.Fatalf("same-issuer email match rebound row %d", original.ID)
	}
}

func TestUpsertUserNoRebindSoftDeleted(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	original, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/old", Subject: "uuid-old-5",
		Email: "grace@example.com", EmailVerified: true,
	})
	if err != nil {
		t.Fatalf("provision grace: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		`UPDATE users SET deleted_at = now() WHERE id = $1`, original.ID); err != nil {
		t.Fatalf("soft-delete grace: %v", err)
	}

	fresh, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/new", Subject: "uuid-new-5",
		Email: "grace@example.com", EmailVerified: true,
	})
	if err != nil {
		t.Fatalf("login after soft delete: %v", err)
	}
	if fresh.ID == original.ID {
		t.Fatalf("login resurrected soft-deleted row %d", original.ID)
	}
}

func TestIdentityFromBearerRejectsUnknownSubject(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	raw := signTestHS256(t, jwt.MapClaims{
		"iss":   "tokevo-auth",
		"sub":   "999999999",
		"email": "ghost@example.com",
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	_, ok, err := store.IdentityFromBearer(ctx, raw)
	if ok || !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("unknown-subject token: ok=%v err=%v, want ok=false ErrInvalidCredential", ok, err)
	}
}

func TestIdentityFromBearerResolvesExistingUser(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	u, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "https://idp.example.com/realms/old", Subject: "uuid-old-6",
		Email: "henry@example.com", EmailVerified: true,
	})
	if err != nil {
		t.Fatalf("provision henry: %v", err)
	}

	raw := signTestHS256(t, jwt.MapClaims{
		"iss": "tokevo-auth",
		"sub": strconv.FormatInt(u.ID, 10),
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	got, ok, err := store.IdentityFromBearer(ctx, raw)
	if err != nil || !ok {
		t.Fatalf("existing-user token: ok=%v err=%v", ok, err)
	}
	if got.Email != "henry@example.com" {
		t.Fatalf("resolved email = %q, want henry@example.com", got.Email)
	}
}

func signTestHS256(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	claims["type"] = "access"
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("test-signing-secret"))
	if err != nil {
		t.Fatalf("sign test token: %v", err)
	}
	return raw
}

func TestUpsertUserRebindOnlyFromListedIssuers(t *testing.T) {
	store := openTestStore(t)
	store.SetRebindIssuers([]string{"jan_legacy", "pending://*"})
	ctx := context.Background()
	newRealm := "https://idp.example.com/realms/current"

	for _, tc := range []struct {
		issuer string
		rebind bool
	}{
		{"jan_legacy", true},
		{"pending://provision-erin", true},
		{"https://idp.example.com/realms/other", false},
		{"pending", false},
	} {
		email := "u" + strconv.FormatInt(time.Now().UnixNano(), 36) + "@example.com"
		original, err := store.UpsertUser(ctx, identity.ExternalIdentity{Provider: "keycloak", Issuer: tc.issuer, Subject: "old-" + email, Email: email, EmailVerified: true})
		if err != nil {
			t.Fatalf("%s: provision: %v", tc.issuer, err)
		}
		signedIn, err := store.UpsertUser(ctx, identity.ExternalIdentity{Provider: "keycloak", Issuer: newRealm, Subject: "new-" + email, Email: email, EmailVerified: true})
		if err != nil {
			t.Fatalf("%s: sign in: %v", tc.issuer, err)
		}
		if got := signedIn.ID == original.ID; got != tc.rebind {
			t.Fatalf("%s: rebound=%v, want %v", tc.issuer, got, tc.rebind)
		}
	}

	store.SetRebindIssuers(nil)
	email := "none@example.com"
	original, _ := store.UpsertUser(ctx, identity.ExternalIdentity{Provider: "keycloak", Issuer: "jan_legacy", Subject: "old-none", Email: email, EmailVerified: true})
	signedIn, err := store.UpsertUser(ctx, identity.ExternalIdentity{Provider: "keycloak", Issuer: newRealm, Subject: "new-none", Email: email, EmailVerified: true})
	if err != nil || signedIn.ID == original.ID {
		t.Fatalf("rebound without an allowlist: %v %v", signedIn.ID == original.ID, err)
	}
}
