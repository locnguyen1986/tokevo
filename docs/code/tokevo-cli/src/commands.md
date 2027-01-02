# tokevo-cli/src/commands

## alias.rs

`tokevo alias`: other names for the same program ([ADR-0036](../../../adr/0036-a-command-name-is-added-never-replaced.md)).

- On macOS and Linux a name is a relative symbolic link next to the binary, so an update that replaces the binary keeps it. On Windows it is a `.cmd` script whose first line is `SCRIPT_MARK`; it sets `TOKEVO_COMMAND_NAME`, because the program sees only its own file name.
- `TAKEN` matches `takenCommands` in core's `config/cli_command.go`. The server and the computer must refuse the same words.
- Nothing records the names. `Names::owns` recognises a link to this binary or a script with the mark, and only those are listed or removed.
- `carry_scripts`: on Windows each release has a folder of its own, so an update copies the scripts into the new one before it switches. `Copy-CommandNames` in `install.ps1` does the same.

## auth.rs

Port of commands/auth.ts: browser-approval login (primary), paste-token fallback (`tokevo auth-token`, `--paste-token`, or old servers), and the `auth status` / `auth logout` subcommands.

### `tty_input`

Interactive input source: /dev/tty on POSIX so prompts work under `curl | bash` (where stdin is the pipe), plain stdin on Windows.

### `default_model_for_login`

The default model a login saves. A login does not ask for one: Claude Code launches pick from the catalog themselves, and a launcher that needs a catalog model (codex, pi, opencode, …) asks on first use and saves the pick. A re-login keeps the default that was already saved.

### `AcquireOptions`

- `pub team: Option<String>,`: `--team <name-or-id>`, or "none". A key's team is fixed at creation, so this is the only chance to set it. Names resolve only on the token path, which holds a credential able to list teams; the browser path can forward a numeric id for the approval page to preselect, and otherwise leaves the choice to that page.
- `pub paste_token: bool,`: Skip the browser-approval flow and go straight to token paste.
- `pub token: Option<String>,`: A pre-supplied access token (`--token`, stdin, or TOKEVO_ACCESS_TOKEN). Implies the paste flow and skips both the browser open and the /dev/tty read, which is what makes `tokevo auth-token` usable unattended.

### `acquire_api_credentials`

Interactive credential acquisition. Preferred path: browser-approval login (the server mints the API key after the user clicks Approve — nothing is pasted and no token ever rides a URL). Falls back to the legacy paste-the-access-token flow when the server predates the approval endpoints. Shared by `tokevo auth` and the inline re-auth offered when a launch hits a 401. Errors instead of exiting so callers decide whether the failure is fatal.

- `if options.token.is_none() {`: A supplied token never opens a page.
- `_ => {`: The team list needs a credential, and on this path there is none until the approval completes. Rather than mint a key with the wrong attribution — which cannot be corrected afterwards — say where the choice can be made.

### `acquire_via_browser_approval`

Browser-approval login: open a session, send the user to the approve page, poll until the server hands back a freshly minted API key. Returns Ok(None) when the server does not expose the flow (older deployments).

- `let session = match create_cli_login_session_for_installation(`: Any failure to OPEN a session — old server (None), WAF/proxy rejecting the unrecognized route, rate limiting, network hiccup — degrades to the paste flow, which works against every server. Only outcomes of a session that actually started (denied, expired, timed out) abort the login.

### `acquire_via_pasted_token`

Legacy flow: browser login → paste access token → validate → mint a CLI API key. Kept for servers that predate browser-approval login.

- `if let Some(token) = preset_token`: Non-interactive path: the token already came from --token / stdin / TOKEVO_ACCESS_TOKEN, so skip the browser and the /dev/tty prompt entirely. Everything downstream (validate, mint, return) is shared.

### `exchange_access_token`

Turn a validated access token (Keycloak JWT or preview-local JWT) into a durable API key. Identity is resolved via /v1/me/identity rather than the older /auth/me (which now answers 308 → /v1/me/identity).

- `let default_team_id = if org > 0 {`: Same cascade as the web form: the organization first, then that organization's teams. Asked here and nowhere later — the key's team is immutable once minted.

  A cached-credential return below short-circuits before this, which is correct: that path reuses an existing key rather than minting one, and an existing key's team cannot be changed.
- `Err(err) if team.is_some() => {`: A key with no team attribution still works. Refusing the login because the team list was unavailable would trade a reporting gap for an outage — unless the caller NAMED a team, in which case silently ignoring it would mis-attribute the key forever.
- `&& team.is_none()`: A key's team is fixed when it is made, so naming one needs a new key.
- `let existing = api_get_raw(&format!("{}/auth/api-keys", urls.api_url), token)?;`: Only replace the same device's key with a compare-and-swap ID. Concurrent requests cannot revoke a key minted by another request in the meantime.

### `mask_key`

Show enough of a key to recognise it and not enough to use it: first 8, last 4. Shared so the two places that display a key cannot drift apart.

### `read_token_from_stdin`

Read an access token from stdin when it is piped in. None for a TTY so the interactive prompt still runs.

### `PreviousLogin`

The saved config a login starts from, read under the credentials lock.

- `endpoint_moved: bool,`: The migration rewrote the endpoint (a leaked web URL). The migrated copy then pairs the old host's key with the new endpoint.

### `load_previous_for_login`

Read the saved config for a login: validate, migrate, then read again.

The organization profiles are validated on the file as it is, on a throwaway copy, before `migrate_config` saves a rewritten one: an invalid `organization_profiles` value survives that save untouched in `extra`, so failing first is what leaves the file byte-identical and mints no key.

The login then works from the \*migrated\* copy, so the cached-organization save writes the migrated file and the fresh path carries migrated fields. When the migration moved the endpoint, that copy's key belongs to the old host: filing it with `remember` would record it under the new endpoint and the cached path would try it, so both are skipped and the login mints a fresh key, as it did before the migration moved ahead of `remember`.

### `carry_claude_preferences`

A fresh credential keeps the preferences the user saved: the timeout, the nonessential-traffic and experimental-beta switches, the compact percentage, the cache opt-ins, the model of each Claude tier and the `disable-log` choice. The seed from `build_full_config` fills only a field the saved file lacks, which after the migration happens only when there is no saved file or the migration could not save.

### `LoginDeps`

The network calls a login makes, injectable so the flow can be tested.

### `LoginOutcome`

- `Cached(TokevoConfig),`: A saved organization credential was reactivated; nothing was minted.
- `Fresh {`: A fresh credential was acquired and saved.

### `login_locked`

Everything a login does while the caller holds the credentials lock: read and migrate the saved config, reuse a cached organization credential or acquire a new one, and save the result.

- `let base_url = resolve_configured_base_url(api_url);`: Resolve URLs: --api-url flag > TOKEVO_BASE_URL env > existing config > defaults.
- `let mut saved_config = build_full_config(SaveFullConfigParams {`: Save config. Hydrate the config object we just wrote rather than re-loading via load_tokevo_config(): the installer runs auth with TOKEVO_BASE_URL set to the \*web\* URL (e.g. https://app.example.com) so it can download the CLI binary, and load_tokevo_config() would re-apply that env value over the resolved API endpoint — persisting the wrong (web) host as api_endpoint. A login that cannot be persisted is a failed login — never report success for credentials that never reached disk.
- `saved_config.default_tags = previous.default_tags;`: Launch labels are the user's, not the credential's: a re-login keeps them, and the choice about the repository tag.

### `complete_login`

The whole post-credential pipeline: migrate config, acquire credentials, pick a model, persist, print next steps. `tokevo auth` and `tokevo auth-token` differ only in how credentials are acquired.

- `let credentials_lock = crate::organizations::lock().unwrap_or_else(|e| {`: Held while credentials are read, minted and saved; released before the readiness check and the optional Claude Code launch (see below).
- `if let Err(err) = save_tokevo_config(&saved_config) {`: Metadata is a cache — a failure here does not invalidate the login.
- `drop(credentials_lock);`: The credentials are on disk; the readiness reads below need no lock.
- `let cli = crate::band::current().cli_name();`: Login ends here and never launches an agent itself: a child launched from `auth` under an installer (`curl | bash`) had no usable terminal to pick a model and left orphaned sessions behind. Say what to run instead.

### `AGENT_GUIDES_URL`

The coding-agent guides, printed at the end of a login.

### `key_check_failure`

What a refused identity request says about the saved key: only 401 and 403 are about the key itself.

### `run_auth_logout`

- `let config = match load_saved_tokevo_config() {`: Operate strictly on the saved file: load_tokevo_config()'s env shortcut would hand us a synthetic config and writing that back would destroy the real saved credentials without revoking anything.

### `reacquire_for_launch`

Exposed for the launch flow's inline re-auth.

### `masks_keys_like_the_ts`

- `assert_eq!(mask_key("sk_live_abcdefghijklmnop"), "sk_live_...mnop"); // gitleaks:allow`: Fixture, not a credential (matches the shape the server mints).

### `relogin_tests`

Re-login over an existing saved config: what carries over, what migrates, and what a deprecated host or a broken file does to the flow.

### `fresh_reauth_keeps_the_saved_claude_preferences`

- `assert_eq!(`: And the value survives a plain reload.

### `carry_over_falls_back_to_the_seed_only_for_missing_fields`

A migration whose save failed leaves `previous` without the fills; the seed then supplies them, and set fields still win.

### `cached_organization_reauth_migrates_the_file_and_files_the_profile`

- `for (version, opt_in) in [(json!(3), None), (json!(5), Some(true))] {`: An older-version file, and a current one that opted in.
- `let profiles = profiles_of(&saved);`: `remember` ran on the migrated copy and filed this credential.

## completion.rs

Port of commands/completion.ts. The TS walked the commander tree with a hand-written generator; completions are regenerated on every shell startup via `eval "$(tokevo completion zsh)"`, so the script shape is not a frozen contract — clap_complete produces richer completions from the same tree.

### `run_completion`

- `let bin_name = name`: Default to the band's own command name so `eval "$(tokevo-stag completion zsh)"` completes `tokevo-stag`, not `tokevo`.

## config_cmd.rs

Port of commands/config-cmd.ts — `tokevo config show / set / claude / vscode`.

VS Code config helpers

config set-tag / clear-tag

### `merged_json_file`

The text of a VS Code file with `incoming` merged in: new keys are added, arrays gain the entries they lack, and everything already there, comments included, stays. `force` replaces the file.

### `write_generated_file`

Write a file derived from AGENTS.md, but not over one that says something else, unless it was generated here (`marker`) or `force` is given.

### `run_config_show`

- `println!();`: The model tiers are the config most worth seeing; the old screen omitted them entirely.
- `println!(`: 3000000 ms is a wall of digits; say what it means.
- `println!(`: "Nonessential: disabled" answered a question nobody asked; name the knob the way the setting names it.

### `launch_labels`

What a `tokevo launch` without `--tag`/`--capture` would send from this shell: `TOKEVO_TAG` over `default_tags`, and `TOKEVO_CAPTURE`.

### `run_config_set_tag`

Replace the saved `default_tags` with `values`, normalised exactly as the server will (comma lists split, lower-cased, shape-checked, sorted, ≤ 16). The saved file only: an env-synthesized config must never be written back.

### `claude_prompt_cache_label`

`config show`'s value for the Claude Code prompt-cache opt-in.

### `omp_cache_retention_label`

`config show`'s value for the omp cache-retention opt-in.

### `cache_opt_in_notes`

What each enabled cache opt-in costs, so the choice is visible where it is reviewed.

### `SETTABLE_KEYS`

The saved settings `tokevo config set` changes. Each is a boolean the launcher already reads: `claude_disable_nonessential_traffic` first, because its note is printed only for that one, and `repo_tag`; `claude_disable_experimental_betas` can join later.

### `NO_SAVED_CONFIG`

`config set` never creates a config: without a login there is nothing for the setting to belong to.

### `NONESSENTIAL_OPT_IN_COST`

What opting in gives up, per Claude Code 2.1.283. Shown in the help and after `config set … true`.

### `set_saved_setting`

Write one setting to the saved config file and nothing else.

The env-aware loader can return a synthetic config (the TOKEVO_API_KEY/TOKEVO_BASE_URL bypass), so this reads and writes the saved file directly. It holds the credentials lock across the load and the save, as the launcher re-auth does: `tokevo auth` holds that lock through the browser login and then saves a copy it read earlier, so an unlocked write made meanwhile would be lost. The lock creates the config directory and `credentials.lock`; a missing or unreadable `config.json` is reported and never created or rewritten.

- `if !config_file().exists() {`: The loader's missing-file error is an untyped string, so the file is checked here to give this command its own message.

### `START`

Equivalent of /# tokevo-config-start[\s\S]\*?# tokevo-config-end\n?/g.

### `run_config_claude`

- `let read_profile = || -> String {`: A profile that exists but cannot be read must never be overwritten — rewriting it from an empty string would destroy the user's shell config.
- `let cfg_file_path = config_file();`: The config path lands inside a shell profile that every new shell re-reads, so quote it the same way the env values are quoted rather than interpolating it into a double-quoted string — $HOME is not ours to assume is free of quotes, spaces or $.
- `let existing = read_profile();`: Remove any existing block, then append the new one.

### `configure_vscode`

- `let mut files: Vec<(PathBuf, String)> = Vec::new();`: Every merge comes before the first write, so a file that cannot be read stops the command with nothing changed.
- `if includes("copilot") {`: 3. .github/copilot-instructions.md (from AGENTS.md)
- `let agents_path = PathBuf::from("AGENTS.md");`: 4. .codex/AGENTS.md (copy for Codex CLI discovery)

### `env_logins_keep_the_default_and_ignore_the_setter`

- `assert!(plan.unset_env.iter().any(|key| key == FLAG));`: A shell export does not leak in either: the launcher unsets it.
- `let saved = crate::config::load_saved_tokevo_config().unwrap();`: The saved file carries the opt-in for non-env launches.

### `removes_the_tokevo_block_from_shell_profiles`

- `let doubled = "x\n# tokevo-config-start\nA\n# tokevo-config-end\ny\n# tokevo-config-start\nB\n# tokevo-conf...`: Multiple blocks are all removed (the TS regex was /g).

## log_toggle.rs

`tokevo disable-log` / `tokevo enable-log`: whether the CLI's own calls carry `X-Tokevo-No-Log: true`. The Tokevo server does not act on that header, so the commands say so instead of promising privacy.

### `NO_EFFECT`

What the header does not do, and what does it.

## orchestrate.rs

`tokevo orchestrate` — run the orchestrator; `orchestrate status` — inspect a session. Port of src/commands/orchestrate.ts (the Tokevo-config bridge plus the command surface; the TUI/REPL entry points did not survive).

### `bridge_tokevo_config`

Inject the Tokevo router env (base URL, auth, tuning) into every orchestrator profile that doesn't carry its own auth — the same unpinned env plan `tokevo launch claude` builds. Explicit profile model values override the plan's inherited-environment cleanup in the runner.

### `bridge_tokevo_config_with`

- `let pins_other_models = TOKEVO_CLAUDE_MODEL_ENV_KEYS.iter().any(|key| {`: The plan turns tool search on for Claude models only; a profile that pins another model keeps Claude Code's default.

### `strip_tokevo_claude_env`

`--default-claude`: strip only the Tokevo auth vars so the machine's own Claude auth is used; model env vars in profiles are preserved.

### `check_named_paths`

The paths the person named must exist before a session is created or resumed, so that a typing error is not taken for a new, empty run.

### `run_orchestrate`

- `if let Some(session) = &opts.session {`: Session selection: --session wins; --plan creates a fresh session and copies the plan in; otherwise a TTY gets the new/resume picker.
- `*headers = crate::launch::telemetry::merge_attribution_lines(headers);`: The run's tags ride next to its run id.

### `run_orchestrate_status`

- `if let Ok(text) = std::fs::read_to_string(runs_dir.join(METRICS_FILENAME)) {`: Legacy metrics.jsonl from TS-era sessions, when present.

## run.rs

`tokevo run`: a command and all its agents in one server run ([ADR-0038](../../../adr/0038-a-factory-run-has-one-budget.md)). What the command gets is in [run-command.md](../../../../tokevo-cli/docs/run-command.md).

### `begin`

An older server ignores a field it does not know, so a run without `budget_usd` in the answer means that nothing would stop it. The command is not started then.

### `settle`

Usage is written after the answer. The run is read until its number of requests has not changed for three seconds, or for six when it is still zero.

### `write_shims`

Only installed agents get a script. A factory looks for agents to decide what it can use, and `tokevo launch` would install one that is missing.

### `SHARED_FILE`

Zeroshot starts its agents with a short list of variables and drops the rest. A script that found its own folder only through a variable then started itself without end. The folder is therefore in the script, and the values are in a file next to it. A value that the agent did get wins over the file.

### `OWN_COMMANDS`

Factories ask an agent for its version or its login before they use it. These calls need no launch and no network.

### `restore_agents`

`agent` takes the folder out of its own `PATH`, or it would start itself. The real agent gets it back, so that an agent it starts is in the run too. `process::program_for` resolves the program first, because the child would look it up in the new `PATH`.

## status.rs

Port of commands/status.ts — `tokevo status`: local config plus live API, version, and upgrade probes.

### `Availability`

- `Refused,`: The server answered and refused this request (a 3xx or 4xx).

### `run_status`

- `let latest = match (&cli_version.latest_version, cli_version.update_available) {`: One line owns the whole update story: latest version, whether an upgrade applies, and what to type — the old screen said it three times ("Latest CLI", "Upgrade: yes", "Upgrade Note").
- `let config_source = if from_env {`: With the environment pair the saved file is not read at all; say so instead of printing a path that may not exist.
- `let model_cell = if active_model.trim().is_empty() {`: No default until a launcher asks for one; say so instead of a blank.
- `let (probe, api_version) = std::thread::scope(|scope| {`: Probe the API and its version in parallel (the TS Promise.all).
- `let reachable = if probe.reachable {`: Reachability, HTTP status and latency are one fact about one request — print them as one line instead of three rows.
- `let state = if probe.connected {`: connected = the probe got a 2xx; reachable-but-erroring is amber.
- `let server = match (&api_version.version, &api_version.environment) {`: Server version + environment (+ reload time) are one identity.

### `reports_upgrade_available_when_the_manifest_version_is_newer`

- `assert_eq!(result.current_version, CLI_VERSION);`: Compares against the real baked-in CLI version, so a published 99.0.0 is always an available upgrade.

## uninstall.rs

Port of commands/uninstall.ts — `tokevo uninstall [--force] [--purge]`.

### `remove_binary`

Remove the installed program. On Windows a running one can only be renamed; the file left behind is returned.

### `run_uninstall_with`

Returns the process exit code instead of exiting, for testability.

- `log_info("The following will be removed:");`: Show summary of what will be removed.
- `if !force {`: Prompt for confirmation unless --force.
- `let stopped = crate::lite::Install::open(paths.config_dir.join("lite"))`: `tokevo up` keeps its data in here: deleting a database under a running server leaves that server broken and unreachable.
- `if paths.config_file.exists() {`: The credentials go first. The binary is running, and Windows does not delete a running program, so what follows can leave files behind.
- `Err(_) if left_behind.is_some() => left_behind = Some(paths.config_dir.clone()),`: The Windows install lives in this directory.

### `the_config_goes_even_when_the_binary_cannot`

- `std::fs::create_dir(&paths.binary_path).unwrap();`: A directory in the binary's place cannot be removed as a file.

### `removes_binary_and_config_file_without_purge`

- `assert!(paths.config_dir.join("other.json").exists());`: Without --purge the rest of ~/.tokevo stays.

## update.rs

The self-update wire format: one binary per platform named `tokevo-<os>-<arch>` (`.exe` on Windows) plus a flat `manifest.json` (`version` and `sha256_<binary>` keys, see scripts/release/make-manifest.py), both served from the release source (src/release.rs). The install dirs (~/.local/bin, ~/.tokevo/bin on Windows) are fixed. On Windows `bin` is now a junction to the current release under ~/.tokevo/versions (see update/windows_layout.rs), so the path old binaries and PATH use still resolves. Port of commands/update.ts.

### `MANIFEST_TIMEOUT`

The manifest is a few hundred bytes; the pre-launch check reads it before every launch past the cooldown, so it must not hold the launch for long.

### `DOWNLOAD_TIMEOUT`

The binary download. The shared agent's connect and per-read limits (`http::CONNECT_TIMEOUT`, `http::IO_TIMEOUT`) catch a dead or stalled server; this caps a download that trickles in below them.

### `CliDownloadPlan`

- `pub sha256: String,`: Expected SHA-256 of the binary: the manifest's `sha256_<binary>` key. A manifest without one does not publish that binary.

### `resolve_update_binary_name`

Release asset name for a platform. The prod band keeps the frozen `tokevo-<os>-<arch>` names; the other bands prefix with their own command name (`tokevo-stag-linux-x64`), so one manifest can carry all three.

### `resolve_update_install_dir_for_band`

Windows installs live under the band's config dir (`~/.tokevo-stag/bin`); POSIX installs share `~/.local/bin` and differ by file name only.

### `resolve_installed_binary_path_for_band`

- `if windows && matches {`: A Windows binary running from its release directory is reached through the `bin` junction; updates and relaunches go through the junction too.

### `installed_binary_file_name`

`tokevo` / `tokevo.exe` for prod, `tokevo-stag` / `tokevo-stag.exe` for stag, …

### `save_launch_auto_update_state`

- `map.insert(`: Mirror the TS: null values are written explicitly (JSON.stringify keeps null, drops undefined) — but the TS only ever assigns strings or null from normalizeVersion; keep it simple and write what we have.
- `let _ = file`: Best-effort but durable: a torn cooldown file only re-triggers the update check, so failures stay silent.

### `release_number`

The version inside a release tag: prod stamps the binary and its manifest with the tag itself (`tokevo-v0.1.55`, see release.yml), the band workflows with the bare number. Anything else is returned unchanged.

### `compare_versions`

Compare dotted numeric versions; None when either side doesn't parse. Mirrors /^(\d+(?:\.\d+)+)(?:[-+].\*)?$/ — at least two numeric parts — after a release tag's `tokevo-[band-]` prefix.

### `parse`

- `let parts: Vec<&str> = numeric.split('.').collect();`: Anything after the numeric part must have been a -/+ suffix.

### `relaunch_updated_binary`

Re-exec the updated binary with the same args and mirror its exit code. The parent leaves terminal signals to the child (see process::hold_terminal_signals). Never returns.

- `"TOKEVO_SKIP_AUTO_UPDATE",`: The child is the updated binary re-running the same command; this guard stops it from auto-updating again (update→relaunch→update loop).

### `prepare_platform_binary`

Ad-hoc codesign a downloaded macOS binary. No-op elsewhere.

macOS refuses to run a downloaded binary carrying the quarantine attribute, and arm64 requires \*a\* signature, so the fresh download is stripped and ad-hoc signed. No entitlements: the Bun build needed a JIT/W^X set (allow-jit, allow-unsigned-executable-memory, …) for its JavaScript engine; the Rust binary needs none of them and granting them would weaken the process for nothing. install.sh does exactly the same thing.

### `install_downloaded_binary`

Install the already-downloaded `<binaryPath>.tmp` over the binary and return the path new runs use. Unix: chmod + codesign + atomic rename. Windows: a new release directory behind the `bin` junction ([`windows_layout`]), or for a binary outside the managed layout a rename of the running exe aside; either way the new binary has answered `--version` with `version` before this reports success.

- `return install_windows_binary(install_dir, binary_path, downloaded, version);`: Never create `bin` here: on Windows it is a junction the layout creates or migrates itself.

### `install_windows_binary`

- `_ => {`: Installed somewhere of the user's choosing: replace it in place.

### `windows_layout_for`

The managed Windows layout whose `bin` is `install_dir`.

### `download_path_for`

Where to write the download that [`install_downloaded_binary`] installs: next to the binary, except in the managed Windows layout, where `bin` is a junction another update may retarget before this one takes the lock.

### `tmp_download_path`

- `os_string.push(format!(".{}.tmp", std::process::id()));`: Two updates at once must not write the same file.

### `parse_cli_manifest`

The SHA-256 the manifest publishes for `binary_name` (key `sha256_<binary_name>`). A manifest is the only thing that says a binary exists, and it always carries the checksum with it, so an entry-less manifest is an error rather than an unverified install.

### `verify_downloaded_binary`

Verify the download against the manifest's published SHA-256, removing it on a mismatch.

### `download_cli_binary_to_file`

- `file.sync_all().map_err(|err| err.to_string())`: flush() on a File is a no-op: without sync_all the binary is still only in page cache when it is renamed over the running executable, so a crash in between can leave a truncated tokevo that the updater itself can no longer repair.

### `should_skip_auto_update_from_env`

Whether the pre-launch auto-update should be skipped based on the environment.

- `TOKEVO_SKIP_AUTO_UPDATE=1` — set on the relaunched child so it never tries to update again (prevents an update→relaunch→update loop).
- `TOKEVO_DISABLE_AUTO_UPDATE=1` — user opt-out (managed installs, CI, etc.).
- `BUN_TEST` / `NODE_ENV=test` — never auto-update inside a test runner.

### `AutoUpdateOutcome`

What the pre-launch auto-update did. There is deliberately no "Restarted" outcome: a direct install ends in `relaunch_updated_binary`, which is typed `-> !` and exits the process, so control never comes back here to report it.

### `maybe_auto_update_before_launch`

Transparent pre-launch self-update behind a 6-hour cooldown. A newer binary is installed and re-executed (never returns in that case); on Windows the relaunch goes through the retargeted `bin` junction.

The check reads the release source (`crate::release`), never the gateway.

### `auto_update_for_unknown_launch`

The same update, past the cooldown: for a launch this binary cannot serve (an agent added in a later release), where waiting out the cooldown would only refuse it. Still a no-op when no newer version is published, and the relaunched child skips it like any other (`TOKEVO_SKIP_AUTO_UPDATE`).

### `run_update`

`tokevo update` — explicit self-update.

`force` skips the never-downgrade guard, for the one case where installing what the manifest currently serves is the point: repairing a corrupted install, or deliberately stepping back to a rolled-back release.

- `match plan`: Never downgrade unless asked to. maybe_auto_update_before_launch has always gated on Ordering::Less, but this path — the command users actually run — installed whatever the manifest served, in the TS original too. A manifest can legitimately be behind the installed binary: a stale CDN edge, a cached response, or a release that was rolled back. Silently reinstalling an older binary there is the one outcome nobody asked for, and it is what made the rollback story ("re-release with a higher version and everything upgrades onto it") only half true.
- `_ => {}`: An unparseable or absent manifest version tells us nothing, so fall through and install rather than refusing to update at all.
- `log_info(`: The running process keeps its own release directory.

### `resolves_installed_binary_paths`

- `assert_eq!(`: Prefers the running executable when it already is the binary.
- `assert_eq!(`: Falls back to the install dir when running under a different name.
- `assert_eq!(`: A Windows binary inside its release directory updates through `bin`.
- `assert_eq!(`: One installed elsewhere is updated where it is.

### `rejects_manifests_without_the_binary`

- `let err = parse_cli_manifest(`: A malformed checksum is no checksum.

### `version_helpers_normalize_and_compare`

- `assert_eq!(`: Multi-part release versions (99.0.0.102) compare correctly.

### `release_tags_compare_by_their_number`

- `assert_eq!(`: Prod stamps the binary and its manifest with the tag itself.

### `manifest_and_binaries_follow_redirects_to_a_separate_asset_origin`

- `let checksum = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9";`: GitHub Releases answers `latest/download/<name>` with a redirect to its asset CDN.

### `verifies_manifest_checksums`

- `assert!(!path.exists());`: A failed verification removes the poisoned download.

### `the_update_guard_only_admits_a_strictly_newer_manifest`

The rollback story ("re-release with a higher version and everything upgrades onto it") only holds if nothing installs backwards. The auto-update path always gated on Less; `tokevo update` did not, in TS or in the first Rust port, so a stale or rolled-back manifest could silently reinstall an older binary over a newer one.

- `assert_eq!(compare_versions("2.6.0", "2.6.0"), Some(Ordering::Equal));`: Same or older: refuse (unless --force).
- `assert_eq!(compare_versions("2.6.0", "not-a-version"), None);`: Unparseable tells us nothing, so the caller falls through to install rather than refusing every update.

### `band_binaries_carry_their_own_asset_names`

- `assert_eq!(`: prod is the frozen contract

### `band_installs_are_isolated_on_disk`

- `assert_eq!(`: POSIX shares ~/.local/bin and differs by file name only
- `let dir = Path::new("/home/me/.local/bin");`: a stag exec path is recognised as the installed binary; a prod one is not

### `host_installed_binary_path`

Off Windows the path is resolved first: macOS reports the link that was run, and an update must replace the binary behind it.

## usage.rs

Port of commands/usage.ts — `tokevo usage` and `tokevo usage limits`.

### `amount_line`

- `let bar = panel::meter(used + reserved, limit, 15);`: The meter carries the at-a-glance answer (how close to the limit, reservations included); the numbers carry the detail.

### `format_usage_summary`

Renders totals, cost, and the per-model breakdown from a /v1/usage/me response. Public for tests.

- `let name_width = by_model`: Ragged "model: N tokens, M requests, $X" lines become a table: the name column sized to the longest model, numbers right-aligned, and a meter showing each model's share of total estimated cost.

### `fetch_usage_limit_status`

- `if let Value::Object(map) = &mut data {`: Normalize the shape like the TS did.

### `format_usage_limit_status`

- `lines.push(format!(`: The verdict belongs in the headline, not four rows down.

### `currency_formatting_is_uniform`

One money formatter for the whole CLI (ui::panel::money): two decimals from a dollar up, extra precision only below a dollar — the old pair of formatters printed $13.90 and $0.4100 in the same breakdown.
