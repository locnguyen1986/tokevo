# tokevo-cli/src/orchestrator

## checklist.rs

CHECKLIST.json — phases, batches, the task state machine, auto-repair. Port of src/orchestrator/checklist.ts.

### `sanitize_id`

Make an id safe to appear in filesystem paths and git branch names: anything outside [A-Za-z0-9._-] becomes '-'. CHECKLIST.json is written by an LLM planner reacting to a user-supplied plan (and is sometimes hand edited), so ids are attacker-influenceable — a phase id like "../../../home/user/.ssh/x" must never traverse out of the history dir. Replacing '/' and '\\' (and ':' for Windows drives) makes any remaining dots inert: without a separator, ".." is just filename text.

### `Checklist::batches`

Group a phase's tasks by batch number, batches sorted ascending.

### `Checklist::mark_fixes_verified`

Verify every fix task created for `target`, and their own fixes: its checks pass now, so whichever attempt got there, the rest are settled.

### `Checklist::prepare_resume`

Prepare a saved checklist for another run: a task that was running when the last one ended runs again, and fix tasks that never settled go, because the check they were for creates new ones if it still fails.

### `Checklist`

Auto-repair / validation (on the raw JSON)

### `Checklist::repair`

Fix the structural mistakes planners actually make: missing ids and statuses, absent cycle_config, duplicate task ids, legacy depends_on.

- `let tid = task`: Duplicate ids across all phases get a -N suffix.
- `let has_deps = task.contains_key("depends_on") || task.contains_key("dependsOn");`: Legacy depends_on → batch 1.

### `Checklist::validate`

Hard errors and soft warnings on raw checklist JSON. Run repair first.

### `hostile_ids_cannot_traverse_paths`

CHECKLIST.json ids come from an LLM reacting to a user-supplied plan (or a hand-edited file); phase ids become filesystem paths and task ids become worktree/branch names, so a hostile id must never survive repair with separators in it.

### `round_trips_the_frozen_json_shape`

The JSON written back must keep the TS-era snake_case shape — old sessions and the planner templates both speak it.

## config.rs

config.yaml parsing, session management, global-dir init. Port of src/orchestrator/config.ts.

### `global_orchestrator_dir`

~/.tokevo/orchestrator — config, templates, skills, sessions. Lives under the band's config dir (`~/.tokevo-stag/orchestrator` for `tokevo-stag`), so sessions and templates are isolated per band like everything else there.

### `interpolate_env`

Replace $ENV_VAR / ${ENV_VAR} with environment values, warning on unset.

- `let end = value[i..].find('$').map_or(bytes.len(), |at| i + at);`: Copy up to the next '$': it is ASCII, so this never cuts a multi-byte character.

### `discover_config`

Global config first, project-local .tokevo/orchestrator/config.yaml second.

### `create_session`

Create ~/.tokevo/orchestrator/sessions/\<random-name>/ stamped with the workDir it belongs to.

### `list_sessions`

Sessions created from the current workDir, newest-first by last use.

### `init_orchestrator`

Ensure ~/.tokevo/orchestrator exists with config.yaml, templates, skills.

## context.rs

Previous-runs context for prompt injection. Port of src/orchestrator/context.ts.

### `needs_previous_runs_context`

Validators get targeted context via phase_tasks; these three inject runs.

### `build_runs_context`

Recent 3 runs in full, older runs as Summary only, capped at max_chars. `phase_run_ids` (when non-empty) scopes the context to the current phase.

- `let head = &result[..floor_char_boundary(&result, max_chars)];`: Cut on a newline inside the cap; a UTF-8 boundary is guaranteed because '\n' is single-byte.

### `older_runs_shrink_to_summaries_and_the_cap_holds`

- `assert!(context.contains("Run 001 (worker) — Summary Only"));`: Runs 1-2 summary-only, 3-5 full.
- `let ids: BTreeSet<u64> = [4, 5].into_iter().collect();`: Phase scoping filters to the given ids.
- `let capped = build_runs_context(dir.path(), 80, 6, None);`: The cap truncates with the marker.
- `assert_eq!(`: No runs before id 1.

## display.rs

Line-based orchestrator display.

The TS orchestrator had two fronts: an Ink/React TUI and this — the plain event-to-line renderer it fell back to without a TTY. The Rust port keeps only the line renderer: every engine event still reaches the terminal, in order, and the output is identical whether interactive or piped to a log. Parallel workers print through a shared lock so lines never interleave.

## embedded.rs

Embedded orchestrator templates and skills.

The files are tokevo-cli/orchestrator/, included at build time. The binary carries them so `tokevo orchestrate` works before ~/.tokevo/orchestrator/ exists; init_orchestrator() syncs them there, where users may override.

### `EMBEDDED_TEMPLATES`

(template name, file name, content)

### `EMBEDDED_SKILLS`

(skill name, file name, content). The tokevo_cli skill is the reference in tokevo-cli/SKILL.md; `tokevo` installs skills/tokevo_cli/SKILL.md for Claude Code, which is a separate document (see skills.rs).

## git.rs

Git plumbing: smart staging, fallback commits, worktrees, merges. Port of src/orchestrator/git.ts.

Business-relevance filter (what a fallback commit may stage)

### `git`

Run git with args in work_dir; Ok(stdout) only on exit 0.

### `SENSITIVE_DIRS`

Directories whose entire contents are off limits to a fallback commit.

### `SENSITIVE_NAME_FRAGMENTS`

Name fragments that make a file sensitive regardless of extension — secrets.yaml, vault.hcl and credentials.toml all pass the extension allowlist, so the name itself has to carry the decision. Erring toward exclusion is safe here: a skipped file just isn't auto-committed; the worker (a human-reviewed agent commit) can still include it deliberately.

### `smart_git_add`

Stage business-relevant, non-sensitive changes — tracked and untracked alike. Tracked files get the same sensitivity gate as untracked ones: a repo legitimately tracking secrets.yaml or vault.hcl (encrypted, SOPS, templates) must not have a worker's edit to it auto-committed unreviewed.

- `let tracked = git(`: Paths relative to work_dir, unquoted: that is what `git add` run there takes, also when work_dir is below the repository root.

### `git_commit_fallback`

If the worker didn't commit, commit for it (business-relevant files only).

### `create_worktree`

- `let base = work_dir.join(WORKTREE_BASE);`: An earlier attempt's worktree or branch may have been kept because it still holds work, so take the first free name.

### `remove_worktree`

Remove a worktree and its branch, but only what holds nothing that would be lost: files left uncommitted keep the worktree, commits that are not merged into the checkout's HEAD keep the branch. Returns a message saying what was kept and where, `None` when everything was removed.

### `is_clean_worktree`

An empty directory, or a worktree of its own with nothing uncommitted. A directory git does not know as a worktree root would report the enclosing repository's status, so it only counts as clean when it is empty.

### `cleanup_orphaned_worktrees`

Remove what an interrupted run left behind. Returns a message per worktree or branch that was kept because it still holds work.

### `has_uncommitted_changes`

Do tracked files have changes that are not committed? The orchestrator's own `.gitignore` entry and history do not count.

### `begin_conflicted_merge`

Restart the merge (for the conflict resolver to work on), then commit or abort depending on whether conflicts remain afterwards. False when git refused to start it, for example because the merge would overwrite local changes: there is nothing to resolve then.

### `has_conflict_markers`

Does a file still carry merge conflict markers? `git add` clears a file's unmerged stage the moment the resolver stages it, whether or not the markers were actually removed — so an index check alone would commit a half-resolved file to the user's branch as if the conflict were fixed. The bare `=======` divider is common legitimate text (markdown underlines), so only the unambiguous start/end markers decide.

- `return false;`: Unreadable (binary, deleted): nothing texty to mis-commit.

### `finish_or_abort_merge`

True only when the branch really is part of HEAD afterwards.

- `let root = git(work_dir, &["rev-parse", "--show-toplevel"])`: git names conflicted files relative to the repository root.
- `if is_merged(work_dir, branch) {`: The resolver may have committed the merge itself.

### `commit_history_update`

Stage + commit the session history directory (best effort).

### `leftover_conflict_markers_abort_the_merge`

`git add` clears a file's conflict stage whether or not the resolver actually removed the markers; the content check is what stops a half-resolved file being committed as a successful merge.

- `git(repo, &["switch", "-qc", "side"]).unwrap();`: Two branches touching the same line.
- `assert!(begin_conflicted_merge(repo, "side"));`: Conflicted merge; "resolver" stages the file WITH markers left in.
- `assert!(begin_conflicted_merge(repo, "side"));`: A genuinely resolved file commits.

### `secretlike_names_and_dirs_are_sensitive`

secrets.yaml and vault.hcl pass the extension allowlist; the name and directory checks are what keep them out of fallback commits.

### `worktree_lifecycle_against_a_real_repo`

- `std::fs::write(Path::new(&wt.path).join("b.rs"), "pub fn b() {}\n").unwrap();`: Commit in the worktree, merge it back.
- `std::fs::write(repo.join("secrets.yaml"), "key: placeholder\n").unwrap();`: A TRACKED sensitive file: committed once by a human, then modified by a "worker". The fallback commit must not pick the edit up — the tracked path used to skip the sensitivity gate entirely.
- `std::fs::write(repo.join("c.rs"), "pub fn c() {}\n").unwrap();`: Fallback commit stages relevant files only.

### `repo`

- `vec!["config", "core.autocrlf", "false"],`: Git for Windows would turn "\n" into "\r\n" on checkout.

### `a_merge_git_refuses_is_not_resolved_and_keeps_the_branch`

- `std::fs::write(repo.join("f.js"), "mine\n").unwrap();`: The person's own edit, not committed.
- `let retry = create_worktree(repo, "B1-1-1", "main").unwrap();`: A retry of the same task gets its own name.

## hooks.rs

Observational shell hooks at orchestrator events. Port of src/orchestrator/hooks.ts.

Hooks receive the JSON payload on stdin and TOKEVO_EVENT / TOKEVO_WORK_DIR / TOKEVO_SESSION_DIR in the environment. Failures log warnings, never abort.

### `named_hooks_resolve_and_unknown_names_are_skipped`

- `assert_eq!(`: Entries with neither command nor hook resolve to nothing.

## mod.rs

The tokevo orchestrator: phase-based parallel execution of AI agents.

Port of src/orchestrator/orchestrator.ts. The engine is 1:1 — planner → phase planner → batched workers in git worktrees → merges with a conflict resolver → shell-check/validator gates with fix tasks and fingerprint bail-outs → checkpointed resume. What did NOT come across, and why:

- The Ink/React TUI and readline REPL. The engine now talks through the line display (display.rs) whether interactive or piped. `--legacy-repl` is gone with them.
- Interactive plan chat. Without a plan the CLI says how to provide one (--plan, or PLAN.md in the session) instead of opening a chat TUI.
- Cloud dispatch. The server endpoints it called no longer exist; there is nothing left to call.

Second Ctrl-C: stop waiting, exit like an uncaught SIGINT would.

Cycle-config validation (tools exist, templates exist)

### `FINAL_CHECKS`

What a fix task for the final checks repairs.

### `build_failure_fingerprint`

Normalized fingerprint of a failed gate, so a retry that reproduces the exact same failures bails out instead of burning more worker runs. Timestamps and commit hashes are scrubbed like the TS version.

### `scrub_volatile`

- `if ch.is_ascii_hexdigit() && ch.is_ascii_lowercase() || ch.is_ascii_digit() {`: Hex hashes 7-40 chars on word boundaries.

### `extract_binary_from_command`

- `while let Some(token_end) = cmd.find(char::is_whitespace) {`: Strip leading VAR=value assignments.

### `validate_cycle_config`

- `if !is_runner && crate::process::resolve_command_path(&binary).is_none() {`: resolve_command_path is `command -v` — existence, not `--version`, which plenty of legitimate check binaries (sh, test, go vet) fail.

### `PhaseLoopEnd`

How the phase loop ended.

- `Finished,`: Every phase was visited.
- `Interrupted(String),`: Ctrl-C or the time limit; the session resumes where it stopped.

### `Orchestrator::run`

- `let total_elapsed = self.prior_elapsed_seconds + self.start_time.elapsed().as_secs_f64();`: Final summary + hook, success or not.

### `Orchestrator::run_pipeline`

- `let checklist = self.run_planner_setup().map_err(|err| {`: Phase 1: planner creates CHECKLIST.json (phase outlines + cycle_config).
- `if let PhaseLoopEnd::Interrupted(reason) = self.run_phase_loop() {`: Phase 2: per-phase planning + batched execution.
- `let final_passed = self.run_final_validation();`: Phase 3: final validation with QA fix rounds.
- `let result = self.session_result(final_passed);`: Only a session with nothing left to do is complete; any other one resumes with its failed tasks.
- `if !self.config.cleanup.is_empty() && !stop_requested() {`: Phase 4: optional cleanup steps.

### `Orchestrator::interrupted`

Save the session so that it resumes, and say how.

### `Orchestrator::session_result`

Ok only when every phase is complete and the last check passed.

### `Orchestrator::preflight`

- `if let Some(session_dir) = &self.config.session_dir {`: Copy the plan into the session so resume is self-contained.

### `Orchestrator::run_planner_setup`

- `let cycle_errors = validate_cycle_config(`: Do the cycle-config tools actually exist here?
- `let mut checklist = checklist;`: Planner writes phase outlines only — the phase planner owns tasks.

### `Orchestrator::run_phase_planner`

- `let checklist_path = self.checklist_path();`: The phase planner writes tasks into CHECKLIST.json on disk — reload and adopt them for this phase.

### `Orchestrator::run_phase_loop`

- `if !self.config.no_planning`: Fill tasks via the phase planner (bounded attempts).
- `if stop_requested() {`: A stopped planner may have written nothing, or only part.
- `if !stop_requested() {`: Phase-end validation. A stop leaves the phase open: its unfinished tasks run when the session resumes.

### `Orchestrator::run_final_validation`

Did the last check over the whole project pass? False without running it when a phase is still open.

### `Orchestrator`

Phase-end validation with QA fix rounds

### `Orchestrator::run_phase_end_validation`

- `let still_failing = |orchestrator: &mut Orchestrator| {`: Tasks only this gate could verify. The ones that already passed their own checks stay verified; the final gate checks them again.

### `Orchestrator::execute_batch_parallel`

- `let parallel = DEFAULT_MAX_PARALLEL.min(worktrees.len());`: Run workers from a queue, at most DEFAULT_MAX_PARALLEL at once. A worker that finishes takes the next task straight away, so one slow task no longer holds up the four that would have followed it in a fixed batch of five.
- `let results = run_queue(&jobs, parallel, |(task, wt_path)| {`: None: a stop came before this task started.
- `self.display.info("Merging and validating:");`: Merge sequentially, validating after each merge.
- `Some(result) => {`: Merge only what a worker finished.

### `Orchestrator::merge_task`

Merge one worker's branch and check the result. A merge that cannot be completed runs the task again in the checkout itself.

- `self.display.info(&format!(`: Serialize: rerun the task on the base branch.

### `Orchestrator::run_worker_for_task`

One worker run in work_dir, with git bookkeeping: fallback commit if the worker didn't commit, history append for main-dir runs, and the files-changed capture. Thread-safe (&self; checklist untouched).

- `if is_main_dir {`: Sequential runs write history before the fallback commit so the commit picks the history file up; worktree runs append post-merge.

### `Orchestrator::settle_worker`

Record how a task's worker ended. True when it finished the task, which is then implemented and ready for its checks. A worker cut short by a stop leaves its task pending for the next session.

### `Orchestrator::execute_task_with_validation`

Sequential path: worker → gate → fix sub-tasks.

### `Orchestrator::validate_and_fix_task`

Gate a task; on failure spawn fix sub-tasks (1.1.1, 1.1.2 …) until it passes, the failures repeat verbatim, or the retry budget runs out. A stop leaves the task implemented; the next session checks it.

- `if stop_requested() {`: A check the stop itself interrupted says nothing about the task.

### `Orchestrator::run_validation_gate`

- `let mut shell_results = Vec::new();`: 1. Shell checks (sequential; each capped at 2 minutes).
- `for v in &matching_validators {`: Validators only read the tree and each reports its own verdict, so they run side by side (same cap as workers); results are reported in configuration order.

### `Orchestrator::run_template`

- `let session_id = runner::new_session_id();`: One Claude Code session per run, shared by its retries.
- `let previous_runs = if needs_previous_runs_context(&step.template) {`: Previous-runs context, phase-scoped for workers when available.

### `Orchestrator::ensure_phase_history_file`

- `let phase_id = checklist::sanitize_id(phase_id);`: Repair sanitizes every id on load; sanitize again here so no other path into this function can turn an id into a traversal.

### `Orchestrator::load_checkpoint`

Ok(None): no checkpoint (fresh session). Err: a checkpoint exists but does not parse — resuming anyway would restart run_counter from 0 and overwrite the session's run folders and history, so that is a hard error the user has to look at, not a silent fresh start.

### `run_queue`

Run `work` over `items` on at most `parallel` threads that take the next item as soon as they finish one, and return the results in item order.

### `SHELL_CHECK_OUTPUT_CAP`

Each stream keeps its last this-many bytes; the end of a failing check's output is where the error is, and it feeds a fix task's prompt.

### `SHELL_CHECK_DRAIN_GRACE`

How long to keep reading after the check exits, for output still in the pipes. A background process the check started can hold them open; the check's result must not wait for it.

### `run_shell_check_in`

Run one shell check with a deadline, reading its stdout and stderr while it runs. Reading only after exit deadlocks as soon as the check writes more than a pipe buffer (64 KiB on Linux): the child blocks on the write, the parent waits for an exit that never comes, and the check sat there until the deadline killed it.

The check runs in its own process group so a timeout can kill everything it started. That group is not the terminal's foreground group, so Ctrl-C no longer reaches it directly: once `stop` reports a graceful stop, the check's group gets the SIGINT the terminal would have sent it.

- `#[cfg(unix)]`: Its own process group, so a timeout kills what the shell started too.
- `let (tx, rx) = channel::<(usize, Option<Vec<u8>>)>();`: (stream, chunk); None marks that stream's end.
- `Err(RecvTimeoutError::Disconnected) => {`: Both readers are done, so recv_timeout no longer waits: pace the poll here, or a check that closed its output but keeps running spins a core until it exits or hits the deadline.
- `let kill_group = |child: &mut std::process::Child| {`: Past the deadline, or when the check can no longer be polled, the whole process group goes: descendants must not outlive the check.

### `best_error`

Best error message: stderr, else output head, else the exit code.

### `gate_failure_text`

What every failed check said, shell checks and validators alike: the text a fix task works from.

### `a_corrupt_checkpoint_is_a_hard_error_not_a_fresh_start`

A checkpoint that exists but does not parse must stop the run loudly: silently treating it as "no checkpoint" restarts run numbering and overwrites the session's run folders.

- `std::fs::remove_file(runs.join(CHECKPOINT_FILENAME)).unwrap();`: Absent checkpoint is a normal fresh session.

### `a_slow_worker_does_not_hold_up_the_queue`

- `use std::sync::atomic::AtomicUsize;`: Item 0 waits for item 9 to finish. In fixed batches of five (the old chunks(5)) item 9 could only start after item 0 returned, so item 0 would time out; a queue lets the other four slots run items 1..9 meanwhile.
- `assert!(results.iter().enumerate().all(|(i, (item, _))| i == *item));`: Results come back in item order, whatever order they finished in.

### `the_worker_prompt_puts_its_static_part_first`

- `let template = include_str!("../../orchestrator/templates/worker/prompt.md");`: Everything before the first per-task placeholder may only use placeholders that stay the same for a whole session, so upstreams with automatic prefix caching can reuse it across tasks.

### `tests`

Shell checks (unix shells; the reader loop is platform-neutral)

### `thread_cpu`

This thread's CPU time: the check's poll loop runs on the caller.

### `a_check_that_closes_its_output_but_keeps_running_does_not_spin`

- `let before = thread_cpu();`: Both readers finish at once, so the output channel is disconnected for the whole second the check still runs.

### `a_graceful_stop_interrupts_the_checks_process_group`

- `let dir = tempfile::tempdir().unwrap();`: The check is outside the terminal's foreground group, so the orchestrator passes Ctrl-C on itself; the shell's foreground `sleep` gets it too, as it would from the terminal.

### `a_check_that_writes_a_megabyte_to_each_stream_completes`

- `let (result, elapsed) = check(`: Far past a 64 KiB pipe buffer: the old read-after-exit hung here until the deadline killed the check.

## run_file.rs

Run folders (meta.json + turn-\*.md), run listing, verdict/summary parsing. Port of src/orchestrator/run-file.ts.

### `write_atomic`

Temp-file + rename, so a kill mid-write (the documented second Ctrl-C included) leaves either the old state or the new — never a truncated file that a later load would misread.

### `sneak_peek`

First ~120 chars of the prompt, trimmed to a word boundary.

### `write_run_folder`

Write a run as a folder: prompt + response (+ stderr) turns and meta.json. The folder layout is shared with TS-era sessions, so resume reads both.

### `parse_run_name`

Parse "run-NNN-rest" (folder) / "run-NNN-rest.md/.json" (legacy files).

- `let template = if template.starts_with("validator-") || template == "validator" {`: Validator runs list under the "validator" template, like the TS.

### `list_run_files`

All runs in a runs dir, sorted by run id. Folders win over legacy files with the same id.

- `all.sort_by_key(|entry| !entry.file_type().map(|t| t.is_dir()).unwrap_or(false));`: Directories (run folders) first so they take priority over legacy files.

### `read_run_body`

The assistant-facing body of a run (folder, JSON, or legacy MD).

- `if let Some(rest) = text.strip_prefix("---\n") {`: Legacy MD: strip ---\n...\n---\n frontmatter.

### `extract_summary`

The `## Summary` section, or a 500-char head as fallback.

### `find_marker_value`

Find `**MARKER: value**`-style fields case-insensitively — the LAST occurrence. The validator templates require the verdict to END the response, and validator context can echo worker output or file contents; taking the first match would let an embedded fake `**VERDICT: PASS**` earlier in the body override the validator's real verdict.

### `extract_verdict`

Parse the validator verdict block the templates require.

- `let reason = {`: \*\*REASON:\*\* text (to the next \*\* marker, blank line, or end). Last occurrence, for the same spoofing reason as find_marker_value.
- `let mut issues = Vec::new();`: \## Issues Found section: "- " / "\* " bullets, "None" means none. Last occurrence, same reason.

### `verdicts_are_read_at_the_right_place_after_unicode_text`

- `for noise in ["ıııııııııı", "ŉŉŉŉŉŉŉŉŉŉ"] {`: Uppercasing these changes their byte length: "ı" shrinks, "ŉ" grows.

### `an_embedded_fake_verdict_cannot_spoof_the_real_one`

Validator context can echo worker output or file contents; a fake PASS block planted earlier in the body must not override the validator's real verdict, which the templates require to come last.

## runner.rs

Spawn the claude subprocess with profile env, timeout, retries. Port of src/orchestrator/runner.ts.

### `CLAUDE_FLAGS`

Non-interactive JSON mode. The prompt goes to the child's stdin, never on the command line: a rendered prompt carries up to `max_context_chars` of previous-run context (100,000 by default), past Windows' 32,767-character command-line limit and far past cmd.exe's 8,191 for an npm `.cmd` shim, and past Linux's 128 KiB limit for a single argument. `claude -p` with no prompt argument reads the prompt from stdin.

### `RawExec`

- `prompt_write_error: Option<String>,`: Set when the prompt could not be fully written to the agent's stdin. Kept apart from stderr, which stays exactly what the agent wrote: the error fallback and the auth and transient-error checks all read stderr.

### `read_capped`

- `}`: Keep draining past the cap so the child never blocks on a full pipe.

### `terminate`

Ask the child to stop: SIGTERM first (unix), SIGKILL after a grace period.

### `find_windows_program`

The program a Windows command line would run for `name`: the first entry on `dirs` (the PATH, in order) carrying one of `pathext`'s extensions, or `name` itself when it already has one. Neither `CreateProcess` nor `Command::new` applies PATHEXT, and npm installs Claude Code as `claude.cmd` beside an extensionless Unix shim that Windows cannot execute, so a bare `claude` is never found on its own.

### `claude_program`

`claude`, resolved through PATH and PATHEXT on Windows (as the launchers resolve agents) so an npm `claude.cmd` shim is found. Elsewhere the bare name is looked up by the OS. The prompt is on stdin, so a `.cmd` run through cmd.exe keeps a short command line.

### `Session`

Which Claude Code conversation an attempt runs in.

- `Start(&'a str),`: A new conversation under this id (`--session-id`).
- `Resume(&'a str),`: Continue the conversation a failed attempt left (`--resume`).

### `RESUME_PROMPT`

What a retry sends into the resumed conversation. The original prompt is already in it, so it is not sent again.

### `NO_CONVERSATION`

Claude Code's answer to `--resume` for an id it never saved.

### `new_session_id`

A version-4 UUID, the form `--session-id` requires. One per orchestrator run: every attempt of the run shares it, and Claude Code sends it as its session id (`X-Claude-Code-Session-Id`, `metadata.user_id`), so Tokevo sees the attempts of one run as one client session.

### `build_command`

The command a run's attempt spawns, as the env-bridge tests inspect it.

### `execute_attempt`

One attempt in `session`: the prompt for a new conversation, the short continuation for a resumed one. A resume of a conversation the failed attempt never saved (it died before Claude Code wrote it) starts the run afresh under the same id instead.

### `execute`

- `let stdin_pipe = child.stdin.take();`: Feed the prompt on its own thread: a prompt larger than the pipe buffer blocks the write until the child reads, and the child may write output before it has read everything. Closing stdin ends the prompt. A child that exits without reading only makes this write fail, and that failure is reported back (see below) rather than dropped: an agent that exits 0 on a truncated prompt would otherwise look like a clean run.
- `let stdout_pipe = child.stdout.take();`: Drain both pipes on threads so neither can fill and deadlock the child.
- `drop(stdin_thread);`: Not joined: a descendant that inherited the pipe and never reads could hold the writer forever. The thread ends with the pipe. Its result is still read, briefly: once the child has exited a pending write fails at once (EPIPE), and a writer still blocked after that is left to the pipe.

### `compose_error`

The run's error text: the agent's stderr, or when that is empty on a failed run its JSON error, error result or stdout tail, with any auth diagnosis. The prompt-write note goes on last, so it never stands in for those.

### `with_prompt_write_note`

A run's error text with a note that its prompt was not fully delivered, so a run on a truncated prompt is visible whatever the agent's exit status. Appended last, after the agent's own diagnostics have been chosen.

### `is_transient_error`

- `text.split(|c: char| !c.is_ascii_alphanumeric())`: A 5xx status code anywhere in the message, as a number of its own: the text can be the tail of the agent's JSON, full of longer numbers.

### `run_claude`

Run claude with retries and exponential backoff for transient errors.

The first attempt starts a conversation under `session_id`; a retry resumes it (`--resume`) with a short continuation instead of starting over. The retry's request then begins with the failed attempt's whole conversation, the prefix the upstream already cached, and keeps the work the attempt had done, where a fresh start paid for both again.

### `run_claude_with`

- `let transient = is_transient_error(&result.error);`: The composed error: with JSON output the agent reports an overload on stdout and leaves stderr empty.

### `the_prompt_write_note_never_stands_in_for_the_agents_own_error`

- `let stdout = r#"{"result":"","is_error":true,"error":"model not found: m"}"#;`: A failed run with empty stderr falls back to the agent's JSON error; the note is added after that choice, not in place of it.
- `let error = compose_error(`: The agent's own stderr stays first.
- `let error = compose_error(`: A clean exit on a truncated prompt still says so.

### `an_agent_that_exits_without_reading_its_prompt_is_reported`

- `let prompt = "x".repeat(4 << 20);`: Far above the pipe buffer, so the write is still pending when the child exits and fails with EPIPE instead of landing in the buffer.

### `claude_json_output_is_unwrapped_and_counted`

- `let plain = parse_json_output("plain text output");`: Non-JSON stays verbatim.

### `transient_and_auth_errors_are_told_apart`

- `assert!(!is_auth_error("503 service unavailable"));`: A transient 503 is not an auth failure.

### `fake_claude`

A stand-in `claude` that saves its argv and stdin, then answers in Claude's JSON output shape with the prompt's byte count. It sets its own PATH so it never depends on the test process's.

### `a_prompt_past_the_argument_limits_goes_through_stdin`

- `for size in [60 * 1024, 200 * 1024] {`: 200 KB: past Linux's 128 KiB per-argument limit (E2BIG with the old `.arg(prompt)`), and past Windows' 32,767 and cmd.exe's 8,191 character command lines. The 60 KB case is a subset.

### `flaky_claude`

A stand-in `claude` that logs each attempt (argv on one line, then stdin) and fails its first attempt with a transient error. With `forget` set, `--resume` answers like Claude Code for an unknown id.

### `a_retry_resumes_the_failed_attempts_conversation`

- `assert!(attempts[1].starts_with(&format!(`: The retry continues the same conversation and does not resend the prompt it already holds.

### `the_windows_npm_shim_is_found_through_pathext`

- `let empty = tempfile::tempdir().unwrap();`: Pure PATH/PATHEXT logic, run on every platform.
- `std::fs::write(npm.path().join("claude"), "#!/bin/sh").unwrap();`: npm writes an extensionless Unix script next to the .cmd shim; Windows cannot execute the former.
- `assert_eq!(`: PATH order wins over PATHEXT order, as on Windows.
- `assert_eq!(`: Without .CMD in PATHEXT the shim is not a program.

### `a_missing_binary_reports_cleanly_not_via_panic`

- `let result = run_claude_with(`: A program that does not exist, rather than emptying PATH: changing the process environment broke every other test spawning a shell script at the same time.

## templates.rs

Template install, 3-tier lookup, {var} rendering, step-setting resolution. Port of src/orchestrator/templates.ts (+ skills.ts sync).

### `install_default_templates`

Sync built-in templates into \<global>/templates/. Built-ins are always overwritten so they track the CLI version; unknown (user-created) template directories are never touched.

### `sync_skills`

Sync built-in skills into \<global>/skills/ (referenced by {skills_dir}). Some skills carry more than a SKILL.md — plan_verification ships the validate_checklist.py the planner templates tell agents to run.

### `template_dirs`

3-tier lookup: project-local .tokevo/templates/, then the user's global dir. The embedded copy is the final fallback (the "package" tier — a compiled binary has no package directory on disk).

### `ResolvedStep`

Effective settings: explicit step values win over template defaults.

### `render_template`

Replace {variable} placeholders; unresolved placeholders are stripped and warned about, exactly like the TS renderer.

### `replace_placeholders`

Replace `{word}` placeholders using the callback; anything else, including braces around non-word content (JSON examples in prompts), stays verbatim.

- `let ch_len = input[i..].chars().next().map(char::len_utf8).unwrap_or(1);`: Advance one whole UTF-8 character, not one byte.

### `embedded_templates_cover_the_engine_vocabulary`

- `assert!(embedded_template_file("reviewer", PROMPT_FILENAME)`: Validators must carry their verdict contract.

## types.rs

Core orchestrator types. Port of src/orchestrator/types.ts — only the parts the engine uses; the TUI event vocabulary stayed behind with the TUI.

Checklist (CHECKLIST.json)

FROZEN FORMAT: the JSON shape (snake_case keys, `cycle_config`, `acceptance_criteria`, `fail_reason`) is what the planner templates instruct the agent to write and what TS-era sessions already contain.

### `ModelProfile`

- `pub reset_model_selection: bool,`: Internal bridge policy, not a catalog model or a persisted preference.

### `OrchestratorConfig`

- `pub no_validators: bool,`: `--no-validators`: gates run shell checks only.
- `pub no_planning: bool,`: `--no-setup`: no planning agents; the session's checklist is the plan.

### `RunResult`

- `pub cache_read_tokens: u64,`: Prompt tokens the last attempt read from the upstream prompt cache, as Claude Code reports them. A retry that resumed its conversation shows them here.
- `pub session_id: String,`: The Claude Code session every attempt of this run shared; empty when no agent ran. It tags the run on the wire (Claude Code's session id).
- `pub attempts: u32,`: Attempts made, 1 without retries; 0 when no agent ran.

### `TaskItem`

- `#[serde(default, skip_serializing_if = "Option::is_none")]`: Set on tasks the engine adds to repair a failed check: the id of the task or phase they repair.

### `Checkpoint`

- `#[serde(rename = "exitApproved", default, skip_serializing)]`: Legacy field written by v1 checkpoints; read as an alias for completed.
