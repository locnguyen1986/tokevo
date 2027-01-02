# `tokevo run`

`tokevo run [options] -- <command>` runs a command, puts every agent it starts into one server run, and prints what the run cost. The reasons are in [ADR-0038](../../docs/adr/0038-a-factory-run-has-one-budget.md).

```bash
tokevo run -- ./factory.sh
tokevo run --budget 5 --model glm-5 --report run.json -- ./factory.sh
```

| Option | Meaning |
|---|---|
| `--budget <usd>` | Core refuses the run's requests once its metered cost has reached this amount. Needs core 3.9 or later; an older server is refused instead of ignored |
| `--model <id>` | One catalog model for every wrapped agent. A `--model` or `-m` that the command gives an agent is dropped |
| `--name <name>` | The run's `workload`, default `factory`. A name always has the same acceptance, "The command exits with 0" |
| `--id <id>` | Your own `external_id`. The same id returns the same run, and a closed run cannot start again |
| `--tag <tag>` | As for `tokevo launch` |
| `--report <file>` | JSON: `run_id`, `state`, `exit_code`, `requests`, `tokens`, `cost_usd`, `budget_usd`, `budget_reached` |

`tokevo run begin`, `show` and `end` are the parts for a tool that sends `X-Tokevo-Run-Id` itself.

## What the command gets

- **`PATH`** starts with a private folder of small scripts, one for each installed agent: `claude`, `codex`, `opencode` and `dsh`. A script runs `tokevo __agent <folder> <name>`, which leaves the folder out of its own `PATH` and calls `tokevo launch`. An agent that is not installed gets no script, so a command that looks for it does not find it.
- `copilot` has no setting for request headers. `pi`, `omp` and `droid` read theirs from a file that stays after the run, where a closed run would break the next start. They are left alone, and `tokevo run` warns when one is installed.
- **`.run.json`** in the same folder holds the run id, the model, the tags and, when they came from the environment, the key and the address. Only the owner can read it, and it goes with the folder when the run ends. A factory may start its agents with a cleaned environment; the script reads from this file what is missing.
- Without `--model`, Claude Code gets the saved default model when the server needs a catalog model, and is refused with a hint when there is none. Nobody is there to pick one.
- Questions about the agent itself (`--version`, `--help`, `auth`, `login`, `mcp`, `config` and similar) go straight to the real program.
- The agent gets the folder in its `PATH` again, so an agent that starts another agent stays in the run.
- **`ANTHROPIC_BASE_URL`, `ANTHROPIC_API_KEY`, `ANTHROPIC_CUSTOM_HEADERS`, `OPENAI_BASE_URL` and `OPENAI_API_KEY`** point to Tokevo, for programs that call an API without an agent. `ANTHROPIC_AUTH_TOKEN` and `CLAUDE_CODE_OAUTH_TOKEN` are removed. OpenAI clients have no variable for extra headers, so their requests are on the key but not in the run.
- **`TOKEVO_RUN_ID`** is the run. Every launcher sends it as `X-Tokevo-Run-Id` ([attribution](attribution.md)).
- No update and no Claude Code pin during the run, because a factory starts agents side by side.

A `--settings` that the command gives Claude Code is kept: its hooks and permissions stay, and Tokevo adds its own values for the endpoint and the headers. Outside a run `tokevo launch claude` refuses the option.

## Output and exit code

Standard output belongs to the command. Everything Tokevo prints goes to standard error. The exit code is the command's own, and decides whether the run is `completed` or `failed`. After the command ends, the CLI waits a few seconds until the number of metered requests stays the same, then closes the run.

"No request was served by Tokevo" means that the command made none, that its agents used a login of their own, or that Tokevo refused every one, for example for a model that is not in the catalog.

## Source

`src/commands/run.rs`, `src/commands/economics.rs`, `src/launch/telemetry.rs` (`request_headers`) and `src/claude/settings.rs` (`take_settings`).
