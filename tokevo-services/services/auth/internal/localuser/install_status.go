package localuser

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	authdatabase "tokevo/auth/internal/infrastructure/database"
	"tokevo/contract/dbutil"
)

const (
	installFresh       = "fresh"
	installInitialized = "initialized"
	keyringClaimed     = "claimed"
	keyringMismatch    = "mismatch"
)

const maxKeyringFingerprint = 256

func openAuthDB(dsn, schema string) (*sql.DB, string, string, error) {
	schema = strings.TrimSpace(schema)
	if schema == "" {
		schema = "tokevo_auth"
	}
	if !dbutil.PgIdentRE.MatchString(schema) {
		return nil, "", "", fmt.Errorf("invalid TOKEVO_AUTH_DB_SCHEMA %q", schema)
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, "", "", fmt.Errorf("open auth database: %w", err)
	}
	return db, schema, `"` + strings.ReplaceAll(schema, `"`, `""`) + `"`, nil
}

func installStatusCmd(ctx context.Context, dsn, schema string, stdout io.Writer) error {
	state, err := installStatus(ctx, dsn, schema)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, state)
	return nil
}

func installStatus(ctx context.Context, dsn, schema string) (string, error) {
	db, name, quoted, err := openAuthDB(dsn, schema)
	if err != nil {
		return "", err
	}
	defer db.Close()

	var schemaExists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)`, name).Scan(&schemaExists); err != nil {
		return "", fmt.Errorf("check auth schema: %w", err)
	}
	if !schemaExists {
		return installFresh, nil
	}
	for _, table := range []string{"users", "local_bootstrap", "local_install"} {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, quoted+"."+table).Scan(&exists); err != nil {
			return "", fmt.Errorf("check %s: %w", table, err)
		}
		if !exists {
			continue
		}
		var hasRows bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+quoted+`.`+table+`)`).Scan(&hasRows); err != nil {
			return "", fmt.Errorf("read %s: %w", table, err)
		}
		if hasRows {
			return installInitialized, nil
		}
	}
	return installFresh, nil
}

func claimKeyringCmd(ctx context.Context, args []string, dsn, schema string, stdout io.Writer) error {
	fs := flag.NewFlagSet("claim-keyring", flag.ContinueOnError)
	raw := fs.String("fingerprint", "", "fingerprint of the launcher's keyring")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	fingerprint := strings.TrimSpace(*raw)
	if fingerprint == "" || len(fingerprint) > maxKeyringFingerprint {
		return fmt.Errorf("--fingerprint is required (1-%d characters)", maxKeyringFingerprint)
	}
	result, err := claimKeyring(ctx, dsn, schema, fingerprint)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, result)
	return nil
}

func checkKeyringCmd(ctx context.Context, args []string, dsn, schema string, stdout io.Writer) error {
	fs := flag.NewFlagSet("check-keyring", flag.ContinueOnError)
	raw := fs.String("fingerprint", "", "fingerprint of the launcher's keyring")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	fingerprint := strings.TrimSpace(*raw)
	if fingerprint == "" || len(fingerprint) > maxKeyringFingerprint {
		return fmt.Errorf("--fingerprint is required (1-%d characters)", maxKeyringFingerprint)
	}
	result, err := checkKeyring(ctx, dsn, schema, fingerprint)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, result)
	return nil
}

const (
	keyringMatch  = "match"
	keyringNone   = "none"
	keyringAbsent = "absent"
)

func checkKeyring(ctx context.Context, dsn, schema, fingerprint string) (string, error) {
	db, _, quoted, err := openAuthDB(dsn, schema)
	if err != nil {
		return "", err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", fmt.Errorf("begin read-only check: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, quoted+".local_install").Scan(&exists); err != nil {
		return "", fmt.Errorf("check local_install: %w", err)
	}
	if !exists {
		return keyringAbsent, nil
	}
	var held string
	switch err := tx.QueryRowContext(ctx, `SELECT keyring_fingerprint FROM `+quoted+`.local_install WHERE id = 1`).Scan(&held); {
	case errors.Is(err, sql.ErrNoRows):
		return keyringNone, nil
	case err != nil:
		return "", fmt.Errorf("read installation claim: %w", err)
	case held == fingerprint:
		return keyringMatch, nil
	default:
		return keyringMismatch, nil
	}
}

func claimKeyring(ctx context.Context, dsn, schema, fingerprint string) (string, error) {
	var result string
	err := withInstallLock(ctx, dsn, schema, func(conn *sql.Conn, _, quoted string) error {
		var exists bool
		if err := conn.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, quoted+".local_install").Scan(&exists); err != nil {
			return fmt.Errorf("check local_install: %w", err)
		}
		if !exists {
			return errors.New("the auth schema is not migrated (no local_install table); run `auth local-user migrate` first")
		}
		var err error
		result, err = claimOn(ctx, conn, quoted, fingerprint)
		return err
	})
	return result, err
}

func claimOn(ctx context.Context, conn *sql.Conn, quoted, fingerprint string) (string, error) {
	stmt := "INSERT INTO " + quoted + ".local_install (id, keyring_fingerprint) VALUES (1, $1) ON CONFLICT (id) DO NOTHING" //nolint:gosec // G202: quoted is the validated, quoted schema identifier, never request input
	if _, err := conn.ExecContext(ctx, stmt, fingerprint); err != nil {
		return "", fmt.Errorf("claim installation: %w", err)
	}
	held, err := heldFingerprint(ctx, conn, quoted)
	if err != nil {
		return "", err
	}
	if held == fingerprint {
		return keyringClaimed, nil
	}
	return keyringMismatch, nil
}

func withInstallLock(ctx context.Context, dsn, schema string, fn func(conn *sql.Conn, name, quoted string) error) error {
	db, name, quoted, err := openAuthDB(dsn, schema)
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(`+installLockKey+`)`, name); err != nil {
		return fmt.Errorf("lock installation: %w", err)
	}
	defer func() {
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, uerr := conn.ExecContext(uctx, `SELECT pg_advisory_unlock(`+installLockKey+`)`, name); uerr != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	return fn(conn, name, quoted)
}

func migrateAndClaimCmd(ctx context.Context, args []string, dsn, schema string, stdout io.Writer) error {
	fs := flag.NewFlagSet("migrate-and-claim", flag.ContinueOnError)
	raw := fs.String("fingerprint", "", "fingerprint of the launcher's keyring")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	fingerprint := strings.TrimSpace(*raw)
	if fingerprint == "" || len(fingerprint) > maxKeyringFingerprint {
		return fmt.Errorf("--fingerprint is required (1-%d characters)", maxKeyringFingerprint)
	}
	result, err := migrateAndClaim(ctx, dsn, schema, fingerprint)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, result)
	return nil
}

const installLockKey = `hashtextextended('tokevo-auth:local-install:' || $1, 0)`

func migrateAndClaim(ctx context.Context, dsn, schema, fingerprint string) (string, error) {
	var result string
	err := withInstallLock(ctx, dsn, schema, func(conn *sql.Conn, name, quoted string) error {
		held, err := heldFingerprint(ctx, conn, quoted)
		if err != nil {
			return err
		}
		if held != "" && held != fingerprint {
			result = keyringMismatch
			return nil
		}
		if err := authdatabase.RunMigrationsOn(ctx, conn, name); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
		result, err = claimOn(ctx, conn, quoted, fingerprint)
		return err
	})
	return result, err
}

func heldFingerprint(ctx context.Context, conn *sql.Conn, quoted string) (string, error) {
	var exists bool
	if err := conn.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, quoted+".local_install").Scan(&exists); err != nil {
		return "", fmt.Errorf("check local_install: %w", err)
	}
	if !exists {
		return "", nil
	}
	var held string
	switch err := conn.QueryRowContext(ctx, `SELECT keyring_fingerprint FROM `+quoted+`.local_install WHERE id = 1`).Scan(&held); {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("read installation claim: %w", err)
	}
	return held, nil
}
