# Tokevo CLI

Agent launcher work: [complete launch reference](docs/launch-command.md).

Command-line tool for the Tokevo AI API router — authentication, token usage,
router configuration, and launchers that point local coding agents (Claude Code,
Codex CLI/App, OpenCode, DeepSeek Harness, Copilot CLI, Droid,
Oh My Pi, Jan Agent, Claude Cowork and legacy Pi) at your Tokevo endpoint.

## Run Tokevo locally

`tokevo up` runs Tokevo Lite on Linux or macOS without Docker and prints a working API key;
`tokevo down` stops it and `tokevo admin` configures it. `tokevo up --help` has the options and
[the deployment guide](../docs/deployment.md#without-docker) says what it installs where.

## Organizations and credentials

`tokevo auth` asks for the paying organization when you have more than one.
Use `tokevo org list`, `tokevo org current`, and `tokevo org switch <name-or-id>`
(or `tokevo switch`) to select a saved organization. `auth --org <id>` requests
one during login; unattended `auth-token --stdin --org <id>` is also supported.
The `tokevo-stag` and `tokevo-dev` commands have the same behavior in their own
configuration directories.

Switching reuses a valid saved key and affects new launches. Already running
clients keep their original payer. Extra keys or servers share organization,
user and upstream capacity limits. `auth logout` removes the current profile;
other organization profiles remain saved. See the [credential and capacity
contract](../tokevo-services/docs/architecture/cli-credentials-and-capacity.md)
for recovery, server settings and rollout.

## Insights MCP

For read-only analytics access from an MCP client, use `tokevo mcp login` and
`tokevo mcp serve`. OAuth grants are organization-bound and stored in the OS
credential store, independently of inference keys. See [Insights MCP](docs/insights-mcp.md)
for configuration, email requirements, permissions and revocation.

## Install

```bash
curl -fsSL https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.sh | bash
                                  # or use the local build at tokevo-cli/dist/
tokevo auth                      # Browser-approval login (approve a code in your browser)
tokevo auth-token                # Or: paste an access token, for servers / restricted networks
```

On Windows:

```powershell
iwr -useb https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.ps1 | iex
```

Both installers download from the **release source**: the latest
[GitHub Release](https://github.com/locnguyen1986/tokevo/releases) of `locnguyen1986/tokevo`
by default, or the URL in `TOKEVO_RELEASES_URL` (`--releases-url` / `-ReleasesUrl`)
when you mirror the binaries or serve them from your own web app. A release source is
a directory URL serving `manifest.json` and one binary per platform
(`tokevo-linux-x64`, `tokevo-linux-arm64`, `tokevo-darwin-arm64`,
`tokevo-darwin-x64`, `tokevo-windows-x64.exe`). `tokevo update`, the pre-launch
auto-update and `tokevo status` read the same variable. They check the download
against the `sha256_<binary>` entry in the manifest and refuse to install a binary
that does not match, or one the manifest does not list. They print only what a user
needs (`Installing Tokevo...`, `Downloaded and verified`); `TOKEVO_DEBUG=1` adds
the release source and hash. `--api-url` chooses the API to sign in to (the default is
the local stack, `http://localhost:8080`), and `TOKEVO_SKIP_AUTH=1` installs without
running `tokevo auth`. `install.sh` prints the `export PATH=…` line for the current shell,
which `curl | bash` cannot change; `install.ps1` updates the running session.

On Windows a running `tokevo.exe` cannot be overwritten, so each release is
installed in its own `%USERPROFILE%\.tokevo\versions\<release>` directory and
`%USERPROFILE%\.tokevo\bin` (the PATH entry) is a directory junction to the
current one. `tokevo update`, the pre-launch auto-update and `install.ps1` all
check that the new binary reports the published version, then move the
junction; sessions already running stay on their version until they exit, and
unused releases are removed by a later update. The first update of an older
install moves its `bin` files into `versions\legacy-*`; if Windows refuses
(for example a shell is sitting in that directory), the running exe is renamed
aside and replaced instead, and a later update migrates it. The implementation
is `src/commands/update/windows_layout.rs`.

`tokevo auth` does not ask for a default model. After approval it runs a read-only
readiness check (models available, spendable credits with a billing link when an
enforced wallet is empty or frozen, installed Claude Code), then prints the
commands to start an agent and a link to the coding-agent guides. It never
launches an agent itself: a child started from `auth` under an installer had no
usable terminal to pick a model and left orphaned sessions. `TOKEVO_DEBUG=1` also
shows the API key suffix, the config path and launch bookkeeping steps, which a
normal run keeps quiet.

Agents that need a saved model (OpenCode, Pi and the external agents except Claude Cowork) ask for one on
their first interactive launch and save it; Codex CLI keeps its own selection. The
pick never blocks a launch: without a terminal or a readable catalog the launch
continues as before, and agents that require a model stop with
`Select a model with --model <catalog-id>`.

Claude launches reconcile the active Claude Code installation to the version in
the server manifest and verify the installed version before reporting success.
On Windows, the native installer runs directly in Windows PowerShell with its own
module path, including when Tokevo was started from PowerShell 7.

### Environments: `tokevo`, `tokevo-dev`, `tokevo-stag`

One binary serves three deployment bands, and the band is the only thing that
differs between them (`src/band.rs`):

| command        | API                          | web                       | config dir        |
|----------------|------------------------------|---------------------------|-------------------|
| `tokevo`      | `http://localhost:8080`       | `http://localhost:3001`   | `~/.tokevo`      |
| `tokevo-dev`  | `https://api-dev.example.com` | `https://dev.example.com`  | `~/.tokevo-dev`  |
| `tokevo-stag` | `https://api-stag.example.com`| `https://stag.example.com` | `~/.tokevo-stag` |

Each band keeps its own `config.json` (API key, endpoint, model), orchestrator
state and, on Windows, its own `bin/` for self-update, so `tokevo-stag launch claude`
cannot pick up a prod key and `tokevo auth` never overwrites a staging login. The
band is resolved once per process, first match wins: the `TOKEVO_BAND` env var
(`prod` | `dev` | `stag`), then an explicit `tokevo-dev` / `tokevo-stag` binary
name, then the band compiled in at build time (`TOKEVO_CLI_BAND`, see `build.rs`),
then prod. A bare `tokevo` name is not an explicit choice, so a plain local build
renamed to `tokevo-stag` targets the stag band; `make build-band BAND=stag`
produces exactly that (`dist/tokevo-stag`). Every URL above is a default, not a
requirement: the plain `tokevo` targets the self-hosted local stack, and any other
deployment is chosen at run time with `TOKEVO_BASE_URL` (with `TOKEVO_API_KEY`) or
`tokevo auth --api-url <gateway>`; an unrecognised `http(s)` host is used as given
(a leading `api.` label is dropped to find the web app). The dev and stag hosts are
`example.com` placeholders: set your own in `src/band.rs` if you operate such
environments.

`install.sh` / `install.ps1` (in `tokevo-web/public/`, also served by the web app at
`/install.sh` and `/install.ps1`) install the plain `tokevo` binary; with
`TOKEVO_BAND=dev|stag` they install `tokevo-dev` / `tokevo-stag` from a release
source that publishes those assets (`tokevo-stag-linux-x64`). The public release
publishes only the plain binaries. A web build can stamp a different default release
source into the served installers with `TOKEVO_INSTALLER_RELEASES_URL`.

### Releasing

Releases are cut from tags: bump `version` in `Cargo.toml`, merge, then push a tag
`v<version>` (for example `v2.6.0`). `.github/workflows/release.yml` builds the five
binaries and the four Lite bundles, runs `tokevo up` from each bundle, writes `manifest.json` (the `version` and one `sha256_<binary>` key per
asset, see `scripts/release/make-manifest.py`) and `SHA256SUMS`, and publishes a GitHub
Release with them. A tag with a suffix (`v2.7.0-rc.1`) is a prerelease, which
`releases/latest` never serves.

Claude routing uses a private per-run settings overlay, so concurrent bands do
not rewrite a shared global settings file. Desktop profiles persist until restored.
`tokevo launch claude-desktop` uses native `/v1/models` discovery with no model
override; select an eligible Claude model in the app after fully reopening it.

## Documentation

Complete command reference, options, and workflows: see [SKILL.md](SKILL.md).

`tokevo launch claude` resets the model to Claude Code's default for the session
using Claude's `--model default` reset value. It ignores saved
Tokevo model defaults and clears inherited model overrides, including tier,
subagent, custom-model and model-context settings. Claude Pool credentials are
selected by the server when eligible; no pool credential is sent to the CLI.
Context-window and compaction overrides (including the saved 80% threshold) apply
only to explicit Tokevo model launches. Ordinary Claude/Pool launches clear both
overrides and leave compaction to Claude Code; their launch output and advanced
settings omit the catalog context/compaction controls.

Use `tokevo launch claude --model <catalog-id>` (exact ids, short forms and family
prefixes resolve against the catalog) or `--model-selection` to explicitly configure
Tokevo models. `tokevo launch` takes only an agent name as its tool; the retired
`tokevo launch <model-slug>` form now fails with "Unknown tool". Catalog agent presets
(`minimax`, `research`, `preview`, `qa`) also pin models; `--agent-type claude` does
not. `tokevo config claude` follows the same rule: shell setup pins models only
with `--model-selection`. Orchestration leaves models unpinned unless its profiles
explicitly configure them.

Routed Claude sessions set `ANTHROPIC_AUTH_TOKEN` and clear `ANTHROPIC_API_KEY` to
avoid conflicting authentication. Saved Claude Code preferences are not edited;
Pool launches override them for the session, including when resuming. An explicit
per-run choice after `--` is preserved, e.g. `tokevo launch claude -- --model haiku`.
The server still needs a route for the resulting default or explicitly chosen model.
Anthropic providers can [discover and synchronize verified native routes](../tokevo-services/docs/reference/claude-native-models.md)
using server-held Pool credentials and an approved price feed.
Ordinary launches use native routing when the server advertises it on `/v1/models`.
Otherwise an interactive terminal offers the Tokevo catalog, grouped by vendor with
display names, context windows and an `alias` tag, highlighting the saved
default if it is present. Your choice applies only to this session and pins all
model tiers and subagents. Noninteractive launches need an explicit `--model`.
Authentication/network failures and an empty catalog still stop launch with recovery
guidance. Explicit catalog launches and native Claude authentication remain available.
Ordinary `tokevo config claude` performs the same check before writing shell
exports; explicit `--model-selection` and removal do not require native routing.
The multi-agent orchestrator (`tokevo orchestrate`) has its own reference at
[docs/orchestrate-command.md](docs/orchestrate-command.md).

That file is the authoritative reference and is kept in sync with [src/cli.rs](src/cli.rs).

### Quick links inside [SKILL.md](SKILL.md)

| Section | Covers |
|---------|--------|
| Authentication & Setup | `tokevo auth`, `tokevo auth-token`, `tokevo status`, `tokevo version`, `tokevo update`, `tokevo uninstall` |
| Authentication & Setup (local install) | `tokevo up`, `tokevo down`, `tokevo admin` |
| Launch AI Agents | `tokevo launch claude / codex / opencode / pi / …` with `--model <id>` for a catalog model (routed through Tokevo; `--native` for local Claude auth) |
| Usage & Logging | `tokevo usage`, `tokevo usage limits`, `tokevo enable-log`, `tokevo disable-log` |
| Configuration | `tokevo config show / set / set-tag / clear-tag / claude / vscode` |
| Shell Completions | `tokevo completion zsh / bash` |

## Develop

The CLI is a single Rust binary crate (the toolchain is pinned by
`rust-toolchain.toml`; rustup installs it automatically).

```bash
cd tokevo-cli
cargo build --release   # target/release/tokevo (~3 MB static-friendly binary)
cargo test              # unit + integration tests
cargo clippy --all-targets -- -D warnings
make build              # copies the host binary into dist/
```

Release binaries are built from source with `make build` /
`cargo build --release` (`tokevo-cli-ci.yml` runs fmt, clippy and tests; the
release workflow builds the five platform binaries, see Releasing). The
self-updater downloads the binary named in the release manifest from the release
source, and checks its SHA-256. The binary names, manifest keys and
`~/.tokevo/config.json` layout are wire contracts with every CLI already
installed (on macOS/Linux self-update replaces the binary in place; on Windows
`bin` stays the same path, now a junction to the current release).

## License

MIT; see the repository
[LICENSE](../LICENSE) and [NOTICE](../NOTICE).

See the [Windows client validation matrix](docs/windows-client-validation.md)
for installed versions, launcher fixes and remaining API/account requirements.
Package installation and configuration checks alone do not certify an integration.

Desktop relaunch and restore preserve unrelated Codex settings and Claude desktop
preferences. Conflicting managed routing/credential settings still require
reconciliation; keep restore journals and backups private. Codex App resolves its
saved default against the available catalog, just like an explicit model. Existing
tasks may retain their own model ID; use the full catalog ID or start a new task.
