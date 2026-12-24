# tokevo-services/services/core/internal/handlers/people/teams

## handler.go

Package teams serves the Organization > Teams surface (/v1/admin/active-org/teams/...).

Every route is scoped to the caller's ACTIVE organization, read from the authorized request (R11 forbids reading raw headers). The org is never taken from the body or the path: the gateway authorized the caller against their active org, so acting on any other one would use a decision that was never made.

### `activeOrgID`

activeOrgID reads the caller's active organization from the authorized request. Zero means "no org context", which every handler treats as a 400 rather than falling back to a default org.

### `callerUserID`

callerUserID reads the acting user. Used as the owner of a team they create.

### `Handler`

Handler serves the Teams surface.

It holds organization.Service as well as team.Service because team membership is a SUBSET of org membership: adding someone to a team who is not in the organization would grant team-scope standing to an outsider, and under the Platform -> Organization wall the org roster is the only list an org admin can see anyway.

### `structureContext`

structureContext is everything a teamDTO needs beyond the row: the organization's tree, its kinds, and the two member counts. Built once per request from three queries however many teams are rendered.

### `Handler.loadStructure`

- `if direct, descendants, err := h.teams.MemberCountsForTree(ctx, orgID, sc.tree); err == nil {`: One roster read answers both member columns (direct and across the subtree). A failure here costs those columns, not the page — the list itself is the navigation and must still render.

### `structureContext.dto`

- `d.PathIDs = []uint{t.ID}`: Archived teams are not in the live tree: path is the team alone.

### `structureContext.nested`

nested renders a node and its children recursively (view=tree).

### `requireOrg`

requireOrg resolves the active org or writes a 400 and returns false.

### `Handler.ListTeams`

- `live := list`: The tree is built from LIVE teams only, whatever the archived flag: an archived team renders with itself as its whole path.

### `Handler.CreateTeam`

- `` ParentID *uint `json:"parent_id"` ``: Structure: optional parent and kind. Absent parent is a root; absent kind is the default for that position.
- `owner := req.OwnerUserID`: The creator owns the team unless they nominate someone else, who must already be in the organization.

### `Handler.singleDTO`

singleDTO renders one team with its structure fields. The extra list read is what gives a single-team response its path; it is one indexed query.

### `Handler.UpdateTeam`

- `` KindID *uint `json:"kind_id"` ``: KindID relabels the team. Parent is NOT accepted here; moving is its own route with its own checks.

### `Handler.ListTeamMembers`

- `if c.Query("include_descendants") == "true" {`: include_descendants=true lists the rosters of the team AND every team beneath it; each row's team_id says which team the person came through, so the UI can tell a direct member from a transitive one.

### `Handler.UpsertTeamMember`

- `if ok := h.requireOrgMember(c, orgID, uint(userID64), "c3f2e9d4-1b56-4a70-8e83-5f9c4da27b31"); !ok {`: Team membership is a subset of org membership — see Handler.

### `Handler.TransferTeamOwnership`

- `if ok := h.requireOrgMember(c, orgID, req.UserID, "8ffbe69e-a0bd-45bd-9dd0-33326b769018"); !ok {`: The service confirms the new owner is on the TEAM; this confirms they are still in the ORGANIZATION. Both are needed, and the team roster alone is not enough: a stale team_members row — from data written before the org-removal cascade existed, or from a race between a concurrent removal and this transfer — would otherwise let ownership land on somebody who has left the organization.

### `Handler.memberCount`

memberCount resolves one team's roster size for a single-team response.

These responses used to hardcode 0, which reported every team as empty regardless of its real roster — harmless while no caller read the field, and a trap for the first one that did. Failing to count degrades to 0 rather than failing the write that already succeeded.

### `Handler.requireOrgMember`

requireOrgMember writes a 400 and returns false when userID is not in the organization.

## handler_hierarchy.go

### `Handler.MoveTeam`

- `` ParentID *uint `json:"parent_id"` ``: ParentID nil or 0 makes the team top-level.
