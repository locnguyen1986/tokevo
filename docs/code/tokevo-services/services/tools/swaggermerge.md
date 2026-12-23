# tokevo-services/services/tools/swaggermerge

## main.go

swaggermerge consolidates per-service swagger.json files into a single OpenAPI document that the gateway serves at /swagger and /api/swagger. It accepts one --service flag per service (each pointing at that service's swagger.json) plus --out for the merged output path.

Merge rules:

- paths are unioned. A duplicate path (same method) is a fatal conflict — services must own non-overlapping URL surfaces.
- components.schemas are unioned by name. A duplicate name with a different shape is a fatal conflict (services must agree on shared models, e.g. Principal lives in contract/).
- tags are unioned and de-duped by name.
- info / host / basePath / schemes / securityDefinitions come from the --core file (the public-facing entrypoint).

Usage: swaggermerge --core core.json --auth auth.json --out combined.json

With --check the merged document is compared against the file at --out instead of being written; a difference is a non-zero exit. `make lint` runs it that way so a committed swagger-combined.json cannot drift behind the per-service swagger.json files it is derived from.

### `main`

- `if _, statErr := os.Stat(src.path); statErr != nil {`: Missing per-service specs are tolerated — a service may not have been swag-generated yet. The intent is that --core is mandatory and additions roll in incrementally.

### `describeDrift`

describeDrift compares two documents structurally (whitespace and key order are irrelevant) and names the first path that differs, or the top-level section when the difference is elsewhere. Empty means equal.

### `sharedInfraPaths`

sharedInfraPaths are documented by every service but represent the same infrastructure surface (liveness, readiness, openapi, metrics). The first service to declare them wins; subsequent declarations are dropped silently to avoid a false-positive collision.

### `mergePaths`

mergePaths copies entries from src.paths into dst.paths. A duplicate (path, method) pair across services is a fatal conflict because the gateway routes each prefix to exactly one upstream — except for shared infrastructure paths (see sharedInfraPaths) where the first declaration wins.

- `continue`: first declaration wins; ignore subsequent dupes

### `mergeSchemas`

mergeSchemas merges definitions/components.schemas. Conflicts where the same schema name has a structurally different shape are fatal (services must agree on shared models via the contract package). Identical re-declarations are silently ignored.

- `if err := mergeSchemaMap(dst, src, "definitions", srcName); err != nil {`: swag emits swagger 2.0 → "definitions"; if we ever upgrade to OpenAPI 3 the equivalent is components.schemas. Handle both.

### `mergeTags`

mergeTags unions tag entries by name. Order is stable.
