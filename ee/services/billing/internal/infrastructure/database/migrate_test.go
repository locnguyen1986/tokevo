package database

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"time"

	"tokevo/billing/migrations"
)

func TestMoneyTablesExist(t *testing.T) {
	required := []string{
		"billing_subjects",
		"billing_subject_aliases",
		"billing_subject_events",
		"wallets",
		"credit_grants",
		"grant_allocations",
		"ledger_effects",
		"debt_sources",
		"debt_movements",
		"credit_authorizations",
		"authorization_allocations",
		"charge_correction_states",
		"charge_corrections",
		"fee_schedules",
		"deposits",
		"purchase_operations",
		"payment_events",
		"billing_ops_audit",
		"deposit_disputes",
		"wallet_freeze_holds",
		"refund_orders",
		"external_refund_settlements",
		"payment_methods",
		"setup_intent_operations",
		"wallet_provider_customers",
		"dispute_discovery_watermarks",
		"delegation_revocations",
		"shedlock",
	}
	body := allMigrationSQL(t, ".up.sql")
	for _, table := range required {
		if !strings.Contains(body, "create table {{schema}}."+table+" (") {
			t.Errorf("no up migration creates %q", table)
		}
	}
	for _, table := range []string{"disputes", "refunds"} {
		if strings.Contains(body, "create table {{schema}}."+table+" (") {
			t.Errorf("%q duplicates a table that already exists under another name", table)
		}
	}
}

func TestEveryUpMigrationHasADown(t *testing.T) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, e := range entries {
		have[e.Name()] = true
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		down := strings.TrimSuffix(name, ".up.sql") + ".down.sql"
		if !have[down] {
			t.Errorf("%s has no %s", name, down)
		}
	}
}

func allMigrationSQL(t *testing.T, suffix string) string {
	t.Helper()
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), suffix) {
			continue
		}
		body, rerr := migrations.FS.ReadFile(e.Name())
		if rerr != nil {
			t.Fatal(rerr)
		}
		b.WriteString(strings.ToLower(stripSQLComments(string(body))))
		b.WriteString("\n")
	}
	return b.String()
}

func TestMigrationsAreSchemaTemplated(t *testing.T) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no embedded billing migrations")
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		body, err := migrations.FS.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(stripSQLComments(string(body)), DefaultSchema) {
			t.Fatalf("%s hardcodes the %s schema; use {{SCHEMA}}", entry.Name(), DefaultSchema)
		}
	}
}

func stripSQLComments(body string) string {
	lines := strings.Split(body, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func TestMigrationNamesOnlyUpFilesSorted(t *testing.T) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	names := migrationNames(entries)
	if len(names) == 0 {
		t.Fatal("expected at least one .up.sql migration")
	}
	for i, name := range names {
		if !strings.HasSuffix(name, ".up.sql") {
			t.Fatalf("migrationNames returned %q", name)
		}
		if i > 0 && names[i-1] >= name {
			t.Fatalf("migrationNames not sorted ascending: %v", names)
		}
	}
}

func TestNormalizeIdentifier(t *testing.T) {
	got, err := normalizeIdentifier("", DefaultSchema)
	if err != nil {
		t.Fatal(err)
	}
	if got != DefaultSchema {
		t.Fatalf("fallback schema = %q", got)
	}
	if _, err := normalizeIdentifier("bad-name", DefaultSchema); err == nil {
		t.Fatal("expected invalid identifier error")
	}
}

func TestQuoteIdent(t *testing.T) {
	if got := quoteIdent(`we"ird`); got != `"we""ird"` {
		t.Fatalf("quoteIdent = %s", got)
	}
}

func TestRunMigrationsRejectsEmptyDSN(t *testing.T) {
	if err := RunMigrations(context.Background(), Config{}); err == nil {
		t.Fatal("expected an error for an empty DSN")
	}
}

func TestCheckReadyRejectsEmptyDSN(t *testing.T) {
	err := CheckReady(context.Background(), Config{Schema: DefaultSchema})
	if err == nil {
		t.Fatal("expected an empty DSN to fail readiness")
	}
	if !strings.Contains(err.Error(), "dsn") {
		t.Fatalf("error %q should name the missing DSN", err)
	}
}

func TestCheckReadyRejectsInvalidSchemaIdentifier(t *testing.T) {
	err := CheckReady(context.Background(), Config{
		DSN:    "postgres://user:pass@127.0.0.1:1/db?sslmode=disable",
		Schema: "not a valid ident",
	})
	if err == nil {
		t.Fatal("expected an invalid schema identifier to fail readiness")
	}
}

func TestCheckReadyRejectsUnreachableDSN(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := CheckReady(ctx, Config{
		DSN:    "postgres://user:pass@127.0.0.1:1/db?sslmode=disable&connect_timeout=1",
		Schema: DefaultSchema,
	}); err == nil {
		t.Fatal("expected an unreachable DSN to fail readiness")
	}
}
