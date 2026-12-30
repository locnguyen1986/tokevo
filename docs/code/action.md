# action

The GitHub Action. How to use it is in [its README](../../action/README.md).

## tokevo.sh

- Inputs come as environment variables and never as `${{ }}` in the script, so a command or a title with shell characters stays data. `run` is a script by purpose: only the author of the workflow writes it.
- `env -u INPUT_GITHUB_TOKEN`: the factory works with its own access. The token that writes the comment is not for it.
- The API key goes to `curl` on standard input, because arguments are visible to other processes.

### `run_command`

The report file decides whether the run took place. A CLI that stops before the command, for example at a refused budget, writes none, and the step must then fail even if the exit code is 0. After that only the command's own exit code counts: a comment that cannot be written is a warning.

### `own_comment`

Anyone can write a comment that looks like ours. Only the one written by the account of the token counts, because its run ids decide which cost the pull request gets. The token of a job cannot read `user`, and its account is `github-actions[bot]`.

### `runs_in`

The comment is the only store. Each hidden line holds one run with the values of its row, so the table can be written again when a run is added.
