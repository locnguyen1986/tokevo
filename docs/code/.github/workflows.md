# .github/workflows

## ci.yml

- `- name: golangci-lint`: The linters gate only lines added since the base, so the existing backlog (`make golangci-all`) does not block unrelated work.
- `- name: go test -race -short`: \-short: the "no infrastructure" tier. Database-backed suites skip without a DSN and run in the database job below. -race: the detector stays on.
- `- name: Core migration and settlement suite`: Each harness drops and recreates its own schema, so point it at a throwaway one.
- `- name: Core repository and service suites`: Every core package whose tests read a database setting, one at a time: they share a database. The opt-in fixtures accept only a database with this name.
- `- name: Browser suite contracts`: The browser suites need a running stack; these two do not.
- `pnpm --filter @tokevo/web build`: build = vite build (generates the route tree) then tsc -b
- `- name: docker build`: Build only: nothing is pushed from this repository's CI.

## client-upstream-watch.yml

- `on:`: Weekly check that the coding clients Tokevo launches have not moved past the versions their launchers were reviewed against (tokevo-cli/src/launch/client_versions.rs). Claude Code is pinned and reconciled; Codex CLI installs at its reviewed version only when missing, and the Codex and Claude desktop apps update themselves, so drift is otherwise noticed only when something breaks.

  Reads public feeds only, writes nothing to the repository, and keeps ONE open tracking issue up to date instead of filing a new one each week. A feed that cannot be read is reported as such, never as "no drift".
- `issues: write`: one tracking issue, created or updated

## design-guard.yml

- `on:`: Design-system palette guard. The full backlog scan remains REPORT-ONLY; new production lines are gated by check-palette-diff.mjs. Existing untouched debt stays visible without blocking unrelated work; additions must use semantic tokens or a reviewed palette-ok exception with a reason.
- `- name: probe suite`: Gating: the guard's own regex catch/allow contract must hold. Uses the preinstalled Node (node:test only, dependency-free — no install step).
- `if ! git cat-file -e "${PALETTE_BASE_SHA}:tokevo-web/package.json" 2>/dev/null; then`: The guard compares added lines against the base. When the base has no web sources at all (the repository's initial import), every existing line would count as new, so there is nothing to compare against.
- `- name: palette scan (report-only)`: Report-only: surface violations (guard writes them to stderr) without failing the PR while the backlog is remediated.

## gitleaks.yml

- `on:`: CLI scanner (no paid organization license), pinned default rules and exact rule-scoped fixtures. Every event scans the working tree and contract; PRs additionally scan base..head, while main/nightly/manual scan all fetched refs.
- `GITLEAKS_LINUX_X64_SHA256: "551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb"`: Reviewed upstream gitleaks_8.30.1_linux_x64.tar.gz checksum. A version upgrade must review this digest, the vendored defaults and the contract.

## govulncheck.yml

- `on:`: Reachability-aware Go vulnerability scan: fails only when OUR code calls a vulnerable function (stdlib or module), so it can gate where trivy.yml's lockfile scan can only see versions. Covers every Go module in the repo, each with the toolchain its go.mod names.
- `schedule:`: Daily re-scan against a fresh vuln DB surfaces newly disclosed CVEs.
- `cache-dependency-path: ${{ matrix.module }}/go.mod`: go.mod, not go.sum: the stdlib-only modules (tools, the dev fakes) have no go.sum.

## lite-bundle.yml

Builds the Tokevo Lite bundles `tokevo up` downloads and runs it from them on every platform they are for. release.yml calls this for a tag and publishes the artifact; pull requests run it when something a bundle holds has changed.

- `- uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0`: No caches: what a release ships is built from the tag alone.

## onboarding.yml

- `- name: Unit tests (Python 3.10+)`: stdlib only, no pip install. The tests use an in-memory fake gateway, so they need neither Docker nor a network.

The real fresh-stack run (scripts/onboard/e2e.sh) builds every image and takes about 15 minutes, so it stays a local acceptance gate. See ee/docs/onboarding.md, "Verifying the onboarding yourself".

## release.yml

Publishes the Tokevo CLI and Tokevo Lite as a GitHub Release.

Runs when the version in tokevo-cli/Cargo.toml changes on main and has no tag yet, or when someone pushes a tag `v\<version>` that matches it. The workflow builds the CLI for five platforms and the Lite bundles `tokevo up` runs for four (lite-bundle.yml, which also runs them), generates manifest.json and SHA256SUMS (scripts/release/make-manifest.py), attests every file and creates the release with the preinstalled `gh` CLI and the workflow's own GITHUB_TOKEN. It needs no secrets. The one action that is not GitHub's own is Trivy, which writes the SBOM in a job that can only read the repository.

Consumers: tokevo-web/public/install.sh and install.ps1, `tokevo update` and `tokevo up` all read https://github.com/locnguyen1986/tokevo/releases/latest/download/ (override: TOKEVO_RELEASES_URL). A tag with a suffix (v2.7.0-rc.1) is published as a prerelease, which `latest` never points at.

- `git ls-remote --exit-code "$GITHUB_SERVER_URL/$GITHUB_REPOSITORY" "refs/tags/$tag" || code=$?`: Exit code 2 means there is no such tag. Any other failure stops the run, so a network fault never looks like a new version.
- `if [[ "$GITHUB_REF_TYPE" == tag ]]; then flags+=(--verify-tag); else flags+=(--target "$GITHUB_SHA"); fi`: From main, creating the release also creates the tag, on the commit that was built.
- `- asset: tokevo-linux-x64`: glibc builds on the oldest hosted images, so the binaries run on every current distribution.
- `- asset: tokevo-darwin-x64`: Cross-compiled on the arm64 runner with Apple's toolchain.
- `- name: Check the tag matches Cargo.toml`: The tag names the release; Cargo.toml is the version dev builds report. They must agree, or `tokevo --version` would contradict the manifest.
- `TOKEVO_CLI_VERSION="$TAG" cargo build --locked --release --target "$TARGET"`: build.rs stamps the version (the leading "v" is stripped) and a build date into the binary; no band is set, so this is plain `tokevo`.
- `sbom:`: Lists the Go, Rust and npm dependencies from the lock files at the released commit, in SPDX. It covers the source tree, so it also names development dependencies of the Go and Rust projects. It does not name the PostgreSQL inside the Lite bundles: lite-bundle.py pins that one by checksum. The check fails the release when one of the three languages is missing.
- `cache: "false"`: What a release ships does not depend on a cache another run can write.
- `contents: write`: create the release and upload its assets
- `id-token: write`: the identity the attestation is signed with; it names this workflow, the commit and the run
- `attestations: write`: store the attestation with the repository
- `- name: Attest where the files were built`: One attestation covers every file of the release, manifest.json, SHA256SUMS and the SBOM included. It comes before the release is created, so a release never appears without one.

## tokevo-cli-ci.yml

CI for the Rust CLI: fmt, clippy, unit/integration tests, a release build, and the black-box e2e command suites against that binary. (Before the Rust rewrite nothing exercised the CLI in CI — it was compile-only on release tags.)

## trivy.yml

- `on:`: Repo-wide Trivy filesystem scan: vulnerable deps (SCA), secrets, and IaC misconfig. Container images are built in ci.yml but not scanned.
- `schedule:`: Daily re-scan against a fresh DB surfaces newly disclosed CVEs.
- `concurrency:`: Cancel superseded runs on the same ref.
- `pull-requests: write`: post the findings as a sticky PR comment
- `- name: Resolve cache date`: Cache the Trivy DB (key rolls daily) to avoid ghcr.io pull rate-limits.
- `- name: Trivy scan (report)`: Report pass: lists CRITICAL/HIGH/MEDIUM, never blocks (exit-code 0).
- `- name: Build report markdown`: Format the report as Markdown once; reused by the summary and PR comment.
- `- name: Publish scan to job summary`: Surface the report on the run's Summary page (every trigger).
- `- name: Comment scan results on PR`: Post the report as one sticky PR comment, updated in place each push. Skipped on fork PRs (read-only GITHUB_TOKEN).
- `- name: Trivy scan (PR gate)`: PR gate: fails on fixable HIGH/CRITICAL. Reuses the DB from the report pass.

## zizmor.yml

- `on:`: Static analysis for the workflows, the composite actions and dependabot.yml. Fails the PR on any finding not silenced in `.github/zizmor.yml`.
- `pull-requests: write`: sticky comment with the report
- `NO_COLOR: "1"`: inside the markdown code block in the sticky PR comment.
- `- name: zizmor (report)`: Pin zizmor: an unpinned `uvx zizmor` tracks latest, so a new release can start failing unrelated PRs on freshly-added audits. v1.30.0 (2026-08-30) added `self-repository`, which flags a pre-existing idiom. Pinned to the last green version until that idiom is fixed and this pin is bumped in a dedicated follow-up. Two passes: a non-blocking one that captures output for the PR comment + summary, then a gating one (last step) that fails the job.
- `- name: Comment scan results on PR`: Skipped on fork PRs — GITHUB_TOKEN is read-only there.
