# tokevo-cli

## Makefile

Tokevo CLI Makefile.

Wraps the cargo build so cross-Makefile callers (the root Makefile, CI) have a stable target surface and don't have to know about cargo flags. The target names are a frozen contract — external callers invoke them by name.

Targets:

```text
install         - Fetch cargo dependencies. Implicit dep of every build*.
build           - Build for the host platform only into dist/.
build-all       - Build every target the host toolchain can reach. The full
                  five-platform release matrix (linux x64/arm64, macOS
                  x64/arm64, windows x64) is produced by CI
                  (.github/workflows/release.yml) on native runners.
build-linux-x64 - Build the static linux-x64 binary into dist/ (musl).
build-windows   - Build windows-x64 .exe and also copy to dist/tokevo.exe.
build-band      - Build the host binary for one deployment band into dist/:
                  `make build-band BAND=stag` -> dist/tokevo-stag(.exe).
                  The band is compiled in (TOKEVO_CLI_BAND, see build.rs) AND
                  carried by the file name, so the binary targets
                  api-stag.example.com with ~/.tokevo-stag however it is invoked.
build-bands     - build-band for prod, dev and stag: dist/tokevo,
                  dist/tokevo-dev, dist/tokevo-stag (isolated per band).
clean           - Remove dist/ and cargo build artifacts.
```

- `BAND         ?= prod`: Deployment band for build-band: prod | dev | stag (src/band.rs).
- `build-band: install`: One band, host platform. The band is passed to build.rs through the environment; cargo re-links when it changes (rerun-if-env-changed).

## build.rs

Build-time metadata stamping — the successor to inject-build-info.ts.

Release workflows set TOKEVO_CLI_VERSION (the git tag); dev builds fall back to Cargo.toml's version and an empty build date, mirroring the TS behavior where CLI_BUILD_DATE was only populated in compiled binaries. Unlike inject-build-info.ts this never rewrites checked-in sources.

### `main`

- `let band = std::env::var("TOKEVO_CLI_BAND")`: Compiled-in deployment band (`prod` | `dev` | `stag`), see src/band.rs. Unset (every local `cargo build`) means prod — the historical behaviour. The band workflows set it so a `tokevo-stag-*` release binary targets staging even before it is renamed; a runtime TOKEVO_BAND or an explicit `tokevo-<band>` binary name still wins over this default.
- `let build_date = if version_override.is_some() {`: ISO-8601 UTC with milliseconds, e.g. 2026-08-22T04:38:40.548Z — the same shape Date.prototype.toISOString() produced.
