# tokevo-cli/src

## band.rs

Deployment band — which Tokevo environment this CLI process is bound to.

One binary serves three bands, and the band is the ONLY thing that differs between `tokevo`, `tokevo-dev` and `tokevo-stag`:

```text
band  binary name    config dir        API                          web
prod  tokevo        ~/.tokevo        http://localhost:8080         http://localhost:3001
dev   tokevo-dev    ~/.tokevo-dev    https://api-dev.example.com   https://dev.example.com
stag  tokevo-stag   ~/.tokevo-stag   https://api-stag.example.com  https://stag.example.com
```

The URLs are placeholders. The prod band defaults to the self-hosted local stack; dev and stag are examples to replace in this file when you operate such environments. Every default is overridable at run time with TOKEVO_BASE_URL / `tokevo auth --api-url`.

Separate config dirs are what make the bands isolated: each holds its own config.json (API key, endpoint, model), orchestrator state and (on Windows) its own bin/ for self-update, so `tokevo-stag launch claude` can never pick up a prod key, and `tokevo auth` never overwrites a stag login.

Resolution order, first match wins:

1. TOKEVO_BAND env var (`prod` | `dev` | `stag`) — scripts and tests.
2. The binary's own name, when it carries an explicit band suffix (`tokevo-dev`, `tokevo-stag`, with or without `.exe`). A renamed copy of any build behaves as its name says. A bare `tokevo` is NOT an explicit choice — it defers to the compiled default.
3. The compiled default (`TOKEVO_CLI_BAND` at build time, see build.rs) — what CI stamps into a band-specific release binary.
4. prod.

The prod band is the plain `tokevo` command: `~/.tokevo` and the `tokevo-<os>-<arch>` release binary names.

### `COMPILED_DEFAULT`

Compiled-in default band; empty when the build did not set TOKEVO_CLI_BAND.

### `Band::token`

`prod` | `dev` | `stag` — the token used in TOKEVO_BAND, build args, image tags and the deployment repository overlay directories.

### `Band::from_token`

Parse a band token. Accepts the common spellings; empty and unknown are None.

### `Band::cli_name`

The command name this band answers to (`tokevo`, `tokevo-dev`, `tokevo-stag`).

### `Band::config_dir_name`

Name of the per-user config directory under $HOME.

### `Band::web_url`

The web app origin: hosts the SPA and the `/cli/authorize` approval page.

### `Band::for_url`

Which band a URL belongs to, by its host. Only the dev and stag placeholder hosts name a band; the prod band is the fallback.

### `Band::from_binary_name`

Band implied by an executable name: only an EXPLICIT suffix counts.

The last path segment is taken by hand rather than via `Path::file_name`: `std::path` only treats the host OS's separator as one, so a Windows `C:\\...\\tokevo-stag.exe` argv[0] would be a single "file name" on Linux. Splitting on both separators keeps the answer the same everywhere.

### `host_matches`

True when `host` appears in `url` as the whole host — at the start or right after `//` (or userinfo `@`), and followed by end, `/`, `:`, `?` or `#`. A host that merely contains or extends it (`api-dev.example.com` vs `dev.example.com`, `dev.example.com.evil.example`) does not match.

### `resolve`

Pure resolution — see the module header for the precedence.

### `current`

The band this process runs as. Computed once; stable for the process lifetime.

### `resolution_precedence`

- `assert_eq!(resolve(Some("qa"), Some("tokevo-dev"), ""), Band::Dev);`: an unknown env value is ignored, not an error
- `assert_eq!(resolve(None, Some("tokevo-dev"), "stag"), Band::Dev);`: explicit binary suffix beats the compiled default
- `assert_eq!(resolve(None, Some("tokevo"), "stag"), Band::Stag);`: bare `tokevo` defers to the compiled default
- `assert_eq!(resolve(None, None, ""), Band::Prod);`: nothing set at all: prod

### `urls_map_back_to_their_band`

- `assert_eq!(Band::for_url("https://gateway.example.com"), None);`: The prod band has no placeholder host: it is the fallback.

### `command_name`

The name that was typed, for help and completions: `TOKEVO_COMMAND_NAME` from a Windows script, else the program's file name when it is a valid other name, else the band's own. It never chooses the band.

## cli.rs

Port of program.ts — the command tree, help texts, and dispatch. `launch` is registered here only for help and completions; main.rs pre-dispatches it to launch::run before clap ever parses (the passthrough semantics live in launch/args.rs).

### `root_after_help`

Root help trailer. Spelled with the running band's own command name and config dir, so `tokevo-stag --help` documents `tokevo-stag auth` and `~/.tokevo-stag/config.json` rather than the prod paths.

### `api_url_arg`

`Override API URL (default: <this band's API>)` — the default named here is the one `auth` actually falls back to (see urls.rs), which differs per band.

### `build_command`

- `Arg::new("version-flag")`: Commander printed the bare version for -V/--version.

### `run`

- `err.exit();`: clap renders its own help/version/error output.
- `crate::launch::run(&argv[2..]);`: Normally pre-dispatched in main.rs; `tokevo launch` reaching clap means it parsed cleanly (e.g. bare `launch`) — route it.
- `let mut command = build_command();`: Bare `tokevo config` prints the group help, like commander.
- `let mut command = build_command();`: No subcommand: print help like commander did (exit 1).

### `the_command_tree_parses_and_carries_every_command`

- `assert!(!limits`: \--team-id was removed with the team plumbing.

### `launch_help_renders_with_the_examples`

- `assert!(help.contains("tokevo launch claude --model minimax "));`: A model is chosen only with --model; the tool is always an agent.

## config.rs

FROZEN CONTRACT: ~/.tokevo/config.json — field names, the v5 migration ladder (including the DEPRECATED_ENDPOINTS rewrites and their order), the TOKEVO_API_KEY/TOKEVO_BASE_URL env bypass, 2-space JSON, and mode 0600 must match the TS CLI exactly or existing users' configs break. Port of lib/tokevo-config.ts.

Self-heal configs where the \*web\* URL leaked into api_endpoint.

### `TokevoConfig`

Field order mirrors the TS interface so saved files keep the familiar key order. Option fields are omitted when absent, matching JSON.stringify's treatment of `undefined`.

- `#[serde(default, skip_serializing_if = "Option::is_none")]`: Server-side id of the CLI API key, so logout can revoke it.
- `#[serde(default, skip_serializing_if = "Option::is_none")]`: ISO expiry of the CLI API key, so expiry warnings beat mid-launch 401s.
- `#[serde(default, skip_serializing_if = "Option::is_none")]`: Opt-in: launched Claude Code sessions cache the main conversation for one hour (`promptCacheTtl: "1h"`) while subagents stay at five minutes. Off (absent or false) by default: a 1h cache write costs more than a 5m one and only pays off for sessions that pause for more than 5 minutes.
- `#[serde(default, skip_serializing_if = "Option::is_none")]`: Opt-in: launched omp sessions ask for long prompt-cache retention (`PI_CACHE_RETENTION=long`). Off (absent or false) by default.
- `#[serde(default, skip_serializing_if = "Vec::is_empty")]`: Tags every launch sends as `X-Tokevo-Tag` when neither `--tag` nor `TOKEVO_TAG` is given (`tokevo config set-tag` / `clear-tag`).
- `#[serde(flatten)]`: Fields written by newer CLI versions must survive a load/save cycle.

### `DEPRECATED_ENDPOINTS`

Order matters: entries are checked first to last and the first match wins. Note "https://api-dev.example.com" does not start with "https://dev.example.com", so a correct endpoint is never rewritten by these web-URL self-heal entries.

Matching is on host boundaries, not a bare prefix. The TS original used endpoint.startsWith(oldUrl), which also swallowed anything that merely began with those characters — "https://dev.example.com.evil.example" is not dev.example.com, but it starts with it. See matches_deprecated_endpoint.

### `matches_deprecated_endpoint`

Does `endpoint` name the same host as the deprecated `old_url`?

True for the URL itself and for anything below it — a port, a path, a query — but not for a different host that happens to share the leading characters. Without the boundary check a custom endpoint like "https://dev.example.com.evil.example" matched "https://dev.example.com" and was rewritten out from under the user.

- `rest.is_empty() || rest.starts_with('/') || rest.starts_with(':') || rest.starts_with('?')`: Exactly the host, or the host followed by something that can only start a new URL component.

### `config_dir`

`~/.tokevo` for the prod band, `~/.tokevo-dev` / `~/.tokevo-stag` for the others (see band.rs). Everything per-user the CLI persists lives under here, which is what keeps the bands isolated from one another.

### `env_credentials_active`

True when both `TOKEVO_API_KEY` and `TOKEVO_BASE_URL` are set and non-empty: the pair `load_tokevo_config` accepts in place of the saved file.

### `load_tokevo_config`

Load the effective config. Sandbox / CI path: when both TOKEVO_API_KEY and TOKEVO_BASE_URL are present, skip the config file entirely (for sandboxes and CI that cannot run `tokevo auth`). Either env var individually overrides the corresponding file field.

- `if env_key.as_ref().is_some_and(|key| key != &config.api_key)`: Saved identity belongs to the saved credential/endpoint pair. A partial override must resolve identity again before configuring client telemetry.

### `load_saved_tokevo_config`

Load exactly what ~/.tokevo/config.json holds — no env shortcut and no env overrides. For code that mutates the saved file (logout): writing back an env-synthesized config would destroy the user's real saved credentials.

### `save_tokevo_config`

Persist the config. Errors are returned rather than swallowed: this file holds the API key, so a silent no-op on a full disk or a permission problem would let `auth` report a successful login (and `logout` a successful sign-out) that never reached disk.

### `write_private_file`

Write via a private temp file and rename into place, so an ENOSPC or a kill mid-write leaves the previous credentials intact instead of a truncated file with the old key gone and the new one absent.

### `build_full_config`

- `claude_prompt_cache_1h: None,`: The 1h/long cache opt-ins stay absent (off) on a fresh config.

### `migrate_config`

- `let Ok(config) = load_saved_tokevo_config() else {`: Migrate the SAVED file, never the env-aware view: with the TOKEVO_API_KEY/TOKEVO_BASE_URL bypass active, the env-aware loader returns a synthetic config and saving it back would destroy the real credentials on disk. (The TS loaded env-aware here — a latent clobber this port deliberately does not preserve.)
- `crate::ui::logger::log_warning(&format!("Could not persist config migration: {err}"));`: Migration is best-effort — the caller carries on with the in-memory config — but never claim a rewrite that did not land.

### `saved_config_for_update`

Merge target for a background write: the saved file, when there is one.

Code that updates a \*field\* (caching a user id, persisting refreshed credentials) must never write back the config it happens to be holding — with the TOKEVO_API_KEY/TOKEVO_BASE_URL bypass active that config is env-synthesized, so saving it would replace the real credentials and drop the saved model preferences and metadata. `None` means there is nothing on disk to merge into, and the caller should skip persisting rather than create a config the user never had.

### `update_saved`

Change the saved file under the credentials lock, so a login that finishes meanwhile is not written over. The saved file only: the env-aware loader can hand back a synthetic config (the TOKEVO_API_KEY/TOKEVO_BASE_URL bypass), and writing that back would destroy the real credentials. Callers must not hold the lock already.

### `api_key_expiry_warning`

Human warning when the saved API key is expired or expiring within a week. Returns None when no expiry is recorded (pre-v5 configs) or the key has plenty of runway.

### `ENV_LOCK`

Env vars and $HOME are process-global; serialize every test that touches them.

### `tests`

- `#[allow(dead_code)]`: dir must live for the guard's lifetime

### `isolated_home`

Point every home-dir lookup at a fresh temp dir. Both HOME and USERPROFILE are overridden: `platform::home_dir()` prefers USERPROFILE on Windows, and overriding HOME alone let these tests write their fixtures straight into the developer's real ~/.tokevo/config.json.

### `individual_env_vars_override_file_fields`

- `std::env::set_var("TOKEVO_API_KEY", "sk_env_only");`: load_saved skips env handling entirely.

### `migration_rewrites_deprecated_endpoints_and_backfills_v5_defaults`

- `let second = migrate_config();`: A second run is a no-op.

### `migration_operates_on_the_saved_file_even_under_the_env_bypass`

- `assert_eq!(migrated.api_key, "sk_saved");`: The saved credentials and endpoint migration are intact — nothing env-synthesized leaked to disk.

### `update_target_is_the_saved_file_even_under_the_env_bypass`

- `let env_view = load_tokevo_config().unwrap();`: The env-aware view is synthetic — no key_id, no model preferences.
- `let target = saved_config_for_update().unwrap();`: A field update must merge into the real saved config instead.

### `no_saved_file_means_nothing_to_merge_into`

- `assert!(target.is_none());`: Pure env run: skip persisting rather than materialise a config file.

### `save_surfaces_write_failures_instead_of_dropping_them`

- `std::fs::create_dir_all(config_file()).unwrap();`: A directory where config.json belongs makes the write fail. The save path must report that rather than let `auth` claim a login that never reached disk. (A directory — not a read-only parent — so the test still fails the write when the suite runs as root.)

### `default_tags_round_trip_and_stay_out_of_the_file_when_empty`

- `assert!(tagged.extra.is_empty());`: A declared field, not swallowed by the forward-compat `extra` map.

### `a_leftover_temp_file_cannot_loosen_the_config_mode`

A write that was killed mid-flight leaves config.json.tmp behind. `OpenOptions::mode` is the \*creation\* mode, so reopening that leftover keeps whatever bits it had, and the rename would carry them onto the live config — which holds the plaintext API key.

- `let tmp = config_file().with_extension("json.tmp");`: Simulate the orphan, world-readable.

### `only_the_deprecated_host_itself_is_rewritten`

The TS original matched with a bare startsWith, so a custom endpoint that merely began with a deprecated host was rewritten out from under the user — contradicting this module's own claim that "a correct endpoint is never rewritten".

- `assert!(matches_deprecated_endpoint(`: The deprecated hosts, and anything genuinely below them.
- `assert!(!matches_deprecated_endpoint(`: Different hosts that share the leading characters.
- `let _home = isolated_home();`: And end to end through the migration: a lookalike host survives.
- `write_config(`: While the real deprecated host is still healed.

## connect.rs

`tokevo connect`: a computer that calls Tokevo and serves its local models. The protocol is in [connected-computers.md](../../../tokevo-services/docs/reference/connected-computers.md).

### `serve`

The workers start before `--approve` adds the provider, because adding it asks the computer for its models.

### `Local::refusal`

The computer decides itself what it serves. A provider that was changed on the server cannot reach another model or path of the local server.

### `Local::answer`

`Content-Length` is set by hand: some local servers do not read a chunked request.

### `Upload`

The body of the answer while it is made. An empty line opens it, so that Tokevo sees the upload at once, and another follows every ten seconds until the local server answers. An error or a lost worker breaks the upload off instead of ending it.

### `secrets`

`computers.json` holds the secret of each computer by server and name, with the same file mode as the login. Losing it means registering under another name, or asking an administrator to remove the old entry.

## fmt.rs

Port of lib/formatting.ts.

### `format_number`

toLocaleString-style thousands separators: 1500 → "1,500".

### `format_duration`

- `let mut parts = Vec::new();`: Zero trailing units are noise: 50m, not 50m 0s; 2h, not 2h 0m 0s.

### `parse_iso_date`

- `chrono::NaiveDate::parse_from_str(value, "%Y-%m-%d")`: Bare dates like "2026-08-20" also parsed in the TS via new Date().

### `format_build_timestamp`

Format an ISO build timestamp for display in the user's local timezone, including the offset so the time is unambiguous across machines. Returns None for an empty/invalid value (e.g. uncompiled dev builds).

## http.rs

FROZEN CONTRACT (headers): every outbound request must carry the stable identity header set — User-Agent "tokevo/\<ver> (+https://github.com/locnguyen1986/tokevo)" and X-Tokevo-Client — to avoid default runtime user agents that edge WAF rules block, plus X-Tokevo-No-Log after `tokevo disable-log`. Port of lib/http-headers.ts + lib/api-client.ts.

Shared reads: one request per process for the same GET

Config-bound client (lib/api-client.ts)

Token-bound raw client (pre-config flows: login, key mint)

### `with_tokevo_client_headers`

Ensure CLI outbound requests carry a stable identity header set.

### `HttpResponse::json_or_empty`

Parse the body as JSON, degrading to `{}` like `res.json().catch(() => ({}))`.

### `CONNECT_TIMEOUT`

Connect timeout for every request. A dead or black-holed host fails here instead of after the operating system's own limit, which can be minutes.

### `IO_TIMEOUT`

Longest wait for any single socket read or write. It bounds a stalled transfer even for callers that set no overall deadline (downloads, login polls) without capping a large body that keeps arriving.

### `is_loopback_url`

Whether a URL names this machine. Such a request never goes through a proxy: the proxy's own loopback is another machine.

### `tls_config`

The certificate authorities HTTPS trusts: the operating system's store, or what SSL_CERT_FILE and SSL_CERT_DIR name in its place, plus the built-in Mozilla roots. A company's own authority therefore works once the machine trusts it, and a container without a store still works.

### `connection_config`

The proxy and trust settings for requests to `url`. Reading the operating system's certificates takes time, so plain HTTP to this machine skips it.

### `agent`

The HTTP agent for `url`. Each kind is built on first use and keeps idle connections, so the calls a launch makes to one host share a TCP and TLS handshake instead of paying for a new one each time.

- `.http_status_as_error(false)`: Any HTTP status is a response, not an error (fetch semantics).
- `.redirect_auth_headers(ureq::config::RedirectAuthHeaders::SameHost)`: Match what the TS client got from fetch: the Authorization header follows a same-host redirect (the API answers /auth/me with a 308 to /v1/me/identity and the bearer has to survive that hop) but is stripped the moment a redirect crosses hosts, so a redirect to another origin can never carry the API key. ureq's default is `Never`, which is safe but would break that same-host hop.
- `.user_agent(tokevo_cli_user_agent())`: ureq would otherwise send its own User-Agent; ours is set per-request.

### `http_request`

Perform an HTTP request. Transport-level failures (DNS, refused, timeout) return Err; any HTTP status returns Ok, mirroring fetch semantics.

`timeout` is an overall deadline for this one call. The shared agent's connect and per-read limits apply with or without it.

### `http_download`

The body of a successful GET, read as it arrives: for a download too large to hold in memory.

### `Memo`

A process-wide, single-flight memo. The first caller for a key computes the value; a caller that arrives while that is still running waits for it instead of starting its own; every later caller gets the stored value.

### `Memo::get_or_init_keeping`

Like [`Memo::get_or_init`], but a value `keep` rejects is only shared with the callers that were already waiting for it: the entry is then dropped, so a caller that arrives later computes it again.

- `let value = cell.get_or_init(|| Arc::new(init())).clone();`: The map lock is released first, so a slow fetch for one key never holds up a caller for another. OnceLock runs one initializer and blocks concurrent callers until it has finished.
- `if entries`: Only this attempt's entry: a retry may already have replaced it.

### `shared_key`

The memo key: the URL plus every header, so a read made with another credential never sees this one's answer.

### `shared_get`

A GET whose answer is shared by every caller in this process that asks for the same URL with the same headers, including callers that arrive while it is still in flight. Any HTTP status is an answer and is kept. A transport failure (refused, reset, timed out) reaches only the callers already waiting on that request; a caller that asks afterwards sends the request again, as it did before the memo, so one dropped connection on the access probe does not also fail the routing check. The first caller's `timeout` governs the request.

Only for reads whose answer cannot change in a way that matters during one short-lived command (a launch). Unit tests bypass the memo: their fixture servers reuse ports, and a stored answer would leak between tests.

### `prefetch_get`

Start a [`shared_get`] on a background thread, so it runs while the caller does other work; the caller's own `shared_get` for it later joins it.

### `api_get_raw`

GET that throws on non-2xx with the server's error detail — without this, a 401 fell through as a normal object and surfaced as a vague downstream message instead of the real cause.

### `api_get_raw_with_timeout`

`api_get_raw` with a request timeout, for best-effort reads that must not hold a command open (the post-login readiness check).

### `shared_get_raw`

[`api_get_raw_with_timeout`] through [`shared_get`]: a launch read that [`prefetch_get_raw`] may already have started joins it instead of asking again.

### `prefetch_get_raw`

Start a [`shared_get_raw`] on a background thread.

### `keep_alive_server`

A keep-alive HTTP/1.1 server that counts the TCP connections it accepts, to see whether calls share one.

### `a_silent_server_fails_at_the_callers_deadline`

- `let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();`: Accepts and never answers: without a deadline this read would sit on the shared agent's per-read limit.

### `a_memo_runs_one_fetch_for_concurrent_and_later_callers`

- `assert_eq!(*memo.get_or_init("GET /v1/version", || 7), 7);`: Another key is another read.

### `a_rejected_value_reaches_waiting_callers_but_not_later_ones`

- `assert_eq!(runs.load(Ordering::SeqCst), 1);`: Callers that were waiting share the one failed attempt.
- `let ok = memo.get_or_init_keeping("k", || Ok(5), Result::is_ok);`: A later caller tries again; its success is then kept.

## login.rs

Port of lib/cli-login.ts + lib/auth-pkce.ts.

Client for the auth service's browser-approval login flow (POST /auth/cli/sessions → user approves at \<web>/cli/authorize → POST /auth/cli/sessions/token polls until the API key is minted).

The CLI generates a PKCE S256 pair: only the challenge travels at session creation, and revealing the verifier at claim time is what proves this process — not someone who merely saw the session id — is the requester.

### `decode_jwt_payload`

Decode a JWT's payload segment without verifying the signature (the token is validated server-side; this only extracts display claims).

### `CliLoginSession`

- `pub expires_in: f64,`: Seconds until the session expires.
- `pub interval: f64,`: Suggested poll interval in seconds.

### `MAX_SESSION_SECONDS`

Reject non-finite and absurd values: Duration::from_secs_f64 panics on non-finite input, so a malicious auth server sending 1e400 must not crash the CLI. A week comfortably bounds any legitimate expires_in/interval.

### `create_cli_login_session`

Open a login session. Returns Ok(None) when the server predates the flow (404/405 from the auth proxy) so callers can fall back to the legacy paste-token login.

### `CliLoginPollResult`

- `Retry,`: The server did not answer, or not now: ask again.

### `poll_cli_login_session`

- `let Ok(response) = response else {`: The session outlives one lost request.
- `_ => Ok(CliLoginPollResult::Pending { interval: 5.0 }),`: An unrecognized status is not a terminal outcome: a newer server may add intermediate states, and treating them as expired would abort a live login. Keep polling; the deadline still bounds the wait.

### `form_urlencode`

application/x-www-form-urlencoded encoding, matching URLSearchParams.

### `build_authorize_url`

Build the browser approval URL. When a wake listener is running, its loopback address and a random state ride along so the approve page can bounce the browser back and complete the terminal instantly — the params carry no secrets, and losing them only means the CLI finishes on its next poll tick.

### `WakeServer::wait_for_wake`

Returns true when the browser pinged us, false on timeout. One-shot: once woken it keeps returning true immediately (callers drop the wake handle after the first wake, like the TS poll loop).

### `parse_query_param`

- `return Some(value.to_string());`: Values we care about are base64url wake states — no decoding needed beyond '+'/percent, which those alphabets never contain.

### `handle_wake_connection`

- `let _ = stream.set_read_timeout(Some(Duration::from_secs(2)));`: The accept loop is single-threaded: a connection that never finishes its request must not block the wake listener for the rest of the login.
- `let mut content_length = 0usize;`: Drain headers (and any body) so the client sees a clean response.
- `if method == "OPTIONS" {`: Chrome gates fetches from public HTTPS pages to loopback behind a Private Network Access preflight — answer it so the approve page's best-effort wake ping is allowed through.

### `start_wake_server`

Start a loopback wake listener on an ephemeral port, bound to 127.0.0.1 only. It exists purely to cut poll latency to zero on desktop logins; returns None when binding fails (the poll loop alone still completes the login).

### `poll_until_settled`

Poll until the session settles. Wakes early when the browser pings the loopback listener; otherwise sleeps the server-suggested interval between polls. Errors on denial, expiry, and timeout.

- `match wake.as_mut() {`: The wake signal is one-shot: once it fires, later iterations fall back to plain interval sleeps, otherwise an already-fired wake would turn a still-pending poll loop into a zero-delay busy loop.
- `CliLoginPollResult::Retry => {}`: Keep the interval and ask again until the deadline.

### `rejects_non_finite_or_absurd_session_durations`

- `let server = serve(|_| {`: serde_json rejects out-of-range literals like 1e400 outright, but a finite-yet-absurd value would still turn the poll loop into a decade-long sleep (and any future non-finite source would panic in Duration::from_secs_f64) — both are clamped to the defaults.

## main.rs

### `main`

- `if argv.get(1).map(String::as_str) == Some("launch") {`: `launch` bypasses clap entirely: known launch flags are extracted wherever they appear and everything else passes through to the agent verbatim — semantics clap cannot express (see launch/args.rs).

## organizations.rs

Organization credentials live in the existing private config, partitioned by API endpoint, account and payer. Switching never changes browser state.

### `lock`

OS lock is released even after a crash. Hold through approval and saving so two terminals cannot race to rotate the same installation credential.

### `installation_id`

- `std::fs::write(path, &id).map_err(|e| e.to_string())?;`: The caller holds the credential lock; this contains no secret.

### `activate_cached`

- `let refused = |err: &str| err.starts_with("HTTP 401") || err.starts_with("HTTP 403");`: Resolve the key's identity on the server before touching the active file, so a failure here preserves the old payer. A key the server refuses is no credential at all, so the caller asks for a new one; any other failure says nothing about the key and is fatal.

### `describe`

The organization line in plain words. "Payer" and "legacy credential" are our terms, not the user's: say which organization is billed, or what to do when this login never recorded one.

## platform.rs

Port of lib/platform.ts: OS predicates, shell-profile resolution, command probing, and best-effort browser opening.

### `shell_command`

Run a shell command line through the platform shell (/bin/sh or ComSpec), mirroring execSync's shell handling.

### `command_version_output`

Run `<cmd> --version` once: its trimmed stdout when it exits successfully (possibly empty), None when the command is absent or fails. The same probe answers both "is it installed" and "which version", so a caller that needs both does not start the client twice.

### `is_safe_browser_url`

Whether a URL is safe to hand to a browser opener.

Only http(s) and only characters that are legal in a URL. Callers already percent-encode the dynamic parts, but this function used to interpolate its argument into a shell command line, where one double quote in a URL was enough to run arbitrary commands — so the guard lives here, next to the spawn, rather than depending on every present and future caller.

- `url.chars().all(|c| {`: RFC 3986 unreserved + reserved + '%'. Notably excludes quotes, spaces, backslashes, backticks and control characters — the ways out of the command line this function used to build.

  '%' has to stay: percent-encoding is how callers make a URL safe in the first place. On Windows the opener still goes through cmd (`start` is a builtin), where a `%NAME%` pair would be expanded — that garbles the URL but executes nothing, since cmd does not run the contents of `%...%`.

### `open_url`

Best-effort browser open; failures are silent (the URL is always printed for the user to open manually).

- `return;`: The caller prints the URL regardless, so refusing to open it costs the user one copy-paste and costs an attacker the whole vector.
- `let mut command = if is_windows() {`: Pass the URL as an argument rather than splicing it into a command line. On unix that means no shell is involved at all.
- `cmd.arg("/d").arg("/s").arg("/c").arg("start").arg("");`: `start` is a cmd builtin, so this one still needs cmd. The empty argument is start's title slot, which otherwise eats the URL.

### `only_plain_http_urls_are_handed_to_the_browser`

open_url used to splice its argument into a shell command line, so a URL carrying a quote could run commands. Callers percent-encode, but the guard belongs next to the spawn rather than in every caller.

- `assert!(!is_safe_browser_url("https://x.example/\"; id; \""));`: Characters that are not legal in a URL at all, and that were the way out of the old command line: quotes, spaces, backslashes, backticks, newlines.
- `assert!(is_safe_browser_url("https://x.example/$(id)"));`: $ ( ) are legal URL sub-delims and are accepted. They are also inert: no shell parses the URL any more on unix, and cmd does not treat $(...) as substitution.
- `assert!(!is_safe_browser_url("file:///etc/passwd"));`: Non-http schemes have no business in a browser opener.

## process.rs

Port of lib/process-launcher.ts: npm tool install, command probing, the native Claude installer, and agent spawning with stdio inheritance.

### `is_safe_version`

Version strings reach shell command lines (npm install, the native Claude installer), and can originate from the server manifest or user flags — refuse anything outside the version-ish charset before interpolating.

### `npm_package_spec`

Append an exact `@version` to an npm package spec. A bare package name (no version) keeps the registry default (`latest`).

### `probe_command`

The `<cmd> --version` probe, shared by every caller in this process: a launch asks it once whether the client is installed and which version it is, and may start it early on a background thread ([`prefetch_command_probe`]) so it overlaps the launch's network reads. Only a found command is remembered; a missing one is probed again, so the check after an install sees the new binary.

### `prefetch_command_probe`

Start [`probe_command`] for `cmd` on a background thread. Read-only: it runs `<cmd> --version` with no stdin and captured output, and installs nothing; the launch's own check later joins it.

### `find_available_command`

The first command that answers `--version`, with what it printed.

### `get_installed_command_version`

Best-effort read of a CLI tool's reported version. Runs `<cmd> --version` and returns the raw stdout for the caller to parse, or None when the command is absent / errors.

### `resolve_command_path`

Resolve the absolute path a command name resolves to on PATH — i.e. the binary that actually runs when you type it. Returns None when not found.

- `if path.extension().is_none() {`: `where C:\path\agent` can return only the literal Unix shim, without expanding PATHEXT as it does for a bare command name.

### `is_windows_program`

- `std::path::Path::new(path)`: npm installs a Unix script, a PowerShell script and a batch shim side by side. `where` can list the extensionless Unix script first; CreateProcess cannot execute it (error 193). Rust supports native and batch programs.

### `install_claude_via_native_installer`

Install/pin Claude Code via Anthropic's official native installer, which writes the binary to ~/.local/bin/claude (macOS/Linux) or %USERPROFILE%\.local\bin\claude.exe (Windows). A native install shadows `npm install -g`, so when the active `claude` is a native install the pin must go through this path to land on the binary that actually runs.

### `powershell_script_command`

Avoid a cmd.exe -> PowerShell quoting round trip, which can turn the entire installer invocation into a string literal and exit successfully without executing it. PowerShell's encoded command format is UTF-16LE.

- `command.env_remove("PSModulePath");`: A parent PowerShell 7 process can export its incompatible module path. Let Windows PowerShell rebuild its own path (the installer needs Get-FileHash from Microsoft.PowerShell.Utility).

### `hold_terminal_signals`

Keep this process alive while the child it is about to spawn uses the terminal. Ctrl+C reaches both, and only the child should react (two processes reacting fight over the same TTY), so SIGINT is caught and dropped here. SIGTERM is sent to this process alone by CI, `docker stop` and `timeout`, so it is passed on to the child.

The signals are caught, not ignored: an ignored signal stays ignored across exec, so the agent and everything it starts would ignore it too, while a caught one returns to its default there. A signal this process was started with ignored (`nohup`, a background job) is left alone.

### `wait_forwarding_signals`

Wait for a child spawned after [`hold_terminal_signals`], passing on the signals it is owed, including one that arrived before the spawn returned.

### `exit_code_from_status`

Exit status → process exit code, mirroring a signal-terminated child with the conventional 128+signal status.

### `agent_program`

Resolve the program to spawn for an agent.

The TS spawned through the shell on Windows (`shell: true`) purely so npm `.cmd` shims resolve, since neither CreateProcess nor `Command::new` applies PATHEXT. Handing arguments to a shell command line is the wrong tool for that job: quoting stops `&`/`|`/`^` from starting a second command, but cmd.exe still expands `%VAR%` \*inside\* double quotes, so a passthrough argument like `-p "80%PATH%"` gets silently rewritten. Resolving the command to a full path instead lets `std` spawn it directly — and for a `.cmd`/`.bat` target std wraps it in cmd.exe with its own audited escaping (the CVE-2024-24576 fix, rustc >= 1.77.2; this crate pins 1.96.1) — so no shell command line is ever built by hand.

- `resolve(command).unwrap_or_else(|| command.to_string())`: Fall back to the bare name when resolution fails, so the spawn error names the command the user asked for.

### `spawn_agent`

Spawn an agent with inherited stdio, wait for it, run the optional exit hook, and exit with the child's code. Never returns.

- `if let Some(hook) = on_exit {`: Per-run settings may contain credentials. Run their cleanup hook on spawn failure too, so a missing binary does not strand files.

### `ensure_agent_installed_with_version`

[`ensure_agent_installed`], plus the `--version` output of the probe that found the command, so the caller can read the installed version without starting the client again. None after a fresh install or when the client printed nothing; the caller then asks for the version itself.

### `a_child_keeps_default_signals_and_receives_a_forwarded_sigterm`

- `for early in [true, false] {`: Before the child is known and while it runs.

### `the_install_check_returns_the_version_its_probe_printed`

- `assert_eq!(ensure_agent_installed("unused", &[name], None), name);`: A second check in the same process reuses the answer.

### `agent_program_resolves_through_path_only_on_windows`

- `assert_eq!(`: Windows: resolve so std can spawn an npm `.cmd` shim directly instead of us hand-building a cmd.exe command line.
- `assert_eq!(agent_program("codex", true, |_| None), "codex");`: Unresolvable: keep the bare name so the spawn error names it.
- `assert_eq!(`: Elsewhere PATH lookup is the OS's job — never rewrite the program.

### `build_agent_command_passes_args_through_without_a_shell`

- `assert_eq!(args, vec!["a b".to_string(), "%PATH%".to_string()]);`: Arguments reach the child verbatim — no shell, so nothing to quote and nothing for cmd.exe to expand.

## readiness.rs

"Are you ready to send a request?" — checked right after login, before the first launch, so a missing model, an empty wallet or a missing Claude Code shows up here with its fix instead of as an error inside the agent.

Nothing here sends a prompt; every check is a read. A check that cannot be answered (billing not deployed, a network hiccup) prints nothing rather than a scary line: the login already succeeded.

### `Credits`

- `Available(String),`: Spendable balance, already formatted (`$25.00`, `25.00 EUR`).
- `Empty,`: Nothing to spend and the wallet is enforced, so requests will be refused.
- `Frozen(Option<String>),`: The wallet is frozen; requests are refused until it is unfrozen.
- `Unknown,`: Nothing worth saying: billing is off, not enforced, or unreadable.

### `Readiness`

- `pub models: Option<usize>,`: Models this key can use; None when the listing could not be read.
- `pub claude_code: Option<String>,`: The installed Claude Code version, if any.
- `pub native_claude_routing: bool,`: The server routes Claude natively (`x-tokevo-native-claude-routing: configured`), so `launch claude` works even with an empty catalog and "no models" is not worth a warning.

### `READ_TIMEOUT`

Each read gets this long, like the model-metadata fetch: the login already succeeded, so a slow or hanging endpoint must not hold it open.

### `check`

- `let listing = crate::http::http_get(`: The listing is read raw: its routing header matters as much as its rows.

### `parse_credits`

`GET /v1/billing/credits`. Amounts are decimal strings (the backend keeps numeric(24,12) and never sends a JSON number); `available` is what can be spent now. A zero balance only matters when the wallet is ENFORCED.

### `print`

Print the readiness lines. `web_url` builds the billing link.

## release.rs

Where the CLI looks for its own releases: `tokevo update`, the pre-launch auto-update, `tokevo status` and the Claude Code pin all read the release manifest from one place.

A release source is a directory URL that serves `manifest.json` and one binary per platform (`tokevo-linux-x64`, …, see scripts/release/). The default is the latest GitHub Release of the open-source repository; point TOKEVO_RELEASES_URL at a mirror or an internal artifact server to override it. install.sh and install.ps1 read the same variable.

### `releases_url`

The release source in effect: TOKEVO_RELEASES_URL when set and non-empty, otherwise the latest GitHub Release. Never ends in a slash.

## skills.rs

Port of lib/embedded-skills.ts + lib/skill-installer.ts. The skill content is embedded at compile time (the successor to generate-embedded.ts).

### `EMBEDDED_TOKEVO_CLI_SKILL`

skills/tokevo_cli/SKILL.md, embedded verbatim into the binary.

### `hash_content_hex`

Hex, matching the TS crypto digest("hex") so existing .tokevo-version hash files stay valid across the rewrite.

### `install_tokevo_skill_for_claude`

Installs the tokevo-cli Claude skill into the user's global skill directory (`~/.claude/skills/tokevo-cli/SKILL.md`). Idempotent: only rewrites when the embedded content changes. Fails silently — never blocks launch.

### `install_tokevo_skill_for_codex`

Installs a namespaced Codex skill without replacing global instructions.

- `use std::io::Write;`: Preserve an existing user-maintained skill too. Version updates are explicit.

### `strip_frontmatter`

- `let ws_len = after_frontmatter.len() - after_frontmatter.trim_start().len();`: Strip the leading whitespace run through its last newline, like the TS /^\s\*\n/ replace (which greedily eats blank lines).

### `hex_hash_matches_the_node_crypto_format`

- `assert_eq!(`: sha256("abc") well-known vector.

## teams.rs

Team attribution for a newly minted CLI key.

A key's team is chosen once, when the key is created, and is immutable afterwards (the schema — "revoke and reissue instead"). So this is the only moment the question can be asked, and it is asked in the same shape as the payer above it: take the obvious answer when there is exactly one, ask when there are several, and refuse to guess when nobody is there to be asked.

### `Team`

- `#[allow(dead_code)]`: Mirrors the wire shape; the caller already scoped the request to one organization, so nothing reads it back.
- `#[serde(default)]`: Where the team sits in the organization's structure: the "/"-joined slug path from the root, e.g. `engineering/platform`. Empty on a server that predates structure, in which case the slug alone is the path.

### `Team::path`

The path the picker shows and `--team` accepts.

### `list`

The caller's teams in one organization — the payer, which is not necessarily the organization their browser last switched to, hence the explicit parameter. The server refuses an organization the caller does not belong to rather than answering an empty list.

### `select`

Resolve the team to attribute the key to. `0` means no team attribution, which is a legitimate answer and the one every key minted before this existed already carries.

The asymmetry with `organizations::select` is deliberate. A key with no payer cannot send a request, so an unresolved organization is an error; a key with no team merely reports less, so an unresolved team is a `0`. That is why several teams without a terminal to ask is not refused here — it would turn a reporting choice into a failed login.

- `let path = wanted.trim_matches('/');`: A "/"-joined slug path is exact and unambiguous: two teams named Infra under different departments are `engineering/infra` and `business/infra`. It is tried first so a path that happens to equal a bare name elsewhere still means the path.
- `let mut sorted: Vec<_> = teams.iter().collect();`: Indent by depth so the structure reads at a glance; the path is what `--team` accepts next time.

### `a_slug_path_resolves_exactly_and_disambiguates_duplicate_names`

- `let err = select(&teams, Some("infra"), false).unwrap_err();`: The bare name matches two teams: the error names both paths.
- `assert_eq!(`: A flat server (no path_slug) still resolves by slug.

### `several_teams_unattended_attribute_nothing_rather_than_failing`

- `assert_eq!(`: The opposite of organizations::select, and deliberately: a key with no team still works, so an unattended run must not die over one.

## urls.rs

Port of lib/url-resolver.ts, band-aware: the placeholder dev/stag hosts map to their band, any other http(s) host is a self-hosted deployment and is used as given, and the fallback for an absent or unparseable base is the band this binary runs as (see band.rs) — the local stack for the plain `tokevo`.

### `STACK_WEB_URL`

Where the multi-container stack publishes the web app on this machine.

### `locate_local_web_app`

Settle where a local stack serves the web app: Tokevo Lite on the API's own origin, the multi-container stack on its own port. The one that answers the login page with HTML is used. When neither does, the address stays and the caller is told, because a page opened there will not load.

### `resolve_urls_for_band`

`default_band` is what an absent/empty base and an unrecognised host resolve to — the running binary's band in production code, injected in tests.

- `if is_loopback(trimmed) {`: Any loopback base is a local stack. The port given is the API's, except the multi-container stack's web port; without one it is the gateway's default 8080. Which origin serves the web app depends on the stack that runs there: see `locate_local_web_app`.
- `if let Some(band) = Band::for_url(trimmed) {`: A placeholder dev/stag host names its band outright.
- `if let Some(urls) = custom_urls(trimmed) {`: Any other http(s) host is the operator's own deployment.
- `ResolvedUrls {`: Neither (a typo): the band this binary runs as.

### `custom_urls`

A self-hosted deployment named by an http(s) URL: the API is that origin, and the web app is the same origin, or the origin without a leading `api.` label when the gateway lives on an `api.` subdomain of the web host.

### `extract_port`

Mirrors base.match(/:(\d+)/)?.[1] — the first `:digits` anywhere in the string (which skips the scheme's `://` because no digit follows it).

### `an_absent_or_unknown_base_falls_back_to_the_running_band`

- `assert_eq!(`: and the plain binary falls back to the local stack

### `a_self_hosted_host_is_used_as_given`

- `let urls = resolve_urls_for_band(Some("https://dev.example.com.evil.example"), Band::Prod);`: A lookalike of a placeholder host is not that band.

### `resolves_loopback_bases_to_the_local_stack`

- `let urls = resolve_urls(Some("http://127.0.0.1:18923"));`: Any other port is the API's own, as given.

## version.rs

A release publisher can read the exact CLAUDE_CODE_PINNED_VERSION constant out of this file by regex to stamp the manifest's claude_code_version (scripts/release/make-manifest.py --claude-code-version). Keep the constant name and the quoted version literal on one line.

### `CLI_VERSION`

Resolved at build time: the TOKEVO_CLI_VERSION env var (release tag) when set, else Cargo.toml's version. See build.rs.

### `CLAUDE_CODE_PINNED_VERSION`

Pinned Claude Code (`@anthropic-ai/claude-code`) version the CLI installs and reconciles to. This is the baked-in fallback / repo source of truth; at runtime it can be overridden by the server manifest's `claude_code_version` field (see src/claude/pin.rs). Bumping this constant is the durable way to advance the pin. A Tokevo-vetted version (between the npm `stable` and `latest` tags); check candidates with `npm view @anthropic-ai/claude-code dist-tags`.

### `CLI_BUILD_DATE`

ISO-8601 UTC timestamp stamped at build time by build.rs. Empty in dev builds (`cargo run`) — only populated when TOKEVO_CLI_VERSION is set.

## testutil.rs

Test-only helper: a minimal local HTTP server, the Rust counterpart of the Bun.serve({ port: 0 }) fixtures the TS tests used.

### `Drop::drop`

- `let _ = std::net::TcpStream::connect(("127.0.0.1", self.port));`: Unblock the accept loop.
