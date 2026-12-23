# Contributing to Tokevo

Thanks for helping improve Tokevo. This page is the short version; the detailed backend
process is in [tokevo-services/docs/contributing.md](tokevo-services/docs/contributing.md).

By participating you agree to the [Code of Conduct](CODE_OF_CONDUCT.md). Report security
problems privately as described in [SECURITY.md](SECURITY.md), never in a public issue.

## Ways to contribute

- **Bug reports and feature requests:** open an issue using the templates. Include the
  commit you tested, reproduction steps and logs with secrets removed.
- **Code, tests and docs:** open a pull request. For anything larger than a small fix,
  open an issue first so we can agree on the approach.
- **Questions:** use [GitHub Discussions](https://github.com/locnguyen1986/tokevo/discussions); see [SUPPORT.md](SUPPORT.md).

## Development setup

Prerequisites: Docker Engine 24+ with the Compose plugin, `make`, Go (see
`tokevo-services/services/core/go.mod`), Node 22+ with pnpm 10+, and a recent Rust
toolchain for the CLI.

```bash
git clone https://github.com/locnguyen1986/tokevo.git && cd tokevo
pnpm install
make start ADMIN_EMAIL=you@example.com   # Tokevo Lite
```

Work on billing or the multi-service stack starts with `make ee-start`; see [ee/README.md](ee/README.md).
[AGENTS.md](AGENTS.md) maps the repository, the [architecture document](docs/architecture.md)
shows how the parts fit, and the [decision records](docs/adr/README.md) say why.

## Before you open a pull request

Run the checks for the area you changed:

| Area | Command |
|---|---|
| Go services | `make -C tokevo-services fmt lint test` |
| Customer web | `pnpm --filter @tokevo/web exec tsc -b && pnpm --filter @tokevo/web test` |
| Admin console | `pnpm --filter @tokevo/admin exec tsc -b && pnpm --filter @tokevo/admin test` |
| Rust CLI | `cargo fmt --manifest-path tokevo-cli/Cargo.toml --check` and `cargo clippy --manifest-path tokevo-cli/Cargo.toml --locked --all-targets -- -D warnings` and `cargo test --manifest-path tokevo-cli/Cargo.toml` |

Format only the files you touched. Keep pull requests focused: one concern per PR, with tests
for behaviour changes, and update the documentation when user-visible behaviour or a
boundary changes.

## Rules that are easy to break

These are enforced by CI and reviewers; the reasons are in [AGENTS.md](AGENTS.md) and
[tokevo-services/AGENTS.md](tokevo-services/AGENTS.md).

- The three inference route families are wire-frozen. Do not change their paths, auth shapes,
  bodies or SSE event names.
- Authorization lives in the auth service. UI gates supplement, never replace, backend checks.
- Money is a decimal string and moves only through typed billing operations, with idempotency.
- Database migrations only move forward: pick the next number, merge in ascending order, and never
  edit a migration that has shipped in a release.
- Never commit secrets, `.env` files, customer data or real payment data.

## Commits and pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org/) (`fix(core): ...`,
  `feat(web): ...`, `docs: ...`, `chore(deps): ...`).
- Fill in the pull request template. A maintainer reviews every PR; CI must be green.
- By contributing you agree your work is licensed under the
  [MIT License](LICENSE). We use the
  Developer Certificate of Origin: sign off your commits (`git commit -s`).
