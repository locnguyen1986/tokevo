# Billing Subject & Billability Contract (A0)

This contract says who is billed for a request: the identifier of the payer, how a personal organization is provisioned, how a credential is bound to a payer, and which request identifiers exist. It applies to core, auth, billing and the gateway.

The parts are implemented in `services/core/internal/domain/{billing/billingoutbox,people/organization,people/orgprovisioning}`, `services/auth/internal/{domain/orgprovisioning,application,http,repository/postgres}`, `ee/services/billing/internal/domain/billing` and `services/contract/billingcontract` (`services/` is under `tokevo-services/`). Obligations that are not met yet are listed in [section 6](#6-ratification-questions-and-open-obligations).

Companions: [ADR-0001](adr/0001-credit-authorization-protocol.md) · [ADR-0002](adr/0002-attempt-admission-settlement.md) · [ADR-0003](adr/0003-ledger-grants-debt.md)

Normative keywords **MUST**, **MUST NOT**, **SHOULD**, **MAY** are used per RFC 2119. Every normative rule carries a stable id (`BS-n`, `PP-n`, `PB-n`, `EX-n`) so code, reviews and tests can cite it. "A0" in code comments means this document.

---

## 0. Why the payer has its own contract

Billing is the Tokevo subsystem whose rows are **financially permanent**. Every other table can be rebuilt from the providers, the catalog, or the identity store. A ledger cannot: once a customer's money is represented by a row keyed on some identifier, that identifier can never be re-pointed, recycled, or renumbered without destroying the audit trail.

Tokevo has **two** organization tables with **independent** `BIGSERIAL` sequences, reconciled by an outbox:

| Store | Table | Surrogate key | Stable public key | Lifecycle columns |
|---|---|---|---|---|
| core (`llm_api`) | `organizations` | `id bigint` (own sequence) | `public_id varchar(32) UNIQUE` | `archived_at timestamptz` |
| auth (`tokevo_auth`) | `organizations` | `id bigserial` (own sequence) | `public_id text UNIQUE` | `archived_at`, `deleted_at` |

Replication is core → auth, one direction, via `auth_sync_outbox` carrying `org.upsert` with the payload `{id, public_id, slug, name, archived_at}` (`services/core/internal/domain/people/authsync/event.go`). The two numeric `id` columns agree **only** because auth's mirror rows are written with core's `id` explicitly; nothing in the schema enforces it, and nothing would detect a divergence.

So money **MUST NOT** be keyed on a number whose meaning depends on which of two independently-sequenced tables you happened to read.

---

## 1. The billing subject

### 1.1 Definition

**BS-1.** The canonical billing subject identifier is
```
billing_subject_id  ::=  core organizations.public_id
```
a string of the form `org_` + 16 lowercase hex characters (`services/core/internal/domain/people/organization/organization.go`: `PublicIDPrefix = "org_"`, `NewPublicID` = prefix + the first 16 hex chars of a UUIDv4). It is the **only organization identifier** that may appear in a financial row — financial rows of course also carry their own keys, amounts, and the other identifiers of §4.3.

**BS-2.** Billing storage **MUST** treat `billing_subject_id` as an opaque, case-sensitive string of at most 64 bytes. Billing **MUST NOT** parse it, derive a numeric id from it, or assume the `org_` prefix beyond validating a non-empty match of `^org_[0-9a-f]{16}$` at the ingress boundary.

**BS-3.** Billing **MUST NOT** store, index, join on, or accept as a wire parameter either numeric `organizations.id`. Numeric org ids **MAY** appear only inside core and auth, and only for non-financial purposes (analytics attribution, RBAC scope resolution). The translation numeric → `public_id` happens exactly once, in core, at attempt-admission time, and the resolved `billing_subject_id` is then **immutable on the attempt row** (see [ADR-0002](adr/0002-attempt-admission-settlement.md) §3).

> **Consequence for `token_usage`.** `token_usage.organization_id` is a *numeric core* org id: an analytics column, not a financial one. `billing_subject_id` is on the attempt row; `token_usage` rows are joined to money through `execution_id` → `billing_attempts`.

### 1.2 Required guarantees

Using core's `public_id` as the payer is safe only while core delivers all of these guarantees.

**BS-4 — Never regenerated.** `organizations.public_id` **MUST** be assigned exactly once, at row creation, and **MUST NOT** be updated for any reason: rename, re-slug, domain change, ownership transfer, tier change, archive, unarchive, restore, or migration. Core **MUST** enforce this at the database layer (a `BEFORE UPDATE` trigger raising on `OLD.public_id <> NEW.public_id`, or a `GENERATED ALWAYS`-equivalent guard). Application-level discipline alone is insufficient — a backfill migration is exactly the actor that breaks it.

**BS-5 — Never reused.** A `public_id` value, once issued, **MUST NOT** be issued again — not after delete, not after re-create with the same name/slug/domain, not after a merge, not after a restore. Reuse is the failure mode that silently attributes one customer's spend to another. Enforcement is the tombstone of BS-7 plus the fact that `NewPublicID` draws from a UUIDv4 (64 bits of entropy; the `UNIQUE` constraint turns a collision into a failed insert, never a silent merge).

**BS-6 — Delete/recreate produces a new subject.** Deleting an org and creating a new one with identical attributes **MUST** produce a different `public_id`, and therefore a different billing subject with a fresh, empty wallet. The old subject's wallet and ledger survive independently (BS-8).

**BS-7 — Tombstone on delete.** Org deletion **MUST** write a durable tombstone row rather than removing the identifier from the namespace. The tombstone **MUST** record `{billing_subject_id, deleted_at, reason, actor}` and **MUST** be consulted by the id allocator so the value can never be re-issued. Tombstone retention is **permanent** — it is smaller than a ledger row and it is the only thing standing between a recycled id and a mis-attributed charge.

**BS-8 — Financial rows are never cascade-deleted.** No org lifecycle transition (archive, delete, merge, restore) **MAY** delete, anonymise, or `ON DELETE CASCADE` a `wallets`, `credit_grants`, `ledger_effects`, `credit_authorizations`, `deposits`, `payment_events`, or `refund_orders` row. Deleting an org **MUST** resolve to: freeze the wallet, block new admissions, and route any residual balance through an audited manual transfer or write-off. This directly contradicts the convenience of `ON DELETE CASCADE`, which is why it is written down.

> **Why an API key's organization reference is `ON DELETE RESTRICT`.** `ON DELETE SET NULL` on `api_keys.organization_id` would silently un-bind every key of a deleted org, and under PB-3 an unbound key is a free-tier key that keeps working, with no audit record. So the foreign key restricts, and deletion goes through the explicit revocation endpoint (`POST /api/auth/internal/organizations/{orgId}/revoke-keys`, §2.3). Both halves are required: the foreign key cannot be forgotten, and the endpoint is what makes deletion possible.

**BS-9 — Merge never rekeys.** An org merge (A absorbed into B) **MUST NOT** rewrite any financial row's `billing_subject_id` from A to B. A merge is modelled as: A's subject is tombstoned-but-readable, an alias `A → B` is recorded (§1.4), and any residual balance moves as **explicit, audited ledger effects** linked by one `merge_id` source key. Note that this is **not** a symmetric debit/credit pair: grant value and debt transfer independently and in opposite ledger directions on each subject, so a merge writes up to four effects ([ADR-0003](adr/0003-ledger-grants-debt.md) LG-28). The history of what A spent stays on A forever.

**BS-10 — `DELETED` is terminal; reversible deletion is a different state.** Both needs are real: accidental deletion must be undoable without destroying a customer's balance, *and* a terminal state must actually be terminal.

- **`PENDING_DELETE`** — deletion requested, inside a grace window, **reversible**. The subject keeps its wallet, its balances stay readable, and no identifier is released.
- **`DELETED`** — the grace window expired or a hard delete was executed. **Terminal.** The identifier is tombstoned permanently (BS-7) and any later "restore" — from a dump, an export, another environment, or a re-create with identical attributes — **MUST** produce a **new** subject with a fresh, empty wallet.

This also maps onto what the schema already distinguishes: auth's `organizations` carries both `archived_at` (reversible) and `deleted_at`.

### 1.3 Subject-state projection billing keeps

Billing keeps its own projection of subject lifecycle, because admission decisions cannot depend on a live call into core:

| Subject state | Source event | Paid admission | Free admission | Deposits | Refunds | Reversible? |
|---|---|---|---|---|---|---|
| `ACTIVE` | `org.created`, `org.unarchived`, `org.delete_cancelled` | per the [refusal table](billing.md#4-the-error-envelope-truth-table-support-grade) | per the same table | allowed | per ADR-0003 | — |
| `ARCHIVED` | `org.archived` | refused (403-class) | refused (403-class) | allowed (settle the balance) | allowed | yes → `ACTIVE` |
| `PENDING_DELETE` | `org.delete_requested` | refused | refused | **refused** | refused | yes → `ACTIVE` |
| `DELETED` | `org.deleted` | refused | refused | **refused** | refused; residual → audited transfer/write-off | **no** |
| `MERGED_AWAY` | `org.merged` | refused | refused | refused | refused | **no** |

**BS-11 — the complete transition table.** Anything not listed **MUST** be refused, and a refusal **MUST** be recorded rather than silently ignored (a silently-dropped lifecycle event is indistinguishable from one that never arrived).

| From ↓ To → | `ACTIVE` | `ARCHIVED` | `PENDING_DELETE` | `DELETED` | `MERGED_AWAY` | *(same state)* |
|---|---|---|---|---|---|---|
| *(absent)* | ✅ `org.created` | ❌ | ❌ | ✅ **tombstone** (BS-11b) | ✅ **tombstone** (BS-11b) | — |
| `ACTIVE` | ✅ *self, `org.renamed`* | ✅ | ✅ | ❌ (must pass through `PENDING_DELETE`) | ✅ | ✅ BS-11d |
| `ARCHIVED` | ✅ | — | ✅ | ❌ | ✅ | ✅ BS-11d |
| `PENDING_DELETE` | ✅ | ❌ | — | ✅ | ❌ | ✅ BS-11d |
| `DELETED` | ❌ | ❌ | ❌ | — | ❌ | ✅ BS-11d |
| `MERGED_AWAY` | ❌ | ❌ | ❌ | ❌ | — | ✅ BS-11d |

**BS-11d — state-preserving events are allowed and advance the version.** `org.renamed` changes display metadata only (BS-16), so it is a legal event from **every** state including the terminal ones — an org's name can be corrected after it is deleted, for audit legibility. It leaves the subject state unchanged and **advances `subject_version`**.

Version advancement matters as much as the permission: a rename that did not advance the version would be indistinguishable from a replay under BS-11a and would be dropped, leaving billing's display metadata permanently stale.

**BS-11a — a monotone per-subject version orders the events.** Every lifecycle event **MUST** carry a `subject_version`, monotonically increasing per subject and assigned by core at the moment the fact becomes durable. Billing **MUST** ignore any event whose `subject_version` is **not greater** than the version already recorded for that subject.

Without this, a delayed `org.created` or `org.unarchived` redelivered after a delete would **resurrect a deleted or merged-away projection** — re-enabling admission for a subject whose wallet was frozen and whose residual balance was written off. At-least-once delivery makes that redelivery a certainty rather than a risk, and the terminal-state table alone does not prevent it: the transition would look like `(absent) → ACTIVE` to a consumer that had pruned its row, or like a legitimate `ARCHIVED → ACTIVE` to one processing out of order. Version-ordering is what makes the terminal states genuinely terminal under retry.

**BS-11b — delete-before-create and merge-before-create both create a terminal subject tombstone.** If `org.deleted` **or** `org.merged` arrives for a `billing_subject_id` billing has never seen, billing **MUST** atomically create the subject row directly in the corresponding terminal state — `DELETED` or `MERGED_AWAY` — exactly as [ADR-0001](adr/0001-credit-authorization-protocol.md) AZ-7 does for cancellation tombstones. It **MUST NOT** be treated as an unknown subject and dropped. A later `org.created` for that id is then refused by BS-11 rather than admitted, and the reordering that would otherwise have produced a live wallet for a dead org is closed by construction.

Both events need this, not just delete. `org.merged` reorders ahead of `org.created` by exactly the same mechanism, and a merged-away subject that gets silently created as `ACTIVE` is worse than a deleted one: it would accept deposits and admissions for an org whose balance has already been transferred to the surviving subject, so the same money would be spendable twice.

**BS-11c.** `DELETED` and `MERGED_AWAY` are terminal. `ARCHIVED` and `PENDING_DELETE` are reversible to `ACTIVE` only.

### 1.4 Aliases

**BS-12.** A `billing_subject_aliases` table maps historical and external identifiers onto a canonical subject. It is an **immutable versioned history with exactly one active row per alias**:
```
(alias_kind, alias_value, version)  →  billing_subject_id
  retired       BOOLEAN NOT NULL DEFAULT false   -- this VERSION is a retirement
  superseded_at TIMESTAMPTZ NULL
  superseded_by BIGINT NULL          -- the row that replaced this one
  actor, reason                      -- mandatory on any row with version > 1

UNIQUE (alias_kind, alias_value) WHERE superseded_at IS NULL     -- at most one active
UNIQUE (alias_kind, alias_value, version)                        -- history is append-only
alias_kind ∈ { core_org_numeric_id, auth_org_numeric_id, legacy_org_public_id,
               merged_from_subject, external_customer_ref, stripe_customer_id }
```

**BS-12a — this resolves the uniqueness-versus-correction conflict.** A flat `UNIQUE (alias_kind, alias_value)` and BS-14's "add a superseding row" are mutually exclusive: the second row would violate the first constraint. The partial unique index above is what makes both true at once — the *history* is append-only and unbounded, while the *resolver* sees at most one active mapping. Retargeting is therefore permitted but never silent: it inserts a new version, marks the previous one superseded, and **MUST** record an actor and a reason, because re-pointing an alias changes which customer a future inbound reference resolves to.

**BS-12b — retargeting is ATOMIC, and EXACTLY one active row is enforced.** The partial unique index gives *at most* one active row, which is not the same guarantee. It permits **zero**: superseding the old row and inserting the new one as two statements leaves a window in which the alias resolves to nothing, and a crash between them makes that window permanent — a silently unresolvable alias, which for an inbound Stripe or external reference means a payment that cannot be attributed to any subject.

Therefore:

- the supersede and the insert **MUST** occur in **one transaction**;
- the transaction **MUST** re-assert, before commit, that the alias has exactly one active row (`SELECT count(*) … WHERE superseded_at IS NULL` = 1, under the row lock);
- a `NOT VALID`-free `CHECK` cannot express this, so it is a transaction-level invariant plus a reconciliation query that reports any alias with zero active rows as a **P1**;
- the new version's `version` **MUST** be `previous + 1`, so a lost update is a constraint violation rather than a gap.

**BS-12c — retirement, and the resolver's three answers.** Deletion of an alias is not an operation. An alias that should no longer resolve is **retired**.

Retirement **INSERTS a new version** marked retired and atomically supersedes the previous row, in the same transaction, carrying an `actor` and a `reason` — exactly like any other correction. It does **not** change the existing active row in any other way.

The history is append-only and the *only* in-place write permitted on any row is stamping `superseded_at`/`superseded_by` once (BS-14). Marking the live row retired in place would be a second kind of mutation — so the audit trail cannot answer *when* an alias stopped resolving, or who stopped it. As an insert, the retirement is a dated, attributed row like everything else, and the exactly-one-active invariant of BS-12b is preserved because the supersede and the insert share a transaction.

The resolver therefore has **three** outcomes, and they are not interchangeable:

| Lookup result | Resolver answer | Why it must be distinct |
|---|---|---|
| one active row, `retired = false` | **resolves** to its subject | the normal path |
| one active row, `retired = true` | **`GONE`** — known, deliberately no longer resolvable, with the subject still readable for audit | a retired alias must not fall through to "unknown", because an unknown reference is what triggers provisioning or a new-subject path. Silently creating a subject for a reference we deliberately retired is how a deprecated external id acquires a second wallet. |
| no active row | **`UNKNOWN`** | never expected under BS-12b; report as a P1 |

**BS-12d.** A retired alias **MUST NOT** be un-retired by clearing the flag on the retired row — that would be the in-place mutation BS-12c forbids. Reinstating it means inserting a further version with `retired = false`, superseding the retired row, with its own actor and reason, so the history records the retirement **and** its reversal as two dated facts.

**BS-13 — Aliases resolve, they never rekey.** An alias **MUST** only be used to *resolve an inbound reference* to the canonical subject at the ingress boundary. Resolving an alias **MUST NOT** trigger any `UPDATE` of `billing_subject_id` on any existing financial row. There is no code path — not a migration, not a repair command, not an admin endpoint — that rewrites `billing_subject_id` on `wallets`, `credit_grants`, `ledger_effects`, `credit_authorizations`, `deposits`, `payment_events` or `refund_orders`. This is enforceable and **MUST** be enforced: a `BEFORE UPDATE` trigger on each of those tables raising when `NEW.billing_subject_id <> OLD.billing_subject_id`.

**BS-14.** Alias rows are append-only and never deleted or updated in place, except to set `superseded_at`/`superseded_by` exactly once. Correcting a mistaken alias means inserting a new version and superseding the old one (BS-12a); the resolver reads the single active row. A retarget **MUST** be audited and **MUST NOT** change any existing financial row (BS-13) — the corrected mapping governs *future* resolutions only, and past charges stay attributed to the subject they were charged to.

**BS-15.** An alias **MUST NOT** be created from a value that is already a canonical `billing_subject_id` of a different live subject. (Otherwise a merge alias could shadow a live wallet.)

### 1.5 Org lifecycle events billing consumes

**BS-16.** Core **MUST** emit the following lifecycle facts in its `billing_outbox` (delivered to `POST /internal/v1/subjects/lifecycle`), and billing **MUST** consume them idempotently, keyed on `(kind, billing_subject_id, event_id)`:

| Event kind | Payload (minimum) | Billing effect |
|---|---|---|
| `org.created` | `{billing_subject_id, subject_version, created_at, created_by, name, slug, is_personal}` | provision wallet (state `DISABLED`), subject state `ACTIVE` |
| `org.archived` | `{billing_subject_id, subject_version, archived_at, actor}` | subject state `ARCHIVED`; refuse new admissions; keep balances readable |
| `org.unarchived` | `{billing_subject_id, subject_version, actor}` | subject state `ACTIVE` |
| `org.delete_requested` | `{billing_subject_id, subject_version, requested_at, actor, grace_until}` | subject state `PENDING_DELETE`; refuse admissions **and** deposits; balances stay readable |
| `org.delete_cancelled` | `{billing_subject_id, subject_version, actor}` | subject state `ACTIVE` |
| `org.deleted` | `{billing_subject_id, subject_version, deleted_at, actor}` | subject state `DELETED` (**terminal**); freeze wallet; open a residual-balance task |
| `org.merged` | `{from_subject_id, into_subject_id, subject_version, merged_at, actor}` | alias `merged_from_subject`; `from` → `MERGED_AWAY`; residual value and debt moved per LG-28 |
| `org.renamed` | `{billing_subject_id, subject_version, name, slug}` | display metadata only; **never** touches the key |

**BS-16a.** Every event carries the monotone `subject_version` of BS-11a, and billing **MUST** discard any event whose version does not exceed the recorded one. Without it, at-least-once redelivery of an old `org.created` or `org.unarchived` resurrects a deleted subject.

**BS-17.** These events are **facts, not commands**. Billing **MUST** apply them at-least-once and idempotently, and **MUST NOT** derive money movement from them beyond the explicitly audited merge/write-off pairs. A replayed `org.deleted` re-asserts the same terminal state and produces no new ledger effect.

**BS-18.** Delete and merge are **explicit facts**. Inferring a delete from the absence of an upsert, or from a `scope.purge`, is not acceptable for a financial consumer: `scope.purge` is an RBAC-cleanup instruction with no ordering guarantee relative to the org row itself. Both outboxes define the kinds (`billingoutbox.EventKind`, `authsync.EventKind`) and billing consumes them. Core has no organization deletion or merge flow yet, so nothing emits `org.delete_requested`, `org.delete_cancelled`, `org.deleted` or `org.merged` today; whoever adds that flow must call `RecordOrganizationDeleted` / `RecordOrganizationMerged` in the same transaction as the change.

---

## 2. Personal-org provisioning

### 2.1 The problem

Every inference-capable principal must bind to exactly one org (§3). Every eligible human customer receives exactly one owned **personal org**, independently of shared memberships, through `POST /v1/me/bootstrap`. A first key with no eligible organization also enters this handshake. Explicit, active and sole-organization key binding resolution remains unchanged; onboarding never moves an existing key or its billing subject. The org must exist in **both** stores before a pending key is usable: core owns the authoritative row and `public_id`, auth owns the credential, mirror and RBAC assignment, joined by the retryable outbox.

### Customer onboarding contract

Auth admits verified human accounts that satisfy the existing internal-domain or approved/used-invitation access rule. Disabled users, service-account principals and platform-only operators receive no tenant ownership. Platform standing is resolved from authoritative platform permissions (plus the existing configured operator allowlist); an operator with an existing live tenant membership may also be a customer. Membership alone does not bypass the internal/invited gate. With `INTERNAL_EMAIL` unset no domain is internal, so access then rests on approved invitations alone.

Auth persists email verification tied to the current email. Password/OIDC access tokens obtain evidence from auth's validated Keycloak claims; email-code redemption proves the address before upsert. Tokevo sessions and refreshes read the persisted evidence. Changing the email or presenting an unverified identity clears it. Existing rows default to unverified and require fresh verified authentication; there is no trust backfill from email suffixes. Auth's identity response carries `email_verified` and `onboarding_eligible`; the gateway requests eligibility enrichment with `include_onboarding=true` only when resolving `POST /v1/me/bootstrap`, and signs these into delegation claims only for human session principals. Ordinary identity resolution skips eligibility queries and defaults the claim to false; an eligibility-store failure refuses bootstrap rather than unrelated authenticated requests. Core never infers evidence from a raw email claim or profile row.

Bootstrap deliberately remains callable by restricted humans: HTTP 200 with `onboarding_eligible: false`, without `personal_org`, and no enrollment or personal provisioning. Core identity materialization and deduplicated login history still run for those users and platform-only operators. Non-session principals are refused. Eligible users receive `onboarding_eligible: true` and `personal_org` with `state` equal to `pending`, `active`, `failed` or `unavailable`. Existing optional `intent_id`, `organization_id`, `billing_subject_id` and `reason` fields retain their meanings. Disabled/unwired provisioning and intent-request failures report `unavailable`; HTTP failures while materializing remain failures. Clients must inspect the typed state, not equate HTTP 200 with readiness.

The verified session enrollment pass queries matching nonarchived shared organizations by exact case-insensitive domain. A partial GIN index over normalized domain arrays (`organizations_live_email_domains_idx`) preserves legacy case/space matching without loading every tenant or rewriting stored policies. New members receive `member`; existing roles are preserved. Domain configuration is rechecked under the organization row lock, and insert-if-absent membership plus auth outbox publication commit together. Personal organizations are excluded. Enrollment depends on verified eligibility, not on personal provisioning being enabled or available; an explicit authoritative ineligibility refusal still prevents enrollment. Repeat bootstrap reconciles existing customers; no separate bulk migration of tenant ownership is required.

Before the first intent and before domain enrollment, auth preserves an existing valid effective organization selection, including the previous alphabetical shared fallback when no explicit selection was saved. Live or active intents suppress re-selection during the current attempt; terminal historical attempts do not. Automatic retries preserve the current effective selection before admission, and operator retries preserve it transactionally before returning to REQUESTED. A new zero-org customer has no prior selection and defaults to personal when provisioning finishes. Bootstrap ensures the intent once before enrollment and reuses that status. If enrollment adds memberships to an otherwise active personal setup, the response remains pending until the next bootstrap verifies their auth mirrors; there is no second ensure/write round trip within one request.

An unavailable personal setup does not prevent authentication, including for a customer with no memberships. The browser retains a warning and shows recoverable account setup where an active organization is required, rather than pretending provisioning succeeded or forcing organization creation. Failed or timed-out setup without memberships remains an error, except for the existing safe invitation-return path. Backend access and membership gates remain authoritative.

The configured sandbox preview identity is trusted only by the existing `Preview.Mode == "local"` login path, which records verified-email evidence. It still must satisfy the customer access policy. A non-admin internal preview customer can provision; a platform-only preview operator with no tenant memberships intentionally remains ineligible. This exception does not verify arbitrary external identities.

Auth rechecks eligibility when admitting a bootstrap or first-key intent; core's driver rechecks it before mint/reconciliation. Existing owner uniqueness, intent anchors, archived-personal recovery, lifecycle events and immutable billing subjects remain in force. `personal_org.state: active` requires an ACTIVE intent, the owned personal organization in core, its owner membership in auth and all current core memberships mirrored by auth. Core's legacy owner roster role is `admin`; `organizations.owner_id` determines the expected auth `owner` role. Poll bootstrap and the existing organization-list endpoint with a bounded budget of at least 90 seconds; outbox/driver propagation is asynchronous. Preserve the server-confirmed active membership; where none is selected, the organization-list resolver prefers the owned personal organization.

A key that becomes live after only the auth-side row exists is a key that can pass identity resolution while its billing subject does not yet exist in core — a request that would be admitted with no wallet, no activation state, and no attributable subject.

### 2.2 States

```
                       ┌───────────────────────── (deadline) ───────────────┐
                       │                                                     ▼
  ── create key ──▶ REQUESTED ──▶ PROVISIONED_CORE ──▶ PROVISIONED_BOTH ──▶ ACTIVE
   (zero-org user)      │                 │                    │
                        │                 │                    └──(subject-state
                        │                 │                        not ACTIVE)──▶ BLOCKED
                        ▼                 ▼
                    FAILED            FAILED  ──(operator retry, SAME org row)──▶ REQUESTED
                        │
                        └──(abandoned after retention)──▶ ABANDONED
```

| State | Meaning — what is durably true | Key usable for inference? |
|---|---|---|
| `REQUESTED` | The key row exists, marked `pending_org`. A provisioning intent row exists with an idempotency key. **Neither** org row is confirmed. | **No** |
| `PROVISIONED_CORE` | The **core** org row exists with its minted `public_id`. The auth-side mirror, membership and RBAC assignment are **not** yet confirmed. | **No** |
| `PROVISIONED_BOTH` | The core row **and** the auth mirror + membership + RBAC owner assignment are all confirmed, and the two rows **agree** on `public_id`. | **No** |
| `ACTIVE` | `PROVISIONED_BOTH` **and** the billing subject exists in billing's projection with state `ACTIVE` and a wallet row. The key's `billing_subject_id` is written and immutable. | **Yes** |
| `BLOCKED` | Provisioning completed but the subject is not admissible (archived, pending-delete or deleted before activation). | No |
| `FAILED` | A provisioning step exhausted its retry budget, or the deadline passed. | **No** |
| `ABANDONED` | `FAILED` past the retention window; the intent is closed and the key is revoked. | No (revoked) |

**PP-1 — core first, and therefore the intermediate state is `PROVISIONED_CORE`.** Core mints the `public_id` and owns `organizations.public_id`; the outbox runs core → auth; auth's `organizations.public_id` is a **mirror** column filled from the `org.upsert` payload. Implementations **MUST NOT** mint a `public_id` on the auth side.

**PP-1a.** There is no `PROVISIONED_AUTH` state. "Auth has the row but core does not" is **unreachable by construction**, because nothing writes the auth mirror before core's row exists, and a state named after the store that is *not* yet confirmed would record an auth-dispatch failure as auth having succeeded.

**PP-2.** A key in any state other than `ACTIVE` **MUST NOT** be usable for inference on any route — including free models, including passthrough, including image generation, including OTLP ingest. The gateway **MUST** refuse it before identity resolution completes, and core **MUST** refuse it again if it ever arrives (defence in depth). The refusal is **`503` with `Retry-After`** while the state is `REQUESTED`/`PROVISIONED_CORE`/`PROVISIONED_BOTH` (provisioning is in progress and will likely succeed) and **`403`** for `BLOCKED`/`FAILED`/`ABANDONED` (it will not).

Rationale for 503-not-402: this is a platform-side provisioning delay, not a credit problem. The "buy more credits" response is reserved for confirmed insufficiency.

**PP-2a — a REVOKED key answers `401`, not `403`, and that supersedes the row above.** Three of the terminal states also revoke the key: `BLOCKED`, `ABANDONED`, and `FAILED(timeout)` (see PP-5 and the reason-sensitive rule in §2.3). Once revoked, the credential is filtered by the ordinary revoked-key predicate before its provisioning state is ever inspected, so the caller sees the generic invalid-credential `401`.

This is deliberate, not an oversight in the implementation. Re-ordering credential resolution to report `403` for a revoked key would mean *not* filtering revoked keys in the hot lookup and instead classifying every rejection — paying that cost on every authentication for a message that applies to a credential the platform has already destroyed. A revoked key is revoked; `401` is the honest answer, and it is the same answer every other revoked key gets.

The `403 org_provisioning_failed` window is therefore the interval in which the intent has failed but the key has *not* been revoked: `FAILED` with a retryable reason (`core_insert`, `auth_permanent`, `public_id_divergence`), which PP-6 keeps alive for an operator retry. That is exactly the case where "it will not succeed, and retrying will not help you" is useful to say.

**PP-3.** The transition `PROVISIONED_BOTH → ACTIVE` **MUST** be gated on a **positive read-back of both views**, not on the absence of an error and not on the outbox row being marked dispatched:
- core: the `organizations` row exists with the expected `public_id` and `archived_at IS NULL`;
- auth: the `organizations` mirror row exists with the **same** `public_id`, the membership exists, and the RBAC `org/owner` assignment exists;
- billing: the subject projection exists with state `ACTIVE` and a wallet row.

A mismatch on `public_id` between the two views is a **hard stop**: state `FAILED` with reason `public_id_divergence`, and a P1 alert. It is the exact corruption BS-3 exists to prevent.

**PP-4.** Provisioning **MUST** be idempotent under retry, keyed on a caller-supplied `provisioning_intent_id`. Two concurrent first-key creations by the same zero-org user **MUST** converge on **one** personal org, never two. Enforcement: a unique constraint on `(owner_user_id, is_personal) WHERE is_personal` in core's `organizations`, plus the intent row's uniqueness.

**PP-4a — auth's anchor is ONE combined partial unique index, not two.** A user may hold at most one intent that is **org-bearing OR live**:

```sql
CREATE UNIQUE INDEX uq_auth_org_prov_anchor_per_user
    ON org_provisioning_intents (owner_user_id)
    WHERE organization_id IS NOT NULL
       OR state IN ('REQUESTED', 'PROVISIONED_CORE', 'PROVISIONED_BOTH');
```

Two *separate* partial indexes — one over org-bearing rows, one over live rows — look equivalent and are strictly weaker. Each is unique only within its own predicate, so an `ACTIVE` org-bearing intent and an org-**less** live rival satisfy different predicates and coexist legally. Closing that is then left to application-level convergence, and any window in that path (a concurrent progression landing between the final org-bearing read and the rival `INSERT`) reopens it: a key gets minted against the rival, waits on an intent nobody will ever drive, and answers `503` until the reaper revokes it — for a user whose personal org already exists.

`A OR B` in one index permits only one row satisfying either, which subsumes both. It still allows a fresh intent for a user whose only prior intent is org-less and terminal, which is correct: core never minted anything, so there is no second org to fear. Revival stays legal because it `UPDATE`s in place.

**Every statement that can take this index's unique violation MUST converge the same way** — the live intent first, then the org-bearing/`ACTIVE` one — and only a user with no anchored intent at all may insert. There are three such statements (the revival CAS, the fresh `INSERT`, and a transition that would drag a second row into the predicate), and letting them answer differently is a defect of its own: the same collision then produces a bind, a retryable conflict or a `500` depending on which one happened to lose. A statement whose result cannot be another intent (a transition) still resolves the survivor, to report a conflict that **names** it rather than a raw constraint violation.

**PP-4b — a mint that binds to an ALREADY-ACTIVE intent MUST revalidate PP-3's four facts IN THE TRANSACTION THAT INSERTS THE KEY, under row locks held to commit.** Activation proved them once, and "once" is not "still": between activation and a later mint the org may have been archived, the owner's membership removed, or their `org/owner` grant revoked. Because the binding a mint writes is immutable (PB-2), a key created against a stale fact can never be repaired — the user owns a permanently unusable credential bound to an org they no longer belong to. On any failure the mint **MUST** create nothing and return a retryable refusal.

Revalidating *before* the `INSERT` as a separate statement is **not** sufficient, and the difference is not academic. It leaves an invalidation window: the check passes, the archive/removal/revocation commits, and the `INSERT` still writes the permanent binding. Proving the facts `FOR SHARE` inside the inserting transaction removes the window by construction — a concurrent invalidation either commits first (and is seen, so the mint refuses) or blocks until the key row is committed. The cost is confined to this path: the ordinary membership-resolved mint locks nothing.

The grant is **two rows**, and both must be locked: the `rbac_assignments` row *and* the `rbac_role_definitions` row it references, because `name`/`scope_kind` on the definition are what make the assignment an `org/owner` grant at all (a rename invalidates it; a delete cascades the assignment away). Lock **definition before assignment** — the order every writer already uses (resolve-role-then-assign; `DELETE` on the definition reaching the assignment through the FK cascade), so the read-back cannot deadlock against them. Share locks do not conflict with each other, so concurrent activations and mints never wait on one another; only a writer mutating the role does.

**PP-5 — Failure and timeout handling.**

| Failure | Detection | Resulting state | Action |
|---|---|---|---|
| Core org insert fails | synchronous error | `FAILED(core_insert)` | key stays `pending_org`; **no** auth row was written (core is first) |
| Outbox dispatch to auth keeps failing | `auth_sync_outbox.attempts` past threshold / `last_error` set | **stays `PROVISIONED_CORE`** | alert on age; key remains 503 |
| Auth rejects the org (e.g. `owner_floor` 409, per R8) | outbox `last_error` records a permanent rejection | `FAILED(auth_permanent)` | page — this is a bug: a fresh personal org cannot legitimately violate the owner floor |
| Auth mirror written but `public_id` disagrees | PP-3 read-back | `FAILED(public_id_divergence)` | **P1** — this is the corruption BS-3 exists to prevent |
| Billing unreachable when projecting the subject | billing consumer lag | stays `PROVISIONED_BOTH` | key remains 503; alert on age |
| Subject reaches a non-`ACTIVE` state before activation | subject projection | `BLOCKED` | key **MUST** be revoked; the org it would have billed is not admissible |
| Overall deadline exceeded (`provisioning_deadline`, default **15 min**) | reaper | `FAILED(timeout)` | key **MUST** be revoked, not silently left pending |

**PP-5a — an auth-dispatch failure is `PROVISIONED_CORE`, never `PROVISIONED_BOTH`-adjacent.** The auth row is precisely what does *not* exist. If the state said otherwise, a monitor or an operator reading that state would conclude the auth side was done and look for the fault in billing, and a resume path keyed on it could skip the auth write entirely and then pass PP-3 by reading the core row twice.

**PP-6.** A `FAILED` intent **MAY** be retried by an operator, which returns it to `REQUESTED` **reusing the same org row if one was created** — a retry **MUST NOT** mint a second `public_id` for the same intent. This is the concrete application of BS-4: even the failure path may not regenerate the identifier.

**PP-7 — what failed provisioning may and may not leave behind.** BS-16 creates the wallet from `org.created`, so an intent that reached `PROVISIONED_CORE` *will* have a wallet. The wallet belongs to the **org**, not to the key:

- A wallet **MAY** exist for a `FAILED`/`ABANDONED` intent, provided the core org row exists. It sits in activation state `DISABLED` with a zero balance, which is the same state every unenrolled org's wallet is in — not an orphan, and not a liability.
- What **MUST NOT** exist is anything **irreversible**: no `credit_grants` row, no `ledger_effects` row, no `deposits` row, no Stripe customer, no `payment_events`.
- If the core org row does **not** exist (`FAILED(core_insert)`), no wallet exists either, because BS-16's `org.created` was never emitted.

**PP-7a.** A `BLOCKED` or `ABANDONED` intent **MUST** revoke the key. Leaving a permanently-unusable key in a user's list, answering 403 forever, is worse than removing it: the user cannot tell it from a working key.

**PP-8.** The personal org **MUST** be marked `is_personal = true` on the core row and carried through `org.created`, so billing can apply personal-tier policy (free-tier caps, fee schedule, spend priorities) without pattern-matching names or slugs.

### 2.3 The handshake between core and auth

Core's driver is `services/core/internal/domain/people/orgprovisioning` (job `org_provisioning_driver_job.go`). It runs only when `ORG_PROVISIONING_ENABLED=true` on **both** core and auth; the default is `false`.

**Division of ownership.** Core owns `organizations` and mints `public_id` (PP-1); auth owns the credential. Auth therefore records an *intent* — a durable statement that a personal org is needed — and core drives it. Auth **MUST NOT** create an org row or mint a `public_id`, and contains no code that could.

#### The endpoints auth exposes

All are gated by the core **service token** (audience `tokevo-auth`), the same credential the existing `/api/auth/internal/organizations` sync routes use.

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/api/auth/internal/org-provisioning-intents?state=<STATE>&limit=<n>` | Find work. `state` defaults to `REQUESTED`; results are ordered by `deadline_at` ascending, oldest first. |
| `GET` | `/api/auth/internal/org-provisioning-intents/{intentId}` | Read one intent (its current state and `state_version`). |
| `POST` | `/api/auth/internal/org-provisioning-intents/{intentId}/transition` | Advance one intent. |
| `POST` | `/api/auth/internal/organizations/{orgId}/revoke-keys` | Revoke every live key bound to an org. **Required before deleting an org** — see below. |

**Transition request:**

```json
{
  "state": "PROVISIONED_CORE",
  "expected_version": 1,
  "organization_id": 4711,
  "billing_subject_id": "org_0123456789abcdef",
  "reason": ""
}
```

`reason` is required exactly when `state` is `FAILED`, `BLOCKED` or `ABANDONED`, and must be one of the closed set in PP-5. `expected_version` is optional but **SHOULD** always be sent: without it two concurrent drivers can both apply a transition and the second silently wins.

**Response codes, and what core's dispatcher must do with each:**

| Status | Code | Meaning | Dispatcher action |
|---|---|---|---|
| `200` | — | Applied, or a duplicate recognised as a no-op | Mark delivered |
| `404` | `intent_not_found` | No such intent | Permanent — drop |
| `409` | `intent_version_conflict` | Someone else advanced it | **Re-read, then decide again** — never blind-retry |
| `422` | `transition_not_permitted` | The state machine forbids it | Permanent — drop and alert (this is a driver bug) |
| `422` | `subject_divergence` | The payload names a different org/subject than the intent already recorded | **P1** — this is PP-3's `public_id_divergence`. Stop; do not retry |
| `503` | — | Auth store unavailable | Retry with backoff |

#### The sequence core drives

1. Poll `state=REQUESTED`. For each intent, create the personal org in core (`is_personal = true`, PP-8) keyed on the **intent id** so a retry cannot mint a second org (PP-6, BS-4).
2. `POST .../transition` with `state=PROVISIONED_CORE`, the numeric `organization_id` **and** the minted `billing_subject_id`. Both are needed here: they are the facts the later activation is checked against.
3. Emit the existing `org.upsert` outbox event so auth's mirror, the membership and the RBAC `org/owner` assignment are written.
4. Poll `state=PROVISIONED_CORE`. When the outbox row for that org is dispatched, **read back both views** (PP-3) — core's row, and auth's mirror + membership + owner assignment — and confirm the `public_id` matches. Then `transition` to `PROVISIONED_BOTH`. A mismatch is `FAILED(public_id_divergence)` and a P1, never a retry.
5. Poll `state=PROVISIONED_BOTH`. Once billing's subject projection exists with a wallet , `transition` to `ACTIVE`, re-sending `organization_id` and `billing_subject_id`.

Auth's side of step 5 is atomic: activation writes the binding onto every key waiting on the intent **in the same transaction** as the state change. Core does not bind keys and has no endpoint to.

**Failure paths core drives** (all per PP-5): a synchronous core insert failure → `FAILED(core_insert)`; a permanent auth rejection → `FAILED(auth_permanent)` and page; a subject that stopped being admissible → `BLOCKED(subject_not_admissible)`. Core does **not** implement the deadline: auth's own reaper drives an expired intent to `FAILED(timeout)` and revokes its keys.

**Key revocation is reason-sensitive**, and a driver must not assume otherwise. Auth revokes the intent's keys for `BLOCKED`, for `ABANDONED`, and for `FAILED` **only when the reason is `timeout`**. `FAILED` for any other reason deliberately leaves the keys live, because PP-6 permits an operator retry back to `REQUESTED` and the key has to survive it. A driver that reported `FAILED(timeout)` for a non-deadline failure would therefore destroy keys a retry was about to revive.

> **Known gap: nothing drives `FAILED → ABANDONED` automatically.** The transition is implemented and reachable through the internal endpoint, and reaching it revokes the intent's keys — but auth has no retention sweeper, because PP-5's "past the retention window" does not name a window and the deadline (`ORG_PROVISIONING_DEADLINE`, 15 minutes) covers only provisioning. The practical exposure is nil: `FAILED(timeout)` already revoked the keys, so `ABANDONED` is bookkeeping. Whoever defines a retention period owns adding the sweep.

#### Org deletion — the ordering requirement

`api_keys.organization_id` is `ON DELETE RESTRICT`. The database will **refuse** to delete an organization while any key still points at it. Core's org-deletion flow **MUST**:

1. `POST /api/auth/internal/organizations/{orgId}/revoke-keys` and read `remaining_live` from the response;
2. repeat until `remaining_live` is `0`;
3. only then delete (or tombstone) the org row.

The endpoint is idempotent — a redelivered call revokes nothing and reports `0` — so it is safe to poll. Skipping it does not corrupt anything; it just makes the delete fail with a foreign-key violation.

**What "delete the org row" means, precisely.** Revocation does **not** clear `api_keys.organization_id` — PB-2 keeps the binding on the row for audit — so the revoked keys still reference the org and the fail-closed FK still refuses a **hard** `DELETE` of auth's mirror row. That is intentional, and it is why the design is:

- **core's `organizations` row** is core's own; it is deleted or tombstoned by core's flow, and auth's FK has no bearing on it;
- **auth's mirror row is NEVER hard-deleted.** It is tombstoned in place (`deleted_at`), consistent with BS-7's permanent tombstone requirement. Nothing needs it gone, and keeping it is what lets a revoked key's binding stay resolvable for audit.

So `revoke-keys` is not preparation for deleting the auth row; it is what makes the org **admission-dead** while leaving the audit trail intact. An operator who genuinely must hard-delete an auth mirror row has to clear the referencing keys by hand, and should expect to lose the ability to attribute their historical spend.

Note also that `remaining_live == 0` is not a *stable* zero: a member could mint a new key between the count and core's delete. Fencing that properly means archiving the org first (an archived org refuses admission per §1.3, and `ResolveOrgBinding` will not bind a new key to it), then revoking, then deleting. The FK is the backstop if the sequence is not followed — the delete fails rather than silently orphaning a key.

**What the audit records.** The revocation writes **one `api_keys.revoked` row per credential**, each naming the `api_key_id`, the owner, the `billing_subject_id` it was bound to, and the reason (`organization_deleted`, or `provisioning_<reason>` when a closed provisioning intent is what killed it), plus one `api_keys.org_revoked` summary row carrying the count. Per-key rows rather than only the aggregate, because an aggregate cannot answer the question an investigation asks — *which* credentials did this deletion terminate — and correlating by `revoked_at` afterwards is inference, not audit: an owner revoking their own key in the same second is indistinguishable from one this path killed.

**No caller yet:** there is no org-deletion path in core or auth (`org.delete` is not wired to an endpoint), so the revoke-keys endpoint is a seam waiting for its caller. Whoever adds the deletion flow owns wiring step 1.

---

## 3. Principal → org binding

### 3.1 The rule

**PB-1.** Every **inference-capable principal** binds to **exactly one** billing subject. "Inference-capable" means *any credential class that can cause a provider call to be made* — today that is `api_keys`; tomorrow it includes any new credential class (OAuth client credentials, agent/session tokens, per-device keys, machine identities, delegated sub-keys, OTLP ingest keys). The rule is stated over the class, not over the table, so that adding a credential type cannot quietly add an unbilled admission path.

**PB-1a — the scope of "every".** PB-1 is **mandatory** for every inference-capable principal at creation (PB-4). Keys created before binding existed form a **closed, finite, monotonically shrinking** grandfathered set: they are free-models-only (PB-3), excluded from enrollment, and their count may only decrease. The two populations need opposite handling: a *new* unbound principal is a bug to reject, an *old* one is a migration item to drain.

**PB-2.** The binding is **immutable**. A principal's `billing_subject_id` is written once, at creation (or by the one-time backfill), and **MUST NOT** be updated. Moving a key between orgs is not an operation — it is "revoke, then create a new key in the target org". Rationale: a mutable binding makes historical spend un-attributable, and it is a privilege-escalation and cost-shifting vector (bind a key to a funded org, spend, rebind).

**PB-3.** A principal with **no** binding is **free-models-only** and is **excluded from billing enrollment**. It **MUST NOT** produce a `billing_attempts` row with `admission_kind = CREDIT_AUTHORIZED`, **MUST NOT** produce a credit authorization, and **MUST NOT** be counted in any enrollment or activation cohort. Its usage is recorded for analytics and never charged.

**PB-4.** Creating an inference-capable principal **without** a binding **MUST** be rejected. The unbound state exists only for grandfathered rows, and its population **MUST** be monotonically non-increasing — a CI/ops check on `COUNT(*) WHERE organization_id IS NULL`, in the same spirit as the grandfather files of R11.

**PB-5.** Request-time selection of the payer is **rejected**. No header, query parameter, JSON field, or JWT claim supplied by the caller may choose the billing subject. The subject is a property of the credential, resolved server-side. A caller-selectable payer is spoofable and is not a security boundary.

**PB-6.** Service tokens (`tokevo_auth.service_tokens`) are **not** inference-capable and **MUST NOT** be bindable. If a future service token needs to invoke inference, it becomes an inference-capable class and PB-1 applies to it — it does not get an exemption.

### 3.2 The delegation-JWT claims

The gateway mints the Ed25519 delegation JWT (`services/contract/authz/delegation/claims.go`). `tokevo.principal.organization_id` (`int64`; `tokevo.principal.org_id` is the deprecated spelling, still accepted) carries the scope. The payer has its own claim.

**PB-7.** A numeric claim is **not** an acceptable carrier for a billing subject (BS-3): it is ambiguous between two independently-sequenced tables and it is not the identifier financial rows are keyed on. The payer and the credential travel in these claims:

| Claim | Type | Required for | Meaning |
|---|---|---|---|
| `tokevo.billing.subject_id` | string | every inference route | The canonical `billing_subject_id` (`org_…`). Empty/absent ⇒ unbound principal ⇒ free-models-only (PB-3). |
| `tokevo.principal.api_key_id` | string | key-authenticated inference | The canonical id of the credential that authorized the call (`api_keys.id`, a UUID). The unit that per-key limits, reversible disable, and per-key cost rollups attach to. |
| `tokevo.principal.credential_class` | string | every inference route | `inference` \| `management`. Only `inference` may reach an inference route. |

**PB-8.** `tokevo.principal.organization_id` **MUST** be retained for RBAC scope resolution and analytics attribution and **MUST NOT** be consumed by any billing decision. The two claims are independent: one addresses a scope, the other addresses a payer.

**PB-9.** Core **MUST** treat `tokevo.billing.subject_id` as fail-closed for enforced orgs: if the claim is absent on a route classified as billable while the subject's activation state is `ENFORCED`, the request **MUST** be refused `503` (state unknown), never admitted as free and never admitted as unbilled.

> **How PB-9 is satisfied.** When the claim is absent there is no subject to look an activation state up for, so the implementation reads the DEPLOYMENT's activation ceiling (`CeilingAuthority`). `handlers/inference/creditgate/gate.go` `principal()` reads `contract.Principal.BillingSubjectID` and, when it is empty, returns the unbound-principal sentinel; `unattributable()` answers 503 `principal_provisioning` for a PAID request under AUTHORITY and serves a free model, or anything under SHADOW, unbilled. **No wallet is debited in either arm.** `handlers/inference/generation/handler.go` `scopeOf()` reads the same claim, so no attempt row is readable by a caller without one.
>
> **The org-id → subject translation MUST NOT be re-introduced on any payer path** (PB-8). Auth resolves the subject through an admissibility subquery that requires a live `ACTIVE` membership (`sessionIdentityColumns`, `postgres/store.go`) and leaves the numeric claim alone, so a user removed from the organization they were last active in keeps the numeric scope and loses only the subject. A fallback to the numeric id would charge an org they no longer belong to. The port that performs the translation survives in the gate for one purpose: naming, in a `billing.payer_claim_absent` WARN, the wallet such a fallback would have debited, so an operator can size the affected population before raising the activation ceiling.

**PB-10.** The claims **MUST** be verified, not trusted from headers. This is already structurally true — R11 forbids handlers from reading raw `X-API-Key` / `X-Principal-*` headers and `services/tools/forbiddenheaderlint` enforces it; the delegation verifier is the only inbound auth core has. This contract adds no mechanism; it names the claims.

**PB-11.** Claim additions to the delegation JWT are additive and **MUST** keep `exp - iat ≤ delegation.MaxTTLSeconds` (300 s; the minter uses 60 s). No claim added here may push a verifier to relax the TTL cap.

### 3.3 Personal-org binding interaction

**PB-12.** A key created by a zero-org user is created in state `pending_org` with **no** binding, and its binding is written exactly once when provisioning reaches `ACTIVE` (PP-3). Between creation and `ACTIVE` it is not free-models-only — it is **unusable** (PP-2). The `pending_org` state and the `unbound legacy` state are **distinct** and **MUST NOT** be conflated: one is "not yet", the other is "never, by grandfather".

---

## 4. `execution_id`, `request_id`, `client_request_id`

### 4.1 Two usage funnels

`token_usage.source` distinguishes proxied inference (`'proxy'`) from imported client usage (`'otlp'`). The OTLP funnel's `request_id` comes from the exporter: a value Tokevo does not mint and cannot guarantee to be unique against proxy traffic, so the two funnels have separate uniqueness keys.

### 4.2 The three identifiers

**EX-1 — `execution_id` is server-minted, per attempt, and canonical.**
`execution_id` is a UUID **minted by core** at the opening transaction of every billable attempt (state `CREATED`/`LIMIT_RESERVED`, [ADR-0002](adr/0002-attempt-admission-settlement.md) §2). It is:
- the **canonical generation id** — the value `GET /v1/generation?id=` takes and the value returned in response metadata;
- the **unique key** for inference `token_usage` rows;
- **one per attempt**, not one per client request. A client retry is a new attempt and a new `execution_id`. A provider-level fallback inside one attempt is a *child provider-attempt record* and does **not** mint a new `execution_id`.

**EX-2.** `execution_id` **MUST NOT** be caller-suppliable. A caller-chosen value would let a client collide with, or overwrite the usage row of, another generation.

**EX-3.** `execution_id` **MUST** be stable across the settlement path: the attempt row, the `token_usage` row, the resolution outbox payload, and the billing-side capture/release all carry the same value. It is the join key between the metering half and the money half.

**EX-4 — `request_id` is unique per source; inference rows are keyed on `execution_id`.** The indexes on `token_usage` are `uq_token_usage_otlp_request_id` (`source = 'otlp'`), `uq_token_usage_proxy_request_id` (every other source) and `uq_token_usage_execution_id`. Each also contains `created_at`, because `token_usage` is partitioned by time and PostgreSQL requires the partition key in a unique index. `request_id` is a support lookup on proxy rows, never the money join.

**EX-5 — `client_request_id` is optional, non-unique correlation.** A caller-supplied correlation value, stored as-is, **not** unique, **not** a key, and list-searchable: `GET /v1/generations?client_request_id=…` returns a **list**. It **MUST NOT** be used for idempotency, deduplication, or any money decision. Length-capped and sanitised at ingress like any other caller string (R3).

**EX-6 — `charge_event_id` is a distinct identifier and is not `execution_id`.** `charge_event_id` is the idempotency key of the credit-authorization protocol ([ADR-0001](adr/0001-credit-authorization-protocol.md)). Keeping them separate is deliberate: `execution_id` identifies *a generation* and exists for SHADOW and free attempts too; `charge_event_id` identifies *a money operation* and is NULL for SHADOW/FREE. A 1:1 mapping is expected for `CREDIT_AUTHORIZED` attempts but **MUST NOT** be assumed by either side — billing never resolves an authorization by `execution_id`.

### 4.3 Identifier summary

| Identifier | Minted by | Cardinality | Unique? | Public? | Used for money? |
|---|---|---|---|---|---|
| `billing_subject_id` | core, at org creation | 1 per org, forever | yes | yes (`org_…`) | **yes** — the payer |
| `credential_id` | auth, at key creation | 1 per credential | yes | yes | limits, rollups, disable |
| `execution_id` | core, per attempt | 1 per attempt | yes | yes (`/v1/generation`) | join key only |
| `charge_event_id` | core, per billable attempt | 1 per authorization | yes | no | **yes** — the operation key |
| `request_id` | provider/exporter | 1 per usage row | yes, per source | no | no |
| `client_request_id` | caller | many | **no** | yes | **no** |
| `organizations.id` (either) | core / auth sequences | per store | per store | no | **no** (BS-3) |

---

## 5. What this contract does not decide

- The wallet activation state machine (`DISABLED → SHADOW → ENFORCING → ENFORCED → PAUSED_CLOSED`): [activation runbook](billing-activation-runbook.md#8-two-phase-cutover-enforcingeffective_at--enforced).
- Fee schedules, refund arithmetic and the ledger equations: [ADR-0003](adr/0003-ledger-grants-debt.md).
- The authorization failure lattice: [ADR-0001](adr/0001-credit-authorization-protocol.md).
- The attempt lifecycle and settlement resolutions: [ADR-0002](adr/0002-attempt-admission-settlement.md).

---

## 6. Ratification questions and open obligations

Code comments cite these question numbers. The table says where each one stands in the code.

| # | Question | State |
|---|---|---|
| **Q1** | Is `organizations.public_id` immutable at the database layer (BS-4)? | **Open.** Core has no `BEFORE UPDATE` trigger on `organizations`; only application code keeps the value fixed. Billing's own rows are guarded (`billing_reject_subject_rekey`). |
| **Q2** | Is `public_id` never reused, with a permanent tombstone the allocator consults (BS-5, BS-7)? | **Open.** Only the `UNIQUE` constraint protects it, which is enough while no code deletes an organization. A deletion flow must tombstone the row, not remove it. |
| **Q3** | Is deletion "tombstone and freeze" with no cascade into financial rows (BS-8)? | Rule in force; billing has no such cascade. The deletion flow itself does not exist. |
| **Q4** | Is merge "alias and audited effects" with no rekeying (BS-9, BS-13)? | Rule in force; the merge flow does not exist. |
| **Q5** | Does core emit explicit delete and merge facts (BS-18)? | The kinds, the payloads and billing's consumer exist. No flow emits them yet. |
| **Q6** | Are 64 bits of entropy accepted for the key space? | Yes: 16 hex characters. BS-2's 64-byte bound allows wider ids for new rows. |
| **Q7** | Is drift between the two `organizations` tables detected? | **Open.** The check is the manual query in the [activation runbook](billing-activation-runbook.md#11-where-tokevobillingsubject_id-comes-from). |
| **Q8** | Does deleting an org silently un-bind its keys? | No: `ON DELETE RESTRICT` plus the revoke-keys endpoint (§2.3). |
| **Q9** | Is the personal organization a first-class concept? | Yes: `organizations.is_personal` (PP-8). |
| **Q10** | Does a stuck first key end revoked? | Yes, after `ORG_PROVISIONING_DEADLINE` (15 minutes, PP-5). |
| **Q11** | Do archived orgs refuse both paid and free admission (§1.3)? | Yes: `SubjectState.AdmitsFree`. |
| **Q13** | Is there a monotone `subject_version` per org (BS-11a)? | Yes: `billing_subject_versions`, allocated in the enqueueing transaction. |
| **Q14** | Is `PENDING_DELETE` a separate, reversible state (BS-10)? | Yes in billing's projection. Core has no flow that requests a deletion. |
| **Q15** | May an alias be retargeted, audited (BS-12a)? | Yes: versioned rows with one active row per alias. |

Machine-checkable projections of §2–§4 and of the ADRs live in `services/contract/billingcontract/`: the state enums and transition tables are Go data, so a divergence between a document and an implementation is a test failure.
