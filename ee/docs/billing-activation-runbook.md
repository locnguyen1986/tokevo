# Billing activation runbook

The procedure for turning billing on: the flags-off deploy, the
per-org rollout, the canary, the rollback, and the disaster drill that has to
pass before real money moves.

Read [billing.md](./billing.md) for the knobs
and the alert vocabulary; this page assumes them.

Before activation, install the
[negative catalog-margin alert](./billing-settlement-observability.md#4-negative-catalog-margin)
in the deployment's rule manager, verify core's two margin counters are scraped,
and attach a synthetic firing test to the activation record. The local Docker
monitoring profile loads the rule; production rule installation and notification
routing are separate deployment steps. This alert does not resolve the
usage-maintenance boundary or payment-provider activation gates below.

> **Two prerequisites gate everything below.** The DB restore/replay drill
> (§9) must have been rehearsed **before real funds**, and the ENFORCED canary
> (§7) must have passed **before any customer activation**. Neither is a
> formality: the first is the only rehearsal of the worst day, and the second is
> the only test of the production topology.

## 1. What ships, and in what state

Billing is two halves that meet at the contract package and at the wire.

**The money half (`ee/services/billing`):** the wallets / grants / ledger / authorizations schema and domain, the internal money API and `GET /v1/billing/credits`, Stripe deposits with the inbox, purchase operations and the ops surface, disputes with the freeze and the explicit debt account, and full-only unused refunds.

**The metering half (core + web):** the billing-subject and billability contract, key classes, mandatory org binding, org lifecycle facts, the core foundation (precision, `execution_id`, attempts, route conformance), live admission (CreditGate, the truth table, ceilings, the breaker), the internal status contract, settlement with the resolution outbox and reconciler, `usage.cost` / `/v1/generation` / the credits surfaces, and the web UI.

A fresh install gets the whole schema from each service's `000001_baseline` migration, including the usage-maintenance boundary installer of section 2. Code comments cite older migration numbers (`000064`, `000077`, `000080`, `000087`, …): they name parts of that baseline and are not files in the current tree.

**Everything lands flags-off.** `TOKEVO_BILLING_MODE=DISABLED` is the default
and no deployment sets otherwise until §5.

### 1.1 Where `tokevo.billing.subject_id` comes from

- **The gateway mints the claim** (`delegation.MintRequest.BillingSubjectID`, `gateway/internal/delegation/minter.go`) from auth's identity response, with **no fallback** to the numeric `tokevo.principal.organization_id`: an absent subject means "unbound", never "guess the org" (BS-3 / PB-8).
- **Auth sources the value from its `organizations.public_id`.** For a session it is `sessionBillingSubject` (`auth/internal/repository/postgres/store.go`): the active org's `public_id`, and only while the caller holds an ACTIVE membership in a non-archived, non-deleted org. For an API key it is the key's immutable `billing_subject_id` (PB-2).
- **The billing subject is CORE's `public_id`** (BS-1). Auth holds a mirror: every org write in core enqueues an `org.upsert` event that carries `public_id`, and auth's `SyncOrganizationMirror` upserts it. Core's admission does not consult auth: it resolves numeric org id to `public_id` from its own table.

**What would break if the two copies diverged.** The customer surface (balance, deposits, history, receipts) would read and fund the wallet auth names, while admission and settlement, which go core → billing directly, would debit the wallet core names. A customer would top up a wallet their inference never draws from. Normal operation cannot cause this, because the value is written once and mirrored verbatim; a hand-edit of either table can. The personal-org handshake checks it once (auth's PP-3 read-back refuses `subject_divergence`). Nothing checks ordinary organizations continuously, so run this query before activation and after any manual change. It must return no rows:

```sql
-- core (llm_api) vs auth (tokevo_auth) on the same instance
SELECT c.id, c.public_id AS core_public_id, a.public_id AS auth_public_id
FROM llm_api.organizations c
FULL OUTER JOIN tokevo_auth.organizations a ON a.id = c.id
WHERE c.public_id IS DISTINCT FROM a.public_id;
```

An `org.upsert` that was never delivered shows here as a missing row; `auth_sync_outbox.last_error` has the reason.

## 2. The usage-maintenance role boundary

**Do this before the metering half serves production traffic.** `token_usage` and
its two rollups are a financial record guarded by triggers that open on a
transaction-local declaration (`tokevo.usage_rollup_write`) — and the declaration
alone is a bearer flag. Any session with the runtime role could set it, and
the guards, their conservation log and the tables were all owned by that same role.

**The declaration guard is a hard error, not a silent skip.** Both halves —
`token_usage_rollup_insert_is_derived()` on `INSERT` and
`token_usage_rollup_key_frozen()` on `UPDATE` — `RAISE EXCEPTION` when a rollup
write is undeclared or reduces a total, which aborts the caller's transaction. So
an aggregate that is missing rows is **never** explained by that guard quietly
dropping them: either the write was refused loudly, or the write was never
attempted. A settlement's own row is folded by the `token_usage_settled_rollup_fold`
trigger; the reconciler reports a row that never folded as `B2` (§2.5).

The schema ships the half a
migration can ship: a `SECURITY DEFINER` merge procedure, a declaration that is only
honoured inside its owner's execution context, the installer/uninstaller and the
report — and, in the same file, the conversion of `record_usage_batch(jsonb)` to
`SECURITY DEFINER` with a function-scoped `SET tokevo.usage_rollup_write = 'on'` (attached best-effort: a migration role without `SET ON PARAMETER` completes with a `WARNING` and no attachment, and the runtime writer's own `SET LOCAL` carries the declaration).
That conversion is the precondition for the revoke: once the hot-path writer runs as
the owner, the boundary can take **all** rollup DML away from the runtime role and the
request path still records usage. **The role does not exist until a DBA creates
it**, and a migration running as the application role cannot create a role it is not
allowed to become.

### 2.1 Check where you are

```sql
SELECT * FROM llm_api.usage_maintenance_boundary('<runtime role>');
SELECT llm_api.usage_maintenance_boundary_installed('<runtime role>');
```

`false` means the boundary is not installed. That is the expected state of a
fresh deployment. Billing works without it, but do not treat the usage tables as a
protected financial record until it is `true`.

**Gate on the predicate, never on a migration number.** `SELECT
llm_api.usage_maintenance_boundary_installed('<runtime role>')` asks the live
catalog whether the boundary is actually there; a ledger check ("the boundary
migration has applied") answers a different question and answers it wrongly in
both directions — the schema applies on every database and leaves the boundary
*uninstalled* (the DBA step is what installs it), and §2.3's migration window
deliberately uninstalls it while the ledger still shows it applied.

### 2.2 Install it

Run as a role that is a member of the new owner and can `ALTER` the four usage
tables — a superuser, or `rds_superuser` on RDS.

```sql
-- 1. The owner. NOLOGIN: nothing ever connects as it; it exists to be a
--    privilege boundary, and a role that can log in is one more credential.
--    It needs CREATE on the schema, because ALTER … OWNER TO requires the
--    incoming owner to be able to create there.
CREATE ROLE tokevo_usage_maintenance NOLOGIN;
GRANT USAGE, CREATE ON SCHEMA llm_api TO tokevo_usage_maintenance;
-- The runtime needs USAGE on the schema it no longer owns, or every table grant
-- below is unreachable. The installer grants it too; stating it here means the
-- ordering is visible rather than implied.
GRANT USAGE ON SCHEMA llm_api TO <runtime role>;

-- 2. TAKE SCHEMA DDL AWAY FROM THE RUNTIME. This is the step that is easy to
--    skip and that the rest depends on. A schema's OWNER may DROP anything in
--    it whoever owns the object, so leaving the schema with the runtime makes
--    the table transfers below decoration. And CREATE on the schema lets the
--    runtime shadow an unqualified reference inside a SECURITY DEFINER guard,
--    or pre-create an OVERLOAD of one that the installer would then hand to the
--    maintenance owner and mark SECURITY DEFINER.
--
--    This is what makes the migration role a SEPARATE role from the runtime —
--    see §2.3. The installer refuses rather than doing it for you, because
--    taking DDL away from a service that migrates itself on boot is a
--    deployment decision with a blast radius far outside this boundary.
ALTER SCHEMA llm_api OWNER TO <ddl role>;
REVOKE CREATE ON SCHEMA llm_api FROM <runtime role>;

-- 3. The runtime must NOT be able to BECOME the owner, be a superuser, or be
--    able to create roles. Verify rather than assume — the installer refuses on
--    each of these, and each would make every check below vacuous:
SELECT rolname, rolsuper, rolcreaterole,
       pg_has_role(rolname, 'tokevo_usage_maintenance', 'MEMBER') AS can_set_role
  FROM pg_roles WHERE rolname = '<runtime role>';
--    All three must be false. `MEMBER`, not `USAGE`: a NOINHERIT membership —
--    or PostgreSQL 16's `GRANT … WITH INHERIT FALSE, SET TRUE` — reads as
--    no-USAGE while still permitting SET ROLE.

--    And no role the runtime can BECOME may be maintenance-capable either. Ask
--    the boundary rather than eyeballing it — this catches the predefined roles
--    a DBA grants without thinking about this feature at all, `pg_write_all_data`
--    most of all: it writes every table in the cluster, so a runtime holding it
--    walks around the whole boundary.
SELECT r.rolname, llm_api.usage_maintenance_capability(r.rolname)
  FROM pg_roles r
 WHERE r.rolname <> '<runtime role>'
   AND pg_has_role('<runtime role>', r.oid, 'MEMBER')
   AND llm_api.usage_maintenance_capability(r.rolname) IS NOT NULL;
--    Must return no rows. The installer refuses while it does, and names them.

-- 4. One call.
SELECT llm_api.install_usage_maintenance_boundary(
    'tokevo_usage_maintenance', '<runtime role>');

-- 5. It verifies itself and names the failing check if it cannot, but check
--    anyway; this is what a deploy gate reads.
SELECT llm_api.usage_maintenance_boundary_installed('<runtime role>');  -- true
SELECT * FROM llm_api.usage_maintenance_boundary('<runtime role>');     -- all true
```

The installer moves the four tables and every guard function to the owner, makes
the aggregate-writing trigger functions `SECURITY DEFINER` under it with
`search_path = pg_catalog, pg_temp` and no PUBLIC execute, and revokes: `DELETE`
and `TRUNCATE` on `token_usage`, and **all** DML — table-level *and*
column-level — on `token_usage_5min`, `token_usage_daily` and
`token_usage_rollup_folds`. The runtime keeps `SELECT`/`INSERT`/`UPDATE` on
`token_usage` (the hot path inserts, and the settlement seals in the same
statement that writes the charge), `SELECT` on the aggregates and the fold log,
`EXECUTE` on the merge procedure, and `EXECUTE` on `record_usage_batch(jsonb)`.

**How many functions the installer converts, and don't count from memory.** The
inventory is in the database:

```sql
SELECT unnest(llm_api.usage_maintenance_definer_functions());
```

It lists the owner-executed functions: the partition, team-attribution and identity-guard functions, `merge_legacy_user_usage(text,text)` and the rollup writers. `update_token_usage_5min()` and `update_token_usage_daily()` have no trigger attached; they stay in the inventory so a re-attached trigger cannot arrive as a `SECURITY INVOKER` one.

`record_usage_batch(jsonb)` is owner-executed too, but is deliberately **not** in
that inventory: the runtime calls it directly, so it must keep an `EXECUTE` grant that the
inventory's `REVOKE … FROM PUBLIC` pass exists to remove. It is covered by
`usage_maintenance_guard_functions()` (ownership, the pinned `search_path`, and the
no-unexpected-overload gate), and `hot_path_intact` checks the runtime's `EXECUTE` on it.

**What the report checks, and why each one is there.** Read it once, so that when
it goes false you know what it is telling you.

| Check | Fails when |
|---|---|
| `merge_procedure_installed` | the merge procedure is missing (the boundary schema is not applied) |
| `runtime_holds_no_maintenance` | the runtime can still perform a maintenance verb — including as a superuser, which bypasses every privilege check and would make the rest of the report vacuous |
| `runtime_cannot_assume_owner` | the runtime can reach the owner's context — by membership, or by holding `CREATEROLE` and granting itself the owner |
| `runtime_is_not_the_owner` · `runtime_cannot_assume_owner` | the runtime can execute in the owner's context |
| `no_assumable_role_holds_maintenance` | some *third* role the runtime can `SET ROLE` into is itself maintenance-capable — a superuser, a `CREATEROLE` holder, a schema owner, a role holding DML on any of the four tables, or one that may set `session_replication_role`. `GRANT escalator TO runtime WITH INHERIT FALSE, SET TRUE` inherits nothing and can still `SET ROLE`, which is why this is asked with `MEMBER` and not `USAGE` |
| `usage_tables_owned_by_boundary` | §2.2 step 2 was skipped, so the tables are not owned by the boundary role |
| `runtime_holds_no_maintenance` | a maintenance verb came back — **including at column level**, which `has_table_privilege` cannot see, so this is the check that catches a well-meaning `GRANT UPDATE (user_id) …` added months later |
| `usage_tables_owned_by_boundary` · `usage_guards_present_and_owned` | ownership drifted, or a guard was dropped |
| `no_unexpected_guard_overloads` | somebody created a function wearing a guard's name |
| `owner_executed_functions_are_pathsafe` | one of the entries in `usage_maintenance_definer_functions()` lost `SECURITY DEFINER`, lost its pinned `search_path`, or gained a PUBLIC execute grant. The check compares a catalog count against `array_length(…)`, so it also fails when a listed function is *absent* |
| `usage_guard_triggers_intact` | a guard trigger was dropped, disabled, re-enabled as ORDINARY rather than `ALWAYS` (an ordinary trigger stops firing under `session_replication_role = 'replica'`), rebound to a different event, or given a `WHEN` clause — an enabled `AFTER INSERT WHEN (false)` trigger of the right name and function satisfies "it exists" completely while never running on the verb it guards |
| `no_unexpected_usage_triggers` | something else is attached to a protected table. A trigger needs only the table's `TRIGGER` privilege plus `EXECUTE` — **not** schema `CREATE` — and PostgreSQL runs it with the privileges of whoever MODIFIES the table, so it executes inside the maintenance owner's context every time a definer writer touches the aggregate |
| `runtime_holds_no_maintenance` · `guard_signatures_are_distinct` · `merge_declares_the_window` | the single capability predicate disagrees with the granular checks; the guard list repeats a signature; the merge procedure lost its window declaration |
| `hot_path_intact` | the boundary was drawn one verb too wide and the request path is broken — including a lost `EXECUTE` on `record_usage_batch(jsonb)`, the hot-path writer |

### 2.3 The cost, and the migration window

**Once installed, core's `AUTO_MIGRATE` can no longer `ALTER` those four
tables.** A migration that touches them fails as the runtime role. Two ways out;
pick one and write it down:

- **Preferred:** run migrations as a dedicated DDL role that *is* a member of
  `tokevo_usage_maintenance`, while the runtime role is not. The boundary is
  never off.
- **Otherwise**, bracket the window:

  ```sql
  -- The uninstaller GRANTS CREATE on the schema back to the runtime. It has to:
  -- `ALTER TABLE … OWNER TO r` and `ALTER FUNCTION … OWNER TO r` both require r
  -- to hold CREATE there, so without it a non-superuser DBA fails on the first
  -- statement — against exactly the arrangement step 2 sets up.
  SELECT llm_api.uninstall_usage_maintenance_boundary(
      'tokevo_usage_maintenance', '<runtime role>');   -- raises a WARNING, on purpose

  -- deploy; core migrates on boot

  -- Closing the window means taking CREATE away again. The installer refuses
  -- while it is held, and names this command.
  REVOKE CREATE ON SCHEMA llm_api FROM <runtime role>;
  SELECT llm_api.install_usage_maintenance_boundary(
      'tokevo_usage_maintenance', '<runtime role>');
  SELECT llm_api.usage_maintenance_boundary_installed('<runtime role>');  -- true
  ```

  The uninstall raises a `WARNING` naming what is off. A boundary that is quietly
  absent is worse than one that was never installed, because the report still
  exists and nobody re-reads it.

**A migration that touches the four tables should tell you this itself.** Open it
with a preflight that reads `token_usage`'s owner and, if the boundary is
installed, raises with the uninstall/re-install sequence above rather than failing
on `must be owner of function correct_token_usage_rollups`; the two bare PostgreSQL
errors describe the symptom and not the cure.

> ### Do not recreate `record_usage_batch` from an old definition
>
> `CREATE OR REPLACE FUNCTION` replaces the **whole** definition — body and
> function-level `SET` options together. The current `record_usage_batch(jsonb)`
> must (a) list `credential_source` and `pool_credential_id` in its `INSERT` column
> list and `jsonb_to_recordset` row type — `jsonb_to_recordset` silently drops keys
> it was not told about, so an older body writes those columns as `NULL` with no
> error — and (b) carry `SET "TimeZone" = 'UTC'`, so the daily bucket key does not
> follow the session's time zone (on a non-UTC cluster a 02:00Z row would land in
> the previous day's bucket, where UTC-window readers never look). Any
> replacement must restate both. Check after touching it:
>
> ```sql
> -- must list credential_source and pool_credential_id, and end with a
> -- `SET TimeZone TO 'UTC'` in proconfig
> SELECT pg_get_functiondef('llm_api.record_usage_batch(jsonb)'::regprocedure);
> SELECT proconfig FROM pg_proc
>  WHERE oid = 'llm_api.record_usage_batch(jsonb)'::regprocedure;
> ```

### 2.4 Handoff

Owner: **DBA / infra**. Not shippable in a migration; see
[microservices.md § the usage-maintenance window](../../tokevo-services/docs/architecture/microservices.md#the-usage-maintenance-window--a-release-dependency).

### 2.5 Repairing the usage rollups as the maintenance owner

A database can carry five-minute and
daily buckets that are **short of their own sealed source rows** — the
settlement's row never folded, so the customer saw each charge in the request
list and never in the Spend total. The reconciler reports that condition as a
`B2` inconsistency, and the schema carries the two SQL verbs for it:
`settled_usage_rollup_shortfall(from, to)` (read-only) and
`repair_settled_usage_rollups(from, to)` (adds the shortfall back; idempotent;
never shrinks a bucket).

**Once the boundary is installed the runtime cannot run the repair**, and neither
verb is a route. The tool is `cmd/repair_settled_usage_rollups`, and it must run
**as the usage-maintenance owner**: either connect as that role, or connect as
the DDL role that is a member of it and pass `-set-role`, which issues `SET ROLE`
before anything runs. Run it from `tokevo-services`. Dry run first — it is the default:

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

Before the boundary is installed the single deployment role can run it without
`-set-role`. A run that reports a remaining shortfall after `-apply` is a run to
read, not to repeat: the verb adds a positive delta, so a second pass over the
same window computes zero.

## 3. The flags-off deploy

Deploy all four services with billing consulted by nothing.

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

**With `MODE=DISABLED` the admission gate performs one predicate call and one
execution-id mint, writes no attempt row, contacts no peer, and the request path
behaves exactly as it did before billing existed.** That is the whole safety
story of this step.

Verify:

- [ ] All four services report `/readyz` healthy. Billing's `/readyz` fails on an
      unreachable DSN **and** on a schema whose migration ledger is missing or
      empty — a replica that cannot serve money traffic must not receive it.
- [ ] `GET /v1/billing/ping` through the gateway returns 200 with a valid token
      and 401 without. This isolates the gateway→billing auth chain from every
      money concern; a failure here is a JWKS or audience problem, not a wallet
      one.
- [ ] `GET /v1/billing/credits` provisions a wallet and returns zeros.
- [ ] The three core loops are running and inert. Their log lines appear; the
      gauges read zero (`tokevo_billing_reconcile_inconsistent` reads `-1`,
      which is correct: no pass has run).
- [ ] No inference request changed shape. Run the frozen-API pin and the SSE
      flush check against the live gateway:
      ```
      GATEWAY_URL=https://<gateway> bash tokevo-services/scripts/ci/frozen-api-pin.sh
      GATEWAY_URL=https://<gateway> bash tokevo-services/scripts/ci/sse-flush-test.sh
      ```
- [ ] Dashboards and alert rules are live **now**, while everything reads zero.
      An alert first seen on activation day is an alert nobody has calibrated.

Both scripts drive a *live gateway*. CI covers the handlers' response shapes and SSE framing (the frozen-API handler lint and the golden shape tests), not the deployed proxy chain: buffering, header rewriting and TLS termination are what these two runs prove. Run them on staging first.

## 4. Funding UI live

Now, and only now, give billing a payment credential **and** name the default provider. Without `TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER` billing drops every provider credential at load and no deposit route exists.

```
TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER=stripe   # the payments switch
TOKEVO_BILLING_STRIPE_SECRET_KEY=sk_test_...     # test band first
TOKEVO_BILLING_DEPLOYMENT_BAND=test
TOKEVO_BILLING_STRIPE_WEBHOOK_SECRET=whsec_...
TOKEVO_BILLING_DEPOSIT_BINDING_SECRETS=<≥32 chars>
TOKEVO_BILLING_CHECKOUT_RETURN_BASE_URL=https://<gateway>
TOKEVO_BILLING_CHECKOUT_APP_RETURN_URL=https://<web>/settings/billing
```

The band is verified against the key prefix at boot and a mismatch is fatal in
both directions. A production environment with a default provider refuses any band
but `live`, so do the test-band purchases on staging. For Airwallex, follow the
[Airwallex setup runbook](airwallex-setup-runbook.md).

The baseline seeds one fee schedule, `launch-usd-v1` for USD. Review it, and seed one
for any other currency before the first purchase: a currency with no covering
schedule is a **refusal**, never a default, so a missing row is a 503 on every
purchase rather than a mispriced one.

**Funding ahead of enforcement is allowed**, and that is the point of doing it
here: an org may deposit while `DISABLED` or `SHADOW`, so nobody is enrolled into
enforcement with an empty wallet.

Verify:

- [ ] `GET /v1/billing/credits` carries `currency` and a `purchase` object. If
      `purchase` is absent, the fee schedule is missing and the web form will
      correctly refuse to quote.
- [ ] A test-mode purchase completes end to end: create → hosted checkout →
      return leg → webhook → credited exactly once. Then **replay the webhook**
      and confirm it is still credited exactly once.
- [ ] `GET /v1/billing/deposits` lists it.
- [ ] An unpaid/abandoned session credits nothing, and the scanner reaches a
      terminal state on it without crediting.
- [ ] An **authenticated** `/v1/billing/*` response carries
      `X-Tokevo-Organization-Id`, and it names the org the caller believes it is
      acting as. It is deliberately **absent** on three shapes and none of them
      is a fault: the public checkout callbacks and the Stripe webhook (there is
      no acting organization — the credential is a capability or a signature),
      an error raised before the delegation token is minted (nothing has been
      resolved yet), and a platform-scoped route (which mints with no org
      attribution at all, and "0" would be a value a client had to interpret).

**No real card funds until dispute ingestion is proven**: a test-band chargeback must
freeze the wallet and move the debt account. Taking money you cannot correctly reverse is the one
irreversible mistake on this page.

## 5. Per-org SHADOW, from a declared cutoff

```
TOKEVO_BILLING_MODE=SHADOW          # the CEILING. An org billing calls
                                     # ENFORCED is observed, never charged.
TOKEVO_BILLING_RECONCILE_ENABLED=true
```

Then move the chosen orgs to `SHADOW` in billing, each **from a declared
cutoff**. Pre-enrolment usage is never charged; attempts admitted before the
boundary stay SHADOW.

`MODE=SHADOW` is a ceiling and not an assertion: it caps whatever billing says
per org. It is what makes the soak safe to run with real activation states
underneath.

Verify:

- [ ] Attempt rows appear for enrolled orgs, with `admission_kind=SHADOW`.
- [ ] `billing_shadow_observations` fills with counterfactual charges — what the
      org *would* have been charged. That table is the soak's whole output.
- [ ] **No** `billing_charge_outbox` rows are produced for SHADOW attempts.
      SHADOW resolves to an observation and is never debited later; a CAPTURE
      envelope from a SHADOW attempt is a bug, not a backlog.
- [ ] Latency: the admission RTT is on the request path. Measure p99 against the
      pre-billing baseline. A regression here reaches every enrolled customer.

## 6. ≥1 week of green reconciliation at the watermark

This is a **gate**, not an observation window.

- [ ] `tokevo_billing_reconcile_inconsistent` has been `0` — not `-1` — for
      **seven consecutive days**.
- [ ] The watermark **advanced** across that window. Record its value at the
      start and the end. The reconciler only advances past rows it proved
      consistent, so a pinned watermark with a flat inconsistency count is
      "stuck on the same row", not "stable". A green gauge with a frozen cursor
      is a failed gate.
- [ ] `tokevo_billing_charge_outbox_dead_lettered` is `0`, and
      `tokevo_billing_charge_outbox_oldest_seconds` never sustained a value
      beyond the dispatch backoff.
- [ ] `tokevo_billing_attempts_uncertain` returned to `0` after any spike, and
      each spike has an explanation.
- [ ] `tokevo_billing_breaker_work_pending` is `0`. Every row in it is a route
      that may be mispriced and is still serving; enrolling customers over an
      undrained breaker backlog enforces prices nobody has checked.
- [ ] Compare the shadow observations against the pre-billing cost figures for
      the same orgs and period. A systematic gap is a pricing bug that
      enforcement would turn into money.

**Record the numbers.** "It looked fine" is not the artefact this gate produces.

## 7. The internal ENFORCED canary

**Production topology. An org you own. Before any customer.**

```
TOKEVO_BILLING_MODE=AUTHORITY      # billing's per-org answer is used verbatim
```

Move **one internal org** to `ENFORCED` via the two-phase transition in §8. Every
other org stays `DISABLED` or `SHADOW`, and `AUTHORITY` is what makes that
per-org distinction real rather than capped.

Then run the four cases deliberately. Not by waiting for them.

### 7.1 Insufficient balance

Spend the canary wallet to near zero and issue a request that cannot be
authorized.

- [ ] `402 insufficient_credit`, with `balance_url` and `top_up_url`.
- [ ] Free models still served while `ledger_balance ≥ 0`, no debt, not frozen.
- [ ] Deposit → the same request succeeds, with no restart and no cache flush.
- [ ] Force debt (a test-mode chargeback): free models now refuse **402** too, and
      a deposit repays the debt **before** it becomes spendable grant.

### 7.2 Outbox delay

Make billing unreachable from core's dispatcher — a network policy, not a
shutdown; the admission path must keep working so you are testing delivery and
not availability.

- [ ] Requests keep being authorized and settled. Settlement is a core
      transaction and does not depend on delivery.
- [ ] `tokevo_billing_charge_outbox_pending` and `tokevo_billing_charge_outbox_oldest_seconds` rise and page.
- [ ] Restore connectivity: the backlog drains, and each resolution is applied
      **exactly once** despite redelivery.
- [ ] Drive one row to the DLQ. Then repair it through the audited route:
      `GET /v1/admin/billing/settlements/{execution_id}` then
      `POST .../repair {"action":"redrive","reason":"canary drill"}`. Confirm the
      audit row names the operator, and that a **delivered** resolution refuses
      repair.

### 7.3 Billing restarts

- [ ] Restart billing mid-request. The in-flight request either completes or
      fails **closed** with `503 billing_unavailable, retryable` — never served
      unbilled.
- [ ] Restart billing between authorize and settle. The hold survives; the
      settlement finds it; no double capture.
- [ ] Kill core mid-settlement. The finalizer resolves the attempt once. If the
      request's usage was already stored as settlement evidence, it charges from
      that. If core died while the answer was streaming, it charges from the usage
      the provider had reported by then, once the request can no longer be running.
      If the provider had reported nothing, the attempt waits out the evidence
      window, is released and the platform absorbs the cost.
- [ ] Restart both at once. Reconciliation is green afterwards.

### 7.4 Concurrency

- [ ] Many concurrent requests on one wallet: `Σ signed ledger_effects =
      Σ grant_remaining − outstanding_debt` holds throughout, and `reserved ≤
      Σ grant_remaining`.
- [ ] A deposit concurrent with heavy spend: no lost update, no negative
      available.
- [ ] Two settlements racing the same `charge_event_id`: exactly one capture.
- [ ] `TOKEVO_BILLING_MAX_IN_FLIGHT_PER_SUBJECT` and `TOKEVO_BILLING_MAX_EXPOSURE_PER_SUBJECT` refuse at the
      bound rather than at the balance.

### 7.5 Exit criteria

- [ ] All four case groups pass.
- [ ] Reconciliation green over the canary period, watermark advancing.
- [ ] Every alert that should have fired **did**, and reached a human.
- [ ] The restore/replay drill (§9) has been rehearsed.

## 8. Two-phase cutover: `ENFORCING(effective_at)` → `ENFORCED`

Core caches activation state, so flipping a wallet is not a cutover. A partitioned
replica must never treat a stale `SHADOW` as authoritative after the boundary.

```
DISABLED → SHADOW → ENFORCING(effective_at, epoch) → ENFORCED
                                                   → PAUSED_CLOSED
                                                        → ENFORCED | SHADOW | DISABLED
```

The verb is `POST /internal/v1/ops/wallets/{billingSubjectId}/activation` with `{"state","effective_at","reason"}`, or the wallet page of the platform console. `ENFORCED` is refused unless the wallet is `ENFORCING` with a past `effective_at`; `force: true` overrides that rule and is audited.

**Phase 1 — announce.** Set `ENFORCING` with an `effective_at` **beyond the
maximum cache lifetime plus the clock-skew allowance**:

```
effective_at ≥ now + TOKEVO_BILLING_ACTIVATION_LEASE_TTL
                   + TOKEVO_BILLING_CLOCK_SKEW
                   + a margin you can defend
```

Every cache entry carries an authority-issued `valid_until`. Past it, a
replica **synchronously verifies or fails closed**.

**Phase 2 — enter.** `ENFORCED` is entered only after replicas have **acked the
epoch**, or after all prior state leases have expired. If neither can be proven,
stay fail-closed and do not proceed — do not "wait a bit longer and assume".

Invariants through the transition:

- Attempts admitted **before** the boundary stay SHADOW. Attempts after it require
  an authorization.
- Every attempt captures `billing_mode` and `activation_epoch` **immutably at
  admission**. Dispatch-time state never reclassifies an attempt.
- Pre-enrolment usage is never charged.

Per org:

- [ ] `ENFORCING` set with a defensible `effective_at`.
- [ ] Epoch ack observed, or every prior lease expired.
- [ ] `ENFORCED`.
- [ ] Watch for one full billing cycle before the next org.

## 9. The DB restore / replay drill

**Rehearse this before real funds. It is the only rehearsal of the worst day.**

The scenario: the billing database is lost or corrupted and must be restored to a
point in time. Everything after that point has to be reconstructed from sources
outside it — Stripe's ledger, and core's resolution outbox.

### 9.1 Stop new paid admission first

Before any recovery step, move every affected organization to `PAUSED_CLOSED` (§10).

**Recovery is a window in which balances are wrong.** A wallet restored to
yesterday shows credit that was spent today, and authorizing against it spends
money twice. `PAUSED_CLOSED` refuses new paid requests, lets authorized attempts
drain, and keeps balances visible.

- [ ] Set `PAUSED_CLOSED` through the activation verb, with a reason naming the
      incident. The global `TOKEVO_BILLING_MODE` does not accept this value: it is a
      per-organization state.

There is no operator verb that places a freeze: freezes come from disputes, and the
only manual verb, `freeze-override`, releases them.

### 9.2 PITR into an ISOLATED instance

- [ ] Restore to a point **before** the corruption, into a **separate** instance.
      Never over the live one: if the replay is wrong you need the corrupt
      original to compare against, and a restore in place destroys the evidence.
- [ ] Record the restore point precisely. It is the replay's lower bound.
- [ ] Verify the restored database's own invariants before replaying anything:
      ```sql
      -- The ledger identity, per wallet.
      -- Σ signed ledger_effects = Σ grant_remaining − outstanding_debt
      ```
      A restore that does not balance is not a base to replay onto.

### 9.3 Replay the Stripe economic effects

Every provider economic effect maps to **one source key**, and the ledger refuses
a duplicate effect on it. That is what makes replay safe rather than merely
idempotent-looking.

- [ ] Enumerate Stripe events from the restore point forward (Stripe's own event
      list is authoritative; our inbox is the thing being rebuilt).
- [ ] Re-ingest through the **normal webhook path** — signature verification, band
      guard, inbox, drain. Not a bespoke script: the whole point is that the
      production path is idempotent, and a bespoke path proves nothing about it.
- [ ] Confirm each deposit is credited **exactly once**, checking
      `credited_principal` and the effect count, not the display status.
- [ ] Confirm disputes and refunds replay with their provenance intact — a won
      dispute must reverse the original revocation **and** any debt-repayment
      allocations, which requires the provenance to have survived.

### 9.4 Replay the resolution outbox

Core's `billing_charge_outbox` is the other authority, and it is undamaged
(different database).

- [ ] Envelopes are stored whole and immutable, so every replay sends the
      **identical bytes**. Nothing re-derives a resolution at delivery time.
- [ ] Requeue every envelope whose `dispatched_at` is after the restore point.
- [ ] Billing answers a redelivery with its **stored result** rather than applying
      a second capture. Confirm on a sample by hand before trusting the count.
- [ ] Reconcile end to end: every settled attempt ↔ exactly one resolution ↔ one
      capture-or-release effect.

### 9.5 Cut over and resume

- [ ] Compare the replayed instance against the corrupt original **and** against
      Stripe's balance report. Three sources; two agreeing is not enough when the
      third is the customer's money.
- [ ] Reconciliation green on the replayed instance, watermark advancing.
- [ ] Set `PAUSED_CLOSED` on the affected wallets in the replayed instance too: the
      restore brought back their old activation state.
- [ ] Point billing at it.
- [ ] Return affected orgs from `PAUSED_CLOSED` to `ENFORCED`, one org at a time,
      checking balances.

### 9.6 What the drill must produce

Not "we did it". A written record of: the restore point, the replay window, the
number of Stripe events and outbox envelopes replayed, the number of duplicates
correctly refused, the wall-clock duration of each phase, and every discrepancy
found with its resolution. **The duration is the number that matters** — it is
how long customers cannot infer, and it is the input to whether pausing
is good enough.

## 10. Rollback = `PAUSED_CLOSED`

Rollback **drains; it never reclassifies.** An attempt admitted as
`CREDIT_AUTHORIZED` stays that way and settles that way, because reclassifying it
would either charge someone who was never authorized or release a hold that was.

| State | Paid model | Free model | Billing UI |
|---|---|---|---|
| `PAUSED_CLOSED` | **503** — no new paid admission | allowed, per last-known non-frozen status | allowed; balances visible; **refunds allowed** |

- Authorized-but-unsettled attempts **drain to completion**.
- The charge dispatcher **keeps running**. Its gate is "is a peer configured",
  not "is billing switched on" — gating it on activation would let a rollback
  strand every outstanding authorization for the duration of the rollback. This
  is the single most important thing to get right about a billing rollback.
- Recovery: `PAUSED_CLOSED → ENFORCED` (resume), `→ SHADOW` (observe again), or
  `→ DISABLED` (give up). Re-entering `ENFORCED` uses the two-phase transition in
  §8 from the beginning.

Do **not** roll back by setting `TOKEVO_BILLING_MODE=DISABLED` globally as a
first move. It is the blunt instrument and it costs the per-org distinction;
`PAUSED_CLOSED` per org is the designed path.

## 11. Organization changes made while billing was off

**A genuine pre-activation step.**

Core emits org lifecycle facts (created, renamed, archived, unarchived) to billing on
its own outbox. While `TOKEVO_BILLING_JOBS_ENABLED` is `false`, its default under
`TOKEVO_BILLING_MODE=DISABLED`, those facts are **not produced**, and turning the
flag on resumes future events without reconstructing the missed ones. An org
created, renamed or archived in that period leaves billing with no record of it.

Activating over that gap is not loud: a wallet is created on the first balance read,
so the result is a wallet with no lifecycle provenance, and an archived org that
still bills. **Activation must therefore either snapshot org state, or fail closed.**

### 11.1 The pre-activation snapshot

There is no verb for this. Run it **after** the flags-off deploy (§3) and **before** any org moves to SHADOW
(§5).

**Step 1 — what core has:**

```sql
-- Against the CORE database.
SELECT public_id, id, name, archived_at, created_at, updated_at
  FROM llm_api.organizations
 ORDER BY public_id;
```

**Step 2 — what billing has:**

```sql
-- Against the BILLING database.
SELECT org_public_id, activation_state, created_at
  FROM tokevo_billing.wallets
 ORDER BY org_public_id;
```

**Step 3 — the difference is the gap.** Two directions, and they mean different
things:

- **In core, not in billing** → an org billing has never heard of. Provision a
  wallet for it before enrolment, so the wallet's creation is a deliberate act
  with a record rather than a side effect of the first balance read.
- **In billing, not in core (or `archived_at` set in core)** → an org that was
  archived or removed during the OFF period. **Do not delete the wallet.** A wallet
  is never cascade-deleted. Keep it `DISABLED` or `PAUSED_CLOSED` with a reason naming
  this reconciliation, and resolve each one by hand: a wallet with a balance
  belonging to an archived org is a finance question, not a cleanup.

**Step 4 — record the reconciliation.** The list of orgs in each direction, and
what was done with each. This is the artefact that lets a later "why does this
org have a wallet" question be answered.

**Step 5 — fail closed if you skip it.** If the snapshot has not been taken, do
not proceed to §5. There is no safe default here: enrolling an org whose
lifecycle billing never saw means enforcing against a wallet whose provenance
nobody can reconstruct.

### 11.2 After activation

Once `TOKEVO_BILLING_MODE` is above `DISABLED`, the lifecycle outbox produces
normally and the gap does not reopen. It reopens on any subsequent OFF period —
so a rollback all the way to `DISABLED` (§10) puts this step back on the path to
re-activation.

## 12. Staged enrollment

After the canary:

1. **Pilot** — a handful of consenting orgs. Two-phase per org (§8). One full
   billing cycle before widening.
2. **Cohorts** — by size, ascending. A pricing bug on a small org is a refund; on
   the largest it is an incident.
3. **General** — remaining orgs, in batches, with the §6 gate re-checked between
   batches. A gate passed once is not passed forever: each cohort brings usage
   shapes the last did not.

Between every batch:

- [ ] Reconciliation green, watermark advancing.
- [ ] `tokevo_billing_breaker_work_pending` at `0`.
- [ ] No unexplained 402/503 rate change.
- [ ] Support has seen no "I was charged wrong" ticket that turned out to be true.

Note: **clamped limits change request semantics** (`max_tokens`, image `n`,
choices). Release-note it, and keep it opt-in per org until that org is
`ENFORCED`.

## 13. Deployment handoff

The repository ships Docker Compose wiring only (no Kubernetes chart). This section is the
precise list that any other deployment tooling needs.

### 13.1 A fourth service

Deployment tooling must model four backends (gateway, auth, core, billing).

| | |
|---|---|
| Name | `tokevo-billing` |
| Image | built from `ee/infra/docker/services-billing.Dockerfile`, build context = repo root |
| HTTP port | `8093` (`HTTP_PORT`) — **cluster-private**. Not published; the gateway is the only ingress. |
| Metrics port | `9094` (`METRICS_PORT`) — scraped |
| Liveness | `GET /healthz` — unconditional; the process is up, do not restart it |
| Readiness | `GET /readyz` — fails on an unreachable DSN and on a schema whose migration ledger is missing or empty. **Gate traffic on this**: a replica that cannot serve money traffic must not receive it. |
| Migrations | Billing applies its own migrations on boot, under a cluster-wide advisory lock (deliberately not configurable). `cmd/billing-migrate` runs the same migrations out of band. |
| Database | its own schema, `tokevo_billing`, in the shared Postgres. Separate credentials from core's are preferred and are what §2's boundary assumes for core. |

### 13.2 Environment

Every variable in [billing.md §2](./billing.md#2-every-knob). The ones that must
be **secrets**, not config:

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

And on **core**: `TOKEVO_BILLING_SERVICE_TOKEN` and `TOKEVO_BILLING_OPS_TOKEN` (one of
billing's `TOKEVO_BILLING_OPS_TOKENS`, for the platform console). And on **gateway**:
`TOKEVO_BILLING_URL` — its presence is what mounts `/v1/billing/*`.

`TOKEVO_DELEGATION_PERMISSIVE_REVOCATION` must be **absent** in production. It is
a dev/CI opt-in and setting it disables a fail-closed check.

### 13.3 Jobs

| Job | Where | Note |
|---|---|---|
| `billing-migrate` | billing | Optional: runs the same migrations ahead of a rollout |
| the inbox drain, the short scan, the full sweep (deposits, inbox, disputes, dispute discovery, refunds), auto top-up | **in-process** in billing | Not CronJobs. They hold leases and coordinate through the database; running them as separate pods would need the same leases and buy nothing. |
| the charge dispatcher, the settlement finalizer, the reconciler | **in-process** in core | Likewise. They start in every deployment, including billing-disabled ones. |

Both services are therefore safe to run with multiple replicas: every loop claims
work with an expiring, fenced claim.

### 13.4 Ingress

- `/v1/billing/*` → **gateway only**. Billing is never directly reachable.
- `POST /v1/billing/webhooks/stripe` and `POST /v1/billing/webhooks/airwallex` must be
  reachable from the provider, through the gateway, **without** authentication: each is
  authenticated by the provider's signature over the raw body plus a band guard. The
  ingress must not
  strip or normalize the request body before it reaches billing, or every
  signature fails.
- `GET /v1/billing/checkout/*` must be reachable by a browser top-level
  navigation, unauthenticated — Stripe's redirect carries no `Authorization`
  header. The credential is a capability in the query string.

### 13.5 Alert rules

The minimum set. Expressions with their reasons, liveness alerts for the billing jobs and
the remedies are in [signals and alerts](billing-settlement-observability.md). Alert on **age** as
well as **depth**; a count alone will not fire on one stuck row.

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

**Never build an alert that sums `..._platform_loss_total` with
`..._platform_loss_exposure_total`.** They are distinct tagged meanings — realized
loss and an exposure bound — and adding them produces a number that is true of
nothing.

### 13.6 Dashboard

One board, four rows: **money in** (deposits, credited, disputes, refunds),
**money out** (captures, releases, platform loss realized vs exposure, breaker),
**plumbing** (outbox depth and age, inbox, reconciliation, watermark), and
**admission** (402/403/422/503 rates by code, admission p99).

## 14. Launch checklist

None of these can be shipped from this repository.

- [ ] **DBA:** create `tokevo_usage_maintenance` and run the installer (§2)
- [ ] **DBA:** decide the migration-role arrangement (§2.3) and write it down
- [ ] **Owner:** accept the [billing subject contract](billing-subject-contract.md), its open
      obligations, and the ADRs
- [ ] **Finance:** ratify the fee schedule, the rounding, and the fee/tax refund
      treatment
- [ ] **Finance:** ratify the refund-after-debt rule — a deposit that repaid any
      debt is not eligible for the 24h unused refund
- [ ] **Deployment:** the billing service, its env, its jobs, its alert rules
      (§13)
- [ ] **Ops:** the restore/replay drill, rehearsed, with its written record (§9)
- [ ] **Ops:** the ENFORCED canary, all four case groups (§7)
- [ ] **Ops:** the OFF-period lifecycle snapshot (§11)
- [ ] **Ops:** ≥1 week of green reconciliation with an advancing watermark (§6)
