# scripts/release

## lite-bundle.py

- `sys.dont_write_bytecode = True`: it imports its neighbour
- `TARGETS = {`: target: (GOOS, GOARCH, zonky platform, SHA-256 of its jar)
- `BINARIES = (`: (module directory, package, output name)

### `wanted_postgres_file`

Keep what a server needs; drop headers, static libraries and build files.

### `write_archive`

A reproducible archive: sorted, owned by root, one timestamp, and each distinct content stored once (some PostgreSQL builds repeat a library under three names).

## make-manifest.py

- `ASSET_NAMES = (`: The binaries a full release publishes, before applying a deployment band.
- `LITE_ASSET_NAMES = (`: What `tokevo up` downloads (scripts/release/lite-bundle.py). The deployment bands publish a CLI only.

### `normalize_version`

`v2.6.0` and `2.6.0` both name 2.6.0; anything else is rejected.

### `build`

Return (manifest dict, SHA256SUMS text) for the binaries in `directory`.
