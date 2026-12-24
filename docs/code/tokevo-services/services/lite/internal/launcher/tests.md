# tokevo-services/services/lite/internal/launcher: tests

## launcher_test.go

### `catalog`

catalog reads the configuration contract the services validate against.

### `closeSite`

closeSite releases the site's opened directories before t's temporary directories are removed (Windows cannot remove a directory held open).

### `TestSiteRouting`

- `"/settings":                 "APP",`: a directory never shadows the route

### `TestBillingIsAddedToAnExistingInstall`

Billing gets its own login and secrets, core and the gateway find it, and an install that adds it later keeps the keys and the keyring it had.

## local_unix_test.go

### `normalizeSQL`

normalizeSQL reduces a script to its statements, comments and the psql variable syntax removed.

### `TestLocalDatabaseMatchesTheComposeProvisioning`

The bundled database gets exactly the roles, grants and schemas Compose's does: a privilege added to one and not the other fails here.

### `TestHelperProcess`

TestHelperProcess is not a test: TestStopOrphans runs it as a service.

### `TestStopOrphansStopsOnlyWhatTheKilledLauncherStarted`

- `killed.Started("/bundle/app/gateway", other)`: The pid now belongs to another program.

### `TestSupervisorNamesACleanExit`

A service that stops with status 0 is a failure with a readable reason.

### `TestLocalDatabaseLifecycle`

With a real PostgreSQL (TOKEVO_TEST_POSTGRES_BUNDLE is a directory holding postgres/bin), create the cluster, start it, stop it and start it again.

### `TestLocalBillingMatchesTheComposeProvisioning`

Billing's role and schema are the same in both databases too.

## review_test.go

### `TestMain`

TestMain doubles as a fake auth local-user (when the test binary is copied as auth) and as a child that writes one oversized log line.

- `pw := "password=unset"`: Record the invocation and succeed, mimicking bootstrap-admin: with no password it succeeds only once bootstrap is complete.
- `if _, err := os.Stat(filepath.Join(dir, "check-keyring-absent")); err == nil {`: Read-only: never writes the "keyring" file.
- `if n, err := os.ReadFile(filepath.Join(dir, "migrate-and-claim-transient")); err == nil {`: Fails (database not up, connection lost) for the first N runs, N being the content of "migrate-and-claim-transient".
- `claimed, err := os.ReadFile(filepath.Join(dir, "keyring"))`: The "database" is the bin directory: its "keyring" file holds the claimed fingerprint, or the answer to force. Migration is recorded in "migrated" only when the answer is claimed.
- `if n, err := os.ReadFile(filepath.Join(dir, "install-fails")); err == nil {`: Fail (database unreachable) for the first N calls, where N is the content of "install-fails"; then answer with the content of "install" (default fresh).
- `status, err := os.ReadFile(filepath.Join(dir, "status"))`: The answer is the content of the "status" file (default none).
- `time.Sleep(time.Hour)`: a migration stuck on a lock

### `TestDatabaseComponentsAreEscaped`

- `cfg, err = LoadConfig(env(map[string]string{"TOKEVO_LITE_DATABASE_URL": "postgres://a:b@x/y", "TOKEVO_LITE_...`: A full URL wins over components.

### `TestCoupledSettingsAreLauncherOwned`

- `local := asMap(LocalUserEnviron(cfg, sec, parent, nil))`: Bootstrap and the user command see exactly what the auth service sees.

### `TestProxyReplacesUntrustedForwardingHeaders`

- `for _, trusted := range []string{"", "10.0.0.0/8"} {`: No trusted proxies (the default), and a peer outside the list.

### `TestProxyKeepsTheChainOfATrustedProxy`

- `got = proxyHeaders(t, "10.0.0.0/8", "10.1.2.3:5555", nil)`: A trusted peer that sends nothing gets the connection's own values.

### `TestSecretsLockIsHeldByTheKernelAndNeverDeleted`

- `if _, err := loadSecretsFresh(path, env(nil)); err != nil {`: A lock file left by a crashed process holds no lock.

### `TestInterleavedChildrenKeepWholeRecords`

- `` _, _ = core.Write([]byte(`{"msg":"core before"}` + "\n" + big[:1000])) ``: Core's oversized record arrives in pieces while auth logs between them.
- `var wg sync.WaitGroup`: And concurrently, in small chunks, as exec's copy goroutines would.
- `if notices != 1+2*5 || len(lines) != 5+2*50 {`: 5 sequential lines (core before, auth 1, the notice, auth 2, core after) + 100 concurrent records, 10 of them replaced by notices.

### `fakeAuthLocalUser`

fakeAuthLocalUser copies the test binary into a bin directory as an auth local-user that records its arguments and succeeds.

### `TestFirstOwnerWithOnlyTheEmail`

- `calls, err := boot(cfg)`: Initialized database: bootstrap-admin, asked without a password, finds its completion record and succeeds, so the restart works.
- `if err := os.WriteFile(filepath.Join(bin, "bootstrap-incomplete"), nil, 0o600); err != nil {`: Fresh database: the same partial pair is refused, not started without an owner.
- `cfg.AdminPassword = "a long password"`: With the password, the fresh install bootstraps.
- `cfg.AdminEmail, cfg.AdminPassword = "", ""`: No email: no bootstrap at all.
- `if _, err := LoadConfig(env(map[string]string{"TOKEVO_LITE_DATABASE_URL": "postgres://u:p@db/x", "TOKEVO_LI...`: A password without an email is not a configuration error (it must not block a restart or the user command); Bootstrap judges it.

### `TestPasswordWithoutEmail`

- `for attempt := 1; attempt <= 2; attempt++ {`: Not bootstrapped: refused on the first start and on every automatic retry (the secrets file published by the first attempt changes nothing).
- `calls, logs, err := boot("complete")`: Bootstrapped earlier: the leftover password is ignored with a warning.
- `if _, _, err := boot("maybe"); err == nil || !strings.Contains(err.Error(), "unexpected answer") {`: An answer outside the contract is an error, not a guess.
- `cfg.AdminEmail = "owner@example.com"`: With an email, bootstrap-status is not consulted.

### `TestExistingSecretsAreMadeDurableBeforeUse`

- `if _, err := loadSecretsFresh(path, env(nil)); err != nil {`: A restart against an existing (possibly not yet durable) file syncs the secrets directory, the data directory and the data directory's parent.
- `fail = true`: A failed sync stops startup before the keys are used.

### `TestInconsistentDelegationKeyIsRefused`

- `raw[ed25519.SeedSize] ^= 0xff`: corrupt the public half

### `TestExistingSecretsAreNeverRegenerated`

- `s, err := loadSecretsFresh(path, env(map[string]string{`: Supplying the missing keys from the environment is enough, and still leaves the file alone.

### `externalSecrets`

externalSecrets supplies every secret through its TOKEVO_LITE_\* name.

### `TestAllExternalSecretsStillMarkTheInstallInitialized`

- `if s, err := ReadSecrets(path, env(ext)); err != nil || s != first {`: The user command works against the initialized install.
- `delete(ext, "TOKEVO_LITE_MODEL_PROVIDER_SECRET")`: A restart that loses one external key fails instead of generating one.

### `TestTheDataDirectoryMustAlreadyExist`

- `var synced []string`: Only the secrets directory below it is created, and the syncs cover it, the data directory and the data directory's parent.

### `TestConfiguredPathsAreAbsolute`

- `for k, v := range Defaults(Core, cfg, Secrets{}) {`: Core runs with BinDir as its working directory, so what it is handed must not depend on that.

### `TestListenersShutDownTogether`

- `ShutdownServers(ctx, []*http.Server{customer, admin})`: The customer server comes first, as in main: with sequential shutdowns the admin listener would keep accepting until it drained.
- `break`: the admin listener is closed while the stream still drains

### `TestMissingSecretsAreGeneratedOnlyForANewDatabase`

- `if _, err := check("initialized", ""); err == nil || !strings.Contains(err.Error(), "Restore lite.env") {`: A database that already belongs to an install: refused, with recovery steps.
- `calls, err := check("fresh", "2")`: A new database, reached after the database comes up: allowed. The probe gets the database settings only, not the encryption secret.
- `start := time.Now()`: A database that never answers: bounded by the start timeout.

### `loadSecretsFresh`

loadSecretsFresh is LoadSecrets against a database confirmed new.

### `TestTheDatabaseCheckRunsUnderTheLockOnlyBeforeGenerating`

- `if release, lerr := lockFile(path + ".lock"); lerr == nil {`: The lock is held while the check runs.
- `if _, err := LoadSecrets(path, env(nil), checker(initialized)); !errors.Is(err, initialized) {`: No lite.env: an initialized database is refused and nothing is written.
- `if _, err := LoadSecrets(path, env(nil), nil); err == nil {`: No check given: generation is refused.
- `if s, err := LoadSecrets(path, env(nil), checker(initialized)); err != nil || s != first || calls != 2 {`: lite.env exists: no check, no generation.
- `if err := os.Remove(path); err != nil {`: lite.env removed after an earlier start (or between a preliminary look and this load): the decision is made here, under the lock, and refused.
- `if _, err := LoadSecrets(filepath.Join(t.TempDir(), "lite.env"), env(externalSecrets(t)), checker(initializ...`: Every secret external: nothing to generate, so no check.

### `TestOnlyANewInstallBeginsOnVersionedPrices`

A new install begins on versioned prices and stays there. One whose lite.env predates them keeps the legacy source, unless its operator sets both.

### `TestStaticFilesCannotEscapeThroughSymlinks`

- `filepath.Join(root, "abs-alias.txt"): filepath.Join(root, "inside.txt"),`: absolute: os.Root refuses it
- `"/leak.txt":           "APP",`: refused: falls back to the app

### `TestTwoKeyringsCannotShareOneDatabase`

- `bin := fakeAuthLocalUser(t)`: one "database" for both launchers
- `second := testConfig(t, map[string]string{"TOKEVO_LITE_BIN_DIR": bin})`: its own data dir

### `TestSecretsMustSuitTheirConsumers`

- `ext["TOKEVO_LITE_SERVICE_TOKEN"] = valid`: The corrected retry succeeds.

### `TestAnInvalidFirstBootSecretNeverClaimsTheDatabase`

- `if _, err := loadSecretsFresh(cfg.SecretsPath(), env(ext)); err == nil {`: main stops when LoadSecrets fails, before Bootstrap could claim.

### `TestUserCommandRequiresTheMatchingKeyring`

- `calls, err := run()`: No claim yet: refused, and nothing is claimed.
- `_ = os.WriteFile(filepath.Join(bin, "keyring"), []byte("someone-else"), 0o600)`: Another install's keyring: refused.
- `_ = os.WriteFile(filepath.Join(bin, "keyring"), []byte(sec.Fingerprint()), 0o600)`: This install's keyring: forwarded.

### `TestMigrateAndClaimIsOneStep`

- `short, generous := cfg, cfg`: Only the persistent-failure case needs the short budget; the others run several fake-binary steps, which the race detector slows down.
- `steps, migrated, err := boot(map[string]string{"keyring": "someone-else"})`: Claimed by another keyring: refused, never migrated, nothing after it.
- `steps, migrated, err = boot(map[string]string{"keyring": "someone-else", "migrate-and-claim-transient": "2"})`: A mismatch behind transient failures: retried, then refused, never migrated.
- `run = short`: Failing every time: stops at the start timeout.
- `for name, files := range map[string]map[string]string{`: Unclaimed (after a transient failure), and claimed by this keyring: claimed, then bootstrap carries on.
- `_, _, err = boot(map[string]string{"keyring": "force-answer-maybe"})`: An answer outside the contract is an error.

### `TestStaticBranchesAcceptOnlyReads`

- `before := len(*proxied)`: API paths keep every method.

### `TestAnAppWithoutIndexIsRefused`

- `_ = os.Mkdir(filepath.Join(root, "index.html"), 0o755)`: a directory is not an entry point

### `TestStaticRootsMustNotOverlapTheDataDirectory`

- `alias := filepath.Join(base, "alias")`: A symlink alias of the data directory.

### `TestAuthAndCoreGetTheirOwnDatabaseLogins`

- `cfg, err = LoadConfig(env(map[string]string{"TOKEVO_LITE_DATABASE_URL": "postgres://s:s@x/y", "TOKEVO_LITE_...`: Per-service URLs override; a service with no login is refused.

### `TestStaticRootsMustNotOverlapEffectiveCoreStorage`

- `link := filepath.Join(base, "link-to-web")`: A symlink in the override that leads into a served root.

### `TestEachDatabaseURLMustNameItsDatabase`

- `if _, err := LoadConfig(env(map[string]string{"TOKEVO_LITE_AUTH_DATABASE_URL": "postgres://a:pa@db/?dbname=...`: A dbname option names it too.

### `TestDatabaseURLsCannotRedirectTheirTarget`

- `cfg, err := LoadConfig(env(map[string]string{`: What the children receive is rebuilt from the validated target.
- `cfg, err = LoadConfig(env(map[string]string{"TOKEVO_LITE_DATABASE_URL": "postgres://db/tokevo?user=u&passwo...`: A login given only as options is kept.

## secrets_fifo_unix_test.go

### `finishQuickly`

finishQuickly fails the test if f does not return quickly: a FIFO must be refused, not waited on.

### `TestSecretFilesMustBeRegularFiles`

- `data := t.TempDir()`: lite.env as a FIFO: refused at startup and by the user command.
- `data2 := t.TempDir()`: The lock file as a FIFO.
- `data3 := t.TempDir()`: A directory where lite.env should be.

## secrets_symlink_unix_test.go

### `TestASymlinkedSecretsDirectoryIsRefused`

- `data2 := filepath.Join(base, "data2")`: lite.env itself as a symlink out of the data directory.
- `realData := filepath.Join(base, "real-data")`: A symlinked data directory is fine: the comparison is against its target.

### `TestReadSecretsAppliesThePlacementRules`

- `data := filepath.Join(base, "data")`: An initialized install, then its secrets directory swapped for a symlink into a served tree holding a copy.
- `data2 := filepath.Join(base, "data2")`: lite.env itself a symlink (to a file inside the data directory, even).

## settings_test.go

### `TestEverySettingInTheTemplateIsReadAndPassedByCompose`

Each line of the template works in both places: the launcher or a service reads the name, and compose.yml passes it from .env.
