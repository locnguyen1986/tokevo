# tokevo-services/services/core/internal/domain/people/team: tests

## hierarchy_test.go

### `fixtureTeams`

fixtureTree builds

```text
Engineering (1, department)
├── Platform (2, sub_department)
│   ├── Field Tools (3)
│   └── Basalt (4)
└── Product (5, sub_department)
    └── Jan (6)
Business (7, department)
Overall (8)
```

### `TestTreeRootsChildrenAndDescendants`

- `if got := ids(tr.Roots()); !equalIDs(got, []uint{7, 1, 8}) {`: Business, Engineering, Overall — by name
- `if got := ids(tr.Descendants(1)); !equalIDs(got, []uint{2, 4, 3, 5, 6}) {`: Platform, Basalt, Field Tools, Product, Jan

### `TestTreeTreatsAMissingParentAsARoot`

- `teams := fixtureTeams()[2:3]`: Field Tools alone, parent 2 absent

### `TestValidateMoveEnforcesMaxDepth`

- `teams := []Team{`: A chain 10 -> 11 -> 12 -> 13 (depth 3 at the leaf) plus a two-level subtree 20 -> 21. Moving 20 under 13 would put 21 at depth 5 (six levels), which exceeds MaxDepth; moving 20 under 12 fits exactly.

## service_hierarchy_test.go

### `TestCreateTeamUnderAParentInheritsTheChainAndSuggestsAKind`

- `created, err = svc.CreateTeamWithStructure(context.Background(), 9, 1, CreateTeamInput{Name: "Data", Parent...`: Under a department the suggested kind is sub-department.

### `TestCreateTeamRefusesAParentFromAnotherOrgAndTooDeep`

- `l4, err := svc.CreateTeamWithStructure(context.Background(), 9, 1, CreateTeamInput{Name: "L4", ParentID: up...`: Field Tools is at depth 2; two more levels reach five; a sixth is refused.

### `TestMoveTeamRewritesTheWholeSubtree`

- `moved, err := svc.MoveTeam(context.Background(), 9, 2, uptr(7))`: Platform (2) with Field Tools (3) and Basalt (4) moves under Business (7).

### `TestMoveTeamToTheRootAndNoOpMoves`

- `if _, err := svc.MoveTeam(context.Background(), 9, 6, uptr(0)); err != nil || len(store.moveCalls) != 1 {`: Zero means root too.

### `TestDeleteImpactCountsDistinctPeopleAcrossTheSubtree`

- `add(4, 102)`: Basalt — same person as above

### `TestKindsLifecycle`

- `if _, err := svc.CreateKind(context.Background(), 9, KindKeyTeam, "Crew", "", 5); err != nil {`: Shadowing a system key is allowed (org label wins on resolution).
- `if _, err := svc.UpdateKind(context.Background(), 9, 1, &label, nil, nil); errType(err) != platformerrors.E...`: System kinds are read-only for the org.
- `if _, err := svc.UpdateTeam(context.Background(), 9, 8, nil, nil, kindPtr(k.ID)); err != nil {`: An in-use kind cannot be archived.
- `if _, err := svc.UpdateTeam(context.Background(), 9, 8, nil, nil, kindPtr(k.ID)); errType(err) != platforme...`: An archived kind is no longer assignable.

### `TestUnarchiveReturnsToTheRootWhenTheParentIsGone`

- `if _, err := svc.ArchiveTeam(context.Background(), 9, 6); err != nil {`: Archive Jan (leaf), then archive its parent Product (now childless), then bring Jan back: Product is archived, so Jan comes back at the root.

### `TestUpdateTeamChecksTheKindBeforeSavingTheName`

A change is saved whole or not at all: a kind that cannot be set leaves the name as it was.

### `TestDeleteRefusesWhileAnArchivedChildExists`

An archived sub-team still names its parent through a RESTRICT foreign key, so it blocks the delete before anything is purged. It does not block an archive, which only has to keep live sub-teams visible.

## service_test.go

### `systemKinds`

systemKinds mirrors the three rows the schema seeds: ids 1..3.

### `failingRosterStore`

failUpsertAfter makes the Nth UpsertTeamMember call fail, so the create-time roster write can be broken without touching anything else.

### `fakeOrgMembers`

fakeOrgMembers stands in for the organization roster.

### `fakeOrgMembers.members`

- `members map[uint]bool`: userID -> in the org

### `fakeTransferrer`

fakeTransferrer stands in for auth's atomic transfer-ownership endpoint.

### `TestCreateTeamSeedsOwnerBeforeRoster`

The owner must reach auth BEFORE the roster is written: auth's owner floor (R8) rejects the first member write into a scope with no healthy owner.

### `TestCreateTeamArchivesWhenOwnerGrantFails`

A team that is live but ownerless cannot be fixed by an org admin, so a failed owner seed must not leave one published.

### `TestCreateTeamArchivesWhenTheOwnerRosterWriteFails`

The nastier half of the create window: the RBAC owner grant has ALREADY landed in auth, so a live team here would show an empty roster while its owner holds real standing on it — and a retry with the same name would collide on the slug rather than resuming.

### `TestGetTeamRefusesATeamFromAnotherOrg`

The cross-org check is the security boundary: auth authorized the caller against their OWN org, so core must confirm the team actually sits there.

### `TestUpsertMemberRefusesToRerollTheOwner`

Demoting the owner here would desync core's teams.owner_id from auth's owner assignment.

### `TestDeleteTeamPurgesTheScopeBeforeDropping`

Team ids are reissued by a restored sequence; a surviving assignment would hand the next team the old one's grants.

### `TestMemberCountsIsScopedToTheCallersOrganization`

The list view asks once for every team rather than once per team.

### `TestRemoveUserFromAllTeamsDropsEveryMembership`

Leaving the org must leave its teams too — otherwise the departing user keeps team-scope RBAC grants inside an org they are no longer in.

- `if m, _ := store.GetTeamMembership(context.Background(), other.ID, 8); m == nil {`: The other org's team is untouched — the cascade is org-scoped.
- `if got := len(mirror.removeCalls) - removalsBefore; got != 2 {`: Each removal must reach auth, or the grant outlives the roster row.

### `TestRemoveUserFromAllTeamsRefusesWhenTheyStillOwnATeam`

Removing a team's owner would leave it ownerless, which auth's owner floor refuses — so the org removal is refused up front with a message naming what to transfer, rather than half-processing the teams.

### `TestTransferOwnershipRefusedWithoutTheAtomicPath`

Half a transfer is worse than none: without the atomic path the only alternative is the member mirror, which cannot demote an owner.

### `TestTransferOwnershipUsesOneAtomicCallAndNoMemberMirror`

The regression this replaced: promote-then-demote through the member mirror left TWO owners in auth (SyncTeamMember leaves a current owner untouched and returns success) against one in core. The RBAC side must be exactly one atomic call, and the member mirror must not be involved at all.

- `if len(transferrer.orgs) != 1 || transferrer.orgs[0] != 42 {`: Auth locks the memberships in the team's organization.
- `if len(mirror.ownerCalls) != 1 {`: No extra owner-mirror or role-mirror traffic: auth did both sides.
- `previous, _ := store.GetTeamMembership(context.Background(), created.ID, 7)`: core's roster is brought into line with the demote auth already did.

### `TestTransferOwnershipRefusesANewOwnerWhoLeftTheOrganization`

The invariant lives on the DOMAIN method, not only in the HTTP handler: a stale team roster row must not let ownership land on somebody who has left the organization, whichever caller arrives.

- `svc.SetOrgMembershipReader(&fakeOrgMembers{members: map[uint]bool{7: true}})`: User 8 is on the team roster but no longer on the org roster.

### `TestTransferOwnershipAllowsACurrentOrganizationMember`

Still allowed when they ARE a current org member.

### `TestTransferOwnershipLeavesCoreUntouchedWhenAuthRefuses`

Auth moves first: if it refuses, core must not record a new owner.
