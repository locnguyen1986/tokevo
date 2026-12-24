# tokevo-services/services

## Makefile

- `workspace:`: `make workspace` (re)creates services/go.work with every peer modules so IDEs and `go vet ./...` from this directory work. The file is gitignored at the repo root, so each developer regenerates it locally — running this target after a fresh checkout or after the module set changes is enough.
- `SWAG_GOTOOLCHAIN ?= $(shell awk '/^toolchain/ {print $$2}' core/go.mod)`: swag type-checks with the Go it runs on; pin it to the services' toolchain.
- `doc:`: Mirrors the root Makefile's `swagger` target — keep the --dir set and SWAG_VERSION in sync. `go run @<version>` pins the binary so this target produces byte-identical output regardless of what swag (if any) is on the caller's PATH. Without the explicit --dir, swag scans only ./ from the module root and fails ParseComment on responses.ErrorResponse because the relevant packages aren't loaded.
- `wire:`: wire regenerates every wire.Build in core/internal/bootstrap/runtime/. CreateApplication and CreateDataInitializer live there; cmd/core calls them through runtime.Run.
