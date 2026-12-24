package postgres

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"testing"

	authdatabase "tokevo/auth/internal/infrastructure/database"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("TOKEVO_AUTH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TOKEVO_AUTH_TEST_DB_DSN not set; skipping DB-backed store test")
	}

	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatalf("generate schema suffix: %v", err)
	}
	schema := "auth_test_" + hex.EncodeToString(raw)

	ctx := context.Background()
	if err := authdatabase.RunMigrations(ctx, authdatabase.Config{DSN: dsn, Schema: schema}); err != nil {
		t.Fatalf("run auth migrations into %s: %v", schema, err)
	}
	t.Cleanup(func() { dropTestSchema(t, dsn, schema) })

	store, err := OpenStore(ctx, StoreConfig{
		DSN:              dsn,
		Schema:           schema,
		JWTSecret:        "test-signing-secret",
		JWTIssuer:        "tokevo-auth",
		EncryptionSecret: "0123456789abcdef0123456789abcdef",
	})
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = store.db.Close() })
	return store
}

func insertBypassingBindingGuard(t *testing.T, store *Store, insert func() error) {
	t.Helper()
	ctx := context.Background()
	if _, err := store.db.ExecContext(ctx,
		`ALTER TABLE api_keys DISABLE TRIGGER trg_auth_api_key_requires_binding`); err != nil {
		t.Fatalf("disable binding guard: %v", err)
	}
	defer func() {
		if _, err := store.db.ExecContext(ctx,
			`ALTER TABLE api_keys ENABLE TRIGGER trg_auth_api_key_requires_binding`); err != nil {
			t.Fatalf("re-enable binding guard: %v", err)
		}
	}()
	if err := insert(); err != nil {
		t.Fatalf("insert pre-migration api key: %v", err)
	}
}

func dropTestSchema(t *testing.T, dsn, schema string) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Logf("cleanup: open db: %v", err)
		return
	}
	defer db.Close()
	if _, err := db.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS %q CASCADE`, schema)); err != nil {
		t.Logf("cleanup: drop schema %s: %v", schema, err)
	}
}
