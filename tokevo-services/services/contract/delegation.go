package contract

import "tokevo/contract/authz/delegation"

// DelegatedTokenClaims is the in-process alias for the verifier-side
// claim shape exposed by contract/authz/delegation. Re-exporting here
// means internal callers don't need to import that package directly,
// and a future rename of the underlying type stays a one-line change.
type DelegatedTokenClaims = delegation.Claims
