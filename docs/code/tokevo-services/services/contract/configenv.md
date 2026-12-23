# tokevo-services/services/contract/configenv

## config.go

Package configenv resolves service-owned runtime names before application boot. The generated catalog is checked against service readers in CI. Values never appear in diagnostics, including parse errors and conflicting migration aliases.

### `Resolve`

Resolve is pure: a failed validation cannot partially alter the process. Legacy reader names are supported for one coordinated deployment migration.

- `enabled, _ := strconv.ParseBool(v)`: The shared middleware historically recognizes exactly "1".
- `for key := range input {`: Reject canonical settings owned by another service, including typos. OS, runtime and dependency variables are untouched. A recognized old reader name wins over the prefix heuristic during the compatibility window.
- `effective := func(key string) string {`: Check required fields against application defaults without exporting those defaults into the environment (SDKs and legacy loaders keep their semantics).
- `v := effective(e.Key)`: Retain service DSN fallback while migrating existing deployments.

### `Configure`

Configure runs once in the binary entrypoint, before goroutines or config loaders. Only explicitly supplied aliases are projected into legacy readers.

## production.go

### `permissive`

permissive reports whether the value selects the permissive revocation stub. Resolve normalizes this key to exactly "1" or "0" before validation runs, but this reads the general shape anyway: a validator that only recognizes the normalized form silently stops protecting anything if that normalization is ever moved or removed.

### `validateProduction`

- `if strings.TrimSpace(env["TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER"]) != "" {`: The default payment provider is the payments switch: while it is unset billing drops every provider credential at load (httpapi.LoadConfig), so a key that arrives with a whole-item secret store turns nothing on and needs no band.
