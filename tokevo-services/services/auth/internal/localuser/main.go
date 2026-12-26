package localuser

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"tokevo/auth/internal/domain/localpassword"
	"tokevo/auth/internal/domain/passwordauth"
	"tokevo/auth/internal/domain/servicetoken"
	authdatabase "tokevo/auth/internal/infrastructure/database"
	authpostgres "tokevo/auth/internal/repository/postgres"
	"tokevo/contract/serviceruntime"
	"tokevo/contract/utils/idgen"
)

func Main(args []string) int {
	if err := run(args, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "auth local-user:", err)
		return 1
	}
	return 0
}

func usage() error {
	return fmt.Errorf("%s", usageText)
}

const usageText = `usage:
  auth local-user migrate
  auth local-user set-password --email EMAIL [--name NAME] [--create] [--if-missing] [--platform-owner]
  auth local-user reset-second-factor --email EMAIL
  auth local-user bootstrap-admin --email EMAIL [--name NAME]
  auth local-user bootstrap-status
  auth local-user install-status
  auth local-user claim-keyring --fingerprint F
  auth local-user check-keyring --fingerprint F
  auth local-user migrate-and-claim --fingerprint F
  auth local-user seed-service-token --name NAME [--audience tokevo-auth] [--scopes a,b] [--ttl 8760h]

set-password flags:
  --create          create the account when no one has this address
  --if-missing      keep the password of an account that already has one; the
                    address is still approved and --platform-owner still applies
  --platform-owner  also grant the platform Owner role to that one account

reset-second-factor removes the authenticator and the recovery codes of one
account, so its password alone signs in again. The password is not changed.

bootstrap-admin creates the deployment's first administrator (account,
password, approval, platform Owner) exactly once. After it has completed it
does nothing at all, even if that account was later removed. An interrupted
run is completed by the next run for the SAME address, which reads no
password (the one the interrupted run set is kept); another address is
refused. An address that already has a local password is refused. While a
bootstrap is pending, set-password refuses to replace that account's
password: finish bootstrap first.

bootstrap-status prints exactly one line and exits 0: "complete",
"pending EMAIL" (an interrupted bootstrap-admin that only EMAIL can resume)
or "none". It needs no email or password and changes nothing.

install-status prints exactly one line and exits 0: "fresh" when the auth
schema does not exist, or exists with no users and no bootstrap record;
otherwise "initialized". It needs only TOKEVO_AUTH_DB_DSN (and
TOKEVO_AUTH_DB_SCHEMA), not TOKEVO_AUTH_ENCRYPTION_SECRET, runs no
migrations and changes nothing. A claimed installation (claim-keyring) also
counts as initialized.

claim-keyring binds the database to the launcher keyring fingerprint F, once.
It prints exactly one line and exits 0: "claimed" when the claim now holds F
(written now, or earlier with the same F) or "mismatch" when another
fingerprint holds it. It runs after migrate, takes the same installation lock
as migrate-and-claim, and needs only the DSN/schema.

check-keyring --fingerprint F only reads the claim and prints exactly one
line, exit 0: "match" (the claim holds F), "mismatch" (another fingerprint),
"none" (unclaimed) or "absent" (no local_install table: no schema, or not
migrated yet). It never writes. DSN/schema only.

migrate-and-claim --fingerprint F holds a session advisory lock for the
schema, then: if another fingerprint already holds the claim it prints
"mismatch" and migrates NOTHING; otherwise it runs the auth migrations,
claims the database for F if unclaimed and prints "claimed". Exit 0 either
way. DSN/schema only.

Passwords are read from TOKEVO_LOCAL_USER_PASSWORD, else the first line of stdin.

seed-service-token refuses a token that is already registered with a
different service name, audience or scope set; supply a new token instead.`

func parseFlags(fs *flag.FlagSet, args []string) error {
	for i := 0; i+1 < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || strings.Contains(a, "=") {
			continue
		}
		f := fs.Lookup(strings.TrimLeft(a, "-"))
		if f == nil || isBoolFlag(f) {
			continue
		}
		next := args[i+1]
		if strings.HasPrefix(next, "-") {
			name, _, _ := strings.Cut(strings.TrimLeft(next, "-"), "=")
			if fs.Lookup(name) != nil {
				return fmt.Errorf("%s: %s needs a value but is followed by the flag %s; "+
					"give the value (use %s=%s for a literal value that looks like a flag)", fs.Name(), a, next, a, next)
			}
		}
		i++
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%s: unexpected argument %q (every value must follow its flag; nothing after it is read)", fs.Name(), fs.Arg(0))
	}
	return nil
}

func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

func dbConfig() (dsn, schema string) {
	dsn = serviceruntime.Env("TOKEVO_AUTH_DB_DSN", serviceruntime.Env("DB_POSTGRESQL_WRITE_DSN", ""))
	schema = serviceruntime.Env("TOKEVO_AUTH_DB_SCHEMA", "tokevo_auth")
	return dsn, schema
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return usage()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dsn, schema := dbConfig()
	if strings.TrimSpace(dsn) == "" {
		return errors.New("TOKEVO_AUTH_DB_DSN is not set")
	}
	switch args[0] {
	case "migrate", "install-status", "bootstrap-status":
		if len(args) > 1 {
			return fmt.Errorf("%s takes no arguments; unexpected %q", args[0], strings.Join(args[1:], " "))
		}
	}
	switch args[0] {
	case "migrate":
		if err := authdatabase.RunMigrations(ctx, authdatabase.Config{DSN: dsn, Schema: schema}); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "auth schema migrated")
		return nil
	case "set-password":
		return setPassword(ctx, args[1:], dsn, schema, stdin, stdout)
	case "reset-second-factor":
		return resetSecondFactor(ctx, args[1:], dsn, schema, stdout)
	case "migrate-and-claim":
		return migrateAndClaimCmd(ctx, args[1:], dsn, schema, stdout)
	case "check-keyring":
		return checkKeyringCmd(ctx, args[1:], dsn, schema, stdout)
	case "claim-keyring":
		return claimKeyringCmd(ctx, args[1:], dsn, schema, stdout)
	case "install-status":
		return installStatusCmd(ctx, dsn, schema, stdout)
	case "bootstrap-status":
		return bootstrapStatus(ctx, dsn, schema, stdout)
	case "bootstrap-admin":
		return bootstrapAdmin(ctx, args[1:], dsn, schema, stdin, stdout)
	case "seed-service-token":
		return seedServiceToken(ctx, args[1:], dsn, schema, stdout)
	default:
		return usage()
	}
}

func setPassword(ctx context.Context, args []string, dsn, schema string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("set-password", flag.ContinueOnError)
	rawEmail := fs.String("email", "", "account email address")
	rawName := fs.String("name", "", "display name for a new account")
	create := fs.Bool("create", false, "create the account when no one has this address")
	ifMissing := fs.Bool("if-missing", false, "keep the password of an account that already has one (approval and --platform-owner still apply)")
	owner := fs.Bool("platform-owner", false, "also grant the platform Owner role")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	email, err := passwordauth.NormalizeEmail(*rawEmail)
	if err != nil {
		return fmt.Errorf("--email: %w", err)
	}
	name, err := passwordauth.NormalizeName(*rawName)
	if err != nil {
		return fmt.Errorf("--name: %w", err)
	}
	store, err := openStore(ctx, dsn, schema)
	if err != nil {
		return err
	}
	if *ifMissing {
		user, err := store.ResolveLocalAccount(ctx, email)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return fmt.Errorf("%s: %w", email, err)
		default:
			cred, found, err := store.LocalCredentialByEmail(ctx, email)
			if err != nil {
				return err
			}
			if found && cred.UserID == user.ID {
				fmt.Fprintf(stdout, "local account %s already has a password; password left unchanged (approval and any requested Owner grant still apply)\n", email)
				return approveAndGrant(ctx, store, email, user.ID, *owner, stdout)
			}
		}
	}
	password, err := readPassword(stdin)
	if err != nil {
		return err
	}
	if err := passwordauth.ValidatePassword(password); err != nil {
		return fmt.Errorf("password: %w", err)
	}
	hash, err := localpassword.Hash(password)
	if err != nil {
		return err
	}
	user, outcome, err := store.SetLocalPassword(ctx, authpostgres.LocalPasswordInput{
		Email: email, Name: name, Hash: hash, CreateIfMissing: *create,
		OnlyIfMissing: *ifMissing,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("no account uses %s; pass --create to make one", email)
	}
	if errors.Is(err, authpostgres.ErrLocalAccountUnverified) {
		return unverifiedAccountError(email, err)
	}
	if err != nil {
		return err
	}
	switch outcome {
	case authpostgres.LocalPasswordUnchanged:
		fmt.Fprintf(stdout, "local account %s already has a password; password left unchanged (approval and any requested Owner grant still apply)\n", email)
	case authpostgres.LocalPasswordCreated:
		fmt.Fprintf(stdout, "created local account %s (user %d)\n", email, user.ID)
	default:
		fmt.Fprintf(stdout, "updated local account %s (user %d)\n", email, user.ID)
	}
	return approveAndGrant(ctx, store, email, user.ID, *owner, stdout)
}

func resetSecondFactor(ctx context.Context, args []string, dsn, schema string, stdout io.Writer) error {
	fs := flag.NewFlagSet("reset-second-factor", flag.ContinueOnError)
	rawEmail := fs.String("email", "", "account email address")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	email, err := passwordauth.NormalizeEmail(*rawEmail)
	if err != nil {
		return fmt.Errorf("--email: %w", err)
	}
	store, err := openStore(ctx, dsn, schema)
	if err != nil {
		return err
	}
	user, err := store.ResolveLocalAccount(ctx, email)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("no account uses %s", email)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", email, err)
	}
	removed, err := store.RemoveSecondFactor(ctx, user.ID, 0)
	if err != nil {
		return err
	}
	if !removed {
		fmt.Fprintf(stdout, "%s has no authenticator; nothing changed\n", email)
		return nil
	}
	fmt.Fprintf(stdout, "removed the authenticator of %s (user %d); the password alone signs in again\n", email, user.ID)
	return nil
}

func bootstrapAdmin(ctx context.Context, args []string, dsn, schema string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("bootstrap-admin", flag.ContinueOnError)
	rawEmail := fs.String("email", "", "first administrator's email address")
	rawName := fs.String("name", "", "display name for the account")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	email, err := passwordauth.NormalizeEmail(*rawEmail)
	if err != nil {
		return fmt.Errorf("--email: %w", err)
	}
	name, err := passwordauth.NormalizeName(*rawName)
	if err != nil {
		return fmt.Errorf("--name: %w", err)
	}
	store, err := openStore(ctx, dsn, schema)
	if err != nil {
		return err
	}
	state, recorded, err := store.LocalBootstrapStatus(ctx)
	if err != nil {
		return err
	}
	hash := ""
	switch state {
	case authpostgres.BootstrapStateComplete:
		fmt.Fprintf(stdout, bootstrapAlreadyDone+"\n", recorded)
		return nil
	case authpostgres.BootstrapStatePending:
		if recorded != email {
			return fmt.Errorf("%w: %s (bootstrap only resumes that address)", authpostgres.ErrBootstrapPendingOther, recorded)
		}
	default:
		password, err := readPassword(stdin)
		if err != nil {
			return err
		}
		if err := passwordauth.ValidatePassword(password); err != nil {
			return fmt.Errorf("password: %w", err)
		}
		if hash, err = localpassword.Hash(password); err != nil {
			return err
		}
	}
	inviteID, err := newInviteID()
	if err != nil {
		return err
	}
	res, err := store.BootstrapLocalAdmin(ctx, authpostgres.BootstrapAdminInput{
		Email: email, Name: name, Hash: hash, InviteID: inviteID,
	})
	if err != nil {
		return err
	}
	switch {
	case res.AlreadyCompleted:
		fmt.Fprintf(stdout, bootstrapAlreadyDone+"\n", res.CompletedEmail)
	case res.Created:
		fmt.Fprintf(stdout, "bootstrapped first administrator %s (user %d, platform owner)\n", email, res.User.ID)
	case res.Resumed:
		fmt.Fprintf(stdout, "completed the interrupted bootstrap for %s (user %d, platform owner); the password it set was kept\n", email, res.User.ID)
	default:
		fmt.Fprintf(stdout, "bootstrapped first administrator %s on the existing account (user %d, platform owner)\n", email, res.User.ID)
	}
	return nil
}

const bootstrapAlreadyDone = "first-administrator bootstrap already completed (for %s); nothing changed"

func bootstrapStatus(ctx context.Context, dsn, schema string, stdout io.Writer) error {
	store, err := openStore(ctx, dsn, schema)
	if err != nil {
		return err
	}
	state, email, err := store.LocalBootstrapStatus(ctx)
	if err != nil {
		return err
	}
	line, err := formatBootstrapStatus(state, email)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, line)
	return nil
}

func formatBootstrapStatus(state, email string) (string, error) {
	switch state {
	case authpostgres.BootstrapStateComplete, authpostgres.BootstrapStateNone:
		return state, nil
	case authpostgres.BootstrapStatePending:
		return state + " " + email, nil
	default:
		return "", fmt.Errorf("unknown bootstrap state %q", state)
	}
}

func approveAndGrant(ctx context.Context, store *authpostgres.Store, email string, userID int64, owner bool, stdout io.Writer) error {
	inviteID, err := newInviteID()
	if err != nil {
		return err
	}
	granted := false
	err = store.WithLockedLocalAccount(ctx, email, userID, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := store.EnsureApprovedInviteTx(ctx, tx, inviteID, email, 0); err != nil {
			return fmt.Errorf("approve %s: %w", email, err)
		}
		if !owner {
			return nil
		}
		var err error
		if granted, err = store.EnsurePlatformOwnerTx(ctx, tx, userID); err != nil {
			return fmt.Errorf("grant platform owner: %w", err)
		}
		return nil
	})
	if errors.Is(err, authpostgres.ErrLocalAccountUnverified) {
		return unverifiedAccountError(email, err)
	}
	if err != nil {
		return err
	}
	if granted {
		fmt.Fprintf(stdout, "granted platform owner to %s (user %d)\n", email, userID)
	}
	return nil
}

func newInviteID() (string, error) {
	id, err := idgen.GenerateSecureID("inv", 18)
	if err != nil {
		return "", fmt.Errorf("generate invite id: %w", err)
	}
	return id, nil
}

func unverifiedAccountError(email string, err error) error {
	return fmt.Errorf("%s: %w; selecting it by email does not prove control of that identity. "+
		"Verify the address with its identity provider or resolve that account, then rerun", email, err)
}

func openStore(ctx context.Context, dsn, schema string) (*authpostgres.Store, error) {
	secret := serviceruntime.Env("TOKEVO_AUTH_ENCRYPTION_SECRET", "")
	if secret == "" {
		return nil, errors.New("TOKEVO_AUTH_ENCRYPTION_SECRET is not set")
	}
	store, err := authpostgres.OpenStore(ctx, authpostgres.StoreConfig{DSN: dsn, Schema: schema, EncryptionSecret: secret})
	if err != nil {
		return nil, fmt.Errorf("open auth store: %w", err)
	}
	return store, nil
}

func seedServiceToken(ctx context.Context, args []string, dsn, schema string, stdout io.Writer) error {
	fs := flag.NewFlagSet("seed-service-token", flag.ContinueOnError)
	name := fs.String("name", "", "service name the token is issued to")
	audience := fs.String("audience", "tokevo-auth", "audience the token is valid for")
	rawScopes := fs.String("scopes", "", "comma-separated scopes")
	ttl := fs.Duration("ttl", 8760*time.Hour, "lifetime of a newly registered token")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	raw := strings.TrimSpace(os.Getenv("TOKEVO_LOCAL_SERVICE_TOKEN"))
	if len(raw) < 32 {
		return errors.New("TOKEVO_LOCAL_SERVICE_TOKEN must hold a token of at least 32 characters")
	}
	if strings.TrimSpace(*name) == "" || *ttl <= 0 {
		return errors.New("--name and a positive --ttl are required")
	}
	var scopes []string
	for _, s := range strings.Split(*rawScopes, ",") {
		if s = strings.TrimSpace(s); s != "" {
			scopes = append(scopes, s)
		}
	}
	store, err := openStore(ctx, dsn, schema)
	if err != nil {
		return err
	}
	existingGrant := func() (bool, error) {
		existing, err := store.ValidateServiceToken(ctx, raw)
		switch {
		case err == nil:
			if err := matchExistingServiceToken(existing, *name, *audience, scopes); err != nil {
				return false, err
			}
			fmt.Fprintf(stdout, "service token for %s already registered (expires %s)\n", existing.ServiceName, existing.ExpiresAt.Format(time.RFC3339))
			return true, nil
		case errors.Is(err, servicetoken.ErrNotFound):
			return false, nil
		default:
			return false, fmt.Errorf("existing service token is not usable (%w); set a new TOKEVO_LOCAL_SERVICE_TOKEN", err)
		}
	}
	if done, err := existingGrant(); done || err != nil {
		return err
	}
	if _, cerr := store.CreateServiceToken(ctx, servicetoken.Token{
		ServiceName: strings.TrimSpace(*name), Audience: strings.TrimSpace(*audience), Scopes: scopes,
		ExpiresAt: time.Now().Add(*ttl),
	}, servicetoken.HashToken(raw)); cerr != nil {
		if done, err := existingGrant(); done || err != nil {
			return err
		}
		return cerr
	}
	fmt.Fprintf(stdout, "registered service token for %s\n", strings.TrimSpace(*name))
	return nil
}

func matchExistingServiceToken(existing servicetoken.Token, name, audience string, scopes []string) error {
	name, audience = strings.TrimSpace(name), strings.TrimSpace(audience)
	have, want := normalizeScopes(existing.Scopes), normalizeScopes(scopes)
	if strings.TrimSpace(existing.ServiceName) == name && strings.TrimSpace(existing.Audience) == audience && slices.Equal(have, want) {
		return nil
	}
	return fmt.Errorf("TOKEVO_LOCAL_SERVICE_TOKEN is already registered as service %q, audience %q, scopes [%s], "+
		"but service %q, audience %q, scopes [%s] were requested; supply a new token for the new grant",
		existing.ServiceName, existing.Audience, strings.Join(have, ","), name, audience, strings.Join(want, ","))
}

func normalizeScopes(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func readPassword(stdin io.Reader) (string, error) {
	if v, ok := os.LookupEnv("TOKEVO_LOCAL_USER_PASSWORD"); ok && v != "" {
		return v, nil
	}
	limit := passwordauth.MaxPasswordLength + 2
	line, err := bufio.NewReader(io.LimitReader(stdin, int64(limit))).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password: %w", err)
	}
	if !strings.HasSuffix(line, "\n") && len(line) >= limit {
		return "", fmt.Errorf("password: longer than %d characters", passwordauth.MaxPasswordLength)
	}
	if strings.HasSuffix(line, "\n") {
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	}
	if line == "" {
		return "", errors.New("no password: set TOKEVO_LOCAL_USER_PASSWORD or pipe it on stdin")
	}
	return line, nil
}
