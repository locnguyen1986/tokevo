# Tokevo CLI — LLM Reference Guide

Complete reference for the Tokevo CLI. Use this to understand every available command, option, and workflow.

Tokevo is an AI API router: one endpoint and one API key in front of many model
providers, with usage and cost recorded per request. The CLI authenticates this
machine against a Tokevo deployment and wires local coding agents to route
through it.

## Prerequisites

- **Auth**: `tokevo auth` authenticates via the browser and saves to `~/.tokevo/config.json`.
- **Config**: `~/.tokevo/config.json` must contain `api_endpoint` and `api_key`.
- **Environments**: `tokevo` (prod, `~/.tokevo`), `tokevo-dev` (api-dev.example.com,
  `~/.tokevo-dev`) and `tokevo-stag` (api-stag.example.com, `~/.tokevo-stag`) are the same
  binary bound to different bands with fully separate config, sessions and self-update;
  every command below works the same under each name. `TOKEVO_BAND=stag tokevo …`
  forces a band for one invocation. See README "Environments".
- **Binary**: `tokevo` (installed globally) or a local build at `tokevo-cli/dist/tokevo`.

---

## All Commands

### Insights MCP

`tokevo mcp login --name org-42 --organization-id 42 --email member@example.test`
authorizes a read-only, organization-bound connection through browser OAuth PKCE.
Use `--api-url` for a custom gateway, `--summaries` to request sensitive summary
consent, or `--no-browser` to open the printed link manually. Tokens require the
OS credential store; Linux needs an unlocked Secret Service. Configure a stdio
MCP client to execute `tokevo mcp serve --name org-42`. Every tool requires the
verified caller's `user_email`; the bridge supplies its HTTP email header.
Owner/admin reads are organization-wide, billing-admin insights are self-only,
and ordinary members are self-only. Revoke in MCP connections settings;
`tokevo mcp forget --name org-42` deletes only local credentials. These grants
are independent of inference keys and require deployment enablement.

### Authentication & Setup

| Command | Description |
|---------|-------------|
| `tokevo auth` | Re-authenticate (opens the browser to approve the login). Options: `--api-url <url>` to override the endpoint, `--org <name-or-id>` for the paying organization, `--team <id>` for the new key's team attribution (fixed once created; `none` for none; a name or path such as `engineering/platform` resolves only with `tokevo auth-token --team`). Use only if credentials expire. Does not ask for a default model; after approval it checks models, credits and Claude Code, then prints how to start an agent (`tokevo launch claude`, `tokevo launch codex`) and the guides link; it never launches one itself. |
| `tokevo auth status` | Show the account, endpoint, and API-key expiry for this machine. |
| `tokevo auth logout` | Revoke the CLI API key server-side and clear saved credentials. |
| `tokevo auth-token` | Paste-an-access-token login for machines the approval flow cannot serve. Options: `--api-url <url>`, `--token <jwt>`, `--stdin`, `--org <name-or-id>`, `--team <path, name or id>`. |
| `tokevo org list` / `org current` / `org switch <name-or-id>` | List saved organization credentials, show the active payer, or switch the payer for new launches (also `tokevo switch <name-or-id>`); running clients keep theirs. |
| `tokevo status` | Show local config plus a live API probe: API URL, credentials, build version, reachability, auth status, latency, model count, local Claude auth, newer CLI release. The model reads `none yet (chosen at first launch)` until an agent's first launch saves one. Option: `--timeout-ms <ms>`. |
| `tokevo version` | Show CLI version. |
| `tokevo update` | Update CLI to the latest version. Downloads the binary named in the release manifest (`manifest.json` in the latest GitHub Release of `locnguyen1986/tokevo`, or at `TOKEVO_RELEASES_URL`), verifies the manifest's SHA-256 checksum, and refuses to install anything that is not strictly newer. Options: `--force` (install what the manifest serves even if not newer — reinstall/rollback). On Windows, running sessions keep their version until they exit. |
| `tokevo up` | Run Tokevo Lite on this machine without Docker: downloads it once with its own PostgreSQL, starts it on localhost in the background, sets up a provider, prices and an API key, and prints them. Safe to repeat. `--json` prints one object (`ok`, `api_base_url`, `api_key`, `model`, `console_url`, `credentials_file`, `next`; on failure `error` and `hint`). Without provider options it uses a demo provider with synthetic replies. Provider options: `--preset demo\|openai\|anthropic\|openrouter\|compatible`, `--base-url <url>`, `--name <name>`, `--api-key-env <var>`, `--models <id,...>`, `--price-in <usd>`, `--price-out <usd>` (USD per 1M tokens), `--auto` (test every current model, add those that answer at the provider's or public list prices, set up fallback and Insights), `--summaries` (with `--auto`: let the Insights writer summarize what people type), `--suggested` (only a few models). Others: `--file <tokevo.yaml>` (apply a setup file instead), `--upgrade` (latest release), `--bundle <path>`. Linux and macOS. Settings (public addresses, email, Google sign-in, payments): edit `settings.env` in the data directory and run it again. Data: `~/.tokevo/lite`, `/var/lib/tokevo` for root, or `TOKEVO_LITE_HOME`. |
| `tokevo down` | Stop the Tokevo Lite that `tokevo up` started; its data is kept. Option: `--json`. |
| `tokevo doctor` | Check the install `tokevo up` made (files, server, ports, API key, administrator, prices, providers) and the sign-in this CLI uses. `--fix` repairs what loses nothing: it starts or restarts the server, replaces a missing or refused key, sets up a first model when there is none and makes secret files private. `--json` prints `ok`, `checks` (`name`, `status`, `detail`, `hint`, `fixable`) and `fixed`. Exits with 1 while something fails. |
| `tokevo admin` | Administer a Tokevo install; always prints JSON. `apply <file>` (make the install match a setup file of providers, models, prices and monthly limits; safe to repeat, `--dry-run` prints the changes), `provider list`, `provider add` (the provider options above and `--dry-run`; the key is read from the environment), `auto` (check every model of the connected providers, add new ones and set up what is missing; `--dry-run`, `--summaries`), `model list`, `key list`, `key create <name>`, `api <METHOD> <path> [--data <json>]` for any endpoint in `<url>/openapi.json`. Signs in with `TOKEVO_ADMIN_TOKEN`, else `TOKEVO_LITE_ADMIN_EMAIL` and `TOKEVO_LITE_ADMIN_PASSWORD`, else the administrator `tokevo up` created. Option: `--url <url>` for another install. |
| `tokevo connect` | Share a model that runs on this computer through the signed-in Tokevo, without opening a port. Runs until stopped. Options: `--target <url>` (default Ollama), `--model <id>` (repeatable), `--name`, `--parallel <n>`, `--target-key-env <VAR>`, `--json` (one line when connected), and `--approve` with `--price-in`/`--price-out` to add it as a provider with an administrator sign-in. Without `--approve` nobody can use it until an administrator adds it. |
| `tokevo alias [name]` | Give the command another name (`tokevo alias acme`, then `acme launch claude`); without a name, list them. `tokevo` keeps working and an update keeps the name. Refuses a name that already runs another program. Option: `--remove`. |
| `tokevo uninstall` | Remove the Tokevo CLI. Options: `--force` (skip confirmation), `--purge` (also remove all data and config, including a local Tokevo Lite, which it stops first). |

### Configuration (`tokevo config`)

| Command | Description |
|---------|-------------|
| `tokevo config show` | Display current configuration including Claude tier models and runtime settings. |
| `tokevo config set claude_disable_nonessential_traffic true\|false` | Save the Claude Code nonessential-traffic opt-in (off by default). Opting in drops release notes, auto-titles and usage metrics. Survives `tokevo auth`; environment logins keep the default. |
| `tokevo config set repo_tag true\|false` | Whether a launch from a git repository also sends `repo:<owner>/<name>`, read from the remote `origin` (on by default; `TOKEVO_REPO_TAG=off` for one shell). Survives `tokevo auth`. |
| `tokevo config set-tag <tag>...` | Save default tags every launch sends as `X-Tokevo-Tag` (comma lists allowed; replaces the saved set; kept across `tokevo auth`). |
| `tokevo config clear-tag` | Remove the saved default launch tags. |
| `tokevo config claude` | Persist Tokevo routing/auth into the shell profile, leaving Claude models unpinned. Options: `--remove` (undo), `--model-selection` (explicitly pick and pin Tokevo models per tier). |
| `tokevo config vscode` | Generate VS Code configuration files (`.vscode/`) for the current workspace. Options: `--dry-run`, `--force`, `--agents <list>` (claude,copilot,codex,opencode). Existing settings, comments and your own instruction files are kept; a file that is not valid JSON stops the command; `--force` replaces the files. |

### Launch AI Agents (`tokevo launch`)

Every agent launches against the Tokevo API router using the API key in
`~/.tokevo/config.json`: `ANTHROPIC_BASE_URL` / `OPENAI_BASE_URL` point at the
configured Tokevo endpoint, and the router picks the upstream provider. The
only exception is `--native`, which hands Claude Code back to the machine's own
Claude auth and strips every Tokevo env var.

| Command | Description |
|---------|-------------|
| `tokevo launch claude` | Launch through the Tokevo router with Claude Code's default model and compaction, including server-enabled Claude Pool use. Resets saved model selections for the session using `--model default` and clears inherited model/context/compaction overrides; saved Tokevo defaults do not apply. Sets routing/auth and timeout. |
| `tokevo launch claude --native` | Launch with native Claude auth from this machine. Strips the Tokevo env vars. |
| `tokevo launch claude --model <id>` | Launch Claude Code with a catalog model pinned for the run. Exact ids, short forms, and family prefixes resolve against the catalog (`minimaxai/minimax-m2.7`, `minimax-m2.7`, `minimax`). Ambiguous prefixes open a picker. The tool is always an agent name: `tokevo launch minimax` fails with "Unknown tool". |
| `tokevo launch --model [id]` | Same as `tokevo launch claude --model <id>`; omit the value to pick a model interactively. |
| `tokevo launch claude --model-selection` | Interactively pick models for the Opus, Sonnet, and Haiku tiers. |
| `tokevo launch claude --advanced-mode` | Review timeout, attribution, traffic and beta settings. Context/compaction controls appear only with explicit Tokevo model selection. |
| `tokevo launch claude --agent-type <type>` | Apply a catalog model preset for `minimax`, `research`, `preview`, or `qa`. `claude` and `codex` do not supply model overrides. |
| `tokevo launch claude --check` | Inspect local configuration and enabled local pin without network, writes, installers or launching; installed/server versions are not checked. |
| `tokevo launch claude --claude-version <v>` | Override the pinned Claude Code version for this run (also via `TOKEVO_CLAUDE_VERSION`). |
| `tokevo launch claude --no-pin-claude` | Skip Claude Code version pinning; launch whatever `claude` is installed. |
| `tokevo launch claude --no-install-skills` | Skip installing the global `tokevo-cli` Claude skill (`~/.claude/skills/tokevo-cli/`). |
| `tokevo launch <agent> --tag <tag>` | Label every request and OTLP export of this launch (`X-Tokevo-Tag`), for any agent; repeatable or a comma list. Without it `TOKEVO_TAG`, then the saved `default_tags`, apply. Lower-cased; values not matching `[a-z0-9][a-z0-9._:/@-]{0,63}` are dropped with a warning; at most 16. From a git repository the launch adds `repo:<owner>/<name>` unless a `repo:` tag is already there. |
| `tokevo launch <agent> --no-capture` | Ask the organization's data capture to skip this launch; honoured only when it allows member opt-out. `--capture=metadata` keeps the usage row and omits content. |
| `tokevo launch codex` | Launch Codex using per-run Tokevo provider overrides, preserving the existing home, sessions, MCP and skills; credentials stay in the child environment and out of the commands Codex runs. Warns if the installed Codex is older than the supported floor (never blocks). |
| `tokevo launch opencode` | Launch OpenCode against the router using a process-local `OPENCODE_CONFIG_CONTENT` overlay; preserve project files and inline JSON/JSONC settings. |
| `tokevo launch copilot --model <catalog-id>` | Launch Copilot CLI with Tokevo Responses and optional authenticated OTLP traces/metrics; preserve GitHub auth and client permissions. |
| `tokevo launch deepseek-harness --model <catalog-id>` | Launch `dsh web` with a private patch overlay and Tokevo Chat Completions; preserve provider/model options and reject additional `--patch` arguments. |
| `tokevo launch droid --model <catalog-id>` | Install or launch Droid with a Tokevo Chat Completions custom model, environment key reference and original-settings backup. |
| `tokevo launch oh-my-pi --model <catalog-id>` | Launch Oh My Pi with a Tokevo Responses model registry and temporary model-role overlay; retain native profiles, plugins and sessions. |
| `tokevo launch jan-agent --model <catalog-id>` | Launch Jan Agent (TUI, or `-- cli agent run "<task>"`) on its built-in `tokevo` provider with the key, band and attribution headers supplied at run time; nothing under `~/.jan` changes. Installs Jan Agent when it is missing and runs `jan update` once when the build lacks the run-time overrides `jan cli agent status` must report. |
| `tokevo launch codex-app --model <catalog-id>` | Configure the shared Codex home with a saved-account Tokevo provider and private OTLP settings, then open the app; use `--restore` for reversible setup. |
| `tokevo launch claude-desktop` | Configure Claude Desktop with a private Tokevo Messages profile, native `/v1/models` discovery and optional authenticated activity export; select models inside Claude; use `--restore` for the original files. |
| `tokevo launch pi` | Launch Pi against the router (writes `~/.pi/agent/models.json` + `settings.json`). |

Use `--model <catalog-id>` for the additional clients listed above. Desktop adapters support offline `--restore`; they persist local
configuration and must not interrupt running tasks. Routed Claude uses a private
per-run settings overlay and preserves global/project settings. Client and model
capabilities govern tools, images, reasoning and hosted features.

API metering remains server-authoritative. The Tools analytics tab reports
request share, active credential owners, tokens, exact usage cost and supplemental
client activity separately. Unknown attribution remains in totals; client labels
are not authorization or pricing inputs. Usage costs do not mean wallet debits.

Extra flags are passed through to the agent (e.g. `tokevo launch claude -p "fix the bug"`).
Anything after a bare `--` is always passed through verbatim.

Claude Pool remains a server-side credential source. The CLI sets only the Tokevo
bearer auth token and clears the conflicting Anthropic API-key variable. It pins
models only for explicit catalog choices (`--model`, `--model-selection`, or a
catalog agent preset). Ordinary shell setup and
orchestration also leave models unpinned; explicit orchestration profile values
still apply. User preferences saved inside Claude Code are preserved, and the
chosen model must have a route on the server. Pool launches override saved Claude
model choices for the session without editing the settings file. Explicit Claude
`--model` arguments after Tokevo's `--` still apply.

Claude Code is pinned to a Tokevo-vetted version on every launch, and its
self-updater is frozen for the session so the pin holds.

### Usage & Logging

| Command | Description |
|---------|-------------|
| `tokevo usage` | View token usage and its cost, which is not a wallet debit. Options: `--period day\|week\|month` (default: month), `--json`. |
| `tokevo usage limits` | View the current five-hour usage-limit windows. Options: `--provider`, `--model`, `--source`, `--organization-id`, `--json`. |
| `tokevo run --budget <usd> -- <command>` | Run a command, such as a software factory, with every agent it starts in one run. Prints the cost at the end and refuses requests at the budget. Options: `--model <id>`, `--name`, `--id`, `--tag`, `--report <file>`. |
| `tokevo run begin --external-id <id> --workload <name> --acceptance <definition>` | Start a tracked workload run on the server; `run show --id <uuid>` reads it and `run end --id <uuid> --state completed\|failed` closes it. |
| `tokevo outcome record --file <path>` | Record a workload outcome from a JSON file. |
| `tokevo disable-log` | Send `X-Tokevo-No-Log: true` with the CLI's own calls. The server does not act on it: requests are still recorded. To keep a run out of organization data capture, use `tokevo launch <tool> --no-capture`. |
| `tokevo enable-log` | Stop sending `X-Tokevo-No-Log`. |

### Orchestrator (`tokevo orchestrate`)

| Command | Description |
|---------|-------------|
| `tokevo orchestrate` | Run the AI agent orchestrator (alias: `orch`). Turns a plan into phases and tasks via planner agents, runs workers in parallel git worktrees, merges their branches (spawning a conflict-resolver agent when needed), and gates every batch/phase with the shell checks and validator agents the planner chose. Checkpoints after every batch. Options: `--plan <file>` (new session from a plan), `--session <dir>` (resume), `-c/--config <path>`, `--no-validators`, `--no-setup`, `--max-hours <n>`, `--default-claude` (use the machine's own Claude auth instead of the Tokevo router env). Exits 1 unless every task is verified and the final checks pass; the same `--session` resumes it. With no arguments on a TTY it offers new-session/resume interactively. |
| `tokevo orchestrate status` | Progress of the latest (or `--session <dir>`) session: runs, per-phase task counts, completion state. |

Sessions live in `~/.tokevo/orchestrator/sessions/<name>/` (plan copy, run folders, `CHECKLIST.json`, `checkpoint.json`); config and agent prompt templates in `~/.tokevo/orchestrator/` (`config.yaml`, `templates/`, `skills/`), auto-installed on first run and overridable per project via `.tokevo/templates/`. See [docs/orchestrate-command.md](docs/orchestrate-command.md) for the full reference.

### Shell Completions

```bash
tokevo completion zsh     # Print zsh completions
tokevo completion bash    # Print bash completions
tokevo completion zsh --name tokevo-local   # Override command name
```

---

## Common Workflows

### Point a coding agent at the router

```bash
tokevo launch claude                       # Claude Code via the Tokevo router
tokevo launch claude --model minimax       # Pin a catalog model for this run
tokevo launch --model                      # Pick a model interactively
tokevo launch codex                        # Codex via the Tokevo router
tokevo launch claude --check               # Show what a launch would do, then exit
```

### Check spend and limits

```bash
tokevo usage --period week
tokevo usage limits --json
```

### Use Tokevo from a plain `claude` invocation

```bash
tokevo config claude                       # Write the env vars to the shell profile
tokevo config claude --remove              # Undo
```

### Set up VS Code integration

```bash
tokevo config vscode                       # Configure all AI agents
tokevo config vscode --agents claude,copilot  # Specific agents only
```

---

## Configuration file

`~/.tokevo/config.json` (mode `0600`) holds `api_endpoint`, `api_key`, the key
id/expiry, the per-tier model selections, and the Claude runtime knobs
(`claude_timeout_ms`, `auto_compact_pct`, `logging_enabled`, …), the off-by-default cache opt-ins `claude_prompt_cache_1h` and `omp_cache_retention_long`, and the saved launch tags `default_tags`.

`TOKEVO_API_KEY` + `TOKEVO_BASE_URL` override the file entirely, so the CLI
works in CI and sandboxes without an interactive `tokevo auth`.

`TOKEVO_DEBUG=1` (or `tokevo launch --debug`) shows the API key suffix, the
config path, installer download details and launch bookkeeping steps.

---

## Troubleshooting

| Problem | Solution |
|---------|----------|
| "Not authenticated" | Run `tokevo auth`. |
| API key expired or rejected mid-launch | `tokevo launch` offers an inline re-auth; otherwise run `tokevo auth`. |
| `Unknown tool '<word>'` | The tool must be an agent name; a model goes in `--model`: `tokevo launch claude --model <id>`. |
| `'<id>' is not in the model catalog` / `Unknown model '<id>'` | Most agents warn and pass the id through; Codex App refuses it and lists the catalog. Use an exact id from that list, or run `tokevo launch --model` to pick one. |
| Claude Code keeps updating past the pin | The pin sets `DISABLE_AUTOUPDATER`/`DISABLE_UPDATES`; `--no-pin-claude` opts out deliberately. |
| Newer CLI available | Run `tokevo update` to self-update. |
| "No default model is saved; launching without one" / "Select a model with --model <catalog-id>" | Pass `--model <catalog-id>`, or launch once in an interactive terminal to pick and save a default. Codex CLI then keeps its own built-in default, an OpenAI id Tokevo may not list. |
| "No credits yet" or "wallet is frozen" after login | Requests are refused; add credits or resolve the freeze at `<web>/settings/billing`. |
| "Organization: not recorded for this login" | Run `tokevo auth` to choose which organization is billed. |

On Windows, reopen the terminal after an installer adds a PATH entry. `--version` or
`--help` working does not prove inference, and some clients exit 0 after an API
error: check the client's output and `tokevo usage`.

Desktop relaunch and restore preserve unrelated Codex settings and Claude desktop
preferences. Conflicting managed routing/credential settings still require
reconciliation; keep restore journals and backups private. Codex App resolves its
saved default against the available catalog, just like an explicit model. Existing
tasks may retain their own model ID; use the full catalog ID or start a new task.

For an unconfigured native Claude route, ordinary interactive launch offers a catalog
choice for this session, grouped by vendor with context windows and `alias` tags. It does not silently use or overwrite the saved default.
Noninteractive runs require `--model <catalog-id>`. Network/authentication failures
and an empty catalog remain errors. Shell configuration and orchestration keep their
explicit native-routing gate and never open this launch picker.
