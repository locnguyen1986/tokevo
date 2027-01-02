# tokevo-cli/src/ui

## logger.rs

Port of lib/logger.ts: status-prefixed log lines, debug logging, and the multi-line in-place step tracker (○ ◐ ● ✗) that log-update used to render.

### `set_debug_enabled`

Forces debug logging on/off for this process (e.g. from a `--debug` flag). The TOKEVO_DEBUG env var also enables it independently.

### `log_debug`

Writes to stderr (so it survives the stdout step tracker) and only when debug mode is on. Never log secrets — log shapes/lengths/claims, not token values.

### `log_step`

Update (or append) a step and re-render the block. An existing active step or a step with the same message is replaced in place, matching the TS tracker's semantics.

- `let _ = write!(stdout, "\x1b[{}A\r\x1b[0J", state.rendered_lines);`: Move up over the previous render and clear to the end of screen.
- `let updated = existing.unwrap_or(state.steps.len() - 1);`: Non-TTY: print the updated line only (log-update appended renders; one line per transition keeps piped output readable).

### `log_step_quiet`

A bookkeeping step (pinning, config loading, skill install, settings preparation): shown only with --debug / TOKEVO_DEBUG, except a failure, which is always shown. What a user needs to see stays on `log_step`.

### `log_steps_done`

Finish the current step block: leave it on screen and reset state.

## panel.rs

The shared visual language for the CLI's information screens.

Before this module, every command drew its own furniture: `status` printed 20 ungrouped rows under a 33-dash ASCII rule, `usage` printed a ragged comma-separated model list, `usage limits` indented one block by three spaces and its neighbor by four, and money came out as $13.90 in one line and $0.4100 two lines later. One vocabulary now — titles, sections, aligned rows, state glyphs, meters — so every screen reads like the same tool.

### `title`

Panel title: bold name over a dim rule, the width following the text.

### `section`

A group heading inside a panel.

### `row`

One aligned `label: value` row. `width` is the label column width in characters (label + colon are padded to it).

### `state_good`

✓ green / ✗ red states with a caller-supplied word.

### `meter`

A usage meter: `████████░░░░░░░` colored by how close `used` is to `limit` (green under 70%, yellow under 90%, red at 90%+). The track is dim so the filled portion carries the signal.

- `let filled = ((fraction * width as f64).round() as usize)`: A nonzero share always shows at least one cell: an all-track bar reads as "unused", which $0.41 of real spend is not.

### `money`

USD with thousands separators and two decimals ($1,234.56); amounts under a dollar keep up to four significant decimals ($0.41, $0.0042) so small per-model costs don't all collapse to $0.00.

- `let (whole, cents) = if cents >= 100 {`: Carry a rounded-up cent into the whole part (e.g. 1.999 → $2.00).
- `let decimals = trimmed.rsplit_once('.').map(|(_, f)| f.len()).unwrap_or(0);`: Never fewer than two decimals: $0.4 reads like a typo.

### `plain`

- `let mut out = String::new();`: Strip SGR sequences for assertions.

### `money_is_consistent_across_magnitudes`

- `assert!(!money(0.41).contains("4100"));`: The old formatter printed $0.4100 next to $13.90; four trailing zeros never appear now.

### `meters_scale_and_color_by_pressure`

- `if style::colors_enabled() {`: Color escalates with the fraction (only when colors are on).

## select.rs

Port of lib/terminal-select.ts: a raw-mode arrow-key select menu with a numbered-list fallback (plus alias words) on non-interactive input.

Interactive input can come from stdin or directly from /dev/tty — the latter matters under `curl | bash`, where stdin is the pipe (the same reason the TS opened /dev/tty explicitly).

### `PromptInput`

- `DevTty,`: Read interactive input from the controlling terminal even when stdin is a pipe (POSIX only; falls back to stdin on Windows).

### `SelectOption`

- `pub group: Option<String>,`: A heading drawn above the first option of each run of equal groups. Headings are not options: arrow keys and the numbered fallback skip them, so grouping never changes which value an index selects.

### `opt_in`

An option under a group heading (see `SelectOption::group`).

### `group_heading`

The heading line for `group`, e.g. `── Claude ─────`.

### `heading_before`

The heading to print before `options[index]`, when a new group starts there.

### `read_line_from`

Read one line of free-text input from the given source (used by the numbered fallback and by `ask`). Returns an empty string on EOF.

### `ask`

Print `question` (no newline) and read the answer from `input`.

### `prompt_arrow_menu`

- `let guard = RawModeGuard::enable()?;`: Raw mode disables output post-processing, so lines need explicit \r\n.

### `a_heading_opens_each_run_of_a_group_and_is_not_an_option`

- `assert_eq!(lines.len(), 9);`: title + blank + 4 options + 2 headings + help

## style.rs

Minimal chalk replacement: ANSI styling gated on stdout being a terminal, NO_COLOR, and FORCE_COLOR — the same signals chalk keys off.

## tok.rs

### `Waiting`

Tok looks around on one line while the command waits. It writes to stderr and only for a person: not in CI, not into a pipe and not when colours are off, so scripts and `--json` see nothing of it. Dropping it clears the line.
