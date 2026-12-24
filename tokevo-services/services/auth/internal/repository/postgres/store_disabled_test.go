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

func seedUser(t *testing.T, store *Store, subject, email string) int64 {
	t.Helper()
	u, err := store.UpsertUser(context.Background(), identity.ExternalIdentity{
		Provider: "keycloak", Issuer: "tokevo-auth", Subject: subject,
		Email: email, EmailVerified: true, Name: subject, Username: subject,
	})
	if err != nil {
		t.Fatalf("seed user %q: %v", subject, err)
	}
	return u.ID
}

func seedAPIKey(t *testing.T, store *Store, userID int64, raw string) {
	t.Helper()
	insertBypassingBindingGuard(t, store, func() error {
		_, err := store.db.ExecContext(context.Background(), `
INSERT INTO api_keys (user_id, name, prefix, suffix, hash, source, expires_at)
VALUES ($1, 'integration', 'sk_test', 'tail', $2, 'manual', now() + interval '1 hour')`,
			userID, hashAPIKey(raw))
		return err
	})
}

func hmacBearer(t *testing.T, userID int64) string {
	t.Helper()
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":  strconv.FormatInt(userID, 10),
		"type": "access",
		"iss":  "tokevo-auth",
		"exp":  time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("test-signing-secret"))
	if err != nil {
		t.Fatalf("sign hmac bearer: %v", err)
	}
	return raw
}

func TestUserDisabledGatesAllCredentialPaths(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	uid := seedUser(t, store, "uuid-suspend-1", "suspend@example.com")
	const rawKey = "sk_test_disabled_gate_secret"
	seedAPIKey(t, store, uid, rawKey)
	bearer := hmacBearer(t, uid)

	otherID := seedUser(t, store, "uuid-active-1", "active@example.com")
	const otherRawKey = "sk_test_other_active_secret"
	seedAPIKey(t, store, otherID, otherRawKey)

	if id, ok, err := store.ValidateAPIKey(ctx, rawKey); !ok || err != nil || id.ID != strconv.FormatInt(uid, 10) {
		t.Fatalf("active: ValidateAPIKey = (%+v, %v, %v), want ok id=%d", id, ok, err, uid)
	}
	if id, ok, err := store.IdentityFromBearer(ctx, bearer); !ok || err != nil || id.ID != strconv.FormatInt(uid, 10) {
		t.Fatalf("active: IdentityFromBearer = (%+v, %v, %v), want ok id=%d", id, ok, err, uid)
	}
	if disabled, err := store.userDisabledByID(ctx, uid); err != nil || disabled {
		t.Fatalf("active: userDisabledByID = (%v, %v), want (false, nil)", disabled, err)
	}

	found, err := store.SetUserDisabled(ctx, uid, true)
	if err != nil || !found {
		t.Fatalf("SetUserDisabled(true) = (%v, %v), want (true, nil)", found, err)
	}

	if id, ok, err := store.ValidateAPIKey(ctx, rawKey); ok || !errors.Is(err, ErrIdentityNotFound) {
		t.Fatalf("suspended: ValidateAPIKey = (%+v, ok=%v, err=%v), want ok=false err=ErrIdentityNotFound", id, ok, err)
	}
	if id, ok, err := store.IdentityFromBearer(ctx, bearer); ok || !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("suspended: IdentityFromBearer = (%+v, ok=%v, err=%v), want ok=false err=ErrInvalidCredential", id, ok, err)
	}
	if disabled, err := store.userDisabledByID(ctx, uid); err != nil || !disabled {
		t.Fatalf("suspended: userDisabledByID = (%v, %v), want (true, nil)", disabled, err)
	}
	got, err := store.DisabledUserIDs(ctx, []int64{uid, otherID})
	if err != nil {
		t.Fatalf("DisabledUserIDs: %v", err)
	}
	if !got[uid] || got[otherID] {
		t.Fatalf("DisabledUserIDs = %v, want only %d disabled", got, uid)
	}

	if _, ok, err := store.ValidateAPIKey(ctx, otherRawKey); !ok || err != nil {
		t.Fatalf("other user's key must still validate while a different user is suspended: ok=%v err=%v", ok, err)
	}

	found, err = store.SetUserDisabled(ctx, uid, false)
	if err != nil || !found {
		t.Fatalf("SetUserDisabled(false) = (%v, %v), want (true, nil)", found, err)
	}
	if _, ok, err := store.ValidateAPIKey(ctx, rawKey); !ok || err != nil {
		t.Fatalf("re-activated: ValidateAPIKey ok=%v err=%v, want ok", ok, err)
	}
	if _, ok, err := store.IdentityFromBearer(ctx, bearer); !ok || err != nil {
		t.Fatalf("re-activated: IdentityFromBearer ok=%v err=%v, want ok", ok, err)
	}
	if got, err := store.DisabledUserIDs(ctx, []int64{uid, otherID}); err != nil || len(got) != 0 {
		t.Fatalf("re-activated: DisabledUserIDs = (%v, %v), want empty", got, err)
	}
}

func TestSetUserDisabledIdempotentAndPreservesInstant(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-idem-1", "idem@example.com")

	if _, err := store.SetUserDisabled(ctx, uid, true); err != nil {
		t.Fatalf("first deactivate: %v", err)
	}
	var first time.Time
	if err := store.db.QueryRowContext(ctx, `SELECT disabled_at FROM users WHERE id = $1`, uid).Scan(&first); err != nil {
		t.Fatalf("read disabled_at: %v", err)
	}

	found, err := store.SetUserDisabled(ctx, uid, true)
	if err != nil || !found {
		t.Fatalf("second deactivate = (%v, %v), want (true, nil)", found, err)
	}
	var second time.Time
	if err := store.db.QueryRowContext(ctx, `SELECT disabled_at FROM users WHERE id = $1`, uid).Scan(&second); err != nil {
		t.Fatalf("re-read disabled_at: %v", err)
	}
	if !second.Equal(first) {
		t.Fatalf("disabled_at changed on re-deactivate: %s -> %s", first, second)
	}

	if _, err := store.SetUserDisabled(ctx, uid, false); err != nil {
		t.Fatalf("re-activate: %v", err)
	}
	var cleared *time.Time
	if err := store.db.QueryRowContext(ctx, `SELECT disabled_at FROM users WHERE id = $1`, uid).Scan(&cleared); err != nil {
		t.Fatalf("read cleared disabled_at: %v", err)
	}
	if cleared != nil {
		t.Fatalf("disabled_at not cleared on re-activate: %v", cleared)
	}
}

func TestSetUserDisabledNotFound(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	if found, err := store.SetUserDisabled(ctx, 9_999_999, true); err != nil || found {
		t.Fatalf("nonexistent user: (%v, %v), want (false, nil)", found, err)
	}

	uid := seedUser(t, store, "uuid-deleted-1", "deleted@example.com")
	if _, err := store.db.ExecContext(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, uid); err != nil {
		t.Fatalf("soft-delete user: %v", err)
	}
	if found, err := store.SetUserDisabled(ctx, uid, true); err != nil || found {
		t.Fatalf("soft-deleted user: (%v, %v), want (false, nil)", found, err)
	}
}
