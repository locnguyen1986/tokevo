# Tokevo CLI

`tokevo` signs in to a Tokevo deployment, launches coding agents against it, reports usage, and can run Tokevo Lite on your machine without Docker.

## Quick start

```bash
curl -fsSL https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.sh | bash
tokevo auth                 # approve a code in your browser
tokevo launch claude        # or codex, opencode, copilot, ...
tokevo usage
```

On Windows:

```powershell
iwr -useb https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.ps1 | iex
```

No deployment yet? `tokevo up` runs Tokevo Lite on Linux or macOS and prints a working API key; `tokevo down` stops it and `tokevo admin` configures it. [Without Docker](../docs/deployment.md#without-docker) says what it installs where.

## Commands

| Command | What it does |
|---|---|
| `tokevo auth`, `auth-token`, `auth logout` | Browser login, login with an access token (servers, restricted networks), logout |
| `tokevo org list / current / switch` | Choose the paying organization |
| `tokevo alias <name>` | Another name for the command, such as your company's |
| `tokevo status`, `version`, `update`, `uninstall` | State of the login and the install |
| `tokevo launch <tool>` | Start a coding agent through Tokevo |
| `tokevo usage`, `usage limits` | Token usage and limits |
| `tokevo config show / set / set-tag / clear-tag / claude / vscode` | Saved settings and shell or editor setup |
| `tokevo mcp login / serve / forget` | Read-only analytics for MCP clients |
| `tokevo run -- <command>` | Run a software factory or any command with one budget and one cost |
| `tokevo orchestrate` | Run a plan through several Claude Code agents |
| `tokevo up / down / doctor / admin` | Tokevo Lite on this machine; `doctor --fix` repairs it |
| `tokevo connect` | Share a model that runs on this computer through Tokevo, without opening a port |

`tokevo --help` has every command. [SKILL.md](SKILL.md) is the full reference with options and workflows.

## Documentation

| Document | Covers |
|---|---|
| [Launch reference](docs/launch-command.md) | `tokevo launch` for every tool: models, tags, offline check, restore, Windows |
| [Claude Code](docs/claude-code.md) | Model selection, saved preferences, version pin, use against a local stack |
| [Claude Desktop (Cowork)](docs/claude-cowork.md) | Desktop profile, model discovery, restore |
| [Codex CLI](docs/codex-cli.md), [Codex App](docs/codex-app.md) | Provider settings, retries, credentials, restore |
| [Copilot CLI](docs/copilot.md), [DeepSeek Harness](docs/deepseek-harness.md), [Droid](docs/droid.md), [Jan Agent](docs/jan.md), [Oh My Pi](docs/oh-my-pi.md), [OpenCode](docs/opencode.md) | One guide per client |
| [Attribution](docs/attribution.md) | Client name, launch id and tag headers per client |
| [Insights MCP](docs/insights-mcp.md) | OAuth login, the stdio bridge, permissions |
| [Run](docs/run-command.md) | `tokevo run`: what a wrapped command gets, budget, report |
| [Orchestrate](docs/orchestrate-command.md) | Pipeline, sessions, flags, hooks |

Two agent skills are compiled into the binary, so changing either changes the program:

- [`skills/tokevo_cli/SKILL.md`](skills/tokevo_cli/SKILL.md) is installed into Claude Code and Codex by `tokevo launch` (`src/skills.rs`).
- [`SKILL.md`](SKILL.md) is the `tokevo_cli` skill given to orchestrator agents (`src/orchestrator/embedded.rs`).

## Login and organizations

`tokevo auth` asks for the paying organization when you have more than one; `--org <id>` chooses it, also for `auth-token --stdin`. `--team <id>` puts the key in a team; a key's team is fixed, so this makes a new key even when a saved one is valid. Logging in again keeps the saved preferences. It does not ask for a default model and never launches an agent. After approval it checks models, spendable credits and the installed Claude Code, then prints the commands to start an agent.

`tokevo org switch <name-or-id>` (or `tokevo switch`) reuses a valid saved key and affects new launches; running clients keep their original payer. `auth logout` removes the current profile only. See the [credential and capacity contract](../tokevo-services/docs/architecture/cli-credentials-and-capacity.md).

## Configuration

Settings live in `~/.tokevo/config.json`. `TOKEVO_API_KEY` with `TOKEVO_BASE_URL` (the gateway origin) replaces it for one process.

| Variable | Effect |
|---|---|
| `TOKEVO_RELEASES_URL` | Release source for the installers, `tokevo update` and `tokevo status` |
| `TOKEVO_DISABLE_AUTO_UPDATE=1` | No self-update check before a launch |
| `TOKEVO_CLI_COMMAND=<name>` | Installers: also add this name for the command, as `tokevo alias` does |
| `TOKEVO_SKIP_AUTH=1` | Installers: do not run `tokevo auth` |
| `TOKEVO_DEBUG=1` | Show the release source, hashes, config path and launch steps |
| `TOKEVO_BAND` | `prod`, `dev` or `stag`; see below |

### Bands

One binary serves three deployments (`src/band.rs`):

| Command | API | Web | Config directory |
|---|---|---|---|
| `tokevo` | `http://localhost:8080` | `http://localhost:3001` | `~/.tokevo` |
| `tokevo-dev` | `https://api-dev.example.com` | `https://dev.example.com` | `~/.tokevo-dev` |
| `tokevo-stag` | `https://api-stag.example.com` | `https://stag.example.com` | `~/.tokevo-stag` |

Each band keeps its own config, orchestrator state and, on Windows, its own `bin/`, so a staging launch cannot pick up a production key. The first match wins: `TOKEVO_BAND`, an explicit `tokevo-dev` or `tokevo-stag` binary name, the band compiled in (`TOKEVO_CLI_BAND`, `make build-band BAND=stag`), then prod.

The URLs are defaults. Choose another deployment with the environment pair or `tokevo auth --api-url <gateway>`; an unrecognised host is used as given, with a leading `api.` dropped to find the web app. On `localhost` the port you give is the API's, and the login page is looked up: Tokevo Lite serves the web app on the API's own port, the multi-container stack on 3001. When neither answers, the command says so. The dev and stag hosts are placeholders: set your own in `src/band.rs` if you operate such environments.

### Proxies and certificates

Requests use `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY`; requests to `localhost` never go through a proxy. HTTPS trusts the operating system's certificate store plus the built-in Mozilla roots. `SSL_CERT_FILE` or `SSL_CERT_DIR` replaces the system store, for example with a company's own authority.

## Install and update

The installers and the updater read a **release source**: a directory URL serving `manifest.json` and one binary per platform (`tokevo-linux-x64`, `tokevo-linux-arm64`, `tokevo-darwin-arm64`, `tokevo-darwin-x64`, `tokevo-windows-x64.exe`). The default is the latest [GitHub Release](https://github.com/locnguyen1986/tokevo/releases). Set `TOKEVO_RELEASES_URL` (`--releases-url` / `-ReleasesUrl`) for a mirror. They refuse a binary that does not match its `sha256_<binary>` entry in the manifest, or that the manifest does not list.

`--api-url` chooses the API to sign in to. `install.sh` prints the `export PATH=...` line for the current shell, which `curl | bash` cannot change; `install.ps1` updates the running session. With `TOKEVO_BAND=dev|stag` they install that band's binary from a source that publishes it; the public release has only the plain binaries. The web app also serves both scripts, and a web build can stamp in another default source with `TOKEVO_INSTALLER_RELEASES_URL`.

### Check where a download came from

The checksums show that a file arrived whole. The build attestation shows that this repository's release workflow built it, and from which commit. Check a file from the [release page](https://github.com/locnguyen1986/tokevo/releases) with the [GitHub CLI](https://cli.github.com):

```bash
gh release download --repo locnguyen1986/tokevo --pattern tokevo-linux-x64
gh attestation verify tokevo-linux-x64 --repo locnguyen1986/tokevo \
  --signer-workflow locnguyen1986/tokevo/.github/workflows/release.yml
```

It exits with an error when the file does not match. The same command works for the Lite bundles, `manifest.json`, `SHA256SUMS` and the SBOM. Releases up to 3.1 have no attestation. The installers, `tokevo update` and `tokevo up` check the checksum only.

`tokevo-sbom.spdx.json` lists the Go, Rust and npm dependencies of the release in SPDX format. It does not list the PostgreSQL inside the Lite bundles.

On Windows a running `tokevo.exe` cannot be overwritten. Each release goes into `%USERPROFILE%\.tokevo\versions\<release>`, and `%USERPROFILE%\.tokevo\bin` (the PATH entry) is a directory junction to the current one (`src/commands/update/windows_layout.rs`). Running sessions keep their version, and a later update removes unused releases. An install that predates this layout is moved into `versions\legacy-*` on its first update; if Windows refuses, the running exe is replaced in place and a later update migrates it.

## Develop

The CLI is one Rust crate; `rust-toolchain.toml` pins the toolchain.

```bash
cd tokevo-cli
cargo build --release   # target/release/tokevo
cargo test
cargo fmt --check
cargo clippy --all-targets -- -D warnings
make build              # copies the host binary into dist/
```

The binary names, manifest keys and `config.json` layout are contracts with every CLI already installed.

### Release

Change `version` in `Cargo.toml` and merge: **merging a new version to `main` publishes it**. `.github/workflows/release.yml` builds the five binaries and the four Lite bundles, runs `tokevo up` from each bundle, and publishes a GitHub Release with `manifest.json` (`scripts/release/make-manifest.py`), `SHA256SUMS`, a list of dependencies (`tokevo-sbom.spdx.json`) and a [build attestation](#check-where-a-download-came-from) for every file. It creates the tag `v<version>` last, so a failed build leaves nothing behind and can be run again. A version that already has a tag is not released again. You can also push the tag yourself, for example to sign it: do that before the version reaches `main`. A version with a suffix (`3.1.0-rc.1`) is a prerelease, which `releases/latest` never serves.

MIT licensed; see [LICENSE](../LICENSE) and [NOTICE](../NOTICE).
