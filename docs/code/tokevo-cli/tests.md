# tokevo-cli/tests

## config_set.rs

`tokevo config set`: the persistent Claude Code nonessential-traffic opt-in. It writes only the saved file, under the credentials lock, and never creates or rewrites a config it cannot read.

### `set_writes_the_saved_file_and_survives_a_reload`

- `assert_eq!(saved["api_key"], "saved-fixture");`: Nothing else in the file moves.

### `set_under_the_env_login_still_writes_only_the_saved_file`

- `assert_eq!(saved["api_key"], "saved-fixture");`: The env-synthesized config never reaches disk.

### `set_without_a_saved_config_creates_none`

- `let mut entries: Vec<String> = std::fs::read_dir(home.path().join(".tokevo"))`: The lock itself creates the directory and its lock file; nothing else.

## launch_check.rs

### `an_unknown_word_fails_fast_with_the_hint_and_writes_nothing`

- `for word in ["minimax", "minimaxai/minimax-m2.7", "foobar", "jan"] {`: A model name is no longer a tool: `tokevo launch <model>` was retired in favour of `tokevo launch claude --model <model>`. Nor is bare `jan`, which would also name the Jan desktop app: Jan Agent is `jan-agent`.
- `let listener = TcpListener::bind("127.0.0.1:0").unwrap();`: Any API call would land here; the listener must stay untouched.

### `codex_app_unknown_model_has_one_strict_error_before_settings_writes`

- `stream.set_nonblocking(false).unwrap();`: Windows hands the listener's non-blocking mode on to the accepted socket, where a read before the bytes fails.
- `if !String::from_utf8_lossy(&request[..n]).starts_with("GET /v1/models ") {`: The launch's other reads (organization features, identity) run alongside the catalog and may arrive first; they are answered 404 and read as OFF.
- `assert_eq!(`: Codex App's input is a model (explicit or saved), never a tool.

## launch_network.rs

What `tokevo launch claude` asks the network before Claude Code starts: one `GET /v1/models` shared by every step that needs the catalog, and the organization-features read alongside it. A fake `claude` on PATH records how it was started instead of running anything; a fake `codex` does the same for `tokevo launch codex` and counts its `--version` probes.

### `Seen`

- `auth_me_delay: Option<std::time::Duration>,`: Make `/auth/me` answer only after this long.

### `serve`

A keep-alive mock of the few Tokevo routes a launch reads.

### `Fixture::without_user_id`

A login that never cached its user id: the launch asks `/auth/me`.

### `Fixture::launch_with`

- `.env("TOKEVO_CLAUDE_VERSION", PINNED)`: An explicit pin: no manifest request to the public site.

### `a_router_launch_reads_the_model_list_once`

- `assert_eq!(seen.count("/v1/models"), 1, "{:?}", seen.requests);`: The access probe and the native-routing probe used to make one request each; they now share it.

### `a_model_launch_takes_the_context_window_from_the_same_listing`

- `assert_eq!(seen.count("/v1/models"), 1, "{:?}", seen.requests);`: The catalog row 404s, so the metadata hydrate falls back to the model listing: the probe's answer, not a new request.

### `tool_search_is_turned_on_for_claude_models_only`

- `let fixture = Fixture::new();`: A pinned catalog model outside Claude keeps Claude Code's default.

### `a_codex_launch_probes_codex_once_and_asks_each_route_once`

- `assert_eq!(fixture.codex_version_probes(), 1);`: One `codex --version` answers both "is it installed" and "which version"; it used to run twice.
- `assert_eq!(fixture.saved_user_id().as_deref(), Some("7"));`: The identity read still caches the user id for the next launch.

### `a_slow_identity_read_is_bounded_and_never_blocks_the_launch`

- `assert!(`: The read gives up at its own deadline (5 s), not the transport's 60 s.

### `launch_timing_reports_phases_only_when_asked`

- `assert!(`: Phase names and durations only: never the key or the endpoint.

## native_claude_smoke.py

### `check`

- `"ANTHROPIC_MODEL": saved, "ANTHROPIC_DEFAULT_OPUS_MODEL": saved,`: Deliberately inherited stale values must be cleared by Tokevo.

## orchestrate.rs

`tokevo orchestrate` end to end, with a shell script in place of Claude Code: what is reported as verified, what a stop keeps, and that no agent work is thrown away.

### `stack`

`agent` is a shell script body run in the agent's work directory with the prompt in `$PROMPT` and the task id in `$TASK`. `batches` gives each task's batch number: task `1.<n>` is the n-th.

### `a_check_that_keeps_failing_fails_its_task_and_fixes_do_not_pile_up`

- `std::fs::write(stack.repo.join("ok"), "").unwrap();`: Once the check passes, the task is verified and its old fixes are gone.

## tls_trust.rs

HTTPS against a private certificate authority, and proxies, with the real binary: `tokevo auth status` reports "Could not reach" for a failed TLS handshake and a verdict on the key once the server answered.

### `certificates`

A CA made for this test and a server certificate it signed.

### `a_private_authority_is_trusted_once_the_machine_names_it_and_loopback_skips_the_proxy`

- `.env("HTTPS_PROXY", "http://127.0.0.1:1");`: Nothing listens here, so a proxied request fails.

## windows_self_update.rs

`tokevo update` on Windows, run by the real binary from an install that predates the versioned layout. The running exe is locked, so this is the case the old deferred PowerShell replace silently failed: the update must migrate `bin` into a junction, point it at a new release directory that answers `--version`, and do the same again from the junction.

### `serve`

Serve the manifest and the binary as a release source, on a free loopback port; the CLI is pointed at it with TOKEVO_RELEASES_URL. Returns its URL.

### `update_migrates_a_legacy_install_and_then_retargets_the_junction`

- `std::fs::create_dir_all(&bin).unwrap();`: An install from before the layout: a real bin directory with the exe and an npm-era wrapper, and a saved config.
- `let second = run(`: Again, now running through the junction: the running release stays, the junction moves to a fresh directory, the legacy copy is reaped.

### `install_ps1_retargets_a_junction_in_place`

install.ps1 retargets an existing junction in place through an Add-Type helper. Run that function from the shipped script in Windows PowerShell 5.1, the shell `iwr | iex` installs use, against a real junction.
