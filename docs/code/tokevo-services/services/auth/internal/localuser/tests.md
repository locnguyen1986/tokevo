# tokevo-services/services/auth/internal/localuser: tests

## args_test.go

### `TestStrayArgumentsAreRejected`

A stray positional argument fails every subcommand before the database is touched: the DSN points at a closed port, so reaching it would fail with a connection error instead of the argument error.

## bootstrap_status_test.go

### `TestBootstrapStatusCommand`

bootstrap-status end to end against a real database: none, then pending, then complete, each as exactly one line, with no email or password given.

### `failOnRead`

failOnRead fails the test if a password is read.

### `TestBootstrapAdminResumesWithoutAPassword`

bootstrap-admin decides from the state whether a password is needed: none needs one; pending resumes reading none; a pending record for another address is refused before reading.

- `if err := run([]string{"bootstrap-admin", "--email", "ann@example.com"}, strings.NewReader(""), &out); err ...`: None: a password is required.
- `hash, err := localpassword.Hash("the interrupted run's password")`: An interrupted bootstrap, as provisioning leaves it: a local account, its credential, and the pending record bound to both.

## flags_test.go

### `TestFlagValueThatIsAFlagIsRefused`

A value-taking flag followed by another of the command's flags is refused before anything runs: `--name --if-missing` must not become a name of "--if-missing" with the flag silently dropped.

### `TestParseFlagsAcceptsExplicitValues`

The explicit form keeps a literal flag-like value possible, and ordinary values (including ones starting with a dash that name no flag) still parse.

## install_status_test.go

### `TestInstallStatusCommand`

install-status end to end: no schema, migrated but empty, one user, and a bootstrap record alone. It runs without TOKEVO_AUTH_ENCRYPTION_SECRET and never creates the schema itself.

### `TestClaimKeyringCommand`

claim-keyring binds the database to one keyring fingerprint, once, with only the DSN and schema: refused before migrate, "claimed" for the first and the same fingerprint, "mismatch" for another, never overwritten; and the claim alone makes install-status report "initialized".

- `for i := 0; i < 2; i++ {`: check-keyring only reads: "none" any number of times, and the installation stays unclaimed and fresh.

## migrate_and_claim_test.go

### `migrateAndClaimSchema`

migrateAndClaimSchema prepares a throwaway schema name and the env the CLI reads (no encryption secret: these commands need only the DSN and schema).

### `TestMigrateAndClaimFresh`

A fresh database is migrated and claimed in one command; repeating it with the same fingerprint is idempotent, and check-keyring then matches.

### `TestMigrateAndClaimMismatchMigratesNothing`

A database another installation claimed is left exactly as it is: no migration is applied, and the command reports mismatch with exit 0.

- `for _, stmt := range []string{`: A schema holding only the claim of another installation (as a database claimed by an older or foreign launcher would), with nothing migrated.

### `TestMigrateAndClaimConcurrentFingerprints`

Two installers racing on one fresh database with different keyrings: exactly one claims it, the other sees mismatch.

### `TestClaimKeyringWaitsForTheInstallationLock`

claim-keyring takes the installation lock migrate-and-claim holds: while another installer holds it, a claim waits, so it can never slip in between that installer's claim check and its migrations.

- `` if _, err := holder.ExecContext(ctx, fmt.Sprintf(`INSERT INTO %q.local_install (id, keyring_fingerprint) VA... ``: The lock holder claims first, then releases.

## read_password_test.go

### `countingReader`

countingReader records how many bytes were consumed from it.

### `TestReadPasswordIsBounded`

- `for name, in := range map[string]string{`: A maximal password with either line ending, or none, is read whole.
- `huge := &countingReader{r: strings.NewReader(strings.Repeat("x", 10*1024*1024))}`: A stream with no newline within the bound is refused, and no more than the bound is ever consumed from it.
- `if _, err := readPassword(strings.NewReader(strings.Repeat("p", max+1) + "\r\n")); err == nil {`: One character over the maximum (with its newline) is refused too.

### `TestReadPasswordStripsOnlyTheLineTerminator`

Only the line terminator is removed: the "\n" and at most one "\r" before it. Other trailing carriage returns, and everything at EOF without a newline, are part of the secret.

## seed_token_test.go

### `TestSeedServiceTokenConcurrent`

Concurrent seeds of one token converge: whichever registers it, every caller asking for the same grant succeeds (the losers re-validate after the unique conflict) and exactly one row exists. A different grant, a revoked token and an expired token are still refused.

- `if _, err := runOut("seed-service-token", "--name", "tokevo-core", "--scopes", "provider:read"); err == nil...`: The same token with a different grant is still refused.
- `for _, stmt := range []string{`: Expired and revoked are refused too, never revived.
