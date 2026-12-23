package postgres

import (
	"context"
	"testing"

	"tokevo/auth/internal/domain/identity"
)

func TestCatalogSeedMigration(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	counts := map[string]int{}
	for table, query := range map[string]string{
		"roles":  `SELECT COUNT(*) FROM rbac_role_definitions WHERE is_system AND organization_id IS NULL`,
		"perms":  `SELECT COUNT(*) FROM rbac_permission_catalog`,
		"grants": `SELECT COUNT(*) FROM rbac_role_grants`,
	} {
		var n int
		if err := store.db.QueryRowContext(ctx, query).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		counts[table] = n
	}
	if counts["roles"] != 10 {
		t.Errorf("system roles = %d, want 10", counts["roles"])
	}
	if counts["perms"] != 27 {
		t.Errorf("permissions = %d, want 27", counts["perms"])
	}
	if counts["grants"] != 60 {
		t.Errorf("role grants = %d, want 60", counts["grants"])
	}

	for _, scope := range []string{"platform", "org", "team"} {
		for _, role := range []string{"owner", "admin", "member"} {
			if _, err := store.systemRoleID(ctx, scope, role); err != nil {
				t.Errorf("system role %s/%s not resolvable: %v", scope, role, err)
			}
		}
	}
}

func TestEnsurePlatformOwnerByEmail(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	alice, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "test", Issuer: "test-idp", Subject: "alice",
		Email: "alice@example.com", EmailVerified: true, Name: "Alice", Username: "alice",
	})
	if err != nil {
		t.Fatalf("upsert alice: %v", err)
	}
	aliceDup, err := store.UpsertUser(ctx, identity.ExternalIdentity{
		Provider: "test", Issuer: "test-idp", Subject: "alice-duplicate",
		Email: "Alice@Example.com", EmailVerified: true, Name: "Alice Dup", Username: "alice2",
	})
	if err != nil {
		t.Fatalf("upsert alice duplicate: %v", err)
	}

	granted, err := store.EnsurePlatformOwnerByEmail(ctx, "  ALICE@example.com ")
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if granted != 2 {
		t.Fatalf("granted = %d, want 2 (both duplicate rows)", granted)
	}

	granted, err = store.EnsurePlatformOwnerByEmail(ctx, "alice@example.com")
	if err != nil {
		t.Fatalf("seed rerun: %v", err)
	}
	if granted != 0 {
		t.Fatalf("rerun granted = %d, want 0", granted)
	}

	for _, id := range []int64{alice.ID, aliceDup.ID} {
		isAdmin, err := store.IsPlatformAdmin(ctx, id)
		if err != nil {
			t.Fatalf("IsPlatformAdmin(%d): %v", id, err)
		}
		if !isAdmin {
			t.Errorf("user %d should be platform admin after seed", id)
		}
	}

	claimed := mustUser(t, store, "claims-bob", "bob@example.com")
	if granted, err := store.EnsurePlatformOwnerByEmail(ctx, "bob@example.com"); err != nil || granted != 0 {
		t.Fatalf("unverified seed = %d, %v, want 0", granted, err)
	}
	if isAdmin, err := store.IsPlatformAdmin(ctx, claimed.ID); err != nil || isAdmin {
		t.Fatalf("unverified user admin = %v, %v", isAdmin, err)
	}

	granted, err = store.EnsurePlatformOwnerByEmail(ctx, "nobody@example.com")
	if err != nil {
		t.Fatalf("seed unknown email: %v", err)
	}
	if granted != 0 {
		t.Fatalf("unknown email granted = %d, want 0", granted)
	}
}
