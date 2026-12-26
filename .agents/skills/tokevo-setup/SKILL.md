---
name: tokevo-setup
description: Install, start, configure and check Tokevo on this machine without questions. Use when asked to set up, run, try or reset Tokevo, add a model provider or API key to it, or when Tokevo work needs a running install to test against.
---

# Set up Tokevo

Every command prints JSON with `--json` (or always, for `tokevo admin`), needs no input and is safe to repeat.

## Choose one way

1. `tokevo` is installed, or a release exists: `tokevo up --json`. No Docker, about a second after the first download. Linux and macOS.
2. A checkout with Docker: `make -s start ARGS="--preset demo --json"`. The first build takes minutes. Use it to run your own changes.
3. Every service in its own container, only for large installs: `make ee-start`; see `ee/README.md`.

Prepaid credit is a switch on the first two: `tokevo up --billing --json`, or `make billing`. It charges nobody until billing is enforced for an organization.

To install the command without its browser sign-in:

```bash
curl -fsSL https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.sh | TOKEVO_SKIP_AUTH=1 bash
```

## After `tokevo up --json`

`ok` is `true` when Tokevo is running and has a key. Read `api_base_url`, `api_key`, `model`, `console_url` and `credentials_file` (also usable as `. <file>`, which sets `TOKEVO_API_KEY` and `TOKEVO_BASE_URL`). `verified` is `false`, with a `warning`, when the model's provider refused the test request. `next` lists what is left to do. On failure read `error` and `hint`, which `make -s start ARGS="... --json"` prints too; the log is `log_file`.

If anything fails later, run `tokevo doctor --fix --json`. Each entry in `checks` has a `status`, a `detail` and a `hint`; act on what still says `fail`. For the Docker install use `make doctor`.

Without options the provider is a demo that returns synthetic text. Say so when you report results.

## Add a real provider

People can do this on the setup page, `<base_url>/setup`. From a terminal, keys come from the environment, never from an argument:

```bash
tokevo admin provider add --preset openai --auto --dry-run   # test the models and print the prices
tokevo admin provider add --preset openai --auto             # everything: models, fallback, Insights
tokevo admin auto                                            # later: new models of the providers you have
tokevo admin provider add --preset openai --models <id> --price-in <usd per 1M> --price-out <usd per 1M>
tokevo admin provider add --base-url http://localhost:11434/v1 --models <id> --price-in 0 --price-out 0
```

Presets: `openai`, `anthropic`, `openrouter`, `compatible`. `--auto` tests every current model, adds those that answer at the provider's own or public list prices, creates `tokevo/best` and `tokevo/fast` with fallback, picks the cheapest model that can write Insights and turns Insights on. It keeps everything that is already set. Report the `models` it prints, with `price_source`, so the user can compare them with what they pay, and `refused` with the reasons. A `listed_in_per_million` next to a model means the list price differs from the saved one: tell the user, and do not change it yourself. Add `--summaries` only when the user agrees that a model reads what people type and writes short summaries of it. `--suggested` instead of `--auto` adds up to four models and nothing else; without either the command names them and changes nothing. `--api-key-env <VAR>` without `--preset` recognises OpenAI, Anthropic and OpenRouter from the key. Otherwise take prices from the provider's pricing page. Never guess a price: it becomes the cost the user sees. The command also publishes the models; a provider added in the console leaves them in Models > Discovery until someone does.

## A model on a computer Tokevo cannot reach

Run this on that computer, signed in as a platform administrator, and leave it running. Whoever runs it can read the prompts of everyone who uses the model, so ask the user first.

```bash
tokevo connect --target http://localhost:11434/v1 --model qwen3:8b --approve
```

## Everything from one file

For a setup you want to repeat, write the providers, models, prices, monthly limits and `tokevo/auto` routing rules to a file and apply it as often as you like. `tokevo admin apply --help` shows the format.

```bash
tokevo admin apply tokevo.yaml --dry-run   # check it and print what would change
tokevo admin apply tokevo.yaml
tokevo admin eval evals.yaml --draft tokevo.yaml   # score its routing on a test set first
tokevo up --file tokevo.yaml --json        # or at the first start
```

## Many short-lived sandboxes

Run `tokevo up --json && tokevo down` once while the image is built. Each container then starts in about a third of a second. See "Ready-made images" in [the deployment guide](../../../docs/deployment.md); such an image holds working keys, so keep it private.

## Anything else

- Another key: `tokevo admin key create <name>`
- Any endpoint: `tokevo admin api <METHOD> <path> --data '<json>'`, with paths from `<base_url>/openapi.json`
- Stop: `tokevo down`. Data stays in `home`.
- Start over: `tokevo down`, then delete `home`. That destroys the install's data, so ask first unless you created it for this task.
- Settings (public addresses, email, Google sign-in, payments): edit `~/.tokevo/lite/settings.env` and run `tokevo up` again, or with Docker edit `.env` and run `docker compose up -d`. Both files explain each setting.
- Other ports: `TOKEVO_LITE_WEB_PORT` and `TOKEVO_LITE_ADMIN_PORT`; another home: `TOKEVO_LITE_HOME`. The internal ports are fixed, so one install runs at a time.
