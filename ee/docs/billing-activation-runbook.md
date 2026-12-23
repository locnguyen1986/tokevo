# Billing activation runbook

How to turn billing on: the flags-off deploy, the per-org rollout, the canary, the rollback, and the disaster drill that must pass before real money moves. [billing.md](./billing.md) has the settings and the alert vocabulary.

Before activation, install the [negative catalog-margin alert](./billing-settlement-observability.md#4-negative-catalog-margin) in the deployment's rule manager, verify that core's two margin counters are scraped, and attach a synthetic firing test to the activation record. The local Docker monitoring profile loads the rule; installing it in production and routing its notifications are your steps.

> **Two prerequisites gate everything below.** Rehearse the DB restore/replay drill (§9) **before real funds**. Pass the ENFORCED canary (§7) **before any customer activation**.

## 1. What ships, and in what state

The money half is `ee/services/billing`: wallets, ledger, authorizations, deposits, disputes and refunds. The metering half is core and web: admission, settlement, the resolution outbox, the reconciler and the credit surfaces. Each service's `000001_baseline` migration has the whole schema, including the installer of section 2. Code comments that cite older migration numbers (`000064`, `000077`, `000080`, `000087`, …) name parts of that baseline, not files.

**Everything lands flags-off.** `TOKEVO_BILLING_MODE=DISABLED` is the default, and no deployment sets otherwise until §5.

### 1.1 Where `tokevo.billing.subject_id` comes from

- **The gateway mints the claim** (`delegation.MintRequest.BillingSubjectID`) from auth's identity response. It never falls back to the numeric `tokevo.principal.organization_id`: an absent subject means "unbound" (BS-3 / PB-8).
- **Auth reads it from its `organizations.public_id`.** For a session (`sessionBillingSubject`) it is the active org's, and only while the caller holds an ACTIVE membership in a live org. For an API key it is the key's immutable `billing_subject_id` (PB-2).
- **The billing subject is CORE's `public_id`** (BS-1). Auth holds a mirror, kept by `org.upsert` events and `SyncOrganizationMirror`. Core's admission uses its own table, not auth.

If the two copies diverged, a customer would top up the wallet auth names while their inference draws from the wallet core names. Normal operation cannot cause this; a hand edit of either table can. Only the personal-org handshake checks it (`subject_divergence`), so run this query before activation and after any manual change. It must return no rows:

```sql
-- core (llm_api) vs auth (tokevo_auth) on the same instance
SELECT c.id, c.public_id AS core_public_id, a.public_id AS auth_public_id
FROM llm_api.organizations c
FULL OUTER JOIN tokevo_auth.organizations a ON a.id = c.id
WHERE c.public_id IS DISTINCT FROM a.public_id;
```

An `org.upsert` that was never delivered shows here as a missing row; `auth_sync_outbox.last_error` has the reason.

## 2. The usage-maintenance role boundary

**Do this before the metering half serves production traffic.** `token_usage` and its rollups are a financial record. Triggers guard them, and the boundary gives the tables and guards to an owner role that the runtime cannot become. The schema ships the installer, but **the role does not exist until a DBA creates it**: a migration that runs as the application role cannot create a role it may not become.

The guards never drop a write silently. `token_usage_rollup_insert_is_derived()` and `token_usage_rollup_key_frozen()` `RAISE EXCEPTION` when a rollup write is undeclared (`tokevo.usage_rollup_write`) or reduces a total. An aggregate that is short was therefore refused loudly or never attempted; the reconciler reports it as `B2` (§2.5).

### 2.1 Check where you are

```sql
SELECT * FROM llm_api.usage_maintenance_boundary('<runtime role>');
SELECT llm_api.usage_maintenance_boundary_installed('<runtime role>');
```

`false` means the boundary is not installed, which is the expected state of a fresh deployment. Billing works without it, but do not treat the usage tables as a protected financial record until it is `true`.

**Gate on this predicate, never on a migration number.** The schema applies everywhere and leaves the boundary uninstalled, and the window of §2.3 uninstalls it on purpose.

### 2.2 Install it

Run as a role that is a member of the new owner and can `ALTER` the four usage tables: a superuser, or `rds_superuser` on RDS.

```sql
-- 1. The owner. NOLOGIN: it is only a privilege boundary. It needs CREATE on the
--    schema, because ALTER … OWNER TO requires that of the incoming owner.
CREATE ROLE tokevo_usage_maintenance NOLOGIN;
GRANT USAGE, CREATE ON SCHEMA llm_api TO tokevo_usage_maintenance;
-- The runtime needs USAGE on the schema it no longer owns.
GRANT USAGE ON SCHEMA llm_api TO <runtime role>;

-- 2. TAKE SCHEMA DDL AWAY FROM THE RUNTIME. Everything else depends on this step:
--    a schema's OWNER may DROP anything in it, and CREATE lets the runtime shadow
--    or overload a guard. It makes the migration role SEPARATE from the runtime
--    (§2.3), so the installer refuses until you have done it.
ALTER SCHEMA llm_api OWNER TO <ddl role>;
REVOKE CREATE ON SCHEMA llm_api FROM <runtime role>;

-- 3. The runtime must NOT be able to BECOME the owner, be a superuser, or create
--    roles. All three must be false; the installer refuses otherwise. Ask for
--    MEMBER, not USAGE: a NOINHERIT membership still permits SET ROLE.
SELECT rolname, rolsuper, rolcreaterole,
       pg_has_role(rolname, 'tokevo_usage_maintenance', 'MEMBER') AS can_set_role
  FROM pg_roles WHERE rolname = '<runtime role>';

--    No role the runtime can BECOME may be maintenance-capable either, predefined
--    roles such as pg_write_all_data included. Must return no rows; the installer
--    refuses while it does, and names them.
SELECT r.rolname, llm_api.usage_maintenance_capability(r.rolname)
  FROM pg_roles r
 WHERE r.rolname <> '<runtime role>'
   AND pg_has_role('<runtime role>', r.oid, 'MEMBER')
   AND llm_api.usage_maintenance_capability(r.rolname) IS NOT NULL;

-- 4. One call.
SELECT llm_api.install_usage_maintenance_boundary(
    'tokevo_usage_maintenance', '<runtime role>');

-- 5. It verifies itself and names a failing check, but check anyway; this is what
--    a deploy gate reads.
SELECT llm_api.usage_maintenance_boundary_installed('<runtime role>');  -- true
SELECT * FROM llm_api.usage_maintenance_boundary('<runtime role>');     -- all true
```

What the installer changes:

| Object | After the install |
|---|---|
| The four tables and every guard function | Belong to the owner. Aggregate-writing trigger functions become `SECURITY DEFINER` with `search_path = pg_catalog, pg_temp` and no PUBLIC execute |
| `token_usage` | The runtime loses `DELETE` and `TRUNCATE`, and keeps `SELECT`, `INSERT` and `UPDATE` |
| `token_usage_5min`, `token_usage_daily`, `token_usage_rollup_folds` | The runtime loses **all** DML, table-level and column-level, and keeps `SELECT` |
| The merge procedure and `record_usage_batch(jsonb)` | The runtime keeps `EXECUTE` |

`SELECT unnest(llm_api.usage_maintenance_definer_functions());` lists the owner-executed functions. `record_usage_batch(jsonb)` is owner-executed too but not in that list, because the runtime must keep its `EXECUTE` grant; `usage_maintenance_guard_functions()` and `hot_path_intact` cover it. The migration attaches `SET tokevo.usage_rollup_write = 'on'` to it best-effort: a migration role without `SET ON PARAMETER` completes with a `WARNING`, and the runtime writer's own `SET LOCAL` carries the declaration.

What each check in the report means:

| Check | Fails when |
|---|---|
| `merge_procedure_installed` | The merge procedure is missing: the boundary schema is not applied |
| `runtime_holds_no_maintenance` | The runtime can perform a maintenance verb: as a superuser, or through a grant that came back, **column-level grants included** (`GRANT UPDATE (user_id) …`) |
| `runtime_is_not_the_owner` · `runtime_cannot_assume_owner` | The runtime can reach the owner's context, by membership or by holding `CREATEROLE` |
| `no_assumable_role_holds_maintenance` | A *third* role the runtime can `SET ROLE` into is maintenance-capable: a superuser, a `CREATEROLE` holder, a schema owner, a role with DML on any of the four tables, or one that may set `session_replication_role` |
| `usage_tables_owned_by_boundary` · `usage_guards_present_and_owned` | §2.2 was not completed, ownership drifted, or a guard was dropped |
| `no_unexpected_guard_overloads` | Somebody created a function with a guard's name |
| `owner_executed_functions_are_pathsafe` | A function in `usage_maintenance_definer_functions()` is absent, or lost `SECURITY DEFINER` or its pinned `search_path`, or gained a PUBLIC execute grant |
| `usage_guard_triggers_intact` | A guard trigger was dropped, disabled, re-enabled as ORDINARY rather than `ALWAYS`, bound to another event, or given a `WHEN` clause |
| `no_unexpected_usage_triggers` | Another trigger is attached to a protected table. It would run in the owner's context, and needs only the `TRIGGER` privilege and `EXECUTE` |
| `guard_signatures_are_distinct` · `merge_declares_the_window` | The guard list repeats a signature; the merge procedure lost its window declaration |
| `hot_path_intact` | The request path is broken, for example by a lost `EXECUTE` on `record_usage_batch(jsonb)` |

### 2.3 The cost, and the migration window

**Once installed, core's `AUTO_MIGRATE` can no longer `ALTER` those four tables** as the runtime role. Pick one way out and write it down:

- **Preferred:** run migrations as a dedicated DDL role that *is* a member of `tokevo_usage_maintenance`, while the runtime role is not. The boundary is never off.
- **Otherwise**, bracket the window:

  ```sql
  -- GRANTS CREATE on the schema back to the runtime, because ALTER … OWNER TO needs it.
  SELECT llm_api.uninstall_usage_maintenance_boundary(
      'tokevo_usage_maintenance', '<runtime role>');   -- raises a WARNING, on purpose

  -- deploy; core migrates on boot

  -- Take CREATE away again; the installer refuses while it is held.
  REVOKE CREATE ON SCHEMA llm_api FROM <runtime role>;
  SELECT llm_api.install_usage_maintenance_boundary(
      'tokevo_usage_maintenance', '<runtime role>');
  SELECT llm_api.usage_maintenance_boundary_installed('<runtime role>');  -- true
  ```

A migration that touches the four tables should open with a preflight: read `token_usage`'s owner and, if the boundary is installed, raise with the sequence above instead of failing on `must be owner of function correct_token_usage_rollups`.

**Do not recreate `record_usage_batch` from an old definition.** `CREATE OR REPLACE FUNCTION` replaces the body and the function-level `SET` options together. Any replacement must:

- list `credential_source` and `pool_credential_id` in the `INSERT` column list and the `jsonb_to_recordset` row type, which otherwise drops them silently and writes `NULL`;
- carry `SET "TimeZone" = 'UTC'`, so the daily bucket does not follow the session's time zone.

Check after touching it:

```sql
-- must list credential_source and pool_credential_id, and end with a
-- `SET TimeZone TO 'UTC'` in proconfig
SELECT pg_get_functiondef('llm_api.record_usage_batch(jsonb)'::regprocedure);
SELECT proconfig FROM pg_proc
 WHERE oid = 'llm_api.record_usage_batch(jsonb)'::regprocedure;
```

### 2.4 Handoff

Owner: **DBA / infra**. A migration cannot ship it; see [microservices.md § the usage-maintenance window](../../tokevo-services/docs/architecture/microservices.md#the-usage-maintenance-window--a-release-dependency).

### 2.5 Repairing the usage rollups as the maintenance owner

A bucket can be **short of its own sealed source rows** when a settlement's row never folded: the customer sees the charge in the request list but not in the Spend total. The reconciler reports it as `B2`. The schema has two verbs: `settled_usage_rollup_shortfall(from, to)` (read-only) and `repair_settled_usage_rollups(from, to)` (adds the shortfall, idempotent, never shrinks a bucket).

Run them with `cmd/repair_settled_usage_rollups`, from `tokevo-services`, **as the usage-maintenance owner**: once the boundary is installed the runtime cannot. Connect as that role, or as the DDL role that is a member of it with `-set-role`. The dry run is the default; do it first:

```bash
# list the shortfall in the window; writes nothing
go run ./services/core/cmd/repair_settled_usage_rollups \
    -dsn "$DDL_DSN" -schema llm_api \
    -from <start, RFC 3339> -to <end, RFC 3339> \
    -set-role tokevo_usage_maintenance

# repair, then re-read the window; the second list must be empty
go run ./services/core/cmd/repair_settled_usage_rollups \
    -dsn "$DDL_DSN" -schema llm_api \
    -from <start, RFC 3339> -to <end, RFC 3339> \
    -set-role tokevo_usage_maintenance -apply
```

Before the boundary is installed, the single deployment role can run it without `-set-role`. If a run still reports a shortfall after `-apply`, investigate it; do not repeat it.

## 3. The flags-off deploy

Deploy all four services. Nothing consults billing yet.

```
# core
TOKEVO_BILLING_MODE=DISABLED
TOKEVO_BILLING_URL=http://tokevo-billing:8093
TOKEVO_BILLING_SERVICE_TOKEN=<minted>
TOKEVO_BILLING_RECONCILE_ENABLED=false

# billing
TOKEVO_BILLING_DB_DSN=...
TOKEVO_BILLING_INTERNAL_TOKENS=<the same secret core holds>
TOKEVO_BILLING_OPS_TOKENS=<separate>
TOKEVO_BILLING_STRIPE_SECRET_KEY=          # EMPTY. No deposit surface yet.
TOKEVO_BILLING_DEPLOYMENT_BAND=test

# gateway
TOKEVO_BILLING_URL=http://tokevo-billing:8093
```

With `MODE=DISABLED` the admission gate writes no attempt row and contacts no peer, so the request path does not change.

Verify:

- [ ] All four services report `/readyz` healthy. Billing's fails on an unreachable DSN **and** on a schema whose migration ledger is missing or empty.
- [ ] `GET /v1/billing/ping` through the gateway returns 200 with a valid token and 401 without. A failure here is a JWKS or audience problem, not a wallet one.
- [ ] `GET /v1/billing/credits` provisions a wallet and returns zeros.
- [ ] The three core loops are running and inert. Their log lines appear and the gauges read zero (`tokevo_billing_reconcile_inconsistent` reads `-1`, which is correct: no pass has run).
- [ ] No inference request changed shape. Run both checks against the live gateway, on staging first. CI does not cover buffering, header rewriting and TLS termination in the deployed proxy chain:
      ```
      GATEWAY_URL=https://<gateway> bash tokevo-services/scripts/ci/frozen-api-pin.sh
      GATEWAY_URL=https://<gateway> bash tokevo-services/scripts/ci/sse-flush-test.sh
      ```
- [ ] Dashboards and alert rules are live **now**, while everything reads zero.

## 4. Funding UI live

Only now give billing a payment credential **and** name the default provider. Without `TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER` billing drops every provider credential at load and no deposit route exists.

```
TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER=stripe   # the payments switch
TOKEVO_BILLING_STRIPE_SECRET_KEY=sk_test_...     # test band first
TOKEVO_BILLING_DEPLOYMENT_BAND=test
TOKEVO_BILLING_STRIPE_WEBHOOK_SECRET=whsec_...
TOKEVO_BILLING_DEPOSIT_BINDING_SECRETS=<≥32 chars>
TOKEVO_BILLING_CHECKOUT_RETURN_BASE_URL=https://<gateway>
TOKEVO_BILLING_CHECKOUT_APP_RETURN_URL=https://<web>/settings/billing
```

The band is verified against the key prefix at boot, and a mismatch is fatal in both directions. A production environment with a default provider refuses any band but `live`, so make the test-band purchases on staging. For Airwallex, follow the [Airwallex setup runbook](airwallex-setup-runbook.md).

The baseline seeds one fee schedule, `launch-usd-v1` for USD. Review it, and seed one for any other currency before the first purchase: without a covering schedule every purchase is refused with 503.

An org may deposit while `DISABLED` or `SHADOW`. Use that, so nobody enters enforcement with an empty wallet.

Verify:

- [ ] `GET /v1/billing/credits` carries `currency` and a `purchase` object. If `purchase` is absent, the fee schedule is missing.
- [ ] A test-mode purchase completes end to end: create → hosted checkout → return leg → webhook → credited exactly once. Then **replay the webhook** and confirm it is still credited exactly once.
- [ ] `GET /v1/billing/deposits` lists it.
- [ ] An abandoned session credits nothing, and the scanner reaches a terminal state on it without crediting.
- [ ] An **authenticated** `/v1/billing/*` response carries `X-Tokevo-Organization-Id`, and it names the org the caller believes it is acting as. It is absent by design on the public checkout callbacks and provider webhooks, on an error raised before the delegation token is minted, and on a platform-scoped route.

**No real card funds until dispute ingestion is proven**: a test-band chargeback must freeze the wallet and move the debt account.

## 5. Per-org SHADOW, from a declared cutoff

Take the organization snapshot of §11 first.

```
TOKEVO_BILLING_MODE=SHADOW          # the CEILING. An org billing calls
                                     # ENFORCED is observed, never charged.
TOKEVO_BILLING_RECONCILE_ENABLED=true
```

Then move the chosen orgs to `SHADOW` in billing, each **from a declared cutoff**. Usage before enrolment is never charged, and attempts admitted before the boundary stay SHADOW. `MODE=SHADOW` caps whatever billing says per org.

Verify:

- [ ] Attempt rows appear for enrolled orgs, with `admission_kind=SHADOW`.
- [ ] `billing_shadow_observations` fills with the charges each org *would* have paid. That table is the output of the soak.
- [ ] **No** `billing_charge_outbox` rows are produced for SHADOW attempts. A CAPTURE envelope from one is a bug.
- [ ] Admission latency: measure p99 against the pre-billing baseline.

## 6. ≥1 week of green reconciliation at the watermark

This is a **gate**, not an observation window.

- [ ] `tokevo_billing_reconcile_inconsistent` has been `0`, not `-1`, for **seven consecutive days**.
- [ ] The watermark **advanced** across that window. Record its value at the start and the end. A green gauge with a frozen cursor is "stuck on the same row": a failed gate.
- [ ] `tokevo_billing_charge_outbox_dead_lettered` is `0`, and `tokevo_billing_charge_outbox_oldest_seconds` never sustained a value beyond the dispatch backoff.
- [ ] `tokevo_billing_attempts_uncertain` returned to `0` after any spike, and each spike has an explanation.
- [ ] `tokevo_billing_breaker_work_pending` is `0`. Every row is a route that may be mispriced and is still serving.
- [ ] The shadow observations match the pre-billing cost figures for the same orgs and period. A systematic gap is a pricing bug.

**Record the numbers.**

## 7. The internal ENFORCED canary

**Production topology, an org you own, before any customer.**

```
TOKEVO_BILLING_MODE=AUTHORITY      # billing's per-org answer is used verbatim
```

Move **one internal org** to `ENFORCED` with the two-phase transition in §8. Every other org stays `DISABLED` or `SHADOW`. Then run the four cases deliberately.

### 7.1 Insufficient balance

Spend the canary wallet to near zero and issue a request that cannot be authorized.

- [ ] `402 insufficient_credit`, with `balance_url` and `top_up_url`.
- [ ] Free models are still served while `ledger_balance ≥ 0`, with no debt and not frozen.
- [ ] Deposit → the same request succeeds, with no restart and no cache flush.
- [ ] Force debt (a test-mode chargeback): free models now refuse **402** too, and a deposit repays the debt **before** it becomes spendable credit.

### 7.2 Outbox delay

Make billing unreachable from core's dispatcher with a network policy, not a shutdown: the admission path must keep working.

- [ ] Requests keep being authorized and settled.
- [ ] `tokevo_billing_charge_outbox_pending` and `tokevo_billing_charge_outbox_oldest_seconds` rise and page.
- [ ] Restore connectivity: the backlog drains, and each resolution is applied **exactly once** despite redelivery.
- [ ] Drive one row to the DLQ, then repair it through the audited route: `GET /v1/admin/billing/settlements/{execution_id}`, then `POST .../repair {"action":"redrive","reason":"canary drill"}`. Confirm that the audit row names the operator and that a **delivered** resolution refuses repair.

### 7.3 Billing restarts

- [ ] Restart billing mid-request. The request completes or fails **closed** with `503 billing_unavailable, retryable`. It is never served unbilled.
- [ ] Restart billing between authorize and settle. The hold survives, the settlement finds it, and there is no double capture.
- [ ] Kill core mid-settlement. The finalizer resolves the attempt once: from stored settlement evidence, else from the usage the provider had reported when core died, once the request can no longer be running. If the provider had reported nothing, the attempt waits out the evidence window and is released, and the platform absorbs the cost.
- [ ] Restart both at once. Reconciliation is green afterwards.

### 7.4 Concurrency

- [ ] Many concurrent requests on one wallet: `Σ signed ledger_effects = Σ grant_remaining − outstanding_debt` holds throughout, and `reserved ≤ Σ grant_remaining`.
- [ ] A deposit concurrent with heavy spend: no lost update, no negative available.
- [ ] Two settlements racing the same `charge_event_id`: exactly one capture.
- [ ] `TOKEVO_BILLING_MAX_IN_FLIGHT_PER_SUBJECT` and `TOKEVO_BILLING_MAX_EXPOSURE_PER_SUBJECT` refuse at the bound rather than at the balance.

### 7.5 Exit criteria

- [ ] All four case groups pass.
- [ ] Reconciliation is green over the canary period, with the watermark advancing.
- [ ] Every alert that should have fired **did**, and reached a human.
- [ ] The restore/replay drill (§9) has been rehearsed.

## 8. Two-phase cutover: `ENFORCING(effective_at)` → `ENFORCED`

Core caches activation state, so a replica must never treat a stale `SHADOW` as authoritative after the boundary.

```
DISABLED → SHADOW → ENFORCING(effective_at, epoch) → ENFORCED
                                                   → PAUSED_CLOSED
                                                        → ENFORCED | SHADOW | DISABLED
```

The verb is `POST /internal/v1/ops/wallets/{billingSubjectId}/activation` with `{"state","effective_at","reason"}`, or the wallet page of the platform console. `ENFORCED` is refused unless the wallet is `ENFORCING` with a past `effective_at`; `force: true` overrides that rule and is audited.

**Phase 1: announce.** Set `ENFORCING` with an `effective_at` beyond the maximum cache lifetime plus the clock-skew allowance. Every cache entry carries a `valid_until`; past it, a replica verifies synchronously or fails closed.

```
effective_at ≥ now + TOKEVO_BILLING_ACTIVATION_LEASE_TTL
                   + TOKEVO_BILLING_CLOCK_SKEW
                   + a margin you can defend
```

**Phase 2: enter.** Enter `ENFORCED` only after replicas have **acked the epoch**, or after all prior state leases have expired. If you can prove neither, stay fail-closed and do not proceed.

Every attempt captures `billing_mode` and `activation_epoch` **immutably at admission**. Attempts admitted **before** the boundary stay SHADOW; attempts after it require an authorization. Usage before enrolment is never charged.

Per org:

- [ ] `ENFORCING` set with a defensible `effective_at`.
- [ ] Epoch ack observed, or every prior lease expired.
- [ ] `ENFORCED`.
- [ ] Watch for one full billing cycle before the next org.

## 9. The DB restore / replay drill

**Rehearse this before real funds.** The scenario: the billing database is lost or corrupted and must be restored to a point in time. Everything after that point is rebuilt from Stripe's ledger and core's resolution outbox.

### 9.1 Stop new paid admission first

A restored wallet shows credit that was already spent, and authorizing against it spends the money twice.

- [ ] Move every affected organization to `PAUSED_CLOSED` (§10) through the activation verb, with a reason naming the incident. It is a per-organization state; the global `TOKEVO_BILLING_MODE` does not accept it.

No operator verb places a freeze. Freezes come from disputes, and `freeze-override` only releases them.

### 9.2 PITR into an ISOLATED instance

- [ ] Restore to a point **before** the corruption, into a **separate** instance. Never over the live one: you need the corrupt original to compare against.
- [ ] Record the restore point precisely. It is the replay's lower bound.
- [ ] Verify the ledger identity per wallet before replaying anything: `Σ signed ledger_effects = Σ grant_remaining − outstanding_debt`. Do not replay onto a restore that does not balance.

### 9.3 Replay the Stripe economic effects

Every provider economic effect maps to **one source key**, and the ledger refuses a duplicate on it.

- [ ] Enumerate Stripe events from the restore point forward. Stripe's own event list is authoritative.
- [ ] Re-ingest through the **normal webhook path** (signature verification, band guard, inbox, drain), not a bespoke script.
- [ ] Confirm each deposit is credited **exactly once**, checking `credited_principal` and the effect count, not the display status.
- [ ] Confirm disputes and refunds replay with their provenance intact: a won dispute must reverse the original revocation **and** any debt-repayment allocations.

### 9.4 Replay the resolution outbox

Core's `billing_charge_outbox` is in a different database and is undamaged. Envelopes are stored whole and immutable, so every replay sends the **identical bytes**.

- [ ] Requeue every envelope whose `dispatched_at` is after the restore point.
- [ ] Billing answers a redelivery with its **stored result** rather than a second capture. Confirm on a sample by hand before trusting the count.
- [ ] Reconcile end to end: every settled attempt ↔ exactly one resolution ↔ one capture-or-release effect.

### 9.5 Cut over and resume

- [ ] Compare the replayed instance against the corrupt original **and** against Stripe's balance report. All three must agree or be explained.
- [ ] Reconciliation is green on the replayed instance, with the watermark advancing.
- [ ] Set `PAUSED_CLOSED` on the affected wallets in the replayed instance too: the restore brought back their old activation state.
- [ ] Point billing at it.
- [ ] Return affected orgs from `PAUSED_CLOSED` to `ENFORCED`, one org at a time, checking balances.

### 9.6 What the drill must produce

A written record of the restore point, the replay window, the number of Stripe events and outbox envelopes replayed, the number of duplicates correctly refused, the wall-clock duration of each phase, and every discrepancy with its resolution. **The duration matters most**: it is how long customers cannot use paid models.

## 10. Rollback = `PAUSED_CLOSED`

Rollback **drains; it never reclassifies.** An attempt admitted as `CREDIT_AUTHORIZED` settles that way.

| State | Paid model | Free model | Billing UI |
|---|---|---|---|
| `PAUSED_CLOSED` | **503**: no new paid admission | allowed, per last-known non-frozen status | allowed; balances visible; **refunds allowed** |

- Authorized-but-unsettled attempts **drain to completion**.
- The charge dispatcher **keeps running** whenever a peer is configured, so keep `TOKEVO_BILLING_URL` set. Without delivery, every outstanding authorization would be stranded.
- Recovery: `PAUSED_CLOSED → ENFORCED` (resume), `→ SHADOW` (observe again), or `→ DISABLED` (give up). Re-entering `ENFORCED` starts the two-phase transition of §8 from the beginning.

Do **not** roll back by setting `TOKEVO_BILLING_MODE=DISABLED` globally as a first move. It loses the per-org distinction.

## 11. Organization changes made while billing was off

**A genuine pre-activation step.** Core sends org lifecycle facts (created, renamed, archived, unarchived) to billing on its own outbox. While `TOKEVO_BILLING_JOBS_ENABLED` is `false`, its default under `TOKEVO_BILLING_MODE=DISABLED`, those facts are **not produced**, and turning the flag on does not reconstruct them. The gap is silent: a wallet is created on the first balance read, so you would get wallets with no lifecycle record, and an archived org that still bills.

### 11.1 The pre-activation snapshot

There is no verb for this. Run it **after** the flags-off deploy (§3) and **before** any org moves to SHADOW (§5).

**Step 1: what core has.**

```sql
-- Against the CORE database.
SELECT public_id, id, name, archived_at, created_at, updated_at
  FROM llm_api.organizations
 ORDER BY public_id;
```

**Step 2: what billing has.**

```sql
-- Against the BILLING database.
SELECT org_public_id, activation_state, created_at
  FROM tokevo_billing.wallets
 ORDER BY org_public_id;
```

**Step 3: resolve the difference.**

- **In core, not in billing**: billing never heard of the org. Provision a wallet for it before enrolment.
- **In billing, not in core (or `archived_at` set in core)**: the org was archived or removed during the OFF period. **Do not delete the wallet.** Keep it `DISABLED` or `PAUSED_CLOSED` with a reason naming this reconciliation, and resolve each one by hand. A balance that belongs to an archived org is a finance question.

**Step 4: record** the orgs in each direction and what was done with each.

**Step 5: fail closed.** If the snapshot has not been taken, do not proceed to §5.

### 11.2 After activation

Above `DISABLED` the lifecycle outbox produces normally. Any later OFF period reopens the gap, so after a rollback to `DISABLED` (§10) repeat this step before you re-activate.

## 12. Staged enrollment

After the canary:

1. **Pilot**: a handful of consenting orgs. Two-phase per org (§8). One full billing cycle before widening.
2. **Cohorts**: by size, ascending. A pricing bug on a small org is a refund; on the largest it is an incident.
3. **General**: remaining orgs, in batches, with the §6 gate re-checked between batches.

Between every batch:

- [ ] Reconciliation green, watermark advancing.
- [ ] `tokevo_billing_breaker_work_pending` at `0`.
- [ ] No unexplained 402/503 rate change.
- [ ] Support has seen no "I was charged wrong" ticket that turned out to be true.

**Per-request limits change request semantics** (`max_tokens`, image `n`, choices). Release-note it, and keep it opt-in per org until that org is `ENFORCED`.

## 13. Deployment handoff

The repository ships Docker Compose wiring only (no Kubernetes chart). Other deployment tooling needs this list.

### 13.1 A fourth service

| | |
|---|---|
| Name | `tokevo-billing`, beside gateway, auth and core |
| Image | built from `ee/infra/docker/services-billing.Dockerfile`, build context = repo root |
| HTTP port | `8093` (`HTTP_PORT`), **cluster-private**. The gateway is the only ingress. |
| Metrics port | `9094` (`METRICS_PORT`), scraped |
| Liveness | `GET /healthz`, unconditional |
| Readiness | `GET /readyz` fails on an unreachable DSN and on a schema whose migration ledger is missing or empty. **Gate traffic on this.** |
| Migrations | Applied on boot under a cluster-wide advisory lock. `cmd/billing-migrate` runs the same migrations out of band. |
| Database | its own schema, `tokevo_billing`, in the shared Postgres. Prefer credentials separate from core's. |

### 13.2 Environment

Every variable in [billing.md §2](./billing.md#2-every-knob). These must be **secrets**:

```
TOKEVO_BILLING_DB_DSN
TOKEVO_BILLING_INTERNAL_TOKENS          # shared with core's TOKEVO_BILLING_SERVICE_TOKEN
TOKEVO_BILLING_OPS_TOKENS
TOKEVO_BILLING_STRIPE_SECRET_KEY
TOKEVO_BILLING_STRIPE_WEBHOOK_SECRET
TOKEVO_BILLING_DEPOSIT_BINDING_SECRETS
TOKEVO_BILLING_AIRWALLEX_CLIENT_ID      # with Airwallex
TOKEVO_BILLING_AIRWALLEX_API_KEY
TOKEVO_BILLING_AIRWALLEX_WEBHOOK_SECRET
```

On **core**: `TOKEVO_BILLING_SERVICE_TOKEN` and `TOKEVO_BILLING_OPS_TOKEN` (one of billing's `TOKEVO_BILLING_OPS_TOKENS`, for the platform console). On **gateway**: `TOKEVO_BILLING_URL`, whose presence mounts `/v1/billing/*`.

`TOKEVO_DELEGATION_PERMISSIVE_REVOCATION` must be **absent** in production. It is a dev/CI opt-in that disables a fail-closed check.

### 13.3 Jobs

| Job | Where | Note |
|---|---|---|
| `billing-migrate` | billing | Optional: runs the same migrations ahead of a rollout |
| the inbox drain, the short scan, the full sweep (deposits, inbox, disputes, dispute discovery, refunds), auto top-up | **in-process** in billing | Not CronJobs |
| the charge dispatcher, the settlement finalizer, the reconciler | **in-process** in core | Start in every deployment, including billing-disabled ones |

Both services are safe to run with multiple replicas: every loop claims work with an expiring, fenced claim.

### 13.4 Ingress

- `/v1/billing/*` → **gateway only**. Billing is never directly reachable.
- `POST /v1/billing/webhooks/stripe` and `POST /v1/billing/webhooks/airwallex` must be reachable from the provider, through the gateway, **without** authentication: the provider's signature over the raw body and a band guard authenticate them. The ingress must not strip or normalize the request body, or every signature fails.
- `GET /v1/billing/checkout/*` must be reachable by a browser top-level navigation, unauthenticated. The credential is a capability in the query string.

### 13.5 Alert rules

The minimum set. The expressions behind it, liveness alerts and the remedies are in [signals and alerts](billing-settlement-observability.md). Alert on **age** as well as **depth**; a count alone will not fire on one stuck row.

| Alert | Expression | Severity |
|---|---|---|
| Outbox stuck | `tokevo_billing_charge_outbox_oldest_seconds > 900` | page |
| Outbox backlog | `tokevo_billing_charge_outbox_pending > 100` for 10m | warn |
| Money owed | `tokevo_billing_charge_outbox_dead_lettered > 0` | page |
| Reconciliation drift | `tokevo_billing_reconcile_inconsistent > 0` | page |
| Reconciler never ran | `tokevo_billing_reconcile_inconsistent == -1` for 1h *after* enabling it | warn |
| Stranded / uncertain | `tokevo_billing_attempts_uncertain > 0` for 1h | page |
| Breaker owed | `tokevo_billing_breaker_work_pending > 0` for 15m | page |
| Outbox unmeasured | `tokevo_billing_charge_outbox_pending < 0` for 5m | warn |
| Settlement loop panics | `rate(tokevo_billing_settlement_job_panics_total[10m]) > 0.05` for 10m | page |
| Negative margin | the shipped [`billing-margin.yml`](../infra/docker/observability/rules/billing-margin.yml) rule | warn |
| Billing job stale | see [job liveness](billing-settlement-observability.md#51-the-alerts) | page |
| Deposits parked | `tokevo_billing_deposits_parked > 0` for 15m | warn |
| Inbox stuck | `tokevo_billing_inbox_stuck_events > 0` | page |
| Deposit ageing | `tokevo_billing_deposits_oldest_nonterminal_age_seconds > 21600` | warn |
| Refund ageing | `tokevo_billing_refund_oldest_in_flight_seconds > 3600` | warn |
| Dispute open | `tokevo_billing_disputes_open > 0` | warn (deadline-driven) |
| Wallets frozen | `tokevo_billing_wallets_frozen_by_dispute > 0` | warn |
| Realized platform loss | `increase(tokevo_billing_reversal_platform_loss_total[1h]) > 0` | warn |
| Verification refused | `increase(tokevo_billing_payment_verification_refused_total[1h]) > 0` | page |

**Never build an alert that sums `..._platform_loss_total` with `..._platform_loss_exposure_total`**: one is realized loss, the other an exposure bound.

### 13.6 Dashboard

One board, four rows: **money in** (deposits, credited, disputes, refunds), **money out** (captures, releases, platform loss realized vs exposure, breaker), **plumbing** (outbox depth and age, inbox, reconciliation, watermark), and **admission** (402/403/422/503 rates by code, admission p99).

## 14. Launch checklist

None of these can be shipped from this repository.

- [ ] **DBA:** create `tokevo_usage_maintenance` and run the installer (§2)
- [ ] **DBA:** decide the migration-role arrangement (§2.3) and write it down
- [ ] **Owner:** accept the [billing subject contract](billing-subject-contract.md), its open
      obligations, and the ADRs
- [ ] **Finance:** ratify the fee schedule, the rounding, and the fee/tax refund
      treatment
- [ ] **Finance:** ratify the refund-after-debt rule: a deposit that repaid any debt is not eligible for the 24h unused refund
- [ ] **Deployment:** the billing service, its env, its jobs, its alert rules
      (§13)
- [ ] **Ops:** the restore/replay drill, rehearsed, with its written record (§9)
- [ ] **Ops:** the ENFORCED canary, all four case groups (§7)
- [ ] **Ops:** the OFF-period lifecycle snapshot (§11)
- [ ] **Ops:** ≥1 week of green reconciliation with an advancing watermark (§6)
