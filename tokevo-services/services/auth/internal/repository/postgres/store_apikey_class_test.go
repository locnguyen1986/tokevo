package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"tokevo/auth/internal/domain/apikey"
)

func seedClassedAPIKey(t *testing.T, store *Store, userID int64, raw, kind string) string {
	t.Helper()
	var id string
	query := `
INSERT INTO api_keys (user_id, name, prefix, suffix, hash, source, expires_at)
VALUES ($1, 'class-test', 'sk_test', 'tail', $2, 'manual', now() + interval '1 hour')
RETURNING id::text`
	args := []any{userID, hashAPIKey(raw)}
	if kind != "" {
		query = `
INSERT INTO api_keys (user_id, name, prefix, suffix, hash, source, kind, expires_at)
VALUES ($1, 'class-test', 'sk_test', 'tail', $2, 'manual', $3, now() + interval '1 hour')
RETURNING id::text`
		args = append(args, kind)
	}
	insertBypassingBindingGuard(t, store, func() error {
		return store.db.QueryRowContext(context.Background(), query, args...).Scan(&id)
	})
	return id
}

func TestAPIKeyKindDefaultsToInferenceAndRejectsUnknown(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-kind-1", "kind@example.com")

	id := seedClassedAPIKey(t, store, uid, "sk_test_kind_default", "")
	key, ok, err := store.FindAPIKeyByID(ctx, id)
	if err != nil || !ok {
		t.Fatalf("FindAPIKeyByID = (%v, %v)", ok, err)
	}
	if key.Kind != apikey.KindInference {
		t.Fatalf("default kind = %q, want %q", key.Kind, apikey.KindInference)
	}
	if key.DisabledAt != nil {
		t.Fatalf("new key disabled_at = %v, want nil", key.DisabledAt)
	}

	mgmtID := seedClassedAPIKey(t, store, uid, "sk_test_kind_mgmt", string(apikey.KindManagement))
	mgmt, _, err := store.FindAPIKeyByID(ctx, mgmtID)
	if err != nil {
		t.Fatalf("find management key: %v", err)
	}
	if mgmt.Kind != apikey.KindManagement {
		t.Fatalf("management kind = %q", mgmt.Kind)
	}

	_, err = store.db.ExecContext(ctx, `
INSERT INTO api_keys (user_id, name, prefix, suffix, hash, source, kind, expires_at)
VALUES ($1, 'bad', 'sk_test', 'tail', $2, 'manual', 'root', now() + interval '1 hour')`,
		uid, hashAPIKey("sk_test_kind_bad"))
	if err == nil {
		t.Fatal("expected the kind CHECK constraint to reject 'root'")
	}
}

func TestValidateAPIKeySurfacesClassAndRefusesDisabled(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	uid := seedUser(t, store, "uuid-disable-1", "disable@example.com")

	const rawKey = "sk_test_reversible_disable"
	id := seedClassedAPIKey(t, store, uid, rawKey, string(apikey.KindManagement))

	ident, ok, err := store.ValidateAPIKey(ctx, rawKey)
	if err != nil || !ok {
		t.Fatalf("live key: ValidateAPIKey = (%v, %v)", ok, err)
	}
	if ident.APIKeyID != id {
		t.Fatalf("api_key_id = %q, want %q", ident.APIKeyID, id)
	}
	if ident.KeyClass != string(apikey.KindManagement) {
		t.Fatalf("key_class = %q, want %q", ident.KeyClass, apikey.KindManagement)
	}
	usedBefore := lastUsedAt(t, store, id)
	if usedBefore == nil {
		t.Fatal("successful validation did not stamp last_used_at")
	}

	disabled, ok, err := store.SetAPIKeyDisabled(ctx, id, true)
	if err != nil || !ok {
		t.Fatalf("SetAPIKeyDisabled(true) = (%v, %v)", ok, err)
	}
	if disabled.DisabledAt == nil {
		t.Fatal("disabled_at not set")
	}
	firstInstant := *disabled.DisabledAt

	if _, ok, err := store.ValidateAPIKey(ctx, rawKey); ok || !errors.Is(err, ErrIdentityNotFound) {
		t.Fatalf("disabled key: ValidateAPIKey = (ok=%v, err=%v), want ok=false ErrIdentityNotFound", ok, err)
	}
	if after := lastUsedAt(t, store, id); after == nil || !after.Equal(*usedBefore) {
		t.Fatalf("refused attempt moved last_used_at: %v -> %v", usedBefore, after)
	}

	again, ok, err := store.SetAPIKeyDisabled(ctx, id, true)
	if err != nil || !ok {
		t.Fatalf("second SetAPIKeyDisabled(true) = (%v, %v)", ok, err)
	}
	if again.DisabledAt == nil || !again.DisabledAt.Equal(firstInstant) {
		t.Fatalf("re-disable moved disabled_at: %v -> %v", firstInstant, again.DisabledAt)
	}

	enabled, ok, err := store.SetAPIKeyDisabled(ctx, id, false)
	if err != nil || !ok {
		t.Fatalf("SetAPIKeyDisabled(false) = (%v, %v)", ok, err)
	}
	if enabled.DisabledAt != nil {
		t.Fatalf("disabled_at not cleared: %v", enabled.DisabledAt)
	}
	if _, ok, err := store.ValidateAPIKey(ctx, rawKey); !ok || err != nil {
		t.Fatalf("re-enabled key: ValidateAPIKey = (ok=%v, err=%v), want ok", ok, err)
	}

	if err := store.RevokeAPIKey(ctx, id, time.Now().UTC()); err != nil {
		t.Fatalf("RevokeAPIKey: %v", err)
	}
	if _, ok, err := store.SetAPIKeyDisabled(ctx, id, false); ok || err != nil {
		t.Fatalf("enable revoked key = (ok=%v, err=%v), want ok=false nil err", ok, err)
	}
	if _, ok, err := store.SetAPIKeyDisabled(ctx, id, true); ok || err != nil {
		t.Fatalf("disable revoked key = (ok=%v, err=%v), want ok=false nil err", ok, err)
	}
	if _, ok, err := store.ValidateAPIKey(ctx, rawKey); ok || !errors.Is(err, ErrIdentityNotFound) {
		t.Fatalf("revoked key still resolves: ok=%v err=%v", ok, err)
	}
}

func TestSetAPIKeyDisabledMissingKey(t *testing.T) {
	store := openTestStore(t)
	if _, ok, err := store.SetAPIKeyDisabled(context.Background(), "00000000-0000-0000-0000-000000000000", true); ok || err != nil {
		t.Fatalf("missing key = (ok=%v, err=%v), want (false, nil)", ok, err)
	}
}

func lastUsedAt(t *testing.T, store *Store, id string) *time.Time {
	t.Helper()
	var out *time.Time
	if err := store.db.QueryRowContext(context.Background(),
		`SELECT last_used_at FROM api_keys WHERE id::text = $1`, id).Scan(&out); err != nil {
		t.Fatalf("read last_used_at: %v", err)
	}
	return out
}
