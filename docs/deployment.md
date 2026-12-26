# Deploying Tokevo

This guide covers running Tokevo yourself. The backend's own reference (ports, environment
variables, Compose fragments) is [tokevo-services/docs/deployment.md](../tokevo-services/docs/deployment.md);
the configuration contract is
[tokevo-services/docs/reference/configuration-contract.md](../tokevo-services/docs/reference/configuration-contract.md).

[Tokevo Lite](#tokevo-lite) is the way to run Tokevo: one program plus PostgreSQL, with
[billing](#billing) as a switch. The [multi-container stack](#multi-container-stack) runs each service on its
own, for installs that outgrow one machine.

## Tokevo Lite

Tokevo Lite is one application container plus PostgreSQL, for self-hosting, evaluation and
usage tracking. It runs gateway, core, auth and, when switched on, billing as child processes of the
`tokevo-lite` launcher, serves the customer app (with the docs) and the platform console, and needs
no Keycloak, mail server, Redis, S3 or monitoring stack.

```bash
make setup ADMIN_EMAIL=you@example.com   # writes .env (mode 0600) with generated passwords
make up                                  # docker compose up -d --build
make onboard                             # provider, prices, API key and one proven request
```

`make start` runs all three, by default with a demo provider that returns fixed text; do not use that
default for a real deployment. A step that fails names the reason and the next step, and with `--json`
prints them as `error` and `hint`. `make doctor` diagnoses the result. `make setup` never overwrites an
existing `.env`. To manage the values yourself, set the variables listed at the top of
[`compose.yml`](../compose.yml) instead.

`make onboard` signs in with the administrator email and password from `.env`. After you remove the
password (below), export `TOKEVO_LITE_ADMIN_PASSWORD` for the command, or pass an administrator's token
in `TOKEVO_ADMIN_TOKEN`. Both commands take flags in `ARGS`; `python3 scripts/onboard/onboard.py --help`
lists them.

Compose records the administrator password in the container's configuration, where `unset` in your
shell, `docker compose restart` or a reboot does not remove it; the one-time bootstrap stops it from
recreating the account but not from staying readable there. Once the first start has succeeded (the
log shows `ready`, and you can sign in), drop the password from the Compose inputs and recreate the
Lite service without it. Volumes are kept, so nothing else changes:

```bash
# first delete the TOKEVO_LITE_ADMIN_PASSWORD line from .env, and unset it in your shell
docker compose up -d --force-recreate tokevo-lite
```

Do not use `docker compose down -v`, which deletes the volumes.

On a newly initialized database volume, neither service runs as a database superuser, and neither
can read or change the other's tables. The PostgreSQL image's bootstrap superuser
(`LITE_POSTGRES_SUPERUSER`, default `postgres`, password `LITE_POSTGRES_SUPERUSER_PASSWORD`) is used
only on the volume's first start, by `infra/docker/lite-db-init.sh`, which creates one
login role per service, each `NOSUPERUSER NOCREATEROLE NOCREATEDB NOREPLICATION NOBYPASSRLS`:

| Role | Variables (Compose) | Owns | Extra privileges |
|---|---|---|---|
| auth | `LITE_POSTGRES_AUTH_USER` (default `lite_auth`), `LITE_POSTGRES_AUTH_PASSWORD` | schema `tokevo_auth` | `CONNECT`, `TEMPORARY` and `CREATE` on the database |
| core | `LITE_POSTGRES_CORE_USER` (default `lite_core`), `LITE_POSTGRES_CORE_PASSWORD` | schema `llm_api` | the same, plus `SET` on the custom parameters `tokevo.usage_maintenance` and `tokevo.usage_rollup_write` |

The database (`LITE_POSTGRES_DB`, default `tokevo`) and its `public` schema stay with the
superuser. Compose pins the image's own database (`POSTGRES_DB`) to `postgres`, so a custom
superuser name creates no database of that name, and the init script refuses a `LITE_POSTGRES_DB`
of `postgres` or a template. That refusal leaves a volume without the Lite roles: the healthcheck
never passes and Lite does not start, so remove that volume and start again with another name. The
superuser keeps both databases; `PUBLIC` loses `CREATE` on `public` and `CONNECT` on the `postgres` maintenance database,
and neither role has any right on the other's schema. Nothing crosses the schema boundary: core
reaches auth's data only through auth's HTTP API. The extra privileges are the minimum the
migrations need. `CREATE` on the database
is needed because both services run `CREATE SCHEMA IF NOT EXISTS`, which PostgreSQL authorizes
before it looks for the schema; it lets a role create new schemas, never touch another role's.
The local initializer also grants `SET` on the two custom usage parameters. Managed PostgreSQL
can provision Lite's two schema-owning roles without those grants. The usage functions restore the
caller's settings after each call, and the billing activation check still requires PostgreSQL to
permit the maintenance declaration on the merge function. Lite never receives the superuser
password.

The script runs only on an empty volume. A volume created by an earlier Compose file keeps the roles
it was created with until you move the data to a newly initialized volume.

All three database passwords have no default: every `docker compose` command for this file needs
them, so keep them in a secret manager or a mode-0600 `.env` file rather than typing them on the
command line. Compose hands each service's login to the launcher as separate components
(`TOKEVO_LITE_DB_HOST`, `_PORT`, `_NAME`, `_SSLMODE`, and `TOKEVO_LITE_DB_AUTH_USER` /
`_AUTH_PASSWORD`, `TOKEVO_LITE_DB_CORE_USER` / `_CORE_PASSWORD`), so a password may contain any
character. The launcher gives auth and `auth local-user` the auth login and core the core login.
Outside Compose, a single shared `TOKEVO_LITE_DB_USER` / `TOKEVO_LITE_DB_PASSWORD` (or
`TOKEVO_LITE_DATABASE_URL`) still works for both, without that separation, and
`TOKEVO_LITE_AUTH_DATABASE_URL` / `TOKEVO_LITE_CORE_DATABASE_URL` set either service's URL directly.
However they are given, the two logins may differ only in user and password: the host, port,
database name and connection options (such as `sslmode`) must be the same, or Lite refuses to start.
The install checks (fresh database, keyring claim, account commands) run over auth's connection, so
core must use that same database.

The database healthcheck logs in over TCP as both roles and runs `SELECT 1`, so Lite starts only
once both can authenticate. Compose initializes the database with
`POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 --auth-local=scram-sha-256`. Without it, initdb
trusts every local-socket and loopback connection, so connections made inside the database
container (this healthcheck, a `docker exec psql`) would not need a password. Like the roles, this
applies only to a newly initialized volume; an existing volume keeps its `pg_hba.conf`.

The customer app and API are on `http://localhost:8080` and the console on `http://localhost:8081`.
Compose publishes both on loopback only; set `TOKEVO_LITE_WEB_BIND` / `TOKEVO_LITE_ADMIN_BIND`
to widen that behind a firewall or proxy.

### Without Docker

`tokevo up` runs the same Lite on Linux or macOS, on one machine and for one operator: evaluation,
development and coding agents. Use the Compose file for a shared server. It downloads
`tokevo-lite-<os>-<arch>.tar.gz` from the release source, checks it against the release manifest's
SHA-256 and starts it in the background:

| What | Where |
|---|---|
| Home | `~/.tokevo/lite`; `/var/lib/tokevo` for root; `TOKEVO_LITE_HOME` moves it |
| Services and apps | `bundles/<version>/app`, run by the same launcher as the container |
| PostgreSQL | `bundles/<version>/postgres`, data in `pg/data`, port 18432 on loopback, with the same two unprivileged roles as Compose; as root it runs as the `postgres` or `nobody` user |
| [Settings](#settings) | `settings.env` (0600) |
| Administrator sign-in | `state.json` (0600) |
| Database passwords, install keyring | `local.env` (0600), `data/` |
| First API key | `credentials.env` (0600), and the CLI's own configuration when it had none |
| Log | `lite.log` |

Every listener is bound to loopback. `tokevo down` stops the services, then the database. `tokevo up
--upgrade` moves to the latest release, whose migrations run at start; back up the home directory while
Lite is stopped before you do. Nothing starts it after a reboot: run `tokevo up` again.

`tokevo doctor` checks the files, server, ports, key, administrator, prices and providers, and says what to do
about each problem. `--fix` makes only the repairs that lose nothing: start or restart, a new key for a missing or
refused one, a first model when there is none, and private secret files. A taken port, a missing price or a
provider that refuses its key is left to you.

#### Setup file

One YAML file can hold the providers, models, prices and monthly limits of an install, and the policy of `tokevo/auto`. Apply it at the first start with
`tokevo up --file tokevo.yaml`, or to any install, Docker and remote ones included, with
`tokevo admin apply tokevo.yaml`:

```yaml
providers:
  - preset: openai            # its key is read from OPENAI_API_KEY
    auto: true                # current models at list prices, fallback and Insights
  - name: Local models
    base_url: http://localhost:11434/v1
    key_env: LOCAL_KEY        # optional: the variable that holds the key
    models:                   # USD per 1M tokens; cached_input is optional
      qwen3: {input: 0, output: 0}
limits:                       # USD per calendar month (UTC); requests stop there
  each_person: 50
  organization: 1000
routing:                      # what tokevo/auto may choose, cheapest first
  tiers:
    fast: [openai/gpt-5.4-mini]
    frontier: {models: [openai/gpt-5.4], description: Hard reasoning and design}
  escalate_on_tool_failures: {failures: 3, max_turns: 5, max_spend_share: 0.25}
  rules:                      # the first live rule that matches decides
    - name: nightly
      when: {tag: ['job:nightly']}
      use: {tier: fast}
      mode: shadow            # shadow, canary (with percent) or on
```

- Applying it again changes only what differs. What the file does not mention stays, and nothing is removed.
- Every provider is asked for its models before the first one is saved. `--dry-run` stops there and prints the changes.
- A model written without a price keeps its current one, or takes the provider's own. With `auto: true` or
  `suggested: true` it can also take the public list price. A model with no price is refused.
- `auto: true` tests every current model of the provider and adds those that answer. Then it creates `tokevo/best` and
  `tokevo/fast`, chooses the model that writes Insights and turns Insights on ([what it does](../tokevo-services/docs/reference/models.md#automatic-setup)).
  `suggested: true` adds only up to four models. `summaries: true` at the top level also lets the writer summarize
  what people type.
- `routing` sets the platform policy. It can also hold `enabled`, `classifier` and `fallback_tier`. `escalate_on_tool_failures`
  also takes `true` (the suggested limits) or `false`. Tiers and rules each
  replace the saved list when they are present; the other settings of a saved policy stay. A tier that is already
  saved, or is called `fast`, `balanced` or `frontier`, needs no description. Teams are written by name. The classifier must already be in
  the catalog. The [routing reference](../tokevo-services/docs/reference/models.md#rules) lists the conditions.
- Keys never go in the file. The limits apply to the oldest shared organization of the administrator.

#### Ready-made images

A container that has already started Tokevo Lite once starts it again in about a third of a second, with the demo
provider, a model and a key in place. For agent sandboxes, dev containers and CI images, do the first start while the
image is built:

```dockerfile
RUN curl -fsSL https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.sh | TOKEVO_SKIP_AUTH=1 bash \
 && export PATH="$HOME/.local/bin:$PATH" && tokevo up --json && tokevo down
```

`tokevo up --json` then starts it in each container. Every copy has the same administrator password, API key and
encryption keys, so keep such an image private and add real provider keys only at run time.

To run a build of your own, build the web apps and the bundle as `.github/workflows/lite-bundle.yml`
does, then `tokevo up --bundle dist/tokevo-lite-linux-x64.tar.gz`. An archive replaces a running Lite. With an
unpacked directory a running Lite is left as it is and the command says that a restart is needed
(`restart_needed` with `--json`): run `tokevo down` first.

### Settings

An install works without changing any setting. The ones people do change are listed, commented out, in one
file, the same for both ways to run Lite:

| | File | Apply a change with |
|---|---|---|
| `tokevo up` | `~/.tokevo/lite/settings.env`, written on the first start | `tokevo up` |
| Docker | `.env`, written by `make setup` | `docker compose up -d` |

| Setting | What it does |
|---|---|
| `TOKEVO_LITE_PUBLIC_URL`, `TOKEVO_LITE_ADMIN_PUBLIC_URL` | The addresses people open for the app and the console |
| `TOKEVO_LITE_TRUSTED_PROXIES` | The TLS proxy in front of Lite, as addresses or CIDRs |
| `TOKEVO_LITE_SMTP_URL`, `TOKEVO_LITE_SMTP_FROM` | Email for invitations and budget alerts: `smtp://user:password@host:587`, STARTTLS only |
| `TOKEVO_AUTH_GOOGLE_CLIENT_ID`, `_CLIENT_SECRET`, `_WORKSPACE_DOMAIN` | [Google sign-in](#direct-google-workspace-sign-in) |
| `TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER`, `_DEPLOYMENT_BAND`, `_STRIPE_*` | [Payments](#billing) |
| `TOKEVO_CORE_LOG_LEVEL` | `debug`, `info`, `warn` or `error` |

The file has comments for each. `settings.env` also takes any other `TOKEVO_*` setting of a service, and a
variable in the environment of `tokevo up` wins over it. With Docker, pass other settings in a Compose override. An
`.env` from an earlier version has no comments; the names above work there too.

Limits, routing, retention and the rest of daily administration are in the platform console, not
in a file. Batch sizes, intervals and timeouts inside the services are not settings: a name an earlier
version read and this one does not is ignored, and the log lists it as not used.

### Billing

Billing adds prepaid credit: a wallet for each organization, a ledger, and purchases through Stripe or
Airwallex. It is off by default and can be switched on for an install that is already in use:

```bash
tokevo up --billing     # without Docker; stays on until --billing=off
make billing            # with Docker; settings are added to .env
```

Tokevo restarts with one more process and gives each organization a wallet. **Nobody is charged and no
request is refused yet.** Two steps remain, in this order:

1. **Let people buy credit.** Set a payment provider in the [settings file](#settings):
   `TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER`, the provider's
   credential and webhook secret, and `TOKEVO_BILLING_DEPLOYMENT_BAND` (`test` or `live`). Webhooks arrive at
   `<public URL>/v1/billing/webhooks/stripe` or `/airwallex`. Airwallex and the
   other settings are in [the billing reference](../ee/docs/billing.md).
2. **Enforce it for an organization**, from the wallet's page in the console. From then on a request without
   credit is refused with `402`. Without a payment provider that organization has no way to pay, so do the first
   step first. The [activation runbook](../ee/docs/billing-activation-runbook.md) has the careful
   procedure for an install with real customers.

An install first created before prices were versioned (its core runs with `TOKEVO_CORE_PRICE_SOURCE=legacy`)
needs a price on every published model first: with billing on, core unpublishes models without one, and refuses to
start if none is left.

Billing connects to PostgreSQL as its own role, `lite_billing`, which owns only the `tokevo_billing`
schema. `tokevo up` and `make billing` create it. With a PostgreSQL of your own, create the role as
[`lite-db-billing.sh`](../infra/docker/lite-db-billing.sh) does, set `TOKEVO_LITE_BILLING=true` and give the login in
`TOKEVO_LITE_DB_BILLING_USER` / `_BILLING_PASSWORD` or `TOKEVO_LITE_BILLING_DATABASE_URL`. A shared login is used when
those are unset. The database must allow the `btree_gist` extension.

Switching billing off keeps the wallets and the ledger. Back up `lite.env` as before; it now also holds billing's
service tokens.

### What differs from the multi-container stack

| Area | Lite behaviour |
|---|---|
| Billing | [Off until you switch it on](#billing). While it is off, core runs with `TOKEVO_BILLING_MODE=DISABLED`, the gateway does not mount `/v1/billing/*`, and `GET /v1/auth-config` reports `billing_enabled: false` so both apps hide wallets, deposits and credit messaging. Usage is still metered and costed on `token_usage`. |
| Sign-in | Auth checks passwords locally (`TOKEVO_AUTH_PASSWORD_DIRECTORY=local`) with Argon2id and a 10-failure / 15-minute lockout, and asks for an authenticator code where a person or the platform setting turned it on. Direct Google Workspace sign-in is optional. Both methods issue Tokevo sessions. Lite does not offer password self-sign-up, emailed codes or password reset email. |
| Accounts | The first administrator is created once, from `TOKEVO_LITE_ADMIN_EMAIL` / `TOKEVO_LITE_ADMIN_PASSWORD`, and granted platform Owner (`auth local-user bootstrap-admin`, which records its completion in the auth database). Later boots never recreate it, even if accounts are deleted, so credentials left in the environment cannot bring back a retired owner. Password resets use `tokevo-lite user set-password --email a@b.c`; new accounts add `--create`, or open the invitation that a platform administrator sent and choose a password there ([ADR-0026](adr/0026-an-administrators-invitation-creates-the-account.md)). A lost authenticator is removed with `tokevo-lite user reset-second-factor --email a@b.c`, which also takes `--home DIR` after `user` for an install that `tokevo up` runs ([ADR-0030](adr/0030-authenticator-codes.md)). A new local account gets the platform Member role, the baseline every account has, in the same step. An additional platform Owner, for example a replacement for the first administrator, also needs `--platform-owner`, which additionally grants the platform Owner role to that one account. See the commands below. The command needs a container that has started once (it never generates the install's secrets) and does not read the bootstrap variables. Setting a password records an approved invite for the address (the operator's approval), clears any lockout and ends the account's sessions. Approved people get a personal organization at first sign-in; anyone signed in can create a shared organization from the web app, and the administrator turns on its features (data capture, guardrails, insights) in the console. |
| Data capture | Bodies are stored on the container's `/data` volume (`TOKEVO_CORE_CAPTURE_LOCAL_STORAGE_PATH`) instead of S3; exports and raw records download through the API with the caller's session. One core instance only. |
| Insights summaries | Off until `TOKEVO_CORE_INSIGHTS_SUMMARY_*` names a model endpoint; other insights work without it. |

Run the account commands on the Docker host, from the repository checkout. `docker compose ... exec
-T tokevo-lite` runs them inside the Lite service of that Compose project and passes the password
on standard input. Use the same project selection as at startup (the same `-p` / `--project-name` or
`COMPOSE_PROJECT_NAME`), so the command reaches the intended installation. To reset an existing account's password (it fails if no
account uses the address, so a typo cannot create one):

```bash
IFS= read -rs -p 'New password: ' TOKEVO_LOCAL_USER_PASSWORD; echo
printf '%s\n' "$TOKEVO_LOCAL_USER_PASSWORD" | \
  docker compose exec -T tokevo-lite tokevo-lite user set-password --email person@example.com
unset TOKEVO_LOCAL_USER_PASSWORD
```

To add a new person, add `--create`. Use it only when you intend to create the account:

```bash
IFS= read -rs -p 'New password: ' TOKEVO_LOCAL_USER_PASSWORD; echo
printf '%s\n' "$TOKEVO_LOCAL_USER_PASSWORD" | \
  docker compose exec -T tokevo-lite tokevo-lite user set-password --email person@example.com --create
unset TOKEVO_LOCAL_USER_PASSWORD
```

To remove the authenticator of a person who lost it and the recovery codes (their password stays):

```bash
docker compose exec -T tokevo-lite tokevo-lite user reset-second-factor --email person@example.com
```

To add another platform Owner, for example a replacement for the first administrator:

```bash
IFS= read -rs -p 'New owner password: ' TOKEVO_LOCAL_USER_PASSWORD; echo
printf '%s\n' "$TOKEVO_LOCAL_USER_PASSWORD" | \
  docker compose exec -T tokevo-lite tokevo-lite user set-password --email owner@example.com --create --platform-owner
unset TOKEVO_LOCAL_USER_PASSWORD
```

Sign in to the console as the new owner and confirm the platform Owner role there before retiring
the original administrator.

#### Direct Google Workspace sign-in

1. In Google Cloud, open **Google Auth Platform**. Set **Audience** to **Internal**
   in a project owned by your Google Workspace organization.
2. Under **Clients**, create a **Web application** OAuth client. Add both Lite
   public origins with `/auth/callback` appended as **Authorized redirect URIs**
   (for example `https://tokevo.example.com/auth/callback` and
   `https://admin.example.com/auth/callback`).
3. Set `TOKEVO_AUTH_GOOGLE_CLIENT_ID`, `TOKEVO_AUTH_GOOGLE_CLIENT_SECRET`
   and `TOKEVO_AUTH_GOOGLE_WORKSPACE_DOMAIN=example.com` in the
   [settings file](#settings) and apply it. Omit all three settings for password-only sign-in.
4. Choose **Continue with Google** on either app. An existing Tokevo account
   requires its current Tokevo password on first use to link the Google
   identity to the same user ID. This preserves the account's password,
   platform role and organization memberships. A new verified Workspace
   account starts as a regular member and needs an organization invitation
   to join an existing shared organization. The admin console still requires
   an eligible platform role.

Use the existing internal email domain settings (`TOKEVO_AUTH_INTERNAL_EMAIL`
and `TOKEVO_CORE_INTERNAL_EMAIL`) for automatic personal organization setup
for employees.

An internal domain or an approved invitation counts only for an address auth has verified: one your
identity provider sends with `email_verified: true`, or one the person confirmed with a sign-in code
or password setup. The same rule covers that person's API keys. If people with an internal address get
`403`, mark their address as verified in the identity provider and let them sign in once more. When
you upgrade the services one at a time, upgrade auth and the gateway before core, since core reads the
verification from the gateway's token.

#### Self-hosted CLI downloads

Deployments can publish customized CLI installers at `/install.sh` and `/install.ps1`
alongside binaries and a checksum manifest under `/cli/`.

Generate the checksum manifest with `scripts/release/make-manifest.py` (optionally
passing `--band dev|stag` for non-default bands). Render both installers at build time
with `TOKEVO_INSTALLER_RELEASES_URL` (for example `https://tokevo.example.com/cli`),
and optionally `TOKEVO_INSTALLER_BAND` and `TOKEVO_INSTALLER_API_URL`. For Lite,
[the CLI asset Dockerfile](../infra/docker/lite-cli-assets.Dockerfile) layers
the staged installers and `/cli/` release assets onto the deployed image.

#### Launcher configuration

The [settings file](#settings) covers most installs. This is everything the launcher reads.

Configuration is `TOKEVO_LITE_*` for the launcher, plus any service runtime name
(`TOKEVO_CORE_*`, `TOKEVO_AUTH_*`, `TOKEVO_GATEWAY_*`) passed through to that service alone.
The launcher variables are:

- The database, either as one URL in `TOKEVO_LITE_DATABASE_URL` (its parts must be URL-encoded)
  or, when that is unset, as components the launcher escapes itself: `TOKEVO_LITE_DB_HOST`,
  `TOKEVO_LITE_DB_PORT` (default `5432`), `TOKEVO_LITE_DB_NAME`, `TOKEVO_LITE_DB_USER`,
  `TOKEVO_LITE_DB_PASSWORD` and `TOKEVO_LITE_DB_SSLMODE` (default `disable`). Compose uses the
  components. Only the host, port and database name are logged.
- `TOKEVO_LITE_PUBLIC_URL` and `TOKEVO_LITE_ADMIN_PUBLIC_URL`: browser origins (scheme, host and
  optional port; no path, query, fragment or credentials). They are canonicalized as a browser
  would (lowercase, default port dropped, IPv6 literals compressed) and must name different
  origins. Hosts must be ASCII: give an internationalized name in its punycode (`xn--`) form.
  IPv6 zones and IPv4 shorthands such as `127.1` are refused. Unset, they default to
  `http://localhost:<TOKEVO_LITE_WEB_PORT>` and `http://localhost:<TOKEVO_LITE_ADMIN_PORT>`; the
  Compose file instead defaults them to the published host ports.
- `TOKEVO_LITE_TRUSTED_PROXIES`: comma-separated CIDRs or addresses of a proxy in front of Lite. Empty by
  default, and then Lite drops every client-supplied `X-Forwarded-*` and `Forwarded` header and
  rebuilds them from the connection before forwarding to the gateway. From a listed peer it keeps
  `X-Forwarded-Proto`, `-Host` and `-For` and appends the peer to the `-For` chain, and
  the gateway skips the listed addresses in that chain to find the caller. Set it to your TLS
  proxy's address: the gateway then sees `https`, and per-address limits and audit records use
  each person's own address instead of the proxy's.
- `TOKEVO_LITE_WEB_PORT` (default `8080`), `TOKEVO_LITE_ADMIN_PORT` (default `8081`),
  `TOKEVO_LITE_DATA_DIR` (default `/data`) and `TOKEVO_LITE_START_TIMEOUT` (default `180s`;
  bounds the whole bootstrap, migrations included, and each service's start). The data directory
  must already exist: a mounted volume (Compose mounts `lite-data` at `/data`, and the image
  declares `/data` as a volume) or a directory you provision. Lite refuses to start without it and
  creates directories only below it.
- `TOKEVO_LITE_ADMIN_EMAIL`, `TOKEVO_LITE_ADMIN_PASSWORD` and `TOKEVO_LITE_ADMIN_NAME`: the
  first administrator (see Accounts above).

The launcher owns the internal ports, peer URLs, database DSNs and schemas, the billing and sign-in
mode, and every setting that must agree between services or with bootstrap: the service secrets
(`TOKEVO_AUTH_JWT_SIGNING_SECRET`, `TOKEVO_AUTH_ENCRYPTION_SECRET`,
`TOKEVO_CORE_MODEL_PROVIDER_SECRET`, `TOKEVO_CORE_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY`,
`TOKEVO_CORE_GUARDRAILS_CLOAK_SECRET`), core's service token, the delegation key id and audience,
and the gateway's trusted proxies. Operator values for these are ignored with a warning; supply the
secrets through their `TOKEVO_LITE_*` names instead.

A new install runs on versioned prices: core's `TOKEVO_CORE_PRICE_SOURCE=offerings` with
`TOKEVO_CORE_CATALOG_SYNC_MODE=inbox`, described in the
[model reference](../tokevo-services/docs/reference/models.md#price-source-price_source). The first
boot records this in `lite.env` as `TOKEVO_LITE_VERSIONED_PRICES=true`. A provider added in the
console then lists its models under Models > Discovery, and serves one once you give it a price and
publish it; `tokevo admin provider add` and `make onboard` do that for the models you name. An
install without that line, because it is older or was started with every secret supplied externally,
stays on `legacy` for both. To switch it, price every model it serves, set both variables and
restart; core refuses to start and names the models if one has no price. Remove both to go back.

#### Generated secrets

First boot generates the signing and encryption secrets into `/data/secrets/lite.env` (mode
0600), holding a kernel lock on `lite.env.lock` so concurrent starts agree on one set. The secrets
directory must resolve inside the data directory, and `lite.env` and its lock must be regular files,
not symlinks, FIFOs or devices; otherwise Lite refuses to start before writing anything. On Unix an
existing `lite.env` must also be private: if group or others can read or write it (for example
after a restore), startup and the account commands stop and say to run `chmod 600` on it. The
account commands apply the same rules when they read the file, and never create it. On every
start, before any key is used, it syncs the file, the secrets directory, the data directory and the
data directory's parent to disk, so a start interrupted between writing and syncing is completed
by the next one. Each secret can instead
be supplied as `TOKEVO_LITE_<NAME>` (see the file); externally supplied secrets are not copied
into the file. The first boot always writes `lite.env`, even when every secret is external and the
file holds only its header: its existence marks the install as initialized. Secrets are generated
only when `lite.env` does not exist yet: if the file exists and a secret is in neither the file nor
its `TOKEVO_LITE_*` variable (a damaged or partly restored file, or an external key dropped from
the deployment), Lite refuses to start, names the missing keys and leaves the file alone. Restore
them from backup or set them as `TOKEVO_LITE_*` variables; new keys would make data encrypted with
the old ones unreadable. A missing `lite.env` alone does not prove a new install either: before
generating any key, Lite waits for the database (up to `TOKEVO_LITE_START_TIMEOUT`) and asks auth
(`auth local-user install-status`). If the database already belongs to an install, Lite refuses to
start and asks you to restore `lite.env` or supply every secret as its `TOKEVO_LITE_*` variable.

On every start Lite also binds the database to its secret set, identified by a SHA-256
fingerprint of the secrets (never the secrets themselves). The auth migrations and that claim are
one step, `auth local-user migrate-and-claim`, run in a single process under one PostgreSQL
advisory lock: a database already claimed by different secrets answers `mismatch` before any
migration runs and is left untouched; otherwise the migrations run and the claim is written, with
no window for another install in between. Only a failed run (the database not up yet, a lost
connection) is retried, until `TOKEVO_LITE_START_TIMEOUT`; an answer is final. A refused start
never seeds tokens, creates accounts or starts the services. The secret set is therefore fixed for the life of the database: changing any
`TOKEVO_LITE_*` secret is refused, not rotated. Every secret must be 32 to 512 visible ASCII
characters (no spaces or control characters), and the service token must also be a Bearer token
(letters, digits and `- . _ ~ + /`, optionally ending in `=`). Only an empty variable counts as not
supplied; any other value, whitespace included, is validated as given. Invalid values are refused
before `lite.env` is written or the database is claimed. The `tokevo-lite user` commands check the claim
read-only (`auth local-user check-keyring`) and change accounts only on `match`, refusing a database that is
unclaimed (`none`), not yet migrated (`absent`) or claimed by other secrets (`mismatch`).

#### First administrator

The first-administrator bootstrap runs whenever `TOKEVO_LITE_ADMIN_EMAIL` is set. After the first
start the password may be removed: auth's completion record lets the bootstrap succeed without it.
On a fresh install an empty password is refused and Lite does not start, so it never runs without
an owner. For `TOKEVO_LITE_ADMIN_PASSWORD` without `TOKEVO_LITE_ADMIN_EMAIL`, Lite asks auth
(`auth local-user bootstrap-status`) on every start: once the first administrator exists
(`complete`) the leftover password is ignored with a warning; until then (`none` or `pending`) Lite
refuses to start, including on automatic restarts. It never blocks the account commands.

#### Backup and restore

Back up the whole `lite-data` volume together with PostgreSQL, and restore them together. The
volume holds both the secrets file (losing it signs everyone out and makes stored provider keys
unreadable) and the data capture bodies under `/data/capture` (without them, capture records remain
but their bodies are gone), as well as uploaded media and the usage journal. `lite.env` holds only
the secrets Lite generated: any secret supplied externally as a `TOKEVO_LITE_*` variable is not in
it, so the database and volume alone are not a complete backup. Keep the original values of external
secrets in a recoverable secret store and supply the same values when you restore; Lite refuses to
start without them, and a new value cannot decrypt the restored data.

#### Shutdown and network

On `docker compose stop`, the launcher drains HTTP for up to 25 seconds and stops its services
within a 40-second total budget; Compose's `stop_grace_period` is 60 seconds.

With `http://` public URLs Lite runs the `dev` configuration profile, which permits the
non-secure refresh cookie a plain-HTTP origin needs. For anything reachable by others, put a
TLS-terminating proxy in front, set both public URLs to its `https://` addresses, and Lite switches
to the `prod` profile. Gateway, core and auth listen on internal ports (18080, 18090, 18092)
that Compose does not publish; like the multi-container stack, they are reachable from other containers on
the same Docker network, so keep Lite on its own network.

### Single-workspace access

Set `TOKEVO_AUTH_WORKSPACE_ORGANIZATION` and
`TOKEVO_CORE_WORKSPACE_ORGANIZATION` to the same public ID of an existing,
active shared organization to restrict customer workspace selection and CLI
approval to that organization and disable self-serve workspace creation.
In Tokevo Lite, set both on the Lite container.
An unknown, archived, or Personal workspace ID prevents auth from starting.

The workspace list and approval form show the configured workspace to its
active members. Verified-domain enrollment still runs during sign-in when
configured for the organization. Existing Personal workspace records are
retained. Keys bound to other organizations and legacy unbound keys are
refused, so affected CLI installations must authorize a new workspace key.

## Multi-container stack

Build these images with the Dockerfiles in [`ee/infra/docker`](../ee/infra/docker); the Compose files do
it for you. This repository does not publish container images.

| Image | What it is |
|---|---|
| `gateway` | The only public listener (`:8080`): route policy, delegation JWTs, proxying |
| `core` | Inference routing, catalog, usage metering, limits, admin APIs |
| `auth` | Identity, sessions, API keys, the single RBAC engine |
| `billing` | Wallets, grants, the append-only ledger, credit authorizations. Keep it cluster-private |
| `tokevo-web` | Customer web app. It serves the public docs under `/docs`, proxied to the `docs` Compose service or, with `--build-arg DOCS_MODE=static`, bundled into the image |
| `tokevo-admin` | Platform operations console |

The four services are versioned and released together; do not mix versions. Start the stack with
`make ee-start`, described in [the onboarding guide](../ee/docs/onboarding.md).

Before exposing the stack beyond your machine, use `tokevo-services/config/env.prod.example`
as the starting point, set real secrets (see [SECURITY.md](../SECURITY.md#handling-secrets)),
and put a TLS-terminating proxy in front of the gateway. Ports and environment variables are in the
[backend deployment reference](../tokevo-services/docs/deployment.md).

## Kubernetes

This repository does not ship a Helm chart. Model four workloads (gateway, core, auth,
billing) and the two frontends, expose only the gateway (and the web apps) through your
ingress or Gateway API, and keep billing cluster-private: the gateway reaches it under a
delegation JWT with audience `tokevo-billing`, and core reaches it with a separate service
credential on the inference admission path.

### Billing's fail-closed configuration

Three settings disable billing, loudly or silently, if they are wrong:

| Variable | Behaviour when unset or wrong |
|---|---|
| `TOKEVO_BILLING_URL` | The gateway does not mount `/v1/billing/*` at all |
| the `/internal/v1/*` service secret | Those money routes are not registered, deliberately: an unauthenticated endpoint that moves customer money is worse than a missing one. Comma-separated so a rotation can hold two values |
| `TOKEVO_DELEGATION_PERMISSIVE_REVOCATION` | Development and CI only. Production must wire a real revocation checker |

Billing also refuses to boot without a DSN, and its `/readyz` fails until the configured
schema is migrated.

## Database migrations

Core, auth and billing each own a schema in PostgreSQL and migrate on boot. Core is gated by
`AUTO_MIGRATE` (default `true`); auth and billing always migrate, so a binary never runs against
an older schema than it queries. Billing takes a cluster-wide advisory
lock while it does.

Each service ships one baseline migration (`000001_baseline`) for a fresh install; later
schema changes are numbered forward migrations after it. Rules for adding one are R6 in
[tokevo-services/AGENTS.md](../tokevo-services/AGENTS.md): numbers are monotone, merge
migration PRs in ascending order, and a down migration that cannot restore data says so.

`token_usage` is partitioned by month. The baseline creates the current and next month's partitions, and core's maintenance job (`ensure_usage_partition`) creates later ones; see
[usage-partitioning](../tokevo-services/docs/reference/usage-partitioning.md).

Post-deploy RBAC verification queries are in
[rbac.md](../tokevo-services/docs/architecture/rbac.md#operational-checks).
