# tokevo-services/services/core/internal/infra/database/repository/people/persondirectoryrepo: tests

## filters_pg_test.go

filters_pg_test.go — the People filters against a REAL Postgres with the real core migrations applied into a throwaway schema. The predicates are SQL (an array containment, an owner_id leg, a bigint[] bind), so a fake cannot observe them.

```text
TOKEVO_CORE_TEST_DB_DSN=postgres://user:pass@localhost:5432/db?sslmode=disable \
  go test ./internal/infra/database/repository/people/persondirectoryrepo/ -run TestFilterPG -v
```

### `openFilterFixture`

- `member("acme", "olga", "admin")`: olga owns acme; her legacy roster row says admin and must not make her match "admin" (owner is owner_id's answer).

### `filterFixture.names`

names lists the matching people by name, sorted, with the total.

### `TestFilterPGOrgRoleOwnerViaOwnerID`

- `got, _ = f.names(t, persondirectory.ListQuery{OrgID: acme, OrgRoles: []string{"admin"}})`: Olga's roster row says admin; she is the owner, so only Ava matches.
- `got, _ = f.names(t, persondirectory.ListQuery{OrgRoles: []string{"owner"}})`: No org: owners of real companies only — Carla owns her personal org and must not appear.

### `TestFilterPGTeamAndDescendants`

- `got, _ = f.names(t, persondirectory.ListQuery{OrgID: acme, TeamID: f.teams["ops"]})`: A team of another organization cannot match inside acme even if a caller skipped the handler's check.

### `TestFilterPGPlatformRole`

- `none := persondirectory.PlatformRoleFilter{Exclude: true, IDs: []uint{u["olga"], u["ava"]}}`: "none": everybody except the holders.

### `TestFilterPGCombinedWithPagination`

- `staffless := persondirectory.PlatformRoleFilter{Exclude: true, IDs: []uint{u["ava"]}}`: All five acme people, then the platform filter drops Ava; the total counts the whole filtered set while the page holds two of them.
- `want(t, "page 2", page, "dmitri", "olga")`: Sorted by name: ben, carla | dmitri, olga.

### `TestFilterPGArchivedSubTeamDoesNotWidenDescendants`

M1: an ARCHIVED sub-team whose only member sits nowhere else does not widen "include sub-teams" — Dmitri belongs only to an archived child of Engineering and must not be listed.

### `TestFilterPGOrgDisabledHiddenUnlessIncluded`

With an org filter, members DISABLED in that org are hidden by default (org_role and team filters included); include_disabled lists them, flagged with the date. Without an org filter nothing changes and rows carry no org state.

- `res, err := f.repo.List(context.Background(), persondirectory.ListQuery{`: The flag and date are on the row, and only for the disabled members.
- `got, _ = f.names(t, persondirectory.ListQuery{})`: Disabled in acme says nothing about globex, and no org filter means no narrowing and no org state (Carla and Dmitri are still listed).
- `got, _ = f.names(t, persondirectory.ListQuery{IncludeDisabled: true})`: include_disabled without an org filter has no effect.

## repository_pg_test.go

repository_pg_test.go — the SQL in this package against a real Postgres.

The queries here are the kind that compile and typecheck perfectly and then fail at runtime: a varchar user_id cast, a partitioned fact table, named parameters, FILTER clauses and a recursive-free CTE chain. None of that is exercised by a fake, so these tests run in the throwaway schema of TOKEVO_CORE_TEST_DB_DSN and skip without one.

Run against a database with data:

```text
PERSONDIRECTORY_TEST_DSN='postgres://user:pass@localhost:5432/db?sslmode=disable&search_path=tokevo_core' \
  go test ./internal/infra/database/repository/people/persondirectoryrepo/ -run TestPG -v
```

They are READ-ONLY apart from the login-event test, which writes rows for a synthetic user id far outside the real range and deletes them again.

### `syntheticUser`

syntheticUser is well above any real id in a restored database, so the write test cannot collide with a person's actual history.

### `TestPGStats`

- `for name, value := range map[string]int64{`: Each bucket is a subset of the whole, so none can exceed it. This is the check that catches a join fanning out — a LEFT JOIN onto a non-unique CTE would inflate a FILTER count past the row count.

### `TestPGListAndFilters`

- `var previous *time.Time`: Newest-first by last activity, with people never seen sorted last.
- `for _, sort := range []string{`: Every sort must at least execute; an invalid ORDER BY is a runtime error.
- `personal, err := repo.List(ctx, persondirectory.ListQuery{Limit: 3, Window: w, PersonalOnly: true})`: The individuals filter must narrow, never widen.
- `if base.People[0].Email != "" {`: Search narrows too, and matches case-insensitively.

### `TestPGFindAndEnrichment`

- `target := page.People[0].ID`: Sorted by requests, so the first row is the busiest person in the window — the one whose enrichment actually has something in it.
- `if u, ok := usage[target]; ok && dailyRequests != u.Requests {`: Both read the same rollup over the same window, so they must agree.

### `TestPGTimelineSources`

- `if _, err := repo.RequestEvents(ctx, target, w, 20); err != nil {`: Each source must execute against the real schema. Emptiness is fine; an error is not.
- `_, _ = repo.SessionEvents(ctx, target, w, 20)`: SessionEvents swallows its error by design (Insights tables may be absent), so the assertion is only that it returns.

### `TestPGLoginEventsRoundTrip`

- `ev.OccurredAt = now.Add(time.Minute)`: A second bootstrap a minute later is the same session, not a new login.
- `ev.OccurredAt = now.Add(persondirectory.DedupeWindow + time.Minute)`: Coming back after the window counts again.

### `TestPGSuspendedFilter`

TestPGSuspendedFilter pins the Enabled / Disabled predicate against a real Postgres, including the two empty-set edge cases that a naive `IN ()` would turn into a syntax error or, worse, into "everybody".

- `page, err := repo.List(ctx, persondirectory.ListQuery{Limit: 2, Window: w, Sort: persondirectory.SortCreated})`: Borrow two real ids to stand in for the suspended set.
- `if only.Total+rest.Total != all.Total {`: The two halves must partition the whole: this is what makes paging through a filtered directory trustworthy.
- `empty, err := repo.List(ctx, persondirectory.ListQuery{`: Nothing suspended: "suspended only" is empty, "enabled only" is everyone.
- `oneRow, err := repo.List(ctx, persondirectory.ListQuery{`: The filter must narrow before LIMIT: a one-row page of a two-row filtered set still reports two.
