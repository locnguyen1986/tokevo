# tokevo-services/services/core/internal/infra/database/repository/people/teamrepo: tests

## hierarchy_pg_test.go

### `TestHierarchyAgainstPostgres`

The hierarchy behaviour that only Postgres can demonstrate: the sibling unique index, SetTeamParent's single transaction over a subtree, and DISTINCT member counting across teams.

- `mk("Infra", "infra", &business.ID, []uint{business.ID})`: Same slug under a different parent is fine.
- `dup := &team.Team{PublicID: "team_h_dup", OrganizationID: orgID, Name: "Infra", Slug: "infra", KindID: kind...`: Same slug under the same parent is not.
- `got, err := repo.GetTeamByID(ctx, infra.ID)`: Round-trip of the array column.
- `if err := repo.SetTeamParent(ctx, platform.ID, &business.ID, map[uint][]uint{`: Move Platform (with Infra) under Business in one transaction.
- `if err := repo.SetTeamParent(ctx, platform.ID, nil, map[uint][]uint{platform.ID: {}, infra.ID: {platform.ID...`: Back to the root.
- `for _, id := range []uint{platform.ID, infra.ID} {`: Distinct members across two teams: one person on both counts once.
- `kinds, err := repo.ListKinds(ctx, orgID, false)`: Kinds: system rows visible, an org row scoped, shadowing resolves to the org's.

### `TestConcurrentOppositeMovesPostgres`

Two opposite moves at once cannot both pass the check for a cycle.

## repository_pg_test.go

These tests run against a REAL Postgres, because the behaviour they cover is the database's, not the repository's: the ON CONFLICT arbiter on UpsertTeamMember and the partial unique index on teams.

The in-memory fakeStore the domain tests use is a plain map with no constraint enforcement, so it cannot observe either. This closes that blind spot.

Gated on TOKEVO_CORE_TEST_DB_DSN so `go test ./...` needs no infrastructure, mirroring auth's testdb_test.go. Each run gets a throwaway schema with the real migrations applied, dropped on cleanup, so repeats never collide.

```text
TOKEVO_CORE_TEST_DB_DSN=postgres://tokevo:pass@localhost:5432/tokevo_db?sslmode=disable
```

### `seedOrgAndUser`

seedOrgAndUser creates the rows teams reference by foreign key.

- `` if err := db.Exec(`INSERT INTO users (issuer, subject, email, name) ``: users is keyed by (issuer, subject) — it has no public_id.

### `TestUpsertTeamMemberRerolesInPlaceAgainstPostgres`

A path that was untested: re-roling an existing member carries the row's primary key into an INSERT whose ON CONFLICT arbiter is (team_id, user_id). That is safe because both identify the SAME row — but only a real database can demonstrate it.

- `for _, role := range []team.Role{team.RoleMember, team.RoleAdmin, team.RoleMember, team.RoleAdmin} {`: Re-role repeatedly, carrying the primary key back in exactly as team.Service.UpsertMember does.

### `TestArchivedTeamReleasesItsSlugAgainstPostgres`

The partial index is what lets CreateTeam archive a half-made team and still let the caller retry with the same name.

- `dupe := &team.Team{PublicID: "team_pg2", OrganizationID: orgID, Name: "Platform", Slug: "platform", KindID:...`: While it is live, the slug is taken.
- `if err := repo.SetTeamArchived(ctx, first.ID, true); err != nil {`: Archived, it is not.

### `TestCountMembersByTeamAgainstPostgres`

CountMembersByTeam replaced an N+1; it must still return one entry per team and omit teams with no members rather than inventing a zero row.

### `TestListTeamsForUserAgainstPostgres`

ListTeamsForUser is a join the fakeStore cannot exercise: it must return only live teams of the given org the user is on, with the role from the roster row, and nothing from other orgs or archived teams.

- `if got[0].Name != "Admin Here" || got[0].Role != team.RoleAdmin {`: Ordered by name: "Admin Here" then "Mine".

### `systemTeamKind`

systemTeamKind resolves the "team" kind the schema seeds; teams.kind_id is NOT NULL, so every row the tests insert needs one.
