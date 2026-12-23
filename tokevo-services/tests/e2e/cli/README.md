# Tokevo CLI end-to-end tests

Install, command and setup tests for the `tokevo` CLI, in Bash (macOS, Linux) and PowerShell (Windows).

## Quick start

From `tokevo-services/tests/e2e/cli`:

```bash
./run-tests.sh                     # every suite
./run-tests.sh --suite commands    # install, commands or setup
./run-tests.sh --list
```

```powershell
.\run-tests.ps1
.\run-tests.ps1 -Suite commands
```

## What is here

| Path | Contents |
|---|---|
| `run-tests.sh`, `run-tests.ps1` | The runners |
| `install/` | Install checks |
| `commands/` | One script per command: version, config, auth (live and against a mock API), launch (`run-test`), usage, log toggles, update; `orchestrate-test.sh` is Bash only |
| `setup/` | The full setup flow |
| `helpers/` | The test framework and the mock API server |

## Configuration

| Variable | Default | Description |
|---|---|---|
| `TOKEVO_E2E_API_URL` | `https://api-dev.example.com` | API endpoint for live tests |
| `TOKEVO_E2E_SKIP_LIVE` | `0` | `1` skips tests that need a running API |
| `TOKEVO_E2E_BINARY` | auto-detected | Path to a built `tokevo` binary |
| `TOKEVO_E2E_CONFIG_DIR` | a fresh temporary directory | Its **parent** becomes the sandbox home; the CLI reads and writes `<sandbox home>/.tokevo` |

## Sandboxing

The suite never runs the CLI against your real home directory. The CLI always reads its config from
the home directory, so `HOME` (and `USERPROFILE` on Windows) is redirected to a sandbox before any test
runs. Without it, a test that runs `auth`, `config claude` or a log toggle would write your real
`~/.tokevo/config.json`.

`--api-url` does not make a run network-safe: the CLI maps every loopback address to a local gateway.
With a local stack running, an "unreachable endpoint" test completes a real login and saves the key it
gets. The sandbox home makes that harmless.

The suite also exports `TOKEVO_DISABLE_AUTO_UPDATE=1` and `TOKEVO_SKIP_CLAUDE_PIN=1`, so a run never
updates the CLI or changes the installed Claude Code.
