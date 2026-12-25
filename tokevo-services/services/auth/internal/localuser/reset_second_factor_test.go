package localuser

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"

	"tokevo/auth/internal/domain/secondfactor"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

func TestResetSecondFactorCommand(t *testing.T) {
	dsn := os.Getenv("TOKEVO_AUTH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TOKEVO_AUTH_TEST_DB_DSN not set; skipping DB-backed CLI test")
	}
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	schema := "cli_factor_" + hex.EncodeToString(raw)
	const secret, email = "0123456789abcdef0123456789abcdef", "owner@example.com"
	t.Setenv("TOKEVO_AUTH_DB_DSN", dsn)
	t.Setenv("TOKEVO_AUTH_DB_SCHEMA", schema)
	t.Setenv("TOKEVO_AUTH_ENCRYPTION_SECRET", secret)
	t.Setenv("TOKEVO_LOCAL_USER_PASSWORD", "a long enough password")
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS %q CASCADE`, schema))
		_ = db.Close()
	})
	runCLI := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(args, strings.NewReader(""), &out)
		return out.String(), err
	}
	for _, args := range [][]string{{"migrate"}, {"set-password", "--email", email, "--create"}} {
		if _, err := runCLI(args...); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	store, err := authpostgres.OpenStore(ctx, authpostgres.StoreConfig{DSN: dsn, Schema: schema, EncryptionSecret: secret})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	user, err := store.ResolveLocalAccount(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := secondfactor.NewSecret()
	if err := store.StartSecondFactor(ctx, user.ID, key); err != nil {
		t.Fatal(err)
	}
	factor, _, err := store.SecondFactor(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ConfirmSecondFactor(ctx, user.ID, factor.Sealed, 1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI("reset-second-factor", "--email", "nobody@example.com"); err == nil || !strings.Contains(err.Error(), "no account") {
		t.Fatalf("%v", err)
	}
	for _, want := range []string{"removed the authenticator", "nothing changed"} {
		if out, err := runCLI("reset-second-factor", "--email", "Owner@example.com"); err != nil || !strings.Contains(out, want) {
			t.Fatalf("%q %v, want %q", out, err, want)
		}
	}
	if on, err := store.SecondFactorEnabled(ctx, user.ID); err != nil || on {
		t.Fatalf("%v %v", on, err)
	}
}
