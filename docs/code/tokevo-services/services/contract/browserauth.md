# tokevo-services/services/contract/browserauth

## policy.go

Package browserauth defines deployment-owned refresh-cookie policy. It is shared by startup validation and auth HTTP handling; request headers never decide whether a cookie is Secure or which origins are trusted.

### `Origins`

Origins splits configured CSV while retaining empty entries for validation.

### `Policy.Secure`

A nil policy is safe for disabled services and direct handler callers.

### `Policy.Allows`

Allows requires exactly one serialized Origin, not null, lists, paths, wildcards or a host inferred from the request. Comparison is exact.
