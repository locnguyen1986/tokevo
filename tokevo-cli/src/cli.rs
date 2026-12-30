use clap::builder::{IntoResettable, StyledStr};
use clap::{Arg, ArgAction, Command};

use crate::ui::banner::banner_text;
use crate::version::{CLI_DESCRIPTION, CLI_VERSION};

fn root_after_help() -> String {
    let band = crate::band::current();
    let name = crate::band::command_name();
    let dir = band.config_dir_name();
    let pad = " ".repeat(name.len().saturating_sub("tokevo".len()));
    let band_note = if band == crate::band::Band::Prod {
        String::new()
    } else {
        format!(
            "\n\nThis binary is bound to the {} environment ({}). Its config, sessions and\n\
             self-updates are isolated from the other bands; `tokevo` (prod) and\n\
             `tokevo-dev` keep their own ~/.tokevo and ~/.tokevo-dev.",
            band.token(),
            band.api_url()
        )
    };
    format!(
        "
No Tokevo yet? `{name} up` runs one on this machine and prints a working key.

Typical workflow:
  1. {name} auth                        {pad}# Authenticate (creates ~/{dir}/config.json)
  2. {name} status                      {pad}# Verify API URL, auth, and connectivity
  3. {name} config                      {pad}# Review/change the default model and settings
  4. {name} launch claude               {pad}# Start Claude Code against the Tokevo router
     {name} launch claude --model <id>  {pad}# Or pin a catalog model for this run
     {name} launch claude --native      {pad}# Or use Claude auth from this machine
  5. {name} usage                       {pad}# Review token usage and spend

Config is stored at ~/{dir}/config.json{band_note}"
    )
}

const LAUNCH_AFTER_HELP: &str = "
Extra arguments after the tool name are passed through to the agent.

Agents launch against the Tokevo API router using your Tokevo API key
(ANTHROPIC_BASE_URL / OPENAI_BASE_URL point at your Tokevo endpoint).

The tool is always an agent name; choose a model with --model. Its value
resolves against the catalog (\"minimaxai/minimax-m2.7\", \"minimax-m2.7\" and
\"minimax\" all work; an ambiguous prefix opens a picker).
Plain Claude launches leave model selection to Claude Code, including Claude Pool
use when enabled by the server. Saved Tokevo models apply only to catalog launches.

--tag labels every request and telemetry export of the run (X-Tokevo-Tag) so
Analytics can break usage down by it; without it TOKEVO_TAG (comma list), then
the saved default_tags (tokevo config set-tag) apply. Tags are lower-cased and
must match [a-z0-9][a-z0-9._:/@-]{0,63}, at most 16; others are dropped with a
warning. From a git repository a launch also sends repo:<owner>/<name>, read
from the remote origin, unless you send a repo: tag of your own or turned it off
(tokevo config set repo_tag false, or TOKEVO_REPO_TAG=off). --no-capture / --capture=metadata (or TOKEVO_CAPTURE) opt the run out
of organization data capture, or keep usage rows without request content.

Examples:
  tokevo launch claude                     # Native routing or a Tokevo model picker
  tokevo launch claude --native            # Use Claude auth from this machine
  tokevo launch claude --model minimaxai/minimax-m2.7 # Pin a catalog model for this run
  tokevo launch claude --model minimax     # Family short form — picks the matching catalog model
  tokevo launch --model                    # Pick a model interactively
  tokevo launch claude --model-selection   # Pick catalog models per tier
  tokevo launch claude --advanced-mode     # Review timeout/compaction/traffic settings
  tokevo launch claude -p \"fix the bug\"    # Pass args through to claude
  tokevo launch claude --check             # Show the launch matrix (incl. pinned Claude version) and exit
  tokevo launch claude --claude-version 2.1.198  # Pin a specific Claude Code version for this run
  tokevo launch claude --no-pin-claude     # Launch whatever 'claude' is installed (skip version pin)
  tokevo launch claude --tag exp-42 --tag team:robotics # Label every request of this run
  tokevo launch codex --tag=exp-42,task:eval # Tags work for every agent; comma lists allowed
  tokevo launch claude --no-capture        # Opt this run out of organization data capture
  tokevo launch codex                      # Codex through the Tokevo router
  tokevo launch opencode                   # Opencode through the Tokevo router
  tokevo launch pi                         # Pi through the Tokevo router
  tokevo launch copilot --model <catalog-id> # Copilot CLI through the Tokevo router
  tokevo launch deepseek-harness --model <catalog-id> # DeepSeek Harness through Tokevo
  tokevo launch droid --model <catalog-id> # Droid through Tokevo
  tokevo launch oh-my-pi --model <catalog-id> # Oh My Pi through Tokevo
  tokevo launch jan-agent --model <catalog-id> # Jan Agent (TUI) through Tokevo
  tokevo launch jan-agent -- cli agent run \"fix the bug\" # Headless Jan Agent run
  tokevo launch codex-app --model <catalog-id> # Configure and open Codex App
  tokevo launch codex-app --restore # Restore prior Codex configuration
  tokevo launch claude-desktop # Claude Desktop gateway with /v1/models discovery
  tokevo launch claude-desktop --restore # Restore prior Claude Desktop configuration";

fn flag(name: &'static str, help: &'static str) -> Arg {
    Arg::new(name)
        .long(name)
        .help(help)
        .action(ArgAction::SetTrue)
}

fn value_arg(
    name: &'static str,
    value_name: &'static str,
    help: impl IntoResettable<StyledStr>,
) -> Arg {
    Arg::new(name).long(name).value_name(value_name).help(help)
}

fn api_url_arg() -> Arg {
    value_arg(
        "api-url",
        "url",
        format!(
            "Override API URL (default: {})",
            crate::band::current().api_url()
        ),
    )
}

fn launch_command() -> Command {
    Command::new("launch")
        .about("Launch an AI agent against the Tokevo API router (or native Claude auth)")
        .after_help(LAUNCH_AFTER_HELP)
        .disable_help_flag(false)
        .arg(Arg::new("tool").value_name("tool").help(format!(
            "Agent to launch: {}. Choose a model with --model",
            crate::launch::tool_names().join(", ")
        )))
        .arg(flag("model-selection", "Interactively select Tokevo models per Claude tier"))
        .arg(
            flag("advanced-mode", "Interactively review Claude env/settings for this run")
                .alias("advance-mode"),
        )
        .arg(flag("tokevo", "Launch via the Tokevo API router (default)"))
        .arg(flag("native", "Launch Claude Code with Claude auth from this machine"))
        .arg(value_arg(
            "agent-type",
            "type",
            "Agent type: minimax, claude, codex, research, preview, qa",
        ))
        .arg(
            Arg::new("model")
                .long("model")
                .value_name("model")
                .num_args(0..=1)
                .help("Catalog model for the Tokevo router; omit the value to pick interactively"),
        )
        .arg(flag(
            "no-install-skills",
            "Skip installing the namespaced Tokevo CLI skill for Claude or Codex",
        ))
        .arg(flag(
            "check",
            "Print the launch matrix (mode, models, Claude pin) and exit",
        ))
        .arg(value_arg(
            "claude-version",
            "version",
            "Override the pinned Claude Code version for this launch (also via TOKEVO_CLAUDE_VERSION)",
        ))
        .arg(flag(
            "no-pin-claude",
            "Skip Claude Code version pinning; launch whatever 'claude' is installed",
        ))
        .arg(
            Arg::new("tag")
                .long("tag")
                .value_name("tag")
                .action(ArgAction::Append)
                .help("Label this launch's requests (X-Tokevo-Tag); repeatable or comma list, any agent (also via TOKEVO_TAG, default_tags)"),
        )
        .arg(flag(
            "no-capture",
            "Opt this launch out of organization data capture (X-Tokevo-Capture: off)",
        ))
        .arg(value_arg(
            "capture",
            "mode",
            "Capture mode for this launch: off, or metadata to keep usage rows without content (also via TOKEVO_CAPTURE)",
        ))
        .arg(flag("debug", "Verbose debug logging (also enabled via TOKEVO_DEBUG=1)"))
        .arg(
            Arg::new("passthrough")
                .num_args(0..)
                .trailing_var_arg(true)
                .allow_hyphen_values(true)
                .hide(true),
        )
}

pub fn build_command() -> Command {
    Command::new(crate::band::current().cli_name())
        .about(CLI_DESCRIPTION)
        .before_help(banner_text())
        .after_help(root_after_help())
        .disable_version_flag(true)
        .arg(
            Arg::new("version-flag")
                .short('V')
                .long("version")
                .help("output the version number")
                .action(ArgAction::SetTrue)
                .global(false),
        )
        .subcommand(Command::new("version").about("Show the CLI version"))
        .subcommand(crate::mcp::command())
        .subcommand(
            Command::new("auth")
                .about("Authenticate with your Tokevo account (approve the login in your browser)")
                .after_help(
                    "
Examples:
  tokevo auth                                  # Authenticate with prod
  tokevo-stag auth                             # Authenticate with staging (own ~/.tokevo-stag)
  tokevo-dev auth                              # Authenticate with dev (own ~/.tokevo-dev)
  tokevo auth --api-url https://api-dev.example.com  # One-off: point THIS binary at dev
  tokevo auth status                           # Show who you are signed in as
  tokevo auth logout                           # Revoke the CLI key and clear credentials

Prefer `tokevo auth-token` on a machine where the approval flow cannot run.",
                )
                .arg(api_url_arg())
                .arg(value_arg("org", "name-or-id", "Organization that pays for requests"))
                .arg(value_arg("team", "name-or-id", "Team this key's usage is attributed to: a path such as engineering/platform, a unique name, or its id (fixed once created; \"none\" for no attribution)"))
                .arg(flag("paste-token", "Use the legacy paste-the-access-token flow"))
                .subcommand(
                    Command::new("status")
                        .about("Show authentication status (account, endpoint, API key expiry)"),
                )
                .subcommand(
                    Command::new("logout")
                        .about("Revoke the CLI API key and clear saved credentials"),
                ),
        )
        .subcommand(
            Command::new("auth-token")
                .about("Authenticate by pasting an access token from the web UI (for servers / restricted environments)")
                .after_help(
                    "
Examples:
  tokevo auth-token                                  # Open the web UI, paste the token back
  tokevo auth-token --api-url http://localhost:3001  # Local stack
  tokevo auth-token --token \"$JWT\"                   # Unattended
  echo \"$JWT\" | tokevo auth-token --stdin            # Unattended, token off the argv

The pasted token is used once to identify you and mint an API key; it is
never written to disk. Only the resulting sk_live_... key is saved.",
                )
                .arg(api_url_arg())
                .arg(value_arg("org", "name-or-id", "Organization that pays for requests"))
                .arg(value_arg("team", "name-or-id", "Team this key's usage is attributed to: a path such as engineering/platform, a unique name, or its id (fixed once created; \"none\" for no attribution)"))
                .arg(value_arg(
                    "token",
                    "token",
                    "Supply the access token directly instead of being prompted",
                ))
                .arg(flag("stdin", "Read the access token from stdin")),
        )
        .subcommand(
            Command::new("status")
                .about("Show Tokevo CLI, API, and upgrade status")
                .after_help(
                    "
Examples:
  tokevo status                         # Show local config + API connectivity
  tokevo status --timeout-ms 5000       # Allow slower API and version probes",
                )
                .arg(
                    Arg::new("timeout-ms")
                        .long("timeout-ms")
                        .value_name("ms")
                        .help("API probe timeout in milliseconds")
                        .default_value("2500"),
                ),
        )
        .subcommand(Command::new("org").about("Manage organization credentials")
            .subcommand_required(true)
            .subcommand(Command::new("list"))
            .subcommand(Command::new("current"))
            .subcommand(Command::new("switch").arg(Arg::new("organization"))))
        .subcommand(Command::new("switch").about("Switch organization for new launches").arg(Arg::new("organization")))
        .subcommand(launch_command())
        .subcommand(
            Command::new("orchestrate")
                .alias("orch")
                .about("AI agent orchestrator with phase-based parallel execution")
                .after_help(
                    "
The orchestrator turns a PLAN.md into phases and tasks (planner + phase
planner agents), runs workers in parallel git worktrees, merges their
branches, and gates each batch/phase with the shell checks and validator
agents the planner chose. Progress checkpoints after every batch, so an
interrupted session resumes with --session (or the interactive picker).

Examples:
  tokevo orchestrate --plan ./PLAN.md    # New session from a plan
  tokevo orchestrate                     # Interactive: new or resume
  tokevo orchestrate --session <dir>     # Resume a specific session
  tokevo orchestrate status              # Progress of the latest session",
                )
                .arg(value_arg("plan", "file", "Path to PLAN.md (copied into a new session)"))
                .arg(
                    Arg::new("config")
                        .short('c')
                        .long("config")
                        .value_name("path")
                        .help("Path to config file"),
                )
                .arg(
                    Arg::new("worker-turns")
                        .long("worker-turns")
                        .value_name("n")
                        .help("No effect; accepted for older scripts")
                        .hide(true),
                )
                .arg(flag("no-validators", "Run no validator agents; shell checks still run"))
                .arg(flag("no-setup", "Run no planning agents (the session needs a CHECKLIST.json)"))
                .arg(
                    Arg::new("max-hours")
                        .long("max-hours")
                        .value_name("n")
                        .value_parser(clap::value_parser!(f64))
                        .help("Max runtime in hours"),
                )
                .arg(value_arg("session", "path", "Resume an existing session directory"))
                .arg(
                    Arg::new("verbose")
                        .short('v')
                        .long("verbose")
                        .action(ArgAction::SetTrue)
                        .help("No effect; accepted for older scripts")
                        .hide(true),
                )
                .arg(flag(
                    "default-claude",
                    "Use the machine's own Claude auth (skip the Tokevo env bridge)",
                ))
                .subcommand(
                    Command::new("status")
                        .about("Session status, progress, and verdicts")
                        .arg(value_arg("session", "path", "Session directory")),
                ),
        )
        .subcommand(Command::new("outcome").about("Report work outcomes").subcommand_required(true)
            .subcommand(Command::new("record").arg(value_arg("file","path","JSON outcome report").required(true))))
        .subcommand(Command::new("run").about("Run a command with one budget and one cost for every agent it starts")
            .after_help(
                "
Every claude, codex, opencode, pi, copilot, droid and dsh that the command starts uses Tokevo.
The whole run is one cost. At the budget, Tokevo refuses its next request.

Examples:
  tokevo run -- ./factory.sh                      # See what it cost
  tokevo run --budget 5 -- zeroshot run 123       # Stop at $5
  tokevo run --budget 5 --model glm-5 -- loki start spec.md
  tokevo run --budget 5 --report run.json -- ./factory.sh",
            )
            .args_conflicts_with_subcommands(true)
            .arg_required_else_help(true)
            .arg(value_arg("budget","usd","Refuse further requests once the run has cost this much, in US dollars"))
            .arg(value_arg("model","id","Use this catalog model for every agent, whatever model the command names"))
            .arg(value_arg("name","name","What kind of run this is, shown in Insights (default: factory)").default_value("factory"))
            .arg(value_arg("id","id","Your own id for the run. The same id cannot run twice"))
            .arg(value_arg("report","file","Write the cost as JSON to this file"))
            .arg(value_arg("tag","tag","Label the requests; repeatable or a comma list").action(ArgAction::Append))
            .arg(Arg::new("command").value_name("command").help("The command to run, after --").last(true).num_args(1..))
            .subcommand(Command::new("begin").arg(value_arg("external-id","id","Idempotency ID").required(true)).arg(value_arg("workload","name","Workload name").required(true)).arg(value_arg("acceptance","definition","Acceptance definition").required(true)))
            .subcommand(Command::new("show").arg(value_arg("id","uuid","Run ID").required(true)))
            .subcommand(Command::new("end").arg(value_arg("id","uuid","Run ID").required(true)).arg(value_arg("state","state","completed or failed").required(true))))
        .subcommand(
            Command::new("usage")
                .about("View token usage summary")
                .after_help(
                    "
Examples:
  tokevo usage                          # Usage for last 30 days (totals, cost, per-model)
  tokevo usage --period week            # Last 7 days
  tokevo usage --period day             # Last 24 hours
  tokevo usage --json                   # Machine-readable
  tokevo usage limits                   # Current 5-hour usage limit windows
  tokevo usage limits --provider codex  # Filter limit status by provider",
                )
                .arg(
                    Arg::new("period")
                        .long("period")
                        .value_name("period")
                        .help("Time period: day, week, month (default: month)")
                        .default_value("month"),
                )
                .arg(flag("json", "Print the raw /v1/usage/me response"))
                .subcommand(
                    Command::new("limits")
                        .about("View current 5-hour usage limit windows")
                        .after_help(
                            "
Examples:
  tokevo usage limits
  tokevo usage limits --provider codex --source otlp
  tokevo usage limits --organization-id 12 --model claude-sonnet-4-20250514
  tokevo usage limits --json",
                        )
                        .arg(value_arg(
                            "provider",
                            "provider",
                            "Filter by provider, e.g. codex or anthropic",
                        ))
                        .arg(value_arg("model", "model", "Filter by requested model"))
                        .arg(value_arg(
                            "source",
                            "source",
                            "Filter by source, e.g. proxy or otlp",
                        ))
                        .arg(value_arg(
                            "organization-id",
                            "id",
                            "Resolve organization-scoped policies for this organization ID",
                        ))
                        .arg(flag("json", "Print raw JSON response")),
                ),
        )
        .subcommand(
            Command::new("config")
                .about("Configuration management")
                .after_help(format!(
                    "
Examples:
  tokevo config show                    # Display current config
  tokevo config set claude_disable_nonessential_traffic true
                                         # Opt Claude Code out of nonessential traffic
  tokevo config set repo_tag false      # Do not tag launches with their repository
  tokevo config set-tag exp-42 team:ml  # Tag every launch (X-Tokevo-Tag) by default
  tokevo config clear-tag               # Stop sending default tags
  tokevo config claude                  # Set shell env vars to use Tokevo as Claude API
  tokevo config claude --remove         # Remove Tokevo env vars from shell
  tokevo config vscode                  # Generate VS Code config (.vscode/)
  tokevo config vscode --dry-run        # Preview without writing files

Config file: ~/{}/config.json",
                    crate::band::current().config_dir_name()
                ))
                .subcommand(Command::new("show").about("Display current configuration"))
                .subcommand(
                    Command::new("set")
                        .about("Change a saved setting")
                        .after_help(format!(
                            "
Settings:
  claude_disable_nonessential_traffic true|false
      Start launched Claude Code sessions with CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1.
      {}
      Survives `tokevo auth`. Environment logins (TOKEVO_API_KEY with
      TOKEVO_BASE_URL) do not read the saved file and keep the default.
  repo_tag true|false
      Whether a launch from a git repository also sends the tag repo:<owner>/<name>.
      On by default. TOKEVO_REPO_TAG=on or off overrides it for one shell.",
                            crate::commands::config_cmd::NONESSENTIAL_OPT_IN_COST
                        ))
                        .arg(
                            Arg::new("key")
                                .value_name("setting")
                                .help("Setting name")
                                .required(true)
                                .value_parser(crate::commands::config_cmd::SETTABLE_KEYS),
                        )
                        .arg(
                            Arg::new("value")
                                .value_name("value")
                                .help("true or false")
                                .required(true)
                                .value_parser(["true", "false"]),
                        ),
                )
                .subcommand(
                    Command::new("set-tag")
                        .about("Save default tags every launch sends as X-Tokevo-Tag")
                        .arg(
                            Arg::new("tags")
                                .value_name("tag")
                                .num_args(1..)
                                .required(true)
                                .help("One or more tags (comma lists allowed); replaces the saved set"),
                        ),
                )
                .subcommand(Command::new("clear-tag").about("Remove the saved default launch tags"))
                .subcommand(
                    Command::new("claude")
                        .about("Override 'claude' to always use Tokevo API in your shell profile")
                        .arg(flag("remove", "Remove Tokevo env vars from shell profile"))
                        .arg(flag(
                            "model-selection",
                            "Interactively select Tokevo models per Claude tier",
                        )),
                )
                .subcommand(
                    Command::new("vscode")
                        .about("Configure VS Code for AI-assisted development")
                        .arg(flag("dry-run", "Show what would be created without writing"))
                        .arg(flag(
                            "force",
                            "Overwrite existing files instead of merging",
                        ))
                        .arg(
                            Arg::new("agents")
                                .long("agents")
                                .value_name("list")
                                .help("Comma-separated agents to configure (claude,copilot,codex,opencode)")
                                .default_value("all"),
                        ),
                ),
        )
        .subcommand(
            Command::new("update")
                .about("Update the Tokevo CLI to the latest version")
                .arg(
                    Arg::new("force")
                        .long("force")
                        .action(ArgAction::SetTrue)
                        .help("Install what the manifest serves even if it is not newer"),
                ),
        )
        .subcommand(up_command())
        .subcommand(
            Command::new("down")
                .about("Stop the Tokevo Lite that `tokevo up` started (its data is kept)")
                .arg(flag("json", "Print JSON")),
        )
        .subcommand(
            Command::new("doctor")
                .about("Find what is wrong with Tokevo on this machine, and repair it with --fix")
                .after_help(
                    "
Checks the install `tokevo up` made: its files, server, ports, API key,
administrator, prices and providers, and the sign-in this command uses.

--fix does only what loses nothing: it starts or restarts the server, creates a
new API key when the saved one is missing or refused, sets up a first model when
there is none, saves that key for this command and makes secret files private.
For everything else it prints what to do. Exits with 1 while something fails.",
                )
                .arg(flag("fix", "Repair what can be repaired safely"))
                .arg(flag("json", "Print one JSON object; progress goes to stderr")),
        )
        .subcommand(connect_command())
        .subcommand(admin_command())
        .subcommand(
            Command::new("disable-log")
                .about("Send X-Tokevo-No-Log with the CLI's own calls (the server records requests anyway)")
                .long_about(format!(
                    "Send X-Tokevo-No-Log: true with the CLI's own calls to Tokevo.\n\n{}",
                    crate::commands::log_toggle::NO_EFFECT
                ))
                .arg(flag("session", "Has no effect").hide(true))
                .arg(flag("permanent", "Save the choice (default)")),
        )
        .subcommand(
            Command::new("enable-log")
                .about("Stop sending X-Tokevo-No-Log (undoes disable-log)"),
        )
        .subcommand(
            Command::new("completion")
                .about("Generate shell completion script")
                .after_help(
                    "
Examples:
  tokevo completion zsh                         # Print zsh completions
  tokevo completion bash                        # Print bash completions
  tokevo completion zsh --name tokevo-local    # For aliases

Setup (add to your shell profile):
  # Zsh — add to ~/.zshrc:
  eval \"$(tokevo completion zsh)\"
  eval \"$(tokevo-local completion zsh --name tokevo-local)\"

  # Bash — add to ~/.bashrc:
  eval \"$(tokevo completion bash)\"",
                )
                .arg(
                    Arg::new("shell")
                        .value_name("shell")
                        .required(true)
                        .help("Shell type: zsh or bash"),
                )
                .arg(value_arg(
                    "name",
                    "name",
                    "Override command name (for aliases like tokevo-local)",
                )),
        )
        .subcommand(
            Command::new("alias")
                .about("Give this command another name, such as your company's")
                .after_help(
                    "
tokevo keeps working, and an update keeps the name. A name that already runs
another program is refused.

Examples:
  tokevo alias acme                     # Now `acme launch claude` works
  tokevo alias                          # List the other names
  tokevo alias acme --remove            # Remove one",
                )
                .arg(Arg::new("name").value_name("name").help("The name to add"))
                .arg(flag("remove", "Remove this name").requires("name")),
        )
        .subcommand(
            Command::new("uninstall")
                .about("Remove the Tokevo CLI from this system")
                .arg(flag("force", "Skip confirmation prompt"))
                .arg(flag(
                    "purge",
                    "Also remove all data, sessions, and config (full ~/.tokevo removal)",
                )),
        )
}

fn provider_args(command: Command) -> Command {
    command
        .arg(value_arg(
            "preset",
            "name",
            "Provider: demo, openai, anthropic, openrouter or compatible (any OpenAI-compatible endpoint)",
        ))
        .arg(value_arg("base-url", "url", "Provider base URL, for example http://localhost:11434/v1"))
        .arg(value_arg("name", "name", "Name for the provider in the console"))
        .arg(value_arg(
            "api-key-env",
            "var",
            "Environment variable that holds the provider key (default: the preset's own, such as OPENAI_API_KEY)",
        ))
        .arg(
            value_arg("models", "ids", "Model ids to expose, as the provider lists them")
                .value_delimiter(',')
                .action(ArgAction::Append),
        )
        .arg(value_arg("price-in", "usd", "Input price, USD per 1M tokens (0 for a self-hosted model)"))
        .arg(value_arg("price-out", "usd", "Output price, USD per 1M tokens"))
        .arg(flag(
            "suggested",
            "Accept suggested models and public list prices where you give none",
        ))
        .arg(flag(
            "auto",
            "Set up everything: test every current model, add those that answer at list prices, then fallback and Insights",
        ))
        .arg(summaries_flag().requires("auto"))
}

fn summaries_flag() -> Arg {
    flag(
        "summaries",
        "Also let the Insights writer summarize what people type; the text is deleted afterwards",
    )
}

fn provider_options(matches: &clap::ArgMatches) -> crate::lite::admin::ProviderOptions {
    let text = |name: &str| matches.get_one::<String>(name).cloned();
    crate::lite::admin::ProviderOptions {
        preset: text("preset"),
        base_url: text("base-url"),
        name: text("name"),
        api_key_env: text("api-key-env"),
        models: matches
            .get_many::<String>("models")
            .into_iter()
            .flatten()
            .map(|m| m.trim().to_string())
            .filter(|m| !m.is_empty())
            .collect(),
        price_in: text("price-in"),
        price_out: text("price-out"),
        suggested: matches.get_flag("suggested"),
        auto: matches.get_flag("auto"),
        summaries: matches.get_flag("summaries"),
    }
}

fn up_command() -> Command {
    provider_args(
        Command::new("up")
            .about("Run Tokevo Lite on this machine, no Docker needed, and print a working API key")
            .after_help(
                "
Downloads Tokevo Lite once (with its own PostgreSQL), starts it in the
background on localhost and sets up a provider, prices and an API key. Without
options it uses a bundled demo provider with synthetic replies. Running it
again is safe: it starts what is stopped and keeps what exists.

Examples:
  tokevo up                                # Demo provider, ready to call
  tokevo up --json                         # The same, for scripts and agents
  OPENAI_API_KEY=... tokevo up --auto      # With OpenAI: its models at list prices, fallback, Insights
  tokevo up --base-url http://localhost:11434/v1 --models <id> --price-in 0 --price-out 0
  tokevo up --file tokevo.yaml             # Providers, models and limits from a file
  tokevo up --billing                      # Add prepaid credit and wallets; kept until --billing=off
  tokevo up --upgrade                      # Move to the latest release
  tokevo down                              # Stop it; data is kept

Public addresses, email, Google sign-in and payments are set in settings.env in
the data directory; run `tokevo up` again to apply a change.

Data lives in ~/.tokevo/lite (/var/lib/tokevo for root); TOKEVO_LITE_HOME moves
it. TOKEVO_LITE_WEB_PORT and TOKEVO_LITE_ADMIN_PORT change ports 8080 and 8081.",
            ),
    )
    .arg(value_arg(
        "bundle",
        "path",
        "Run this bundle (a directory or .tar.gz) instead of a release",
    ))
    .arg(flag(
        "upgrade",
        "Install the latest release before starting",
    ))
    .arg(
        value_arg(
            "billing",
            "on|off",
            "Run the billing service too. Nobody is charged until billing is enforced for an organization",
        )
        .num_args(0..=1)
        .require_equals(true)
        .default_missing_value("on")
        .value_parser(["on", "off"]),
    )
    .arg(
        value_arg(
            "file",
            "path",
            "Apply this setup file (providers, models, prices, limits, routing) once it runs",
        )
        .conflicts_with_all([
            "preset",
            "base-url",
            "name",
            "api-key-env",
            "models",
            "price-in",
            "price-out",
            "suggested",
            "auto",
        ]),
    )
    .arg(flag(
        "json",
        "Print one JSON object; progress goes to stderr",
    ))
}

fn connect_command() -> Command {
    Command::new("connect")
        .about("Share a model that runs on this computer through Tokevo, without opening a port")
        .after_help(
            "
The computer calls Tokevo and waits for requests, so it can sit behind a router
or firewall. It serves only the models it names, and only while this runs.
Nobody can use them until a platform administrator adds the computer once.

Everyone who may use the model sends their prompts to this computer.

Examples:
  tokevo connect                             # Ollama on this computer
  tokevo connect --target http://localhost:1234/v1 --model qwen3-8b
  tokevo connect --approve                   # when you are the administrator",
        )
        .arg(
            value_arg(
                "target",
                "url",
                "The local model server, with an OpenAI-compatible API (default: Ollama)",
            )
            .default_value("http://localhost:11434/v1"),
        )
        .arg(value_arg(
            "target-key-env",
            "variable",
            "Environment variable with the local server's key, when it has one",
        ))
        .arg(value_arg(
            "name",
            "name",
            "Name of this computer (default: its host name)",
        ))
        .arg(
            value_arg("model", "id", "Share only this model; repeat it for more")
                .action(clap::ArgAction::Append),
        )
        .arg(
            value_arg("parallel", "n", "Requests at the same time, 1 to 16")
                .value_parser(clap::value_parser!(u8).range(1..=16))
                .default_value("2"),
        )
        .arg(flag(
            "approve",
            "Also add this computer as a provider, with your administrator sign-in",
        ))
        .arg(
            value_arg(
                "price-in",
                "usd",
                "With --approve: USD per 1M input tokens (default 0)",
            )
            .requires("approve")
            .requires("price-out"),
        )
        .arg(
            value_arg(
                "price-out",
                "usd",
                "With --approve: USD per 1M output tokens (default 0)",
            )
            .requires("approve")
            .requires("price-in"),
        )
        .arg(flag("json", "Print one line of JSON when connected"))
}

fn run_connect(matches: &clap::ArgMatches) -> ! {
    let text = |name: &str| matches.get_one::<String>(name).cloned();
    crate::connect::run(&crate::connect::ConnectOptions {
        target: text("target").unwrap_or_default(),
        target_key_env: text("target-key-env"),
        name: text("name"),
        models: matches
            .get_many::<String>("model")
            .map(|models| models.cloned().collect())
            .unwrap_or_default(),
        parallel: usize::from(*matches.get_one::<u8>("parallel").unwrap_or(&2)),
        approve: matches.get_flag("approve"),
        price_in: text("price-in"),
        price_out: text("price-out"),
        json: matches.get_flag("json"),
    })
}

fn eval_command() -> Command {
    Command::new("eval")
        .about("Score models or a routing policy on a test set, with what each one costs")
        .after_help(
            "
Every case is sent through the API as an ordinary request of your account, so it
is metered, limited and charged like one.

  # evals.yaml
  name: support
  models: [openai/gpt-5.4-mini, tokevo/auto]
  system: You answer for Acme support.    # optional
  parameters: {max_tokens: 400}           # optional, added to every request
  judge: openai/gpt-5.4                   # only for judge checks
  cases:
    - id: refund
      prompt: How long does a refund take?
      expect:                             # every check has to hold
        contains: [refund, 14 days]       # also exact, not_contains, regex
        judge: Says who to contact
    - id: order
      prompt: Extract the order number from \"order 1234 is late\" as JSON.
      expect:
        json_schema: {type: object, required: [order]}

Examples:
  tokevo admin eval evals.yaml --model tokevo/auto
  tokevo admin eval evals.yaml --draft tokevo.yaml --save
  tokevo admin eval evals.yaml --min-score 0.9     # exit code 1 below it",
        )
        .arg(
            Arg::new("file")
                .value_name("file")
                .required(true)
                .help("The test set"),
        )
        .arg(
            value_arg(
                "model",
                "id",
                "Model to test instead of the file's; repeat it for more",
            )
            .action(clap::ArgAction::Append),
        )
        .arg(value_arg(
            "draft",
            "setup-file",
            "Also test tokevo/auto under the routing policy of this setup file, without saving it",
        ))
        .arg(value_arg(
            "min-score",
            "share",
            "Fail when a candidate passes less than this share of the cases, 0 to 1",
        ))
        .arg(value_arg(
            "jobs",
            "n",
            "Requests at the same time, 1 to 16 (default 4)",
        ))
        .arg(flag(
            "save",
            "Keep the scores on the server, for the console's Evals page (no prompts or answers)",
        ))
}

fn eval_options(matches: &clap::ArgMatches) -> crate::lite::eval::EvalOptions {
    let text = |name: &str| matches.get_one::<String>(name).cloned();
    let number = |name: &str| -> Option<f64> {
        text(name).map(|value| match value.parse() {
            Ok(number) => number,
            Err(_) => clap::Error::raw(
                clap::error::ErrorKind::InvalidValue,
                format!("--{name} needs a number, not '{value}'\n"),
            )
            .exit(),
        })
    };
    crate::lite::eval::EvalOptions {
        file: text("file").unwrap_or_default().into(),
        models: matches
            .get_many::<String>("model")
            .map(|models| models.cloned().collect())
            .unwrap_or_default(),
        draft: text("draft").map(Into::into),
        jobs: number("jobs").unwrap_or(4.0) as usize,
        min_score: number("min-score"),
        save: matches.get_flag("save"),
    }
}

fn admin_command() -> Command {
    Command::new("admin")
        .about(
            "Administer a Tokevo install: providers, models, API keys, evals, any endpoint (JSON output)",
        )
        .after_help(
            "
Signs in with TOKEVO_ADMIN_TOKEN, else TOKEVO_LITE_ADMIN_EMAIL and
TOKEVO_LITE_ADMIN_PASSWORD, else the administrator `tokevo up` created.

Examples:
  tokevo admin provider list
  tokevo admin provider add --preset anthropic --auto --dry-run
  tokevo admin provider add --preset anthropic --auto
  tokevo admin auto                        # the same for the providers you have
  tokevo admin provider add --preset anthropic --models <id> --price-in 3 --price-out 15
  tokevo admin apply tokevo.yaml --dry-run
  tokevo admin key create ci
  tokevo admin api GET /v1/admin/status
  tokevo admin api POST /v1/organizations --data '{\"name\":\"Acme\",\"template\":\"api_only\"}'

Every endpoint is described at <url>/openapi.json.",
        )
        .arg_required_else_help(true)
        .subcommand_required(true)
        .arg(
            value_arg(
                "url",
                "url",
                "The install to administer (default: the one `tokevo up` runs)",
            )
            .global(true),
        )
        .subcommand(
            Command::new("provider")
                .about("Model providers")
                .subcommand_required(true)
                .arg_required_else_help(true)
                .subcommand(Command::new("list").about("List providers"))
                .subcommand(
                    provider_args(Command::new("add").about(
                        "Register a provider (or update it), price its models and switch them on",
                    ))
                    .arg(flag(
                        "dry-run",
                        "Print the models and prices without saving anything",
                    )),
                ),
        )
        .subcommand(
            Command::new("auto")
                .about("Check every model of every provider and set up the rest; safe to repeat")
                .after_help(
                    "
For each connected provider: finds its current models, sends each new one a very
short test request, adds those that answer at the provider's price or the public
list price, and leaves out the rest with the reason. Then it creates tokevo/best
and tokevo/fast with fallback, picks the cheapest model that can write for
Insights and turns Insights on.

What is already set stays as it is, prices too: a price that differs from the
list is shown as listed_in_per_million and listed_out_per_million. Running this
accepts the prices of the models it adds; --dry-run prints them first.",
                )
                .arg(summaries_flag())
                .arg(flag(
                    "dry-run",
                    "Test the models and print what would change, without saving anything",
                )),
        )
        .subcommand(
            Command::new("apply")
                .about("Make the install match a setup file; safe to repeat")
                .after_help(
                    "
The file lists what the install should have. Applying it again changes only what
differs. What the file does not mention stays as it is, and nothing is removed.

  # tokevo.yaml
  providers:
    - preset: openai               # its key is read from OPENAI_API_KEY
      auto: true                   # current models at list prices, fallback, Insights
    - name: Local models
      base_url: http://localhost:11434/v1
      models:                      # USD per 1M tokens
        qwen3: {input: 0, output: 0}
  limits:                          # USD per calendar month
    each_person: 50
    organization: 1000
  routing:                         # what tokevo/auto may choose, cheapest first
    tiers:
      fast: [openai/gpt-5.4-mini]
      frontier: [openai/gpt-5.4]
    escalate_on_tool_failures: true  # or {failures: 3, max_turns: 5, max_spend_share: 0.25}
    rules:                         # the first live rule that matches decides
      - name: nightly
        when: {tag: ['job:nightly']}
        use: {tier: fast}
        mode: shadow               # shadow, canary (with percent) or on

A provider's key comes from the variable key_env names, else the preset's own.
suggested: true instead of auto adds only a few models. summaries: true at the
top lets the Insights writer summarize what people type.",
                )
                .arg(
                    Arg::new("file")
                        .value_name("file")
                        .required(true)
                        .help("The setup file"),
                )
                .arg(flag(
                    "dry-run",
                    "Check the file and the providers, and print what would change",
                )),
        )
        .subcommand(
            Command::new("model")
                .about("Models")
                .subcommand_required(true)
                .arg_required_else_help(true)
                .subcommand(
                    Command::new("list").about("List every provider's models with their prices"),
                ),
        )
        .subcommand(eval_command())
        .subcommand(
            Command::new("key")
                .about("API keys")
                .subcommand_required(true)
                .arg_required_else_help(true)
                .subcommand(Command::new("list").about("List API keys (never their secrets)"))
                .subcommand(
                    Command::new("create")
                        .about("Create an API key and print it once")
                        .arg(
                            Arg::new("name")
                                .value_name("name")
                                .required(true)
                                .help("Name for the key"),
                        ),
                ),
        )
        .subcommand(
            Command::new("api")
                .about("Call any API endpoint as the administrator")
                .arg(
                    Arg::new("method")
                        .value_name("method")
                        .required(true)
                        .help("GET, POST, PUT, PATCH or DELETE"),
                )
                .arg(
                    Arg::new("path")
                        .value_name("path")
                        .required(true)
                        .help("Path, such as /v1/admin/status"),
                )
                .arg(value_arg("data", "json", "JSON request body")),
        )
}

fn run_admin(matches: &clap::ArgMatches) -> ! {
    use crate::lite::admin::AdminCommand;
    let text = |m: &clap::ArgMatches, name: &str| m.get_one::<String>(name).cloned();
    let command = match matches.subcommand() {
        Some(("provider", sub)) => match sub.subcommand() {
            Some(("add", add)) => AdminCommand::ProviderAdd {
                options: provider_options(add),
                dry_run: add.get_flag("dry-run"),
            },
            _ => AdminCommand::ProviderList,
        },
        Some(("auto", sub)) => AdminCommand::Auto {
            summaries: sub.get_flag("summaries"),
            dry_run: sub.get_flag("dry-run"),
        },
        Some(("apply", sub)) => AdminCommand::Apply {
            file: text(sub, "file").unwrap_or_default().into(),
            dry_run: sub.get_flag("dry-run"),
        },
        Some(("model", _)) => AdminCommand::ModelList,
        Some(("eval", sub)) => AdminCommand::Eval(eval_options(sub)),
        Some(("key", sub)) => match sub.subcommand() {
            Some(("create", create)) => {
                AdminCommand::KeyCreate(text(create, "name").unwrap_or_default())
            }
            _ => AdminCommand::KeyList,
        },
        Some(("api", sub)) => AdminCommand::Api {
            method: text(sub, "method").unwrap_or_default(),
            path: text(sub, "path").unwrap_or_default(),
            data: text(sub, "data"),
        },
        _ => unreachable!("clap requires a subcommand"),
    };
    crate::lite::admin::run(text(matches, "url").as_deref(), &command)
}

pub fn render_launch_help() -> String {
    build_command()
        .find_subcommand_mut("launch")
        .expect("launch subcommand exists")
        .render_help()
        .to_string()
}

pub fn run(argv: Vec<String>) -> ! {
    let mut command = build_command();
    let matches = match command.try_get_matches_from_mut(&argv) {
        Ok(matches) => matches,
        Err(err) => {
            err.exit();
        }
    };

    if matches.get_flag("version-flag") {
        println!("{CLI_VERSION}");
        std::process::exit(0);
    }

    match matches.subcommand() {
        Some(("mcp", sub)) => {
            if let Err(message) = crate::mcp::run(sub) {
                eprintln!("{message}");
                std::process::exit(1);
            }
        }
        Some(("version", _)) => {
            println!("{CLI_VERSION}");
        }
        Some(("org", sub)) => {
            if let Some((action, args)) = sub.subcommand() {
                let target = if action == "switch" {
                    args.get_one::<String>("organization").map(String::as_str)
                } else {
                    None
                };
                if let Err(e) = crate::organizations::run(action, target) {
                    crate::ui::logger::log_error(&e);
                    std::process::exit(1);
                }
            }
        }
        Some(("switch", sub)) => {
            if let Err(e) = crate::organizations::run(
                "switch",
                sub.get_one::<String>("organization").map(String::as_str),
            ) {
                crate::ui::logger::log_error(&e);
                std::process::exit(1);
            }
        }
        Some(("auth", sub)) => match sub.subcommand() {
            Some(("status", _)) => crate::commands::auth::run_auth_status(),
            Some(("logout", _)) => crate::commands::auth::run_auth_logout(),
            _ => crate::commands::auth::run_auth(
                sub.get_one::<String>("api-url").map(String::as_str),
                sub.get_flag("paste-token"),
                sub.get_one::<String>("org").map(String::as_str),
                sub.get_one::<String>("team").map(String::as_str),
            ),
        },
        Some(("auth-token", sub)) => crate::commands::auth::run_auth_token(
            sub.get_one::<String>("api-url").map(String::as_str),
            sub.get_one::<String>("token").map(String::as_str),
            sub.get_flag("stdin"),
            sub.get_one::<String>("org").map(String::as_str),
            sub.get_one::<String>("team").map(String::as_str),
        ),
        Some(("status", sub)) => {
            let timeout_ms = sub
                .get_one::<String>("timeout-ms")
                .and_then(|value| value.parse::<u64>().ok())
                .filter(|value| *value > 0)
                .unwrap_or(2_500);
            crate::commands::status::run_status(timeout_ms);
        }
        Some(("launch", _)) => {
            crate::launch::run(&argv[2..]);
        }
        Some(("orchestrate", sub)) => match sub.subcommand() {
            Some(("status", status)) => crate::commands::orchestrate::run_orchestrate_status(
                status.get_one::<String>("session").map(String::as_str),
            ),
            _ => {
                for (id, used) in [
                    ("worker-turns", sub.contains_id("worker-turns")),
                    ("verbose", sub.get_flag("verbose")),
                ] {
                    if used {
                        crate::ui::logger::log_warning(&format!(
                            "--{id} has no effect and will be removed"
                        ));
                    }
                }
                crate::commands::orchestrate::run_orchestrate(
                    crate::commands::orchestrate::OrchestrateOptions {
                        plan: sub.get_one::<String>("plan").cloned(),
                        config_path: sub.get_one::<String>("config").cloned(),
                        no_validators: sub.get_flag("no-validators"),
                        no_setup: sub.get_flag("no-setup"),
                        max_hours: sub.get_one::<f64>("max-hours").copied(),
                        session: sub.get_one::<String>("session").cloned(),
                        default_claude: sub.get_flag("default-claude"),
                    },
                )
            }
        },
        Some(("run", sub)) if sub.subcommand().is_none() => {
            let text = |name: &str| sub.get_one::<String>(name).cloned();
            let budget = text("budget").map(|raw| crate::commands::run::valid_budget(&raw));
            let result = budget.transpose().and_then(|budget| {
                crate::commands::run::run(crate::commands::run::RunOptions {
                    command: sub
                        .get_many::<String>("command")
                        .map(|c| c.cloned().collect())
                        .unwrap_or_default(),
                    budget,
                    model: text("model"),
                    name: text("name").unwrap_or_default(),
                    external_id: text("id"),
                    tags: sub
                        .get_many::<String>("tag")
                        .map(|t| t.cloned().collect())
                        .unwrap_or_default(),
                    report: text("report").map(Into::into),
                })
            });
            match result {
                Ok(code) => std::process::exit(code),
                Err(err) => {
                    crate::ui::logger::log_error(&err);
                    std::process::exit(1);
                }
            }
        }
        Some(("outcome" | "run", sub)) => {
            if let Err(err) = crate::commands::economics::command(sub) {
                crate::ui::logger::log_error(&err);
                std::process::exit(1);
            }
        }
        Some(("usage", sub)) => match sub.subcommand() {
            Some(("limits", limits)) => {
                crate::commands::usage::run_usage_limits(
                    &crate::commands::usage::UsageLimitsOptions {
                        provider: limits.get_one::<String>("provider").cloned(),
                        model: limits.get_one::<String>("model").cloned(),
                        source: limits.get_one::<String>("source").cloned(),
                        organization_id: limits.get_one::<String>("organization-id").cloned(),
                        json: limits.get_flag("json"),
                    },
                );
            }
            _ => crate::commands::usage::run_usage(
                sub.get_one::<String>("period")
                    .map(String::as_str)
                    .unwrap_or("month"),
                sub.get_flag("json"),
            ),
        },
        Some(("config", sub)) => match sub.subcommand() {
            Some(("show", _)) => crate::commands::config_cmd::run_config_show(),
            Some(("set", set)) => crate::commands::config_cmd::run_config_set(
                set.get_one::<String>("key")
                    .map(String::as_str)
                    .unwrap_or(""),
                set.get_one::<String>("value")
                    .map(String::as_str)
                    .unwrap_or(""),
            ),
            Some(("set-tag", set)) => crate::commands::config_cmd::run_config_set_tag(
                &set.get_many::<String>("tags")
                    .map(|values| values.cloned().collect::<Vec<_>>())
                    .unwrap_or_default(),
            ),
            Some(("clear-tag", _)) => crate::commands::config_cmd::run_config_clear_tag(),
            Some(("claude", claude)) => crate::commands::config_cmd::run_config_claude(
                claude.get_flag("remove"),
                claude.get_flag("model-selection"),
            ),
            Some(("vscode", vscode)) => crate::commands::config_cmd::run_config_vscode(
                vscode.get_flag("dry-run"),
                vscode.get_flag("force"),
                vscode
                    .get_one::<String>("agents")
                    .map(String::as_str)
                    .unwrap_or("all"),
            ),
            _ => {
                let mut command = build_command();
                let config = command
                    .find_subcommand_mut("config")
                    .expect("config subcommand exists");
                print!("{}", config.render_help());
            }
        },
        Some(("update", sub)) => crate::commands::update::run_update(sub.get_flag("force")),
        Some(("connect", sub)) => run_connect(sub),
        Some(("up", sub)) => crate::lite::run_up(&crate::lite::UpOptions {
            bundle: sub.get_one::<String>("bundle").cloned(),
            upgrade: sub.get_flag("upgrade"),
            json: sub.get_flag("json"),
            billing: sub.get_one::<String>("billing").map(|v| v == "on"),
            file: sub.get_one::<String>("file").map(Into::into),
            provider: provider_options(sub),
        }),
        Some(("down", sub)) => crate::lite::run_down(sub.get_flag("json")),
        Some(("doctor", sub)) => {
            crate::lite::doctor::run(sub.get_flag("fix"), sub.get_flag("json"))
        }
        Some(("admin", sub)) => run_admin(sub),
        Some(("disable-log", sub)) => {
            crate::commands::log_toggle::run_disable_log(sub.get_flag("session"))
        }
        Some(("enable-log", _)) => crate::commands::log_toggle::run_enable_log(),
        Some(("completion", sub)) => crate::commands::completion::run_completion(
            sub.get_one::<String>("shell")
                .map(String::as_str)
                .unwrap_or(""),
            sub.get_one::<String>("name").map(String::as_str),
        ),
        Some(("alias", sub)) => crate::commands::alias::run_alias(
            sub.get_one::<String>("name").map(String::as_str),
            sub.get_flag("remove"),
        ),
        Some(("uninstall", sub)) => {
            crate::commands::uninstall::run_uninstall(sub.get_flag("force"), sub.get_flag("purge"))
        }
        _ => {
            let mut command = build_command();
            let _ = command.print_help();
            println!();
            std::process::exit(1);
        }
    }
    std::process::exit(0);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_command_tree_parses_and_carries_every_command() {
        let command = build_command();
        command.clone().debug_assert();
        for name in [
            "version",
            "auth",
            "auth-token",
            "status",
            "launch",
            "usage",
            "config",
            "update",
            "disable-log",
            "enable-log",
            "completion",
            "alias",
            "uninstall",
            "up",
            "connect",
            "down",
            "doctor",
            "admin",
        ] {
            assert!(
                command.find_subcommand(name).is_some(),
                "missing subcommand {name}"
            );
        }
        let status = command.find_subcommand("status").unwrap();
        assert!(status
            .get_arguments()
            .any(|arg| arg.get_long() == Some("timeout-ms")));
        let usage = command.find_subcommand("usage").unwrap();
        let limits = usage.find_subcommand("limits").unwrap();
        assert!(limits
            .get_arguments()
            .any(|arg| arg.get_long() == Some("provider")));
        assert!(!limits
            .get_arguments()
            .any(|arg| arg.get_long() == Some("team-id")));
        assert!(limits
            .get_arguments()
            .any(|arg| arg.get_long() == Some("json")));
    }

    #[test]
    fn launch_help_renders_with_the_examples() {
        let help = render_launch_help();
        assert!(help.contains("tokevo launch claude --check"));
        assert!(help.contains("--no-pin-claude"));
        assert!(help.contains("tokevo launch claude --model minimax "));
        assert!(help.contains(&format!(
            "Agent to launch: {}.",
            crate::launch::tool_names().join(", ")
        )));
        for retired in ["model slug", "tokevo launch minimax", "<model-slug>"] {
            assert!(!help.contains(retired), "{retired}");
        }
        let root = root_after_help();
        assert!(root.contains("launch claude --model <id>"));
        assert!(!root.contains("<model-slug>"));
    }
}
