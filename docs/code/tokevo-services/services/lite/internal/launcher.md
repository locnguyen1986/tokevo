# tokevo-services/services/lite/internal/launcher

## config.go

Package launcher runs Tokevo Lite: the gateway, core and auth binaries, and billing when it is switched on, as child processes of one container, the customer and admin web apps served as static files, and a first boot that needs nothing but a PostgreSQL URL.

It changes no service behaviour. Each child gets only its own service's configuration (the configuration contract forbids some variables per service, and a shared environment would trip it), and the services keep talking to each other over HTTP with the gateway's delegation tokens.

### `GatewayPort`

Internal ports. They sit away from the public web port (8080 by default) that the gateway would otherwise also want.

### `Config`

Config is the launcher's own configuration, read from TOKEVO_LITE_\*.

### `Config.AuthDatabaseURL`

AuthDatabaseURL and CoreDatabaseURL are the two services' database logins. Compose gives each its own role owning only its own schema, so core's process cannot read or change auth's tables; a single URL for both is still accepted outside Compose.

### `Config.Billing`

Billing runs the billing service too, with a database login of its own.

### `Config.PublicURL`

- `PublicURL          string`: customer app and API, e.g. https://tokevo.example.com

### `Config.AdminPublicURL`

- `AdminPublicURL     string`: platform console, e.g. https://admin.tokevo.example.com

### `Config.ListenHost`

ListenHost is the address both front doors bind. Empty is every interface, which a container needs; local mode uses loopback.

### `Config.Environment`

- `Environment   string`: dev or prod, handed to every service

### `Config.TrustedProxies`

TrustedProxies are the peers (a TLS terminator in front of Lite) whose X-Forwarded-\* headers the front door passes on and the gateway looks behind for the caller's address. Empty by default: forwarding metadata from anyone else is replaced by what the connection itself shows.

### `LoadConfig`

LoadConfig reads the environment. getenv is os.Getenv outside tests.

- `var err error`: Paths are made absolute before anything is derived from them: the children run with BinDir as their working directory, so a relative data directory would name a different place for core than for the launcher.
- `if cfg.PublicURL, err = canonicalOrigin(get("TOKEVO_LITE_PUBLIC_URL", fmt.Sprintf("http://localhost:%d", cf...`: Without an explicit public URL, the origin is the listener itself.
- `cfg.Environment = strings.ToLower(get("TOKEVO_ENVIRONMENT", ""))`: The configuration contract's production profile requires a secure refresh cookie and https browser origins. An http address can only be a local evaluation, so it runs under the dev profile unless the operator says otherwise (and then the contract refuses it, loudly).

### `billingEnabled`

billingEnabled reads TOKEVO_LITE_BILLING: off unless it is a true boolean.

### `databaseURL`

databaseURL builds the PostgreSQL URL from TOKEVO_LITE_DB_\* components, escaping each one, so a password may contain any character.

svc is AUTH, CORE or BILLING. The login is TOKEVO_LITE_DB_\<svc>_USER and TOKEVO_LITE_DB_\<svc>_PASSWORD, or, when the service-specific user is unset, the shared TOKEVO_LITE_DB_USER and TOKEVO_LITE_DB_PASSWORD.

- `if pw := getenv(passKey); pw != "" {`: The password is read untrimmed: leading or trailing spaces are legal.

### `serviceDatabaseURL`

serviceDatabaseURL resolves one service's database URL: TOKEVO_LITE_\<svc>_DATABASE_URL, else TOKEVO_LITE_DATABASE_URL (shared), else the TOKEVO_LITE_DB_\* components.

### `canonicalOrigin`

canonicalOrigin reduces a public URL to the browser origin it names: lowercase scheme and host, no default port, no trailing slash. Anything a browser Origin header can never carry (userinfo, a path, a query or a fragment) is refused rather than silently dropped.

### `canonicalHost`

canonicalHost spells a host the way a browser serializes it in an Origin header, or refuses it when that cannot be done reliably here: IP literals in their canonical form (IPv6 compressed, in brackets), DNS names in lowercase ASCII. Unicode names must be given in their punycode (xn--) form, and numeric shorthands a browser would rewrite (127.1, 0x7f.1) are refused.

### `parsePrefixes`

parsePrefixes reads a comma-separated list of CIDRs or single addresses.

### `absPath`

absPath resolves a configured path against the launcher's working directory.

### `dbTarget`

dbTarget is what a PostgreSQL URL connects to, without its credentials: lowercase host, explicit port (5432 by default), the database name (from the path, or a dbname option) and every other connection option.

### `targetOptions`

targetOptions are connection options that would choose another server or database than the URL's host, port and path. They are refused in the query (a URL that sets one would connect somewhere the checks never saw), except dbname given alone, without a path.

### `parseDBTarget`

parseDBTarget reads a PostgreSQL URL into its target and its login, refusing any ambiguity about where it connects: a database given both in the path and as dbname, a repeated dbname, a multi-host authority, a target-changing option, or a login given both in the authority and as a user/password option.

### `dbTarget.dsn`

dsn rebuilds a connection URL from a validated target and a login: the only form a child ever receives, so what it connects to is exactly what was checked.

### `Config.normalizeDatabases`

normalizeDatabases validates the services' database URLs and replaces them with normalized ones rebuilt from the validated target. They may differ only in their logins: freshness, the keyring claim and the user command all go through auth's connection, so core must be on that very database, or it would migrate and write another install's data with these keys. Errors name fields, never values (options can hold credentials).

- `if t.name == "" {`: PostgreSQL would otherwise default the database to the login name, which differs between the two logins.

### `dbTarget.differences`

differences names the fields and option keys in which two targets differ: never their values, which can hold credentials (sslpassword, for one).

### `Config.validate`

- `if c.PublicURL == c.AdminPublicURL {`: Both origins are canonical here, so equal strings are the same origin.
- `return nil`: The bootstrap administrator variables are judged by Bootstrap, which knows whether the install is already initialized; leftovers must not stop a restart or the user command.

### `Config.HTTPS`

HTTPS reports whether the customer origin is served over TLS.

### `Config.SecretsPath`

SecretsPath is where generated secrets persist across restarts.

### `Getenv`

Getenv is the process environment, for LoadConfig.

## env.go

### `Service`

Service names a child. Billing runs only when Config.Billing is set.

### `Service.prefix`

prefix is the configuration contract's runtime prefix for a service.

### `passthrough`

passthrough are process-level variables every child may need (TLS roots, outbound proxies to model providers, locale). Nothing service-specific.

### `authSchema`

Schemas Lite places the services in. Bootstrap (migrations, the service token, the first administrator) and the user command write to the auth schema, so the running auth service must read the same one.

### `owned`

owned are settings Lite must control: for the processes to find each other, for the launcher's health checks to mean anything, and for settings that must agree with bootstrap or with another service (schemas, secrets, the service token, the delegation key id and audience). Secrets are supplied through their TOKEVO_LITE_\* names instead. An operator value for one of these is ignored with a warning.

### `Defaults`

Defaults returns Lite's configuration for one service, before operator overrides. Every key is a runtime name from the configuration catalog (contract/configenv/catalog.json); a test holds them to it.

- `priceSource, syncMode := "legacy", "legacy"`: Versioned prices need the Discovery inbox: core refuses the other combination. An operator may set both to switch either way.
- `"TOKEVO_CORE_BILLING_URL":         billingURL,`: No billing service: nothing is authorized or debited, usage is still metered, and the apps hide wallets and deposits.
- `"TOKEVO_CORE_ORG_PROVISIONING_ENABLED": "true",`: Personal organizations are provisioned at first sign-in, as in the production profile.
- `"TOKEVO_CORE_LOGIN_METHODS":        "none",`: Lite gets its sign-in methods from auth.
- `"TOKEVO_CORE_MEDIA_STORAGE_BACKEND":      "local",`: One host, local disk: no Redis, no S3.
- `env["TOKEVO_CORE_BILLING_MODE"] = "AUTHORITY"`: AUTHORITY is a ceiling: an organization is charged only once an administrator enforces billing for it.
- `return map[string]string{`: No payment provider: there are wallets but no way to buy credit until the operator sets TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER and its keys.
- `env := map[string]string{`: TOKEVO_LITE_ADMIN_EMAIL is deliberately not passed on as TOKEVO_AUTH_SYSTEM_ADMIN_EMAIL: bootstrap-admin grants the first administrator a durable platform Owner role by user id, and an email allowlist would keep granting platform standing to that address after the owner is retired.

### `gatewayTrustedProxies`

gatewayTrustedProxies names the hops the gateway skips when it looks for the caller's address: the launcher's own front door, and the proxies the operator put in front of that. The front door drops forwarding headers from every other peer, so the gateway never sees an address a stranger claimed.

### `Environ`

Environ builds one child's environment: the process basics, Lite's defaults for that service, then the operator's own TOKEVO_\<SERVICE>_\* values. Another service's variables never leak in. It returns the environment and the operator keys it ignored because Lite owns them.

- `if _, ours := vals[k]; v == "" && !ours {`: Compose passes a setting nobody made as an empty value.

### `localUserKeys`

localUserKeys are the auth settings the auth local-user command shares with the running auth service. All are launcher-owned, so both always see the same values.

### `LocalUserEnviron`

LocalUserEnviron is the environment for the auth local-user command: the auth database settings only, taken from the auth service's own defaults.

### `describeDSN`

describeDSN names the database for logs: host, port and database name only. Credentials may sit in the userinfo or in query parameters, so nothing else is printed.

## local.go

Local mode: `tokevo-lite local` runs Tokevo Lite on one machine without Docker, from a release bundle, with the PostgreSQL that ships in it.

```text
<bundle>/app/        the services, migrations, apps and docs (TOKEVO_LITE_BIN_DIR)
<bundle>/postgres/   PostgreSQL (bin, lib, share)
<home>/data/         the launcher's data directory (secrets, media, capture)
<home>/pg/data/      the database cluster
<home>/settings.env  the operator's settings (settings.go)
<home>/local.env     the database role passwords (0600)
<home>/lite.lock     held while running; its content is the launcher's pid
<home>/children.pid  the programs it started; removed by a clean stop
```

Every listener, the web app and the console included, binds loopback unless TOKEVO_LITE_LISTEN_HOST says otherwise.

### `LocalDBPort`

LocalDBPort is the bundled PostgreSQL's default port.

### `DemoPort`

DemoPort is the bundled synthetic upstream's loopback port.

### `Local`

Local is a running local install: its lock, database and demo upstream.

### `Local.noOrphans`

- `noOrphans    bool`: children.pid lists only this launcher's own programs

### `OpenLocal`

OpenLocal prepares home and takes its lock.

- `if err := l.loadSettings(); err != nil {`: Before the lock: `tokevo up` takes a settings file newer than the lock as changed since the start.

### `AttachLocal`

AttachLocal reads the settings and passwords of an install that is running, for one command next to it. It takes no lock and starts nothing. `local.env` must exist, so a wrong directory is an error and not a new install.

### `Local.loadPasswords`

loadPasswords reads the role passwords, generating them on first use. They are hexadecimal, so they need no quoting in SQL.

### `Local.provisionBilling`

provisionBilling gives the stopped cluster billing's role and schema. The password is recorded last: while it is missing, the next start does it again.

### `billingSQL`

billingSQL is infra/docker/lite-db-billing.sh for the bundled database.

### `Local.StartDatabase`

StartDatabase creates the cluster on first use and starts PostgreSQL.

- `if _, err := os.Stat(filepath.Join(l.pgData(), "postmaster.pid")); err == nil {`: A launcher that was killed leaves its PostgreSQL behind. pg_ctl checks the pid file against the live process before it signals.
- `go func() {`: Closed after the one report, so every later receive returns at once.

### `errOrExited`

errOrExited names a clean exit too: a program that should keep running and stops with status 0 has still failed.

### `Local.Exited`

Exited reports PostgreSQL stopping on its own.

### `Local.createCluster`

createCluster builds the cluster beside its final place and renames it there last, so an interrupted first start leaves nothing half-made.

Roles, grants and schemas are those of infra/docker/lite-db-init.sh; a test keeps the two in step. They run in PostgreSQL's single-user mode, so the bundle needs no client and the superuser never gets a password: only the service roles can connect at all (pg_hba.conf).

### `Local.single`

single runs sql as the superuser in single-user mode, on a stopped cluster.

- `return l.pg(ctx, sql, "postgres", "--single", "-j", "-D", dir, "-c", "exit_on_error=true", db)`: \-j ends a statement at a semicolon and an empty line, not at a newline.

### `Local.writeHBA`

writeHBA lets only the named service roles in, only over loopback. The file is truncated in place, so it keeps the account PostgreSQL runs as for owner.

### `Local.pg`

pg runs one bundled PostgreSQL program to completion.

### `Local.StartDemo`

StartDemo runs the synthetic upstream the demo provider points at.

### `Local.Getenv`

Getenv is the launcher configuration for this install: the operator's environment over the local defaults, except the database, which is ours.

### `Local.Stop`

Stop ends the demo upstream and PostgreSQL (a fast shutdown: open transactions roll back, the cluster closes cleanly) and frees the lock.

- `for range l.pgDone {`: any exit is the stop we asked for

### `Local.Started`

Started records a program this launcher runs, one "pid path" line each, so the next start can stop it if this launcher is killed.

### `orphanStop`

orphanStop is how long an orphan may take to stop before it is killed.

### `Local.StopOrphans`

StopOrphans stops the programs a killed launcher left behind: they still hold their ports. A pid counts only while it runs the recorded program, so a reused pid is never signaled. The caller holds the lock, so no live launcher owns them. PostgreSQL is StartDatabase's.

- `for i := len(lines) - 1; i >= 0; i-- {`: Newest first, as Supervisor.Stop does.

### `CheckPorts`

CheckPorts reports a port another program holds, before anything starts.

## local_unix.go

### `pgAccount`

pgAccount is the account PostgreSQL runs as. PostgreSQL refuses to run as root, which is what a container or a sandbox usually is, so there it runs as `postgres` or `nobody`. Nil keeps the current user.

### `pgAccount.own`

own lets the account reach dir (below home) and gives it dir's contents. home itself becomes traversable but not listable; every secret in it is its own 0600 file owned by root.

### `runs`

runs reports whether pid is a live process started as path.

- `return strings.HasPrefix(string(raw), path+"\x00")`: Empty for a process that has exited and was not collected yet.
- `out, err := exec.Command("ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output() //nolint:gosec,noctx...`: macOS has no /proc.

### `pgAccount.apply`

- `cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}`: Its own process group: a Ctrl-C in the terminal reaches the launcher, which stops the services before their database.

## secrets.go

### `Secrets`

Secrets are the values a fresh install must invent and then keep: losing them signs everyone out (JWT), breaks stored provider keys and captured destinations (encryption keys), or orphans the gateway's delegation key. They live in DataDir/secrets/lite.env (mode 0600) and an operator may supply any of them through the environment instead.

### `Secrets.JWTSigningSecret`

- `JWTSigningSecret     string`: auth: Tokevo session tokens

### `Secrets.AuthEncryptionSecret`

- `AuthEncryptionSecret string`: auth: signed links, stored secrets

### `Secrets.ModelProviderSecret`

- `ModelProviderSecret  string`: core: provider credentials at rest

### `Secrets.ServiceToken`

- `ServiceToken         string`: core -> auth service token

### `Secrets.DelegationPrivateKey`

- `DelegationPrivateKey string`: gateway: Ed25519, base64 of 64 bytes

### `Secrets.PoolEncryptionKey`

- `PoolEncryptionKey    string`: core: Claude Pool / capture destinations

### `Secrets.GuardrailsCloak`

- `GuardrailsCloak      string`: core: guardrail cloak keys

### `Secrets.BillingServiceToken`

Set only when billing is on (billingSpecs).

### `Secrets.BillingOpsToken`

- `BillingOpsToken      string`: core -> billing's operator routes

### `Secrets.BillingDepositSecret`

- `BillingDepositSecret string`: billing: signs deposits handed to a payment provider

### `Secrets.VersionedPrices`

VersionedPrices reports that this install charges and routes from the versioned offering prices. It is no secret, but it is decided with them (see versionedPricesKey).

### `versionedPricesKey`

versionedPricesKey marks, in lite.env, an install that began on versioned prices. It is written only with keys generated for a database confirmed new: an older install may serve models with no price version, and core refuses to start on versioned prices then, so it stays as it is until its operator switches.

### `secretSpec`

secretSpec ties each field to its file/env name and generator.

### `billingSpecs`

billingSpecs are generated when billing is first switched on, which may be long after the install began. Nothing is encrypted with them, so they are no part of the keyring's Fingerprint and a lost one is simply replaced.

### `lockWait`

lockWait bounds how long first-boot initialization waits for another process holding the secrets lock.

### `LoadSecrets`

LoadSecrets reads the secrets file, overlays values from the environment, generates whatever is still missing and writes the file back when it changed. getenv is os.Getenv outside tests. It holds a kernel lock on lite.env.lock for the whole read-generate-publish, so two processes starting on a fresh volume cannot each invent different keys.

path is DataDir/secrets/lite.env. DataDir must already exist (a mounted volume or a pre-provisioned directory): Lite creates directories only below it, so every directory it creates hangs off a base whose own entry it does not have to make durable.

freshDatabase is consulted under the lock, on the one branch that generates keys (no lite.env, and a secret not supplied externally): it must return nil only when the database is confirmed new (RequireFreshInstall). A missing lite.env in front of an existing database is refused rather than given new keys. A nil check refuses generation.

- `if err := secretsInsideDataDir(path, dataDir); err != nil {`: Before anything is created or published: the secrets directory, the lock and lite.env must physically live inside the data directory, so a symlink cannot place the keys in a served tree or another volume.
- `if err := syncUpTo(filepath.Dir(path), filepath.Dir(dataDir)); err != nil {`: The file may be visible without being durable: a previous start can have been killed between its rename (or creating the secrets directory) and the directory sync. Re-establish durability before any key is used: the secrets directory, DataDir (which holds its entry) and DataDir's parent. Nothing above DataDir was created by Lite.

### `secretsInsideDataDir`

secretsInsideDataDir refuses a secrets directory, lock file or lite.env that resolves (through symlinks) outside the resolved data directory. Paths that do not exist yet are checked through their nearest existing ancestor.

- `for _, p := range []string{path + ".lock", path} {`: lite.env and its lock are Lite's own files: never symlinks, even dangling ones, whose targets would not resolve to be checked.

### `syncUpTo`

syncUpTo syncs dir and each ancestor up to and including root (or the filesystem root, if root is not an ancestor).

### `syncDirFn`

syncDirFn is syncDir, replaceable in tests to observe or fail syncs.

### `ReadSecrets`

ReadSecrets loads already-initialized secrets without generating any. It is for the user command, which must never create the install's keys: a secrets file that is missing or incomplete is an error.

It applies the same placement rules as LoadSecrets (inside the data directory, no symlinked lite.env or lock, a regular private file) without creating anything.

### `loadSecrets`

loadSecrets resolves every secret from the environment override or the file. Missing secrets are generated only for a fresh install, one with no secrets file yet: an existing file that lacks a secret (damaged, or partially restored) is an error and is left untouched, because a new key would make data encrypted under the old one unreadable.

- `if freshDatabase == nil {`: About to generate keys: only for a database confirmed new. This runs under the secrets lock, so the decision and the generation see the same state of lite.env.
- `*field = getenv(spec.name)`: Only an empty value is absent. Anything else, whitespace included, is the operator's value and goes to validation as is.
- `if changed || fresh {`: A fresh install always publishes the file, even with every secret supplied externally and nothing generated (only the header is written): its existence is what marks the install as initialized, so a later start that loses an external key fails instead of generating.

### `lockFile`

lockFile takes an exclusive kernel lock (flock on Linux) on a stable lock file, waiting up to lockWait for another holder, and returns the release function. The file itself is never deleted: ownership lives in the open descriptor, so a crashed holder's lock disappears with its process and no stale-lock recovery is needed.

- `return func() { _ = f.Close() }, nil`: Closing the descriptor releases the lock.

### `Secrets.Fingerprint`

Fingerprint identifies the secret set without revealing it: hex SHA-256 over every secret as name=value lines, sorted by name.

### `bearerToken68`

bearerToken68 is the RFC 6750 b64token / token68 alphabet.

### `maxSecretLength`

maxSecretLength bounds every secret; generated ones are 64 to 88 characters.

### `Secrets.validate`

validate checks every secret against what its consumer accepts, before lite.env is published or the database is claimed for this keyring: a value that passes here but fails downstream would otherwise be pinned to the database. Every secret is 32 to 512 printable ASCII characters with no whitespace (the env file, the services' env loaders and, for the service token, an HTTP Authorization header all need that).

- `if v[i] < 0x21 || v[i] > 0x7e {`: Visible ASCII only: no space, control character or non-ASCII byte. For the service token this is the HTTP token68 / header-value safe set it travels in as a bearer credential.
- `if !bearerToken68.MatchString(s.ServiceToken) {`: Core sends the service token as an HTTP Bearer credential, whose grammar is RFC 6750 token68.
- `if err != nil || len(key) != ed25519.PrivateKeySize ||`: The key is seed || public key: rebuild it from the seed and require the whole value to match, so a public half that does not belong to the seed (or 64 random bytes) is refused rather than signing tokens nobody can verify.

### `requireRegular`

requireRegular checks the opened file itself (fstat), so what is read is what was checked.

### `readEnvFile`

- `f, err := os.OpenFile(path, os.O_RDONLY|secretOpenFlags, 0) //nolint:gosec // G304: lite.env inside the val...`: Used by startup and by the user command alike: never follows a symlink, never blocks on a FIFO, and reads only a regular file.
- `if info, err := f.Stat(); err == nil && checkPrivateMode && info.Mode().Perm()&0o077 != 0 {`: The keys stay private even when the file was restored by hand.

### `mkdirDurable`

mkdirDurable creates dir and any missing ancestors, from the nearest existing ancestor down, syncing each parent after creating its child so every new directory entry survives a power loss (a no-op on Windows).

### `writeEnvFile`

writeEnvFile publishes the secrets atomically and durably: a synced temporary file, a rename, then a sync of the directory so the rename itself survives a power loss.

- `f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")`: A unique temporary name, published with an atomic rename.

## secrets_lock_unix.go

### `tryLock`

tryLock takes an exclusive, non-blocking flock on f. The kernel releases it when the descriptor closes or the process exits, so a crash can never leave a lock behind.

### `syncDir`

syncDir fsyncs a directory so entries created or renamed in it are durable.

## secrets_lock_windows.go

Windows is a development and test platform only; the image is Linux.

### `syncDir`

syncDir is a no-op: Windows cannot fsync a directory handle, and Windows is not a deployment target.

### `tryLock`

tryLock takes an exclusive, non-blocking LockFileEx lock on the first byte of f. Windows releases it when the handle closes or the process exits.

## secrets_open_unix.go

### `secretOpenFlags`

secretOpenFlags are added to every open of lite.env and its lock file: O_NOFOLLOW refuses a symlink in the final component, and O_NONBLOCK keeps a FIFO or device from blocking the open before the regular-file check.

### `checkPrivateMode`

checkPrivateMode: on Unix an existing lite.env must not be readable or writable by group or others.

## secrets_open_windows.go

### `secretOpenFlags`

secretOpenFlags: Windows has no FIFOs in the file system and no O_NOFOLLOW. secretsInsideDataDir's Lstat check refuses a symlinked lite.env or lock, and requireRegular checks the opened file.

### `checkPrivateMode`

checkPrivateMode: Windows permission bits do not express owner-only access (that is an ACL), so they are not checked.

## settings.go

### `settingsTemplate`

settingsTemplate lists the settings an install usually changes, all commented out. scripts/setup.sh appends the same file to Docker's .env.

### `Local.loadSettings`

loadSettings reads \<home>/settings.env into this process's environment, creating the commented template on first use. A variable that is already set in the environment wins.

### `parseSettings`

parseSettings reads NAME=value lines as Docker Compose reads .env: # begins a comment line, and a value may stand in one pair of quotes. Errors name the line and never its value, which may be a secret.

### `SMTP`

SMTP is the relay every service sends email through; nil sends none.

### `parseSMTP`

parseSMTP reads TOKEVO_LITE_SMTP_URL (smtp://user:password@host:587) and TOKEVO_LITE_SMTP_FROM.

### `Config.smtpSettings`

smtpSettings are the relay's settings under one service's own names.

## static_open_unix.go

### `openFlags`

openFlags opens static files without blocking on FIFOs or devices; the caller then requires a regular file.

## static_open_windows.go

### `openFlags`

openFlags: Windows has no FIFOs in the file system; a plain read-only open.

## supervisor.go

### `child`

child is one supervised service process.

### `Supervisor`

Supervisor starts the services in order and stops them together: if any one exits, the others are stopped and Run returns, so the container's restart policy restarts Lite as a whole rather than limping on.

### `Supervisor.OnStart`

OnStart, when set before Start, is told of each service process.

### `Supervisor.Bootstrap`

Bootstrap prepares the database before any service starts: the auth schema (which every later step writes into), core's service token, and the first administrator. Each step is idempotent, so it runs on every boot. The whole of it, every subprocess included, must finish within TOKEVO_LITE_START_TIMEOUT.

- `var status string`: Migration and the keyring claim are one auth local-user process under one database advisory lock: a database already claimed by another keyring answers `mismatch` before anything is migrated, and an unclaimed one is migrated and claimed for this keyring (a SHA-256 fingerprint, never the secrets) with no window between the two. Only a failed run (non-zero exit: the database not up yet, a lost connection) is retried; an answer is final.
- `out, err := s.localUserOutput(ctx, nil, "bootstrap-status")`: A leftover password is harmless only once auth's durable record says the first administrator exists; until then it is a broken first-start configuration, on every retry.
- `extra := map[string]string{}`: The first administrator is created once. auth local-user records completion in the auth database with the account, and every later boot is a no-op, even if all local accounts were deleted since, so credentials left in the environment never recreate a retired owner. Later owners are an explicit `tokevo-lite user` operation.

  The password may be absent after the first start: bootstrap-admin then succeeds when its completion record exists and fails asking for a password when it does not, so a fresh install with an empty password is refused rather than started without an owner.

### `commandError`

commandError is a failed auth local-user run, keeping its output apart.

### `Supervisor.localUser`

localUser runs the auth local-user command with the auth database settings. ctx bounds it: on expiry the process is killed.

### `Supervisor.localUserOutput`

localUserOutput runs auth local-user and returns its standard output.

### `runAuthLocalUser`

runAuthLocalUser runs auth local-user with env and returns its standard output. A non-nil logger receives its output lines on success.

- `cmd.WaitDelay = 5 * time.Second`: Return even if a stray descendant keeps the output pipe open.
- `var stdout, stderr bytes.Buffer`: Standard output is the command's answer; errors go to stderr. Both are reported on failure.

### `VerifyKeyring`

VerifyKeyring checks, without claiming anything, that the database belongs to sec: `auth local-user check-keyring --fingerprint F` prints `match`, `mismatch`, `none` (no claim yet) or `absent` (no claim table yet). Only `match` passes.

- `return errors.New("the database has not been claimed by a Tokevo Lite install yet; start Tokevo Lite once, ...`: none: migrated but unclaimed; absent: no claim table yet.

### `RunUserCommand`

RunUserCommand forwards a `tokevo-lite user` command to auth local-user, only after VerifyKeyring confirms the database belongs to these secrets. password, when set, is passed as TOKEVO_LOCAL_USER_PASSWORD.

### `dbRetryInterval`

dbRetryInterval is the pause between attempts while the database is not reachable yet.

### `RequireFreshInstall`

RequireFreshInstall is the check LoadSecrets runs, under its lock, before it would generate secrets (no lite.env and at least one secret not supplied externally). It asks auth, with the database settings only, whether this database already belongs to an install: `auth local-user install-status` prints `fresh` or `initialized`. Generating new keys for an initialized database would make everything encrypted with the lost keys unreadable, so that is refused. The database may still be starting: attempts repeat until TOKEVO_LITE_START_TIMEOUT.

### `Supervisor.Start`

Start launches auth, billing when it is on, and core, waits for them, then the gateway. Core and billing verify delegation tokens against the gateway's JWKS, which they fetch lazily, so the gateway may come up after them.

- `if err := s.spawn(Billing); err != nil {`: Before core, whose first act is to report every organization to it.

### `Supervisor.spawn`

- `w := s.lineWriter(svc)`: exec copies the child's output into the writer until EOF, and Wait returns only after that copy finishes, so the pipe is always drained and the last lines are not lost.

### `maxLine`

maxLine is the longest log record forwarded. A longer one is discarded through its newline and replaced by one structured notice, so a record never reaches the output in pieces.

### `LineWriter`

LineWriter forwards one child's output a whole line at a time, so records from different services never interleave. Services log JSON; it is passed on unchanged for log collectors. Write never fails or blocks on the child's account, so the child never stalls on a full pipe.

### `LineWriter.dropped`

- `dropped int`: \>0 while discarding an oversized record

### `NewLineWriter`

NewLineWriter forwards service's output to out, serializing whole lines with outMu, which every writer sharing out must share.

### `LineWriter.Flush`

Flush forwards an unterminated last line, or the notice for a record that was being discarded.

### `LineWriter.notice`

notice reports a discarded record as one JSON line and ends discarding.

### `healthInterval`

healthInterval is how often a starting service is asked. Loopback probes are cheap, and the wait is most of a restart's time.

### `Supervisor.exited`

exited reports a child that has already stopped.

- `c.done <- err`: keep it observable for Wait

### `Supervisor.Wait`

Wait blocks until a child exits or ctx ends, and reports which.

### `Supervisor.Stop`

Stop signals every child with SIGTERM, newest first, and kills whatever is still running at deadline.

### `ErrStopped`

ErrStopped is returned by Run when the launcher was asked to stop.

## web.go

### `Site`

Site is one public origin: the customer app or the platform console. Each serves its own static build and forwards the API to the gateway, so both apps are same-origin with the API and need no CORS.

### `Site.DocsRoot`

- `DocsRoot string`: static docs export, served under /docs (customer app only)

### `Site.SPAAuth`

- `SPAAuth  []string`: /auth/\* paths that are app routes, not API calls

### `apiPrefixes`

apiPrefixes reach the gateway. Everything else is the app.

### `WebSite`

WebSite is the customer app: the same routes the web image's nginx serves.

### `AdminSite`

AdminSite is the platform console, with the console image's stricter policy.

### `NewGatewayProxy`

NewGatewayProxy forwards to the gateway, streaming responses as they arrive (server-sent events must not be buffered).

The gateway trusts forwarding headers from loopback, which is this proxy, so this proxy decides what they say. Every client-supplied X-Forwarded-\*, Forwarded and X-Real-IP header is dropped, and X-Forwarded-For, -Host and -Proto are rebuilt from the connection itself, unless the direct peer is one of trusted (a TLS terminator the operator named in TOKEVO_LITE_TRUSTED_PROXIES): then those three are kept from its request and the peer is appended to the -For chain.

- `for k := range pr.Out.Header {`: ReverseProxy removes only Forwarded and X-Forwarded-For, -Host and -Proto; drop every other forwarding header a client could have sent (X-Forwarded-Port, -Prefix, ...).
- `pr.Out.Host = pr.In.Host`: Keep the public Host so generated links name the public origin.

### `peerTrusted`

peerTrusted reports whether the direct peer address is in trusted.

### `Site.Handler`

Handler serves the site. api is the gateway proxy. The static and docs directories are opened once as os.Root, so every file is opened through a root that refuses paths, ".." and symlinks leading outside it, and the opened file itself is what gets served: nothing is checked by name and then reopened.

The roots stay open for the process lifetime; the returned handler is also an io.Closer that releases them. A directory that cannot be opened is an error naming it, so startup fails rather than serving 404s.

- `if f, _, ok := openFile(app, "/index.html"); ok {`: The app's entry point must be there: without it every route would be a 404 behind a healthy-looking listener.

### `siteHandler.Close`

Close releases the opened directories.

### `siteHandler.ServeHTTP`

- `doc := r.Clone(r.Context())`: The machine-readable API description, at the address tools try first. Core serves it, merged with auth's, as /swagger/doc.json.
- `if r.Method != http.MethodGet && r.Method != http.MethodHead {`: Everything below is static content (SPA auth routes, docs, assets and the app index): reads only. http.ServeContent itself would answer any method.

### `siteHandler`

siteHandler is a Site with its directories opened.

### `siteHandler.app`

- `app, docs *os.Root`: docs is nil for a site without docs

### `openFile`

openFile opens a URL path inside root. Anything that escapes the root (lexically or through a symlink) or is not a regular file is refused. The caller closes the file.

- `f, err := root.OpenFile(filepath.FromSlash(name), openFlags, 0)`: openFlags includes O_NONBLOCK on Unix, so opening a FIFO or device cannot block before the regular-file check below rejects it.

### `serveOpened`

serveOpened serves an already opened file. http.ServeContent, unlike http.ServeFile, neither reopens by name nor redirects index.html.

### `siteHandler.serveStatic`

- `h.serveIndex(w, r)`: Directories and unknown paths are app routes: no `$uri/` step, so a directory never shadows the route of the same name.

### `siteHandler.serveDocs`

serveDocs mirrors the docs static export rules: extensionless pages are .html files, and a missing page is a 404, never the app.

### `privateStorageKeys`

privateStorageKeys are core's storage settings. The operator may point them anywhere (they are not launcher-owned), so the effective values are what CheckStaticRoots compares, not Lite's defaults.

### `CheckStaticRoots`

CheckStaticRoots refuses a served directory that is, contains or lies inside private storage: the data directory (secrets) and core's effective capture, media and usage-journal paths, after operator overrides in parent (the process environment). Paths are compared with symlinks resolved (for a path that does not exist yet, its nearest existing ancestor), and a relative core path is taken relative to core's working directory, BinDir. os.Root confines requests to a root; this keeps private data out of every root.

### `resolveExisting`

resolveExisting resolves symlinks in path; for a path that does not exist yet, it resolves the nearest existing ancestor and appends the rest.

### `within`

within reports whether path is dir or lies below it.

### `ShutdownServers`

ShutdownServers drains every server at once under ctx and returns when all have finished (or ctx expired). Concurrent, so one listener's long drain (an inference stream) never leaves another accepting new connections.

### `NewServer`

NewServer wraps a handler with the timeouts a public listener needs. There is no write timeout: inference streams for minutes.
