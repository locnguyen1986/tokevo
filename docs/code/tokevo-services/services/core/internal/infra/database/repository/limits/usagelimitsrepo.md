# tokevo-services/services/core/internal/infra/database/repository/limits/usagelimitsrepo

## adjustments.go

### `Repository.ExtendWindow`

ExtendWindow raises one open window's USD allowance. It takes the same advisory lock admission takes before it reads a window, so an extension and a concurrent request serialise: the request sees either the old limit or the new one, never a half-applied row.

## alerts.go

### `NotificationKindBudgetThreshold`

NotificationKindBudgetThreshold is the outbox kind a threshold crossing enqueues.

### `emitThresholdEventsTx`

emitThresholdEventsTx records every alert threshold the just-finalized reservations carried their budgets across, and enqueues one notification per new event. before is the settled usage without this settlement: after minus actual. The unique key makes a concurrent or replayed settlement a no-op.

- `if len(policy.AlertThresholds) == 0 || policy.Allocation == usagelimits.AllocationPerTag {`: A per-tag allowance belongs to one of an agent's own end users, of which there may be thousands; nobody here can act on one of them running low, so only the agent's pooled budgets alert.
- `periodStart, _ = usagelimits.PeriodBounds(policy, at)`: One alert per threshold per local day: the day's bucket, not the sliding range start, is the period that keys it.

### `policyOrganization`

policyOrganization is the organization a budget belongs to; nil for a platform policy or a legacy global member policy.

## breakdown.go

### `Repository.SpendRows`

SpendRows walks the policy's windows in the period to their finalized reservations, and each reservation to the usage row that carried it (token_usage.usage_limit_reservation_group_id). The spend is the reservation's actual cost — the figure the budget counted — and one usage row names the member and model, so a group with several rows is not counted twice.

- `` windows = `w.policy_id = ? AND w.status = 'active' AND w.window_start <= ? AND w.window_end > ?` ``: Every other kind has one current window per subject: the one open now.

### `memberNameSQL`

memberNameSQL is memberDisplayNameSQL's name expression for a LEFT JOINed u.

## modelset.go

### `resolveModelSetTx`

resolveModelSetTx validates a policy's model set against the catalog inside the write transaction and rewrites it to canonical public ids.

Soft-deleted catalog rows do not count; inactive ones do, because an admin may pause a model and re-activate it, and a budget saved on it should apply again when it comes back. No inference route serves an inactive model.

An id may be a catalog public id or a published alias (model_aliases): the alias is stored as the model it names, because admission matches the canonical id handlers resolve before reserving. A pattern must match at least one catalog model today, so a typo cannot save a budget that silently matches nothing. Anything unresolvable is reported together as one UnknownModelsError.

### `canonicalModelID`

- `if err := tx.Table("model_aliases a").`: An alias counts only while the model it names is still in the catalog: aliases are not removed with their model.

## repository.go

### `NewRepository`

NewRepository binds the repository to the TRANSACTION-AWARE database handle.

It used to hold a raw \*gorm.DB, which meant every method opened its own transaction and could not join a caller's. That is fine on its own, and it was how this repository worked for its whole life — but it makes ADR-0002 AT-6 unachievable: "CREATED and LIMIT_RESERVED are committed by the SAME opening transaction". With a raw handle, the billing admission coordinator's attempt insert and this repository's reservation commit separately, so a crash between them leaves either a reservation nobody will release or an attempt with no reservation to release.

Behaviour outside a transaction is unchanged: Database.GetTx returns the base handle when the context carries no transaction, so every existing caller sees exactly what it saw before.

### `Repository.conn`

conn returns the ambient transaction when there is one, and the base handle otherwise.

Where a method already wraps its work in .Transaction(...), calling it on an ambient transaction makes GORM open a SAVEPOINT rather than a second transaction — so the method keeps its own atomicity while still committing with the caller's work.

### `Repository.UpdatePolicy`

UpdatePolicy applies the patch and hierarchy-validates the merged result inside one transaction with the policy row locked, so concurrent patches serialize (no lost updates) and the validated snapshot is exactly the one persisted.

- `if errors.Is(err, gorm.ErrRecordNotFound) {`: Map the target-row lookup specifically — a record-not-found surfacing from any later step must not masquerade as a 404.
- `if patch.ModelIDs != nil || patch.ModelPatterns != nil {`: Only a patch that names the model set re-validates it against the catalog: a model retired after the budget was written must not make every later edit of the amount fail.

### `Repository.validateHierarchyTx`

validateHierarchyTx blocks a child policy whose limits exceed a comparable ancestor's, evaluated within the caller's transaction. Disabled policies may stage any value; the check re-runs on the merged result when they are enabled. Note an ancestor that is disabled, then re-enabled with a tighter limit, does not retro-block its children — they surface as children_exceeding warnings on the re-enable write, and runtime min-wins already enforces the tighter ancestor.

- `if policy.OrganizationID != nil && policy.ScopeKind != usagelimits.ScopeAgent {`: An agent has no membership row; the service checks it against auth's directory before the write (Service.verifyAgentTarget).

### `Repository.policiesForHierarchy`

- `if len(organizationID) > 0 {`: The agent's other budgets are its nearest ancestors (an agent cap over a tier pool over a per-user allowance); IsComparableAncestor skips the policy itself and its siblings.
- `if scopeID != nil {`: A user may belong to several organizations and any of them can constrain the user at runtime (org policies apply per request), so user-scope policies clamp against EVERY org the user is in — not just the single-org heuristic used for subject resolution.
- `}`: platform and organization policies have no comparable ancestor scope

### `maxDescendantPolicies`

maxDescendantPolicies bounds the descendant scan that powers the warn-only children_exceeding response; warnings past the cap are dropped, never the enforcement (runtime min-wins is unaffected).

### `Repository.ResetWindow`

ResetWindow ends a window now and releases its reservations. For a rolling policy one bucket is not a meaningful unit to an administrator — the budget's "used" is the sum over the range — so resetting any bucket resets every active bucket of the same policy and subject.

### `Repository.FinalizeReservationGroup`

- `if err := tx.Transaction(func(sp *gorm.DB) error {`: Threshold alerts are decided on settled usage, in the settlement's own transaction: the event and its outbox row exist exactly when the usage that crossed the threshold does. They run in a savepoint, and a failure there is logged, never returned: an alert must not be able to roll back a settlement, which on billed deployments carries money.

### `Repository.matchingPolicies`

- `if subject.Agent && subject.OrganizationID != nil {`: An agent's budgets bind only requests on that agent's key, in the organization the key belongs to, and only when the request carries every tag the budget requires (tags.go).
- `q = q.Where("(window_kind <> ? OR (starts_at <= ? AND ends_at > ?))", usagelimits.WindowDateRange, now, now)`: A date-range budget is inert outside its range: it neither blocks nor counts a request there.

### `addModelMatch`

addModelMatch admits a policy for the request's model. A policy with a model set matches when the model is one of its ids or starts with one of its patterns' prefixes; a policy without one keeps the legacy optional equality on the free-text model column. The request's model is the catalog public id — handlers canonicalise aliases before admission.

### `placeTagged`

placeTagged applies the per-tag rule to the matched policies. A blocking per_tag budget that cannot place the request refuses it; a track-only one never refuses, so it simply does not count a request it cannot place.

### `lockWindowSubject`

lockWindowSubject serialises everything that reads and then writes one policy's window for one subject: admission and an administrator extension.

### `decide`

decide builds the policy's decision for one request. For a rolling policy window is today's bucket — the row a reservation lands on — while used and reserved are the sums over every bucket in the trailing range.

- `policy = usagelimits.WithWindowExtra(policy, window)`: An administrator's extension raises this window's USD limit only.

### `rollingBuckets`

rollingBuckets returns the policy's active buckets for subjectKey inside the trailing range at now. Callers hold the window's advisory lock when they are about to reserve, so the sum cannot move under them.

### `validatePolicy`

validatePolicy delegates to the domain rules; kept as a local alias so every persistence path keeps validating the exact snapshot it writes.

## workspace.go

### `serviceAccountProvider`

memberDisplayNameSQL labels a member for the budget/spending-target picker.

The chain is real name, then the local part of whatever address we hold, then the id. The EMAIL step is what matters: every account provisioned since June 2026 arrives through the gateway delegation, whose claim set carries tokevo.principal.email but no name and no preferred_username, so core's self-heal writes a row with an email and nothing else. Without this step those members render as "Member 193934" — a number no operator can act on — and on this deployment that is the majority of the directory, not an edge case.

The local part rather than the whole address, and applied to username too: username is in practice a copy of the email, so stripping the domain in one branch and not the other would show "do" beside "minh@corp.test" in the same list. split_part on a value with no "@" returns it unchanged, so a genuine handle survives.

The id fallback stays as a guard for a row with no address at all, which nothing produces today. serviceAccountProvider marks an agent's backing principal (user.ProvisionServicePrincipalByID).

### `Repository.BudgetWorkspace`

- `rolling := []int64{0}`: Rolling buckets that closed on an earlier day still count toward the trailing range, so for rolling budgets only the read reaches back MaxRollingDays; every other kind needs just the windows open now, which is also what Windows reports to older clients.
- `windowPrincipals := []uint{0}`: Agents have no membership row. Label the agents this organization budgets directly, plus any agent principal holding a window on one of its budgets: a per-member budget also meters the organization's agents under user:\<id>, and without a target they read as former members.
- `if err = db.Where("enabled = true AND (scope_kind = ? OR (scope_kind = ? AND organization_id IS NULL AND sc...`: Platform policies are inherited read-only. Legacy global member policies are visible for explanation but never become tenant-managed rows.
