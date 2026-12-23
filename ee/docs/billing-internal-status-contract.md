# Internal subject-status contract

The read core makes before it admits a billable request. Billing serves it (`GetSubjectStatus`, `ee/services/billing/internal/http/handlers.go`); core's client is `StatusClient` (`tokevo-services/services/core/internal/infra/billing/status_client.go`).

It returns three facts in **one round trip**, because the admission pre-flight is budgeted at one billing round trip plus one core INSERT:

1. **The subject's activation state**, with an authority-issued `valid_until` and the activation epoch. Without it a partitioned replica keeps treating a stale `SHADOW` as authoritative after a cutover.
2. **A status lease** ([ADR-0001](adr/0001-credit-authorization-protocol.md) §10), so a free model can be admitted as `FREE_STATUS_APPROVED` instead of refused 503. AT-5 forbids a free admission on an unknown or expired status.
3. **The balance projection**, so the refusal for a free model under debt is a 402 rather than an opaque 503.

It is a read: it provisions nothing, and every answer carries `Cache-Control: no-store`.

## The contract

```
GET /internal/v1/subjects/{billing_subject_id}/status
Authorization: Bearer <core's scoped service token>
Accept: application/json
```

`{billing_subject_id}` is the [BS-1](billing-subject-contract.md#11-definition) subject (`^org_[0-9a-f]{16}$`). Core
path-escapes it even though the format is constrained, because the value arrives
from a database column and a client that trusts a format it does not enforce is
one schema change away from building a URL out of arbitrary bytes.

### 200

```json
{
  "billing_subject_id": "org_0123456789abcdef",
  "activation": {
    "mode": "ENFORCED",
    "epoch": 12,
    "valid_until": "2026-08-28T12:01:30Z"
  },
  "status": {
    "lease_id": "...",
    "billing_subject_id": "org_0123456789abcdef",
    "status": "OK",
    "freeze_epoch": 4,
    "issued_at": "2026-08-28T12:00:00Z",
    "not_after": "2026-08-28T12:00:30Z"
  },
  "credits": {
    "ledger_balance":   "12.500000000000",
    "available":        "10.000000000000",
    "reserved":         "2.500000000000",
    "outstanding_debt": "0.000000000000"
  }
}
```

- `activation.mode` ∈ `DISABLED | SHADOW | ENFORCING | ENFORCED | PAUSED_CLOSED`. An unrecognised value is **failed closed** by core, not defaulted:
  defaulting to `DISABLED` on a mode this build has not learned would silently
  un-bill an enrolled org.
- `status.status` ∈ `OK | FROZEN | IN_DEBT` — the admission-relevant projection of
  AZ-32. Anything else core reads as `UNKNOWN`, which refuses the free admission
  rather than granting one on a value nobody agreed on.
- `status` is **OPTIONAL**. Billing omits it for a subject whose lifecycle state refuses free
  traffic, for a tombstoned wallet, and when a scheduled cutover leaves no room for a lease
  inside the activation entry. Core then refuses free models 503; the status read itself
  succeeds. A `FROZEN` or `IN_DEBT` subject still gets a lease, which is what makes the
  refusal a specific 403 or 402.
- `credits.available` excludes `reserved` and credit whose term has ended (ADR-0003 LG-4), so
  it can be lower than `ledger_balance − reserved`.
- Every amount is a **decimal string**, never a JSON number: a JSON number is a
  float64 in most decoders, and a float money value is a rounding error waiting
  for a large enough figure.

### Errors

Billing answers every 4xx/5xx with a nested envelope; core also accepts the flat form
ADR-0001's examples show:

```json
{"error": {"code": "billing_unavailable", "message": "...", "retry_after_seconds": 5}}
```

| Condition | HTTP | code |
|---|---|---|
| malformed subject in the path | **422** | `invalid_request` |
| no wallet provisioned for the subject | **503** | `billing_unavailable` |
| missing or wrong service token | **401** | `unauthorized` |

**Every non-2xx is `ErrBillingUnavailable` to core, including a 404.** A 404 is
the tempting exception — "the subject has no wallet, so it is not enrolled, so
proceed unbilled" — and that is exactly the reasoning that un-bills an enforced
org during a routing mistake. Enrolment is the *activation state*, and a response
core could not read tells it nothing about that state. Billing's `Authorize` answers 503 for an unprovisioned subject for the same reason.

## Two properties the billing side MUST honour

These are not decoration; they are the reason the fields exist.

### 1. `activation.valid_until` is issued by the AUTHORITY

Core never computes it. A cutover's `effective_at` must be set beyond the
maximum cache lifetime plus a clock-skew allowance, and **only the authority knows
that bound**. A response with no `valid_until` is refused by core rather than
defaulted, because a core-invented expiry is the stale-`SHADOW` hazard with a
plausible timestamp on it. A `valid_until` that arrives already in the past is
refused with that specific reason.

Core also enforces **epoch monotonicity per subject**: once a replica has observed
epoch N it refuses any later answer carrying a lower one. AT-2 freezes the epoch on
every attempt admitted under it, so accepting a superseded epoch stamps a
permanent, wrong value onto financial rows. A lower epoch is either a stale read
from a lagging billing replica or a rollback nobody announced; neither is
something core may act on.

### 2. `status.not_after − status.issued_at` MUST NOT exceed the activation bound

AZ-35. A lease that outlives the activation cache entry reintroduces exactly the
hazard the authority-issued expiry closes. Core checks it (`Config.StatusLeaseMaxLifetime`, wired from
`TOKEVO_BILLING_ACTIVATION_LEASE_TTL`) and refuses a longer lease, so an
over-long lease is a visible refusal rather than a silent stale window.

`freeze_epoch` MUST be bumped on **every** freeze, unfreeze and debt-crossing
transition (AZ-34). That bump is what invalidates every outstanding lease with a
lower epoch **without billing having to reach the replicas holding them** — and it
is the half of the mechanism that is easy to omit and expensive to lose: with only
`not_after`, a freeze takes effect no sooner than the longest lease lifetime, and
a disputed wallet keeps being served free traffic for that whole window.

## Timing defaults

The bounds on the two services must fit together:

```
activation TTL (90s) − core's TOKEVO_BILLING_CLOCK_SKEW (60s) = lease TTL (30s)
```

Core refuses an activation entry that is already inside its skew allowance, which puts a floor under the activation TTL, and refuses a lease longer than `TOKEVO_BILLING_ACTIVATION_LEASE_TTL`, which caps the lease. Billing's five variables, and its boot check against core's values, are in [billing.md §2.5a](billing.md#25a-billing-service--the-status-surface). `valid_until` is also clamped to a scheduled cutover, so no entry outlives one.

## Currency on authorizations

`POST /internal/v1/authorizations` returns **`currency`** on every grant. Core **fails closed** without it, and on a currency other than the one it requested: an amount without its currency is not a money value, and a hold in another currency does not bound the request.
