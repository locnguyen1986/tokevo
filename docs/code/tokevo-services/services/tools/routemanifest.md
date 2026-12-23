# tokevo-services/services/tools/routemanifest

## main.go

Command routemanifest finds routes that core and the gateway register on gin directly instead of through contract.Registrar, which is what gives a route its RoutePolicy.

Usage:

```text
go run ./routemanifest [-root <dir>] [-check]
```

```text
-root   path to services/ (default: ".")
-check  exit non-zero on findings
```

### `forbiddenMethods`

forbiddenMethods lists the gin.IRoutes / gin.IRouter methods that register routes, fallbacks, or static handlers directly.

### `scannedDirs`

scannedDirs are the services whose routes need a RoutePolicy. Auth and billing do not use the registrar.

### `allowedRoutes`

allowedRoutes are the gateway's own direct registrations: two documents it answers itself, for anyone, and the fallback that applies its route table to everything it forwards.

### `finding.Route`

- `Route  string`: the path, when it is a literal

### `scan`

scan returns every direct registration that is not in allowedRoutes, ordered by file and line.
