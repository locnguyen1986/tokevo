# tokevo-services/services/core/internal/domain/billing/billinggeneration: tests

## status_test.go

### `TestDeriveStatus`

TestDeriveStatus pins the branch ORDER, which is where the rule lives.

Each case names the reading it rules out. The two that matter most:

- a SHADOW attempt answers `not_billed` even with a resolution present, because AT-4 makes "never debited" permanent and a SHADOW_OBSERVATION also carries customer_charge = 0 — so a check that looked only at the charge would report an unenrolled org as billed-and-charged-nothing;
- CANCELLED is answered before admission kind, because AT-8 makes it a STRUCTURAL claim that no provider was contacted, which is a stronger and more useful statement than "not billed".

### `TestScopeValidity`

TestScopeValidity — an unbound principal owns no generations, and an empty scope must never reach a WHERE clause where `billing_subject_id = ”` would match whatever a future bug writes there.
