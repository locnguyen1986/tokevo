# tokevo-services/services/core/internal/infra/database/repository/people/teamrepo

## hierarchy.go

### `PostgresRepository.WithTreeLock`

WithTreeLock serializes changes to one organization's team tree.

### `PostgresRepository.SetTeamParent`

SetTeamParent re-parents a team and rewrites the ancestor chain of its whole subtree in one transaction. The rows are locked FOR UPDATE first so two concurrent moves of overlapping subtrees serialize instead of interleaving their ancestor rewrites.

### `ancestorsToRow`

ancestorsToRow encodes the chain as a bigint[]; pq.Int64Array is a driver.Valuer, which a plain []int64 is not.

### `PostgresRepository.CountDistinctMembers`

CountDistinctMembers counts distinct live users across the teams.

### `PostgresRepository.ListTeamMembersMany`

ListTeamMembersMany is ListTeamMembers over several teams at once.

### `PostgresRepository.GetKindByKey`

GetKindByKey resolves a key against the organization's own kinds first, then the system ones, so an organization may shadow a system label.

## repository.go

Package teamrepo persists organization teams.

### `PostgresRepository.GetTeamByID`

GetTeamByID returns (nil, nil) when no such row exists. "Not found" is a domain decision here — the service turns it into a 404 only after checking the team's organization, so that a team in another org is indistinguishable from one that does not exist.

### `PostgresRepository.CreateTeam`

CreateTeam inserts the row and copies the assigned id back onto the domain value — the service needs it immediately to seed the RBAC owner grant.

### `PostgresRepository.DeleteTeam`

DeleteTeam removes the team. team_members rows go with it through the FK's ON DELETE CASCADE; the RBAC assignments are purged separately by the service before this runs.

### `PostgresRepository.ListTeamMembers`

ListTeamMembers joins users so the roster carries identity in one query rather than N lookups from the handler.

An INNER JOIN is correct here: team_members.user_id is ON DELETE CASCADE, so a row without a live user cannot persist, and excluding soft-deleted users matches every other roster in the product (a deactivated account is not a member anyone can act on).

### `PostgresRepository.ListTeamsForUser`

ListTeamsForUser joins the roster to the team rows once, so the member-facing picker is one round trip rather than a roster read per team.

### `PostgresRepository.GetTeamMembership`

GetTeamMembership returns (nil, nil) when the user is not on the team.

### `PostgresRepository.UpsertTeamMember`

UpsertTeamMember inserts or re-roles a membership, keyed on the (team_id, user_id) unique index so a concurrent add cannot duplicate a row.

The re-role path carries the existing primary key, and that is safe rather than an oversight. A pkey conflict would only escape the ON CONFLICT arbiter if it named a DIFFERENT row than the arbiter match — but the service reads the existing member by (team_id, user_id) and copies that row's id, so the two always identify the same row and DO UPDATE resolves it. Carrying the id also avoids burning a sequence value on every re-role, which dropping it would do: nextval is evaluated before the conflict is detected.

### `PostgresRepository.CountMembersByTeam`

CountMembersByTeam counts members for many teams at once. One grouped query replaces the per-team roster reads the list view used to issue.
