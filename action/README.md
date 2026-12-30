# Tokevo GitHub Action

Runs a software factory or a coding agent with one budget, writes its cost on the pull request, and counts that cost for the pull request once it is merged. It works with your own Tokevo.

## Run

```yaml
name: Factory
on: workflow_dispatch
permissions:
  contents: write
  pull-requests: write
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: locnguyen1986/tokevo/action@v3.9.0
        with:
          api-key: ${{ secrets.TOKEVO_API_KEY }}
          base-url: https://tokevo.example.com
          budget: 5
          run: ./factory.sh
```

The command must install the agents it uses, or an earlier step must. Every `claude`, `codex`, `opencode` and `dsh` it starts by name goes through Tokevo ([what a command gets](../tokevo-cli/docs/run-command.md)). An agent that signs in with its own plan does not, and the action warns when it saw no request.

## Report the merge

```yaml
name: Tokevo
on:
  pull_request:
    types: [closed]
permissions:
  pull-requests: read
jobs:
  merged:
    runs-on: ubuntu-latest
    steps:
      - uses: locnguyen1986/tokevo/action@v3.9.0
        with:
          api-key: ${{ secrets.TOKEVO_API_KEY }}
          base-url: https://tokevo.example.com
```

The key must be of the same person or agent as the key of the run, because only the reporter of a run can link it.

## Inputs

| Input | Meaning |
|---|---|
| `api-key` | A Tokevo inference key. Use one of an [agent](../tokevo-docs/content/docs/getting-started/agents.mdx) with its own limit |
| `base-url` | The address of your Tokevo. The runner must reach it |
| `run` | The command. Without it, the action reports a merge |
| `budget` | US dollars. At this cost Tokevo refuses the next request of the run |
| `model` | One catalog model for every agent |
| `name` | What kind of run this is, default `factory` |
| `pull-request` | The number, when the action cannot find it |
| `comment` | `false` for no comment |
| `github-token` | Default: the token of the job. The command does not get it from the action |
| `version` | The CLI release to install, default `latest` |

Outputs: `run-id`, `cost`, `budget-reached`, `pull-request`. The step has the exit code of the command.

## Which pull request

The one in `pull-request`, else the one that started the workflow, else the open one of the branch that is checked out, else the only one that was opened during the run. When several were opened, the action says so and writes nothing.

There is one comment for each pull request. Another run adds a row to it. The run ids are in the comment, and the merge step reads them only from the comment that the same account wrote.

## Tests

```bash
python3 -m unittest discover -s action/tests -p 'test_*.py'
```

`qa/install/runs.spec.ts` runs the script against a real install.
