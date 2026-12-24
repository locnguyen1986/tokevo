# tokevo-services/services/core/internal/infra/database/repository/people/persondirectoryrepo

## filters.go

filters.go — the People list's organization, team, organization-role and platform-role filters, and the team reads the console's Team picker and Teams column use.

Every filter here is a WHERE clause on the list query, so it applies before LIMIT/OFFSET and the total counts what the filter selects, never a page.

### `directoryFilterClauses`

directoryFilterClauses adds the People predicates to args and returns their clauses. Callers have already validated the inputs: TeamID belongs to OrgID, OrgRoles are known roles.

- `teamMatch = "(t.id = @team_id OR (t.archived_at IS NULL AND t.ancestor_ids @> ARRAY[CAST(@team_id AS bigint...`: ancestor_ids is the root-first chain of a team's ancestors so containing the chosen team means "sits somewhere under it". Archived sub-teams do not widen the set.
- `orgScope := "o.is_personal = false AND o.archived_at IS NULL"`: Which organizations count: the one the list is narrowed to, or — without one — every real, live company. Everybody owns their personal organization, so counting those would make "owner" match the whole platform.
- `` legs = append(legs, `EXISTS ( ``: The owner is classified by owner_id only: a legacy roster row saying 'admin' for the owner must not make them match "admin".
- `clauses = append(clauses, "false")`: Nobody holds the requested roles: the empty set, not everyone.

### `uintArray`

uintArray renders ids as a Postgres bigint[] literal, ONE bind parameter however large the set: the platform-role set can be every account on the platform (everyone holds platform/member), far past the bind-parameter cap an expanded IN list would hit. Elements are rendered by strconv only.

### `Repository.ResolveOrganization`

ResolveOrganization maps a numeric id or a public id to the id.

### `Repository.ResolveTeam`

ResolveTeam maps a numeric id or a public id to the id, only within orgID.

### `teamAncestorNames`

teamAncestorNames is the root-first chain of a team's ancestors' names.

### `Repository.OrgTeams`

OrgTeams lists an organization's teams, archived included, tree order.

### `Repository.TeamsForUsers`

TeamsForUsers maps each user to their non-archived teams in orgID.

## repository.go

Package persondirectoryrepo is the Postgres half of the People directory.

Two rules shape every query here.

1. token_usage.user_id is varchar, and the fact table is partitioned by created_at. Every cast is guarded by `user_id ~ '^[0-9]+$'` — an unguarded CAST aborts the whole statement on the first non-numeric principal id (service accounts write those) — and every scan over the fact table carries a created_at bound so partition pruning applies. Window totals come from token_usage_daily, which is small; only the things a rollup cannot answer (status codes, client names, the last few minutes) touch token_usage itself, and then only over a short window.
2. Auth owns keys, leases and suspension. Nothing in this file reads them.

header strip and audit reader

### `recentWindow`

recentWindow is how far back the queries that need minute precision are allowed to scan the fact table. Anything older is answered from the daily rollup at day precision, which is all the UI renders for it anyway ("16 d ago").

### `Repository.RecordLogin`

RecordLogin appends a session start unless an equivalent one landed inside window.

The de-duplication is a conditional INSERT, one round trip. It is best effort: two statements that run at the same instant do not see each other's row, and both insert.

- `` insert := ` ``: The dedupe guard is decided HERE rather than in SQL. Passing the window as a parameter (`WHERE ? <= 0 OR NOT EXISTS ...`) made Postgres infer int4 for it, and a Duration in nanoseconds overflows that — the insert failed for every caller that asked for de-duplication at all.

### `personRow`

personRow is the flat projection the list and detail queries share.

### `personRow.OrgDisabledAt`

OrgDisabledAt is set only by the list query with an org filter.

### `listCTE`

listCTE is the shared prelude: the three "when were they last seen" sources and the 24-hour failure counter the errors filter needs.

The three sources are kept separate rather than pre-merged because the row has to say WHAT the person was last doing, not just when — "3 min ago · request · Claude Code" is the useful cell, and a single GREATEST would lose which branch won.

### `Repository.List`

- `orgState := "CAST(NULL AS timestamptz)"`: With an org filter the row also carries the person's membership state there.

### `Repository.Find`

- `"window_from": time.Now().UTC().AddDate(-5, 0, 0),`: Detail reads the whole history for "last seen", not one window: the page must be able to say "last request 4 months ago" rather than showing a blank because the selected window is 30 days.

### `listPredicate`

listPredicate builds the WHERE clause and its named arguments.

- `clauses := []string{"u.deleted_at IS NULL", "u.auth_provider IS DISTINCT FROM 'service_account'"}`: An organization's agent is mirrored here as its backing principal; it is not a person, so the directory never lists it.
- `active := "\n      AND om.disabled_at IS NULL"`: A member disabled in that organization is left out unless the caller asks for them; every other filter (org_role, team) is ANDed with this, so it narrows those too.
- `` clauses = append(clauses, `NOT EXISTS ( ``: "Individual" means: belongs to no real company. Someone with no membership at all counts — they are as individual as it gets — so this is a NOT EXISTS on non-personal orgs rather than an EXISTS on personal ones.
- `if q.Suspended != nil {`: Suspension is auth's fact, handed in as a complete id set so the filter lands in SQL rather than on an already-paginated page.
- `clauses = append(clauses, "false")`: Nobody is suspended, so "suspended only" is the empty set. An absent predicate here would return everybody.
- `clauses = append(clauses, "u.id IN @suspended_ids")`: No parentheses around the placeholder: GORM expands a slice named argument to `(1,2,3)` itself, and wrapping it again makes a row constructor — Postgres then reports `integer = record`.
- `}`: "enabled only" with nothing suspended needs no predicate at all.
- `` clauses = append(clauses, `f.failed > 0 AND f.failed::float8 / NULLIF(f.total, 0) >= 0.25`) ``: A quarter of a person's traffic failing is the threshold the strip counts and the chip filters on; below that a handful of 429s is ordinary backpressure, not a fault worth surfacing.

### `listOrder`

- `return "GREATEST(u.last_login_at, rr.last_at, rs.last_at, CAST(wu.last_day AS timestamptz)) DESC NULLS LAST...`: NULLS LAST matters: people who have never been seen would otherwise sort to the top of a "most recently active" list.

### `latestActivity`

latestActivity picks the most recent of the three sources and names it. A request beats a login at the same instant: "made a request" is the stronger statement about someone being at work.

### `Repository.Memberships`

- `` if err := r.db.WithContext(ctx).Raw(` ``: organizations.owner_id is the ownership fact, not the roster role — a member row saying 'owner' and the org's owner_id can disagree, and the column wins.

### `Repository.Sparklines`

- `index := map[uint]map[string]int64{}`: Dense series: the console draws a bar per day and a gap must read as "nothing that day", not as a shorter chart.

### `Repository.Breakdown`

- `type named struct {`: Models come from the rollup (cheap, exact over the window). Clients and keys are not in the rollup, so they read the fact table — bounded to the recent window so the scan stays partition-pruned, and labelled as such by the caller.

### `Repository.RequestEvents`

RequestEvents returns the person's failures individually and their successes folded into hourly rows.

A busy day is thousands of successful requests; listing them would bury every other kind of event. Failures are what an operator is looking for, so they stay one line each, newest first.

- `log := logger.GetLogger()`: The failures already read are still worth showing.

### `Repository.SessionEvents`

SessionEvents reads Insights client sessions. The summary line is included only where the organization opted into prompt summaries — the join simply finds no row otherwise, so no switch is needed here.

- `return nil, nil`: Insights tables are present in every deployment that ran the schema, but a timeline is worth rendering without them.

### `Repository.AuditEvents`

AuditEvents returns admin actions taken ON this person and BY this person.

Both directions matter: "who suspended them" and "what did this operator do" are the two halves of an investigation, and audit_logs records the actor as admin_user_id and the subject as resource_id.

### `Repository.MembershipEvents`

MembershipEvents reports when the person joined each organization. Core's organization_members carries joined_at; there is no leave record, so this is a joins-only stream and says so by its titles.

### `Repository.Stats`

Stats counts the same people the directory lists: an organization's agents (service principals) are excluded here as in listPredicate.

- `var rows []row`: Positional parameters, not named ones: GORM leaves a named parameter that sits directly in front of a `::` cast unsubstituted, and Postgres then reports the placeholder as a missing column. Ordinals have no such ambiguity, and the argument order is fixed by the query text below.

### `Repository.ListAudit`

- `var total int64`: GORM rejects an argument list for a statement with no placeholders, and an unfiltered audit read has none — so the args are passed only when the predicate actually used some.

### `humanAction`

humanAction turns an audit action slug into the sentence the timeline shows. Unknown actions fall through as themselves with separators relaxed, so a newly added action is readable before anyone updates this map.
