# tokevo-services/services/contract/authz/delegation: tests

## claims_billing_test.go

### `TestBillingClaimWireNamesMatchContract`

TestBillingClaimWireNamesMatchContract pins the JSON names of the A2b claims against the contract projection. The two are edited in different packages by different PRs; without this, a rename in one place would ship a claim nobody reads and a reader looking for a claim nobody mints — a failure mode that is invisible to every unit test on either side.

### `TestBillingClaimsAreOmittedWhenEmpty`

TestBillingClaimsAreOmittedWhenEmpty keeps the additions additive: an unbound principal, or a session bearer, must produce a payload with NO billing claim rather than one carrying an empty string. A present-but-empty claim and an absent claim decode identically in Go but not in every consumer, and PB-3 keys "free-models-only" on absence.

### `TestBillingClaimsDoNotRelaxTheTTLCap`

TestBillingClaimsDoNotRelaxTheTTLCap is PB-11 as a test: the additions are data, not policy, and must not move MaxTTLSeconds.
