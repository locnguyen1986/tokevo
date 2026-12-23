# `tokevo orchestrate`

Source: `tokevo-cli/src/orchestrator/mod.rs` (engine),
`src/commands/orchestrate.rs` (command surface).
Related: `src/orchestrator/{checklist,config,templates,runner,git,run_file,context,hooks,display}.rs`,
embedded prompt templates under `tokevo-cli/orchestrator/`.

The orchestrator turns a markdown plan into a phase/task checklist and drives
Claude Code agents through it: planning agents decide the work and the quality
gates, worker agents implement tasks in parallel git worktrees, and validator
agents plus shell checks decide what counts as done. Everything runs locally —
the only network traffic is the agents' own API calls through the Tokevo
router (or the machine's Claude auth with `--default-claude`).

```bash
tokevo orchestrate --plan ./PLAN.md    # New session from a plan
tokevo orchestrate                     # Interactive: new session or resume
tokevo orchestrate --session <dir>     # Resume a specific session
tokevo orchestrate status              # Progress of the latest session
tokevo orch ...                        # Alias
```

## Pipeline

1. **Planner** (`planner` template, 2 attempts): reads the plan, researches the
   repo, writes `CHECKLIST.json` — phase *outlines* plus a `cycle_config`
   naming the shell checks and validator templates for this project. The
   orchestrator auto-repairs common structural mistakes (missing ids/statuses,
   duplicate task ids, legacy `depends_on`), validates that the chosen shell
   check binaries exist on PATH and the validator templates resolve, and feeds
   failures back into the retry.
2. **Phase planner** (per phase, 2 attempts): fills the current phase with
   tasks, each carrying acceptance criteria and a `batch` number.
3. **Batches**: tasks in the same batch run from a queue, up to 5 at once, each
   in its own git worktree under `.tokevo/worktrees/`. A worker that finishes
   takes the next task at once, so one slow task does not hold up the rest.
   The tasks then merge back one at a time. A merge conflict spawns the
   `conflict_resolver` agent; if it cannot resolve it, or git refuses the merge,
   the task's branch is kept and the task is re-run on the base branch. A
   single-task batch, a non-git work dir, or a checkout with uncommitted changes
   to tracked files runs sequentially with no worktree. A worktree is removed
   only when it is clean, and a branch only when it is merged; anything else is
   kept and named in the output.
4. **Gates**: after each task, `every_batch` shell checks run; at phase end,
   `end_of_phase` checks and validator agents run; after the last phase, all of
   them run once more. Shell checks run one after another. Validator agents
   only read the tree, so they run side by side (up to 5), and their verdicts
   are reported in configuration order. A failing gate spawns a fix task (`1.1.1`, `1.1.2`, …)
   with the output of every failed check as guidelines — bounded by a retry
   budget, and bailing early when a retry reproduces byte-identical failures
   (fingerprints scrub timestamps and commit hashes first).
   A task whose worker failed, or whose checks still fail after that, is marked
   failed; the run goes on with the other tasks and its phase stays open.
5. **Bookkeeping**: if a worker forgets to commit, the orchestrator commits for
   it — staging only business-relevant files and never sensitive ones (.env,
   keys, credentials). Task summaries append to `.tokevo/history/<run>/` and
   are committed separately.

Shell checks run with a 2-minute deadline in their own process group, so a
timeout kills what the check started too. Because that group is not the
terminal's, the orchestrator passes a Ctrl-C (graceful stop) on to a running
check's group itself. Their stdout and stderr are read
while they run, so a check can print any amount (each stream keeps its last
1 MiB). A background process the check leaves holding the pipes delays the
result by at most 2 seconds.

Agents get their prompt on stdin, never as a command-line argument. A rendered
prompt carries up to `max_context_chars` of previous-run context (100,000 by
default), which does not fit in one argument on Linux (128 KiB) or in a Windows
command line (32,767 characters, or 8,191 through cmd.exe for npm's
`claude.cmd`). On Windows `claude` is looked up through `PATH` and `PATHEXT`,
so npm's `claude.cmd` shim is found. The Windows lookup
is unit-tested on every platform but has not been run on Windows.

Each agent run is one Claude Code conversation with an id the orchestrator
assigns (`--session-id`). A retry after a transient failure or a timeout
resumes that conversation (`--resume`) with a short "continue" message
instead of starting over. The retry's request then begins with the failed
attempt's whole conversation, which the upstream may already hold in its
prompt cache, and keeps the work the attempt had done. If the failed attempt
never saved a conversation, the retry starts afresh under the same id. The id
also tags the run: Claude Code sends it as its session id on every request,
and the run folder's `meta.json` and the `on_run_start` and
`on_run_complete` hook payloads carry it as `sessionId` / `claude_session_id`,
with `attempts` and the cache-read token count.

The worker template puts its static part (workflow, rules) first and the
per-task sections (working directory, assigned task, phase context, validator
feedback) after it, so upstreams with automatic prefix caching (OpenAI-style,
vLLM) can reuse that part across tasks. Anthropic caches only at explicit
breakpoints, and the prompt is one text block, so this layout does not help
there. A customised worker template keeps its own layout.

Progress checkpoints after every batch (`checkpoint.json`), so a killed run
resumes where it stopped. On unix, one Ctrl-C requests a graceful stop at the
next boundary; a second aborts immediately. After a stop, the time limit or a
failed task, the session stays open: resuming it runs the pending and failed
tasks again.

The command exits 0 only when every phase is complete and the final checks
pass. Any other end exits 1 and prints the command that resumes the session.

## Sessions and files

| Path | What |
|---|---|
| `~/.tokevo/orchestrator/config.yaml` | Orchestrator config (profiles, limits, hooks). Created on first run. |
| `~/.tokevo/orchestrator/templates/<name>/` | Agent prompt templates (`prompt.md` + `config.yaml`). Built-ins re-sync on every run; custom ones are never touched. Project-local overrides: `.tokevo/templates/<name>/`. |
| `~/.tokevo/orchestrator/skills/` | Skills referenced by templates via `{skills_dir}` (includes `plan_verification/validate_checklist.py`). |
| `~/.tokevo/orchestrator/sessions/<name>/` | One session: `PLAN.md` copy, `session.json`, `runs/` (run folders, `CHECKLIST.json`, `checkpoint.json`). |
| `<repo>/.tokevo/history/` | Per-run task summaries, committed to the repo. |
| `<repo>/.tokevo/worktrees/` | Ephemeral worktrees; gitignored automatically; orphans that hold no work are swept at startup. |

## Flags

| Flag | Behavior |
|---|---|
| `--plan <file>` | Create a new session and copy the plan into it. |
| `--session <dir>` | Resume that session (checkpoint + checklist state). |
| `-c, --config <path>` | Explicit config file (default: global, then project-local). |
| `--no-validators` | Run no validator agents. Shell checks still run. |
| `--no-setup` | Run no planning agents. The session must have a `CHECKLIST.json`; phases without tasks stay open. |
| `--max-hours <n>` | Stop starting new phases after this budget. |
| `--default-claude` | Strip the Tokevo auth env; agents use the machine's own Claude auth. Model env vars in profiles are preserved. |

## Tokevo env bridge

Unless `--default-claude` is given, each configured profile that doesn't carry
its own `ANTHROPIC_AUTH_TOKEN`/`ANTHROPIC_API_KEY` inherits the same env plan
`tokevo launch claude` builds (router base URL, key and transport tuning).
Saved Tokevo model tiers, context and compaction settings are not injected.
Profiles without an explicit main, tier, subagent or custom model environment setting
use Claude's `--model default` session reset, so a saved Claude selection cannot
leak into an ordinary Pool run. Explicit profile models remain authoritative.
Requires `tokevo auth` first and server routes for the models Claude selects.
Before applying the bridge, ordinary profiles require the server's
`X-Tokevo-Native-Claude-Routing: configured` response on `GET /v1/models`.
Missing configuration, an old server, or a failed check stops orchestration with
an actionable error. Explicit model profiles and profiles with their own auth
do not require this signal. No saved catalog model is selected as a fallback.

For a deployment serving only Tokevo catalog models, configure a profile
explicitly rather than relying on the saved CLI default:

```yaml
profiles:
  default:
    env:
      ANTHROPIC_MODEL: "your-configured-catalog-model"
```

## Hooks

`config.yaml` may bind shell commands to engine events (`on_run_complete`,
`on_validation_result`, `on_error`, …). Hooks are observational: they get the
JSON payload on stdin and `TOKEVO_EVENT`/`TOKEVO_WORK_DIR`/
`TOKEVO_SESSION_DIR` in the environment; failures and timeouts log warnings
and never abort the pipeline.

## Scope

The orchestrator runs entirely on the local machine and calls the same `/v1` inference API as any other client. It has no plan chat (without a plan the CLI errors with instructions: `--plan <file>`), no interactive TUI or REPL (the engine speaks through a plain line display, identical interactive or piped), and no cloud dispatch to a backend service.
