package database_test

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"tokevo/contract/dbutil"
	"tokevo/core/internal/infra/database"
)

// migrateSchema is one throwaway schema of TOKEVO_CORE_TEST_DB_DSN, not yet
// migrated.
func migrateSchema(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	dsn := os.Getenv("TOKEVO_CORE_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TOKEVO_CORE_TEST_DB_DSN not set; skipping DB-backed migration test")
	}
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	schema := "migrate_test_" + hex.EncodeToString(raw)
	bound, err := dbutil.WithSearchPath(dsn, schema)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Connect(database.Config{DatabaseURL: bound, MaxIdle: 2, MaxOpen: 4, LogLevel: gormlogger.Silent})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec(fmt.Sprintf("DROP SCHEMA IF EXISTS %q CASCADE", schema))
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db, schema
}

func exec(t *testing.T, db *gorm.DB, statement string) {
	t.Helper()
	if err := db.Exec(statement).Error; err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

// The first migration is one transaction: a process that dies during it leaves
// the version record and nothing else, and the next start applies it again.
func TestAnInterruptedFirstMigrationIsRetriedPostgres(t *testing.T) {
	for _, state := range []string{"(1, true)", "(0, false)"} {
		db, schema := migrateSchema(t)
		exec(t, db, fmt.Sprintf("CREATE SCHEMA %q", schema))
		exec(t, db, fmt.Sprintf("CREATE TABLE %q.schema_migrations (version bigint NOT NULL PRIMARY KEY, dirty boolean NOT NULL)", schema))
		exec(t, db, fmt.Sprintf("INSERT INTO %q.schema_migrations VALUES %s", schema, state))
		if err := database.AutoMigrate(db, schema); err != nil {
			t.Fatalf("record %s over an empty schema: %v", state, err)
		}
		var users int64
		if err := db.Table("users").Count(&users).Error; err != nil {
			t.Fatalf("record %s: the baseline is not there: %v", state, err)
		}
	}
}

// With anything in the schema the first migration may have been applied, so
// nothing is guessed: the start stops and names what the operator must check.
func TestADirtyFirstMigrationOverDataStopsPostgres(t *testing.T) {
	db, schema := migrateSchema(t)
	if err := database.AutoMigrate(db, schema); err != nil {
		t.Fatal(err)
	}
	exec(t, db, "INSERT INTO organizations(public_id, name, slug) VALUES ('org_kept', 'Kept', 'kept')")
	exec(t, db, "UPDATE schema_migrations SET version = 1, dirty = true")
	err := database.AutoMigrate(db, schema)
	if err == nil || !strings.Contains(err.Error(), schema) || !strings.Contains(err.Error(), "schema_migrations") {
		t.Fatalf("want an error that names the schema and the record, got %v", err)
	}
	var record struct {
		Version int64
		Dirty   bool
	}
	if err := db.Raw("SELECT version, dirty FROM schema_migrations").Scan(&record).Error; err != nil {
		t.Fatal(err)
	}
	var kept int64
	db.Table("organizations").Where("public_id = 'org_kept'").Count(&kept)
	if record.Version != 1 || !record.Dirty || kept != 1 {
		t.Fatalf("the database changed: %+v, %d kept rows", record, kept)
	}
}

// Opening a second pool (the capture database, a tool) does not redirect the
// code that reads the shared handle.
func TestConnectLeavesTheSharedHandleAlonePostgres(t *testing.T) {
	before := database.DB
	db, _ := migrateSchema(t)
	if database.DB != before || database.DB == db {
		t.Fatal("Connect replaced the shared database handle")
	}
}
