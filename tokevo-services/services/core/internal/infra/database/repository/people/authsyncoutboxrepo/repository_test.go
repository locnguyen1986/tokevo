package authsyncoutboxrepo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tokevo/core/internal/domain/people/authsync"
	"tokevo/core/internal/infra/database/dbschema"
	"tokevo/core/internal/infra/database/transaction"
)

func openTestRepo(t *testing.T) *PostgresRepository {
	t.Helper()
	dsn := os.Getenv("TOKEVO_CORE_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TOKEVO_CORE_TEST_DB_DSN not set; skipping DB-backed outbox test")
	}

	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatalf("generate schema suffix: %v", err)
	}
	schema := "core_test_" + hex.EncodeToString(raw)

	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open admin connection: %v", err)
	}
	if err := admin.Exec(fmt.Sprintf(`CREATE SCHEMA %q`, schema)).Error; err != nil {
		t.Fatalf("create schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		if err := admin.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS %q CASCADE`, schema)).Error; err != nil {
			t.Logf("cleanup: drop schema %s: %v", schema, err)
		}
		if sqlDB, err := admin.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	db, err := gorm.Open(postgres.Open(withSearchPath(dsn, schema)), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open scoped connection: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db.AutoMigrate(&dbschema.AuthSyncOutbox{}); err != nil {
		t.Fatalf("automigrate auth_sync_outbox into %s: %v", schema, err)
	}
	return NewPostgresRepository(transaction.NewDatabase(db))
}

func withSearchPath(dsn, schema string) string {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		return dsn + sep + "search_path=" + schema
	}
	return strings.TrimSpace(dsn) + " search_path=" + schema
}

func mustEnqueue(t *testing.T, r *PostgresRepository, kind authsync.EventKind, payload any) uint {
	t.Helper()
	ctx := context.Background()
	if err := r.Enqueue(ctx, kind, payload); err != nil {
		t.Fatalf("enqueue %s: %v", kind, err)
	}
	var id uint
	if err := r.getDB(ctx).
		Model(&dbschema.AuthSyncOutbox{}).
		Select("id").
		Order("id DESC").
		Limit(1).
		Scan(&id).Error; err != nil {
		t.Fatalf("read back enqueued id: %v", err)
	}
	return id
}

func syncState(t *testing.T, r *PostgresRepository, orgID uint) (pending, rejected bool) {
	t.Helper()
	pending, rejected, err := r.SyncStateFor(context.Background(), orgID)
	if err != nil {
		t.Fatalf("SyncStateFor(%d): %v", orgID, err)
	}
	return pending, rejected
}

func TestSyncStateForClearsRejectionAfterACorrectiveEvent(t *testing.T) {
	r := openTestRepo(t)
	ctx := context.Background()
	const orgID uint = 4242

	if pending, rejected := syncState(t, r, orgID); pending || rejected {
		t.Fatalf("empty outbox = (pending=%v rejected=%v), want (false false)", pending, rejected)
	}

	orgRow := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{
		ID: orgID, PublicID: "org_0000000000004242", Slug: "personal-abc", Name: "Personal",
	})
	memberRow := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{
		OrgID: orgID, UserID: 7, Role: "owner",
	})
	if pending, rejected := syncState(t, r, orgID); !pending || rejected {
		t.Fatalf("freshly enqueued = (pending=%v rejected=%v), want (true false)", pending, rejected)
	}

	if err := r.MarkDispatched(ctx, orgRow, "409 owner_floor"); err != nil {
		t.Fatalf("mark rejected: %v", err)
	}
	if err := r.MarkDispatched(ctx, memberRow, ""); err != nil {
		t.Fatalf("mark dispatched: %v", err)
	}
	pending, rejected := syncState(t, r, orgID)
	if pending {
		t.Errorf("pending = true, want false (both rows are dispatched)")
	}
	if !rejected {
		t.Fatalf("rejected = false, want true — the latest org.upsert IS refused and the driver must still block")
	}

	corrective := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{
		ID: orgID, PublicID: "org_0000000000004242", Slug: "personal-abc", Name: "Personal",
	})
	if err := r.MarkDispatched(ctx, corrective, ""); err != nil {
		t.Fatalf("mark corrective dispatched: %v", err)
	}

	pending, rejected = syncState(t, r, orgID)
	if pending {
		t.Errorf("pending = true, want false")
	}
	if rejected {
		t.Errorf("rejected = true after a successful corrective event; the org is permanently un-advanceable and PP-6's operator retry can never succeed")
	}
}

func TestSyncStateForStillBlocksAGenuinelyRejectedOrg(t *testing.T) {
	r := openTestRepo(t)
	ctx := context.Background()
	const orgID uint = 909

	orgRow := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: orgID})
	memberRow := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, UserID: 7, Role: "owner"})
	if err := r.MarkDispatched(ctx, orgRow, ""); err != nil {
		t.Fatalf("mark org dispatched: %v", err)
	}
	if err := r.MarkDispatched(ctx, memberRow, "422 unknown_user"); err != nil {
		t.Fatalf("mark member rejected: %v", err)
	}
	if _, rejected := syncState(t, r, orgID); !rejected {
		t.Fatal("rejected = false, want true (the owner grant is refused)")
	}

	later := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: orgID})
	if err := r.MarkDispatched(ctx, later, ""); err != nil {
		t.Fatalf("mark later org dispatched: %v", err)
	}
	if _, rejected := syncState(t, r, orgID); !rejected {
		t.Error("rejected = false; a corrective org.upsert masked a still-refused org.member.upsert, so the driver would advance an org whose owner grant auth never accepted")
	}

	fixed := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, UserID: 7, Role: "owner"})
	if err := r.MarkDispatched(ctx, fixed, ""); err != nil {
		t.Fatalf("mark membership fix dispatched: %v", err)
	}
	if _, rejected := syncState(t, r, orgID); rejected {
		t.Error("rejected = true after both kinds' latest rows succeeded")
	}
}

func TestSyncStateForKeepsPendingUnscopedAndIgnoresOtherOrgs(t *testing.T) {
	r := openTestRepo(t)
	ctx := context.Background()
	const orgID uint = 55
	const otherOrgID uint = 56

	stale := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: orgID})
	newer := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: orgID})
	if err := r.MarkDispatched(ctx, newer, ""); err != nil {
		t.Fatalf("mark newer dispatched: %v", err)
	}
	if pending, rejected := syncState(t, r, orgID); !pending || rejected {
		t.Errorf("older undelivered row = (pending=%v rejected=%v), want (true false)", pending, rejected)
	}

	if err := r.MarkRetry(ctx, stale, "503 upstream", time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("mark retry: %v", err)
	}
	if pending, rejected := syncState(t, r, orgID); !pending || rejected {
		t.Errorf("retrying row = (pending=%v rejected=%v), want (true false) — backoff is not a permanent refusal", pending, rejected)
	}

	other := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: otherOrgID})
	if err := r.MarkDispatched(ctx, other, "409 owner_floor"); err != nil {
		t.Fatalf("mark other rejected: %v", err)
	}
	if _, rejected := syncState(t, r, orgID); rejected {
		t.Errorf("org %d reported rejected because org %d was refused", orgID, otherOrgID)
	}
	if _, rejected := syncState(t, r, otherOrgID); !rejected {
		t.Errorf("org %d not reported rejected", otherOrgID)
	}

	if pending, rejected := syncState(t, r, 0); pending || rejected {
		t.Errorf("SyncStateFor(0) = (pending=%v rejected=%v), want (false false)", pending, rejected)
	}
}

func TestSyncStateForDoesNotLetOneMemberMaskAnother(t *testing.T) {
	r := openTestRepo(t)
	ctx := context.Background()
	const orgID uint = 1234
	const owner uint = 7
	const bystander uint = 8

	identity := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: orgID})
	if err := r.MarkDispatched(ctx, identity, ""); err != nil {
		t.Fatalf("mark identity dispatched: %v", err)
	}
	ownerGrant := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, UserID: owner, Role: "owner"})
	if err := r.MarkDispatched(ctx, ownerGrant, "422 unknown_user"); err != nil {
		t.Fatalf("reject owner grant: %v", err)
	}
	if _, rejected := syncState(t, r, orgID); !rejected {
		t.Fatal("rejected = false, want true (the owner grant was refused)")
	}

	other := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, UserID: bystander, Role: "member"})
	if err := r.MarkDispatched(ctx, other, ""); err != nil {
		t.Fatalf("mark bystander dispatched: %v", err)
	}
	if _, rejected := syncState(t, r, orgID); !rejected {
		t.Fatal("a membership event for an unrelated user masked the rejected OWNER grant; the org would advance without an owner on auth's side")
	}

	fixed := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, UserID: owner, Role: "owner"})
	if err := r.MarkDispatched(ctx, fixed, ""); err != nil {
		t.Fatalf("mark owner fix dispatched: %v", err)
	}
	if _, rejected := syncState(t, r, orgID); rejected {
		t.Error("rejected = true after the owner's own grant succeeded")
	}
}

func TestSyncStateForSurvivesARetryThatLaterBecomesARejection(t *testing.T) {
	r := openTestRepo(t)
	ctx := context.Background()
	const orgID uint = 4321
	const owner uint = 7
	const bystander uint = 8

	identity := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: orgID})
	if err := r.MarkDispatched(ctx, identity, ""); err != nil {
		t.Fatalf("mark identity dispatched: %v", err)
	}
	ownerGrant := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, UserID: owner, Role: "owner"})
	if err := r.MarkRetry(ctx, ownerGrant, "503 upstream", time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("mark owner retry: %v", err)
	}
	other := mustEnqueue(t, r, authsync.KindOrgMemberUpsert, authsync.OrgMemberUpsertPayload{OrgID: orgID, UserID: bystander, Role: "member"})
	if err := r.MarkDispatched(ctx, other, ""); err != nil {
		t.Fatalf("mark bystander dispatched: %v", err)
	}
	if pending, rejected := syncState(t, r, orgID); !pending || rejected {
		t.Errorf("mid-retry = (pending=%v rejected=%v), want (true false)", pending, rejected)
	}

	if err := r.MarkDispatched(ctx, ownerGrant, "422 unknown_user"); err != nil {
		t.Fatalf("reject owner grant: %v", err)
	}
	pending, rejected := syncState(t, r, orgID)
	if pending {
		t.Errorf("pending = true, want false (every row is dispatched)")
	}
	if !rejected {
		t.Error("the rejection disappeared once pending cleared; unscoped pending only delays a wrong answer, it cannot replace scoping rejected correctly")
	}
}

func TestSyncStateForIsCorrectInsideAnAmbientTransaction(t *testing.T) {
	r := openTestRepo(t)
	ctx := context.Background()
	const refusedOrg uint = 77
	const cleanOrg uint = 78

	refused := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: refusedOrg})
	if err := r.MarkDispatched(ctx, refused, "409 owner_floor"); err != nil {
		t.Fatalf("mark refused: %v", err)
	}
	clean := mustEnqueue(t, r, authsync.KindOrgUpsert, authsync.OrgUpsertPayload{ID: cleanOrg})
	if err := r.MarkDispatched(ctx, clean, ""); err != nil {
		t.Fatalf("mark clean: %v", err)
	}

	if err := r.db.WithinTransaction(ctx, func(txCtx context.Context) error {
		pending, rejected, err := r.SyncStateFor(txCtx, refusedOrg)
		if err != nil {
			return err
		}
		if pending || !rejected {
			t.Errorf("in-tx SyncStateFor(%d) = (pending=%v rejected=%v), want (false true)", refusedOrg, pending, rejected)
		}
		pending, rejected, err = r.SyncStateFor(txCtx, cleanOrg)
		if err != nil {
			return err
		}
		if pending || rejected {
			t.Errorf("in-tx SyncStateFor(%d) = (pending=%v rejected=%v), want (false false)", cleanOrg, pending, rejected)
		}
		return nil
	}); err != nil {
		t.Fatalf("WithinTransaction: %v", err)
	}
}
