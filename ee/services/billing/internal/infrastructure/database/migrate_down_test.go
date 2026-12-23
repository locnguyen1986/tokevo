package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"tokevo/billing/migrations"
	"tokevo/contract/dbutil"
)

const testDBEnv = "TOKEVO_BILLING_TEST_DB_DSN"

func openMigrationTestDB(t *testing.T) (*sql.DB, string, string) {
	t.Helper()
	dsn := os.Getenv(testDBEnv)
	if dsn == "" {
		t.Skip(testDBEnv + " not set; skipping DB-backed migration test")
	}
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatalf("generate schema suffix: %v", err)
	}
	schema := "billing_mig_" + hex.EncodeToString(raw)

	if err := RunMigrations(context.Background(), Config{DSN: dsn, Schema: schema}); err != nil {
		t.Fatalf("run billing migrations into %s: %v", schema, err)
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if _, derr := db.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS %q CASCADE`, schema)); derr != nil {
			t.Logf("cleanup: drop schema %s: %v", schema, derr)
		}
		_ = db.Close()
	})
	return db, schema, `"` + schema + `"`
}

func applyMigrationFile(t *testing.T, db *sql.DB, quotedSchema, name string) error {
	t.Helper()
	body, err := migrations.FS.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	_, err = db.ExecContext(context.Background(), strings.ReplaceAll(string(body), "{{SCHEMA}}", quotedSchema))
	return err
}

func migrationFiles(t *testing.T, suffix string) []string {
	t.Helper()
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), suffix) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

func relationExists(t *testing.T, db *sql.DB, schema, relation string) bool {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`
SELECT EXISTS (
  SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = $1 AND c.relname = $2
)`, schema, relation).Scan(&exists); err != nil {
		t.Fatalf("check relation %s.%s: %v", schema, relation, err)
	}
	return exists
}

func TestSearchPathBindsTheConfiguredSchema(t *testing.T) {
	_, schema, _ := openMigrationTestDB(t)

	bound, err := dbutil.WithSearchPath(os.Getenv(testDBEnv), schema)
	if err != nil {
		t.Fatalf("bind search_path: %v", err)
	}
	db, err := sql.Open("pgx", bound)
	if err != nil {
		t.Fatalf("open bound db: %v", err)
	}
	defer db.Close()

	var path string
	if err := db.QueryRow("SHOW search_path").Scan(&path); err != nil {
		t.Fatalf("SHOW search_path: %v", err)
	}
	if !strings.Contains(path, schema) {
		t.Fatalf("SHOW search_path = %q, which does not name %s", path, schema)
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM refund_orders").Scan(&n); err != nil {
		t.Fatalf("an unqualified read did not resolve into %s: %v", schema, err)
	}

	kw, kerr := dbutil.WithSearchPath(keywordDSN(t, os.Getenv(testDBEnv)), schema)
	if kerr != nil {
		t.Fatalf("bind search_path onto a keyword DSN: %v", kerr)
	}
	kdb, oerr := sql.Open("pgx", kw)
	if oerr != nil {
		t.Fatalf("open keyword-form db: %v", oerr)
	}
	defer kdb.Close()
	if err := kdb.QueryRow("SELECT count(*) FROM refund_orders").Scan(&n); err != nil {
		t.Fatalf("a keyword-form DSN did not resolve into %s: %v", schema, err)
	}
}

func keywordDSN(t *testing.T, dsn string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Skipf("%s is not a URL DSN; skipping the keyword-form half", testDBEnv)
	}
	pairs := []string{"host=" + u.Hostname()}
	if p := u.Port(); p != "" {
		pairs = append(pairs, "port="+p)
	}
	if u.User != nil {
		pairs = append(pairs, "user="+u.User.Username())
		if pw, ok := u.User.Password(); ok {
			pairs = append(pairs, "password="+pw)
		}
	}
	if name := strings.TrimPrefix(u.Path, "/"); name != "" {
		pairs = append(pairs, "dbname="+name)
	}
	if mode := u.Query().Get("sslmode"); mode != "" {
		pairs = append(pairs, "sslmode="+mode)
	}
	return strings.Join(pairs, " ")
}

func TestMigrationsUpDownUp(t *testing.T) {
	db, schema, quoted := openMigrationTestDB(t)

	moneyTables := []string{
		"wallets", "credit_grants", "grant_allocations", "ledger_effects",
		"debt_sources", "debt_movements", "credit_authorizations",
		"authorization_allocations", "charge_correction_states", "charge_corrections",
		"billing_subjects", "billing_subject_aliases", "billing_subject_events",
		"fee_schedules", "deposits", "purchase_operations", "payment_events",
		"billing_ops_audit",
		"deposit_disputes", "wallet_freeze_holds",
		"refund_orders",
		"external_refund_settlements", "payment_methods", "setup_intent_operations",
	}
	for _, table := range moneyTables {
		if !relationExists(t, db, schema, table) {
			t.Fatalf("after up: %s.%s is missing", schema, table)
		}
	}

	downs := migrationFiles(t, ".down.sql")
	for i := len(downs) - 1; i >= 0; i-- {
		if err := applyMigrationFile(t, db, quoted, downs[i]); err != nil {
			t.Fatalf("apply %s: %v", downs[i], err)
		}
	}
	for _, table := range moneyTables {
		if relationExists(t, db, schema, table) {
			t.Fatalf("after down: %s.%s still exists", schema, table)
		}
	}

	if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s.schema_migrations`, quoted)); err != nil {
		t.Fatalf("clear schema_migrations: %v", err)
	}
	for _, name := range migrationFiles(t, ".up.sql") {
		if err := applyMigrationFile(t, db, quoted, name); err != nil {
			t.Fatalf("re-apply %s: %v", name, err)
		}
	}
	for _, table := range moneyTables {
		if !relationExists(t, db, schema, table) {
			t.Fatalf("after second up: %s.%s is missing", schema, table)
		}
	}
}

func TestDownMigrationsLeaveNoOrphanedFunctions(t *testing.T) {
	db, schema, quoted := openMigrationTestDB(t)

	before := schemaFunctions(t, db, schema)
	if len(before) == 0 {
		t.Fatal("no functions exist after up; this test would pass vacuously")
	}
	for _, want := range []string{"billing_authorization_immutable", "billing_hold_release_is_one_way"} {
		if !containsString(before, want) {
			t.Fatalf("after up: %s.%s() is missing, so the drop below proves nothing", schema, want)
		}
	}

	downs := migrationFiles(t, ".down.sql")
	for i := len(downs) - 1; i >= 0; i-- {
		if err := applyMigrationFile(t, db, quoted, downs[i]); err != nil {
			t.Fatalf("apply %s: %v", downs[i], err)
		}
	}
	if after := schemaFunctions(t, db, schema); len(after) != 0 {
		t.Fatalf("after down: %s still holds %v — every function a migration creates needs a matching DROP FUNCTION in its own down",
			schema, after)
	}
}

func TestHotPathIndexesExist(t *testing.T) {
	db, schema, _ := openMigrationTestDB(t)
	for _, index := range []string{
		"idx_authorization_allocations_active",
		"idx_authorization_allocations_wallet_active",
	} {
		if !relationExists(t, db, schema, index) {
			t.Errorf("index %s.%s is missing", schema, index)
		}
	}
}

func schemaFunctions(t *testing.T, db *sql.DB, schema string) []string {
	t.Helper()
	rows, err := db.Query(`
SELECT p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname = $1 ORDER BY p.proname`, schema)
	if err != nil {
		t.Fatalf("list functions in %s: %v", schema, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func containsString(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}

func TestLedgerIdentityIsADatabaseConstraint(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	seedSubjects(t, db, quoted, "org_0000000000000001", "org_0000000000000002")
	if _, err := db.Exec(fmt.Sprintf(
		`INSERT INTO %s.wallets (wallet_id, org_public_id, ledger_balance, grant_remaining_total, outstanding_debt)
		 VALUES (gen_random_uuid(), 'org_0000000000000001', 100, 0, 0)`, quoted)); err == nil {
		t.Fatal("expected the LG-1 CHECK to refuse ledger_balance != grant_remaining_total - outstanding_debt")
	}
	if _, err := db.Exec(fmt.Sprintf(
		`INSERT INTO %s.wallets (wallet_id, org_public_id, ledger_balance, grant_remaining_total, outstanding_debt)
		 VALUES (gen_random_uuid(), 'org_0000000000000002', 100, 100, 0)`, quoted)); err != nil {
		t.Fatalf("a wallet satisfying LG-1 must insert: %v", err)
	}
}

func TestLedgerEffectsAreAppendOnly(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	seedSubjects(t, db, quoted, "org_000000000000000a")
	mustExec(t, db, fmt.Sprintf(
		`INSERT INTO %s.wallets (wallet_id, org_public_id) VALUES ('11111111-1111-1111-1111-111111111111', 'org_000000000000000a')`, quoted))
	mustExec(t, db, fmt.Sprintf(
		`INSERT INTO %s.ledger_effects (effect_id, wallet_id, org_public_id, effect_type, source_id, amount)
		 VALUES (gen_random_uuid(), '11111111-1111-1111-1111-111111111111', 'org_000000000000000a', 'deposit_credit', 'dep-1', 10)`, quoted))

	if _, err := db.Exec(fmt.Sprintf(`UPDATE %s.ledger_effects SET amount = 11`, quoted)); err == nil {
		t.Fatal("expected an UPDATE on ledger_effects to be refused (LG-I5)")
	}
	if _, err := db.Exec(fmt.Sprintf(`DELETE FROM %s.ledger_effects`, quoted)); err == nil {
		t.Fatal("expected a DELETE on ledger_effects to be refused (LG-I5)")
	}
}

func TestEffectSignMatchesType(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	seedSubjects(t, db, quoted, "org_000000000000000b")
	mustExec(t, db, fmt.Sprintf(
		`INSERT INTO %s.wallets (wallet_id, org_public_id) VALUES ('22222222-2222-2222-2222-222222222222', 'org_000000000000000b')`, quoted))

	cases := []struct {
		effectType string
		amount     string
		wantOK     bool
	}{
		{"spend_capture", "-5", true},
		{"spend_capture", "5", false},
		{"deposit_credit", "5", true},
		{"deposit_credit", "-5", false},
		{"merge_debt_out", "5", true},
		{"merge_debt_out", "-5", false},
		{"merge_debt_in", "-5", true},
		{"merge_debt_in", "5", false},
		{"expiry_debit", "0", false},
	}
	for i, tc := range cases {
		linked := "NULL"
		if tc.effectType == "spend_capture" {
			linked = "'ce-1'"
		}
		_, err := db.Exec(fmt.Sprintf(
			`INSERT INTO %s.ledger_effects (effect_id, wallet_id, org_public_id, effect_type, source_id, amount, linked_charge_event_id)
			 VALUES (gen_random_uuid(), '22222222-2222-2222-2222-222222222222', 'org_000000000000000b', '%s', 'src-%d', %s, %s)`,
			quoted, tc.effectType, i, tc.amount, linked))
		if tc.wantOK && err != nil {
			t.Errorf("%s %s should be accepted: %v", tc.effectType, tc.amount, err)
		}
		if !tc.wantOK && err == nil {
			t.Errorf("%s %s should be refused (LG-7a)", tc.effectType, tc.amount)
		}
	}
}

func TestSubjectRekeyIsRefused(t *testing.T) {
	db, _, quoted := openMigrationTestDB(t)
	seedSubjects(t, db, quoted, "org_000000000000000c", "org_000000000000000d")
	mustExec(t, db, fmt.Sprintf(
		`INSERT INTO %s.wallets (wallet_id, org_public_id) VALUES ('33333333-3333-3333-3333-333333333333', 'org_000000000000000c')`, quoted))
	if _, err := db.Exec(fmt.Sprintf(
		`UPDATE %s.wallets SET org_public_id = 'org_000000000000000d' WHERE wallet_id = '33333333-3333-3333-3333-333333333333'`, quoted)); err == nil {
		t.Fatal("expected a subject rekey on wallets to be refused (BS-13)")
	}
}

func seedSubjects(t *testing.T, db *sql.DB, quotedSchema string, subjects ...string) {
	t.Helper()
	for _, s := range subjects {
		mustExec(t, db, fmt.Sprintf(
			`INSERT INTO %s.billing_subjects (billing_subject_id, state) VALUES ('%s','ACTIVE')`,
			quotedSchema, s))
	}
}

func mustExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.Exec(query); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}
