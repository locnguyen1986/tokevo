# tokevo-services/services/core/internal/domain/people/team

## hierarchy.go

### `MaxDepth`

MaxDepth is how many levels a structure may have: a root and up to four ancestors beneath it (ck_teams_max_depth). Five is what Linear allows on its deepest plan and more than any customer has asked for; the constant is here so the domain answers with a clear 400 before Postgres answers with a CHECK violation.

### `Kind`

Kind is the table-driven label a team carries. A kind with a nil OrganizationID is a system kind every organization sees; one with an organization id belongs to that organization alone.

Kind is descriptive only. It decides a badge and a default grouping level in Insights, never authorization, attribution or where a team may sit.

### `Kind.IsSystem`

IsSystem reports whether the kind is one of the seeded, org-independent ones.

### `KindKeyDepartment`

The three system kind keys seeded by the schema. KindKeyTeam is what every pre-existing team was backfilled to and what a new team without an explicit kind gets.

### `ValidateKindKey`

ValidateKindKey checks an organization-defined kind key against the CHECK constraint in the schema so the caller gets a 400 and not a 500.

### `ValidateKindLabel`

ValidateKindLabel bounds the human-readable label.

### `SuggestedChildKindKey`

SuggestedChildKindKey is the default kind the UI proposes for a new team under a parent of the given kind. A department's child is usually a sub-department; anything else's child is usually a team. It is a hint the admin may override — nothing enforces it.

### `Node`

Node is a team placed in its organization's tree with the derived facts the API and the UI need: its path from the root, its children, and the members of everything beneath it.

### `Tree`

Tree is an organization's teams indexed for hierarchy questions. Build it from ListTeams once per request; every question it answers is then a map lookup, so the handlers never ask the database "who is under X" per row.

### `NewTree`

NewTree indexes the teams. A team whose parent is missing from the list (archived, or filtered out by the caller) is treated as a root so the tree never loses a node; the service keeps that from happening for live data by refusing to archive a parent with live children.

### `Tree.Roots`

Roots returns the top-level nodes, sorted by name.

### `Tree.Node`

Node returns the node for a team id, or nil.

### `Tree.Children`

Children returns the direct children of id, sorted by name.

### `Tree.Descendants`

Descendants returns every team beneath id, depth-first, EXCLUDING id itself.

### `Tree.SubtreeIDs`

SubtreeIDs returns id followed by every descendant id — the set a "team and its sub-teams" read filters on.

### `Tree.Ancestors`

Ancestors returns the path from the root down to id's parent, using the tree rather than the stored ancestor_ids so a freshly built tree and the column can be checked against each other in tests.

### `Tree.Depth`

Depth is the number of ancestors above id: 0 for a root.

### `Tree.PathNames`

PathNames returns the names from the root to id inclusive.

### `Tree.PathIDs`

PathIDs returns the ids from the root to id inclusive.

### `Tree.PathSlug`

PathSlug joins the slugs from the root to id with "/": the spelling the CLI accepts for --team and the API-key picker shows under a name.

### `Tree.IsDescendant`

IsDescendant reports whether candidate sits anywhere beneath ancestor.

### `Tree.SubtreeHeight`

SubtreeHeight is the number of levels in id's subtree counting id itself: 1 for a leaf. Used to check that a move keeps the deepest descendant within MaxDepth.

### `Tree.ResolveBySlugPath`

ResolveBySlugPath finds a team by its "/"-separated slug path ("engineering/platform/infra"). Exact from the root; returns nil when no team sits at that path.

### `Tree.ValidateMove`

ValidateMove checks that team may be placed under newParent (nil = root): same organization, not itself, not one of its own descendants, and the resulting depth of its deepest descendant still within MaxDepth. It returns the ancestor ids the moved team would carry.

- `if len(ancestors)+t.SubtreeHeight(teamID) > MaxDepth {`: len(ancestors) is the new parent's level counted from 1 (PathIDs includes the parent itself); SubtreeHeight counts the moved team as 1. Their sum is the level of the deepest team after the move, so exactly MaxDepth passes and MaxDepth+1 is refused (TestValidateMoveEnforcesMaxDepth).

## service.go

### `Service`

Service is the team business layer. Every method is scoped by an organization id supplied by the caller (handlers resolve it from the authorized request, never from the body), so a team can only ever be reached through the org that owns it.

### `Service.SetOrgMembershipReader`

SetOrgMembershipReader wires the org-roster check. Set after construction because organization.Service and team.Service reference each other (the org service holds this one as its team-membership purger), which a constructor argument would turn into a cycle.

### `Service.SetOwnershipTransferrer`

SetOwnershipTransferrer wires the atomic owner-transfer path. Injected after construction (as organization.Service does) because it depends on the RBAC admin client, which is not always configured.

### `NewPublicID`

NewPublicID mints a prefixed public id, matching organization.NewPublicID.

### `Service.Membership`

Membership returns the user's membership of the team, or nil when they are not on it. It answers a containment question only — the caller decides what membership entitles them to.

### `Service.ListTeamsForUser`

ListTeamsForUser returns the organization's live teams the user belongs to, with their role in each. Member-facing surfaces (the analytics team picker) use this instead of the admin roster: a member sees their own teams, not the organization's.

### `Service.ListTeams`

ListTeams returns the organization's teams.

### `Service.MemberCounts`

MemberCounts returns member counts keyed by team id, in one query.

Scoped by the caller's organization: it counts only teams the org owns, so a caller cannot probe another org's team sizes by id.

### `Service.GetTeam`

GetTeam resolves a team and confirms it belongs to organizationID.

The ownership check is the security boundary for every team route: auth authorizes at ('team', id) via the owning org's admin standing, which means the caller's ORG is what was checked. If core did not re-check that the team actually sits in that org, an admin of org A could name a team id from org B and be authorized against their own org while acting on someone else's team.

### `Service.CreateTeam`

CreateTeam creates a team owned by ownerUserID and seeds that owner's team-scope RBAC assignment.

Owner-first ordering is deliberate and mirrors organizations: the auth-side owner floor (R8) rejects the first member write into a scope that has no healthy owner, so the owner has to land before anything else. A team left live with no owner is the state an org admin cannot fix without platform surgery, so a failed owner seed archives the row rather than publishing it.

### `Service.createTeam`

createTeam is the shared body of CreateTeam and CreateTeamWithStructure; decorate sets the hierarchy fields on the row before it is written.

- `if err := s.store.UpsertTeamMember(ctx, &Member{`: The owner is a member of their own team. Recorded after the RBAC owner seed so the roster never shows a member the authoritative store has not granted.

  This write has its own failure path rather than sharing the one above, because the state it can leave behind is worse: the owner already HOLDS the RBAC grant, so a live team here would show an empty roster while its owner has real standing on it — and a retry with the same name would then collide on uq_teams_org_slug instead of resuming. Archiving closes both: the half-made team is not live, and the partial unique index frees its slug for the retry.

### `Service.archiveFailedCreate`

archiveFailedCreate takes a half-created team out of circulation.

Best effort by construction: the caller is already returning an error, and failing to archive must not mask it. The log line is the operator's signal that a team row needs attention.

### `Service.UpdateTeam`

UpdateTeam renames or re-describes a team.

### `Service.DeleteTeam`

DeleteTeam removes a team and purges its RBAC scope.

The purge is not optional cleanup. Team ids come from a sequence that a restored or re-seeded database can reissue; a surviving assignment at ('team', 7) would silently grant the next team 7 whatever the old one's members held. Purge first, then delete: if the purge fails the team stays and the operation is retryable, whereas deleting first would strand grants with nothing left to name them.

- `if err := s.refuseIfChildren(ctx, organizationID, t.ID, "delete", true); err != nil {`: A parent cannot go while it has sub-teams, archived ones included: parent_team_id is ON DELETE RESTRICT, and refusing here names the children instead of surfacing a foreign-key error after the RBAC purge already ran.

### `Service.ListMembers`

ListMembers returns the team's roster with identity fields attached.

### `Service.UpsertMember`

UpsertMember adds a user to the team or changes their role.

The user must already belong to the organization — that check is the caller's (handlers hold the org membership port). Owner is not assignable here; see Role.IsAssignable.

- `if t.OwnerID != nil && *t.OwnerID == userID {`: Demoting the owner through the member API would leave core's teams.owner_id pointing at someone auth no longer records as owner. Ownership moves through TransferOwnership, which writes both.
- `if err := s.mirror.MirrorTeamRole(ctx, t.ID, userID, organizationID, string(role)); err != nil {`: RBAC first: a roster row the authoritative store has not granted is a member the gateway will refuse, which reads as a broken team rather than a failed write.

### `Service.RemoveMember`

RemoveMember drops a user from the team.

Refusing to remove the owner is core's local guard; auth's owner floor (R8) is the authoritative one and would answer 409 anyway. Checking here turns that into a clear 400 before a cross-service round trip.

### `Service.RemoveUserFromAllTeams`

RemoveUserFromAllTeams drops a user from every team in the organization.

Called when they leave the org, because team membership is a subset of org membership: leaving the org must shrink the subset too, or the departing user keeps team roster rows and — the part that matters — their team-scope RBAC grants inside an org they no longer belong to.

Ownership is the one case this cannot resolve on its own. Removing a team's owner would leave it ownerless, and auth's owner floor (R8) refuses that, so those teams are reported instead of silently half-processed: the org member's removal fails with a message naming what needs transferring first.

- `if err := s.mirror.MirrorTeamMemberRemoval(ctx, t.ID, userID); err != nil {`: RBAC first, then the roster — the same order UpsertMember uses, so a failure never leaves a grant without a roster row to explain it.

### `Service.TransferOwnership`

TransferOwnership moves ownership to another member of the team.

The RBAC side is ONE call, not two. Doing it as promote-then-demote through the member mirror looks right and is not: auth's SyncTeamMember leaves a current owner untouched and returns success, so the demote silently no-ops and the team ends up with two owners in auth and one in core. The transfer endpoint does both sides in a single transaction (see infra/auth.TeamOwnershipTransferrer).

Auth moves first. If it succeeds and core then fails, the operation is retryable and the authoritative store is already correct; the reverse order would leave core pointing at an owner auth never granted. The new owner must already be a member — promoting a non-member would grant team standing to somebody the roster never showed.

- `if s.orgMembers != nil {`: The team roster alone is not enough. A stale team_members row — written before the org-leave cascade existed, or racing a concurrent removal — would otherwise let ownership land on somebody who has left the organization. The handler checks this too; keeping it here means the guarantee does not depend on which caller arrives.
- `return nil, validationError(ctx,`: Refusing beats performing half a transfer. Without the atomic path the only alternative is the member mirror, which cannot demote an owner and would desync the two stores.
- `actor := uint(0)`: grantedBy is the AUDIT ACTOR — auth records it as who performed the transfer (rbac_admin_ext.go: ActorID). Passing newOwnerUserID made every transfer say the RECIPIENT did it, so when org admin X hands team ownership from A to B, the durable record names B. An audit trail that attributes an action to the person it was done FOR is worse than one that says nothing, because it reads as authoritative.

  Taken from the signed principal, which is the only trustworthy answer available here. When there is none — an internal caller with no authenticated request — 0 is passed deliberately: "unknown actor" is legible, an affirmative wrong name is not.
- `if previousOwner != 0 && previousOwner != newOwnerUserID {`: Auth already demoted the previous owner as part of the transfer transaction; this only brings core's roster into line with it. No mirror call — re-reporting the demotion through the member path would hit the leave-the-owner-alone branch and achieve nothing.

## service_hierarchy.go

### `CreateTeamInput`

CreateTeamInput is what a structure-aware create carries beyond the name. ParentID nil is a root; KindID 0 resolves to the system "team" kind (or, when a parent is given, to SuggestedChildKindKey of the parent's kind).

### `DeleteImpact`

DeleteImpact is what deleting a team would touch. The handler serves it before the destructive call so the dialog can list it; the destructive call re-checks Children and refuses on its own.

### `DeleteImpact.Children`

Children includes archived sub-teams: they still name this team as their parent, so they block the delete like live ones.

### `DeleteImpact.AttributedKeysUnknown`

AttributedKeysUnknown is always true today: API keys live in auth and core does not count them. The UI says so rather than showing 0.

### `Service.LoadTree`

LoadTree indexes the organization's live teams.

### `Service.resolveKind`

resolveKind turns the caller's kind nomination into a kind the organization may use: 0 means the default, anything else must be a live system kind or one of the organization's own.

- `return nil, validationError(ctx, "no default team kind is configured", "d3e4f5a6-b7c8-4d9e-8f0a-1b2c3d4e5f60")`: The system rows are seeded by the schema; missing them is a broken deployment, not a caller mistake.

### `Service.CreateTeamWithStructure`

CreateTeamWithStructure creates a team under an optional parent with a kind. Same owner-first ordering and failure handling as CreateTeam; the hierarchy checks run first so a refused placement never seeds RBAC.

### `Service.MoveTeam`

MoveTeam places a team (and its whole subtree) under newParent, or at the root when newParent is nil. Refuses cycles, cross-organization parents, archived parents and anything deeper than MaxDepth. Attribution is untouched: every key and usage row still names the same team id; only what the team's usage rolls into changes, from the next read on.

### `Service.moveTeam`

moveTeam is MoveTeam under the tree lock.

- `byTeam := map[uint][]uint{t.ID: newAncestors}`: Rewrite the moved team's chain and, beneath it, every descendant's: each descendant's new chain is the new prefix followed by the part of its old chain below the moved team.

### `Service.ArchiveTeam`

ArchiveTeam hides a team. Refused while it has live sub-teams, because an archived parent would leave them orphaned in every tree read.

### `Service.UnarchiveTeam`

UnarchiveTeam brings a team back under its parent, with the chain the parent has NOW: the parent may have moved while the team was archived, and a move rewrites live teams only. The team returns at the root when its parent is archived or gone, so it is never re-attached to an invisible node, and when its old place would be deeper than MaxDepth, because an archived team cannot be moved out of the way first.

### `Service.DeleteImpact`

DeleteImpact reports what a delete would touch, without touching anything.

### `Service.subTeams`

subTeams lists the direct sub-teams of a team, sorted by name.

### `Service.refuseIfChildren`

refuseIfChildren is the shared guard for delete and archive. Archiving only has to keep live sub-teams visible; deleting also has to count the archived ones, whose parent_team_id is the same RESTRICT foreign key.

### `Service.SubtreeIDs`

SubtreeIDs returns the team and every live team beneath it — the set an "include sub-teams" analytics read filters on. The team must be in the organization; an archived team resolves to just itself.

### `Service.ListMembersIncludingDescendants`

ListMembersIncludingDescendants returns the rosters of the team and every team beneath it. A person on two of those teams appears once per team, each row naming the team it came through (Member.TeamID); the caller collapses by user when it wants distinct people.

### `Service.MemberCountsForTree`

MemberCountsForTree returns both counts the Teams page shows — direct members per team and distinct people across each team's subtree — from ONE roster read. The list endpoint used to issue a grouped count for the direct number and would have needed a second scan for the subtree number; reading the org's rosters once (one indexed query, a few hundred rows at most) and folding in Go answers both. When no team has a parent the fold is skipped: the two numbers are the same by definition.

### `Service.ListKinds`

ListKinds returns the kinds the organization may label a team with.

### `Service.CreateKind`

CreateKind adds an organization-defined label.

### `Service.getOrgKind`

getOrgKind resolves a kind the organization OWNS (system kinds are read-only).

### `Service.UpdateKind`

UpdateKind relabels an organization-defined kind.

### `Service.ArchiveKind`

ArchiveKind retires an organization-defined kind that no live team uses.

## team.go

Package team owns an organization's teams — a named subset of one org's members.

A team here is a grouping of members, not a work-tracking container: it exists so an org admin can attribute spend and hand out access by group rather than one user at a time.

Core owns the entity; tokevo-auth owns what a team role may DO (auth seeds the team-scope vocabulary, and R7 makes auth the single RBAC store). The split is exactly the one organizations already use.

### `MaxNameLength`

MaxNameLength / MaxDescriptionLength mirror the column widths in the schema so a too-long value is a 400 from the domain rather than a 500 from Postgres.

### `Role`

Role is a team-scope role. The three ranks mirror the system roles seeded at team scope by the schema, and the CHECK constraint on team_members.role.

### `Role.IsValid`

IsValid reports whether the role is one of the three team-scope ranks.

### `Role.IsAssignable`

IsAssignable reports whether the role may be set through the member API.

Owner is deliberately excluded. Ownership moves through the transfer path so core's teams.owner_id and auth's owner assignment change together; a plain member upsert that could mint a second owner would put the two out of step and give the owner floor (R8) two answers.

- `}`: values not listed above need no handling here

### `Team`

Team is an organization's named group of members.

### `Team.OwnerID`

OwnerID is the team's single owner. Nil means the team is ORPHANED — its owner's account was deleted (the FK is ON DELETE SET NULL) — and an org admin can reassign one.

### `Team.ParentID`

ParentID places the team under another team of the same organization. Nil is a root. KindID names the table-driven label the team carries; AncestorIDs is the materialized root-first chain of ancestors, excluding the team itself, so len(AncestorIDs) is the depth. The service writes both parent and ancestors in one transaction (Store.SetTeamParent).

### `Team.Depth`

Depth is how many ancestors sit above the team: 0 for a root.

### `Team.IsArchived`

IsArchived reports whether the team is soft-archived.

### `Member`

Member is one user's membership of one team.

### `MemberView`

MemberView pairs a membership with the identity fields the roster UI needs, so listing a team's members does not require a second round trip per user.

### `UserTeam`

UserTeam is a team together with the role one user holds in it — the shape "which teams am I on" answers with, so a member-facing picker does not need a roster read per team.

### `validationError`

validationError and notFoundError keep R4's stable-UUID discipline in one place: each call site names its own id, so a report from the field points at exactly one line.

### `Slugify`

Slugify derives a URL-safe slug from a team name. Teams are unique by (organization_id, slug), so this is what decides collisions — two names that differ only in punctuation or case are the same team.

### `ValidateName`

ValidateName checks a team name and returns the slug it will be stored under. A name that slugifies to nothing (punctuation or emoji only) is rejected here rather than colliding on an empty slug in the database.

### `ValidateDescription`

ValidateDescription bounds the free-text description.

### `Store`

Store is the persistence port for teams. No HTTP or DB types cross it (R1).

### `Store.ListTeamsForUser`

ListTeamsForUser returns the organization's live (non-archived) teams the user is a member of, with their role in each.

### `Store.CountMembersByTeam`

CountMembersByTeam returns member counts for many teams in ONE grouped query. The list view needs a count per team; asking per team turned the Teams page into N+1 round trips that grew with the org.

### `Store.SetTeamParent`

SetTeamParent re-parents one team and rewrites the ancestor chain of every team in ancestorsByTeam, in ONE transaction. The map always contains the moved team itself and each of its descendants, so a subtree can never be left half-moved.

### `Store.WithTreeLock`

WithTreeLock runs fn in one transaction that holds the organization's team-tree lock, so what fn reads of the tree is still true when it writes. fn uses the store it is given, not the outer one.

### `Store.CountDistinctMembers`

CountDistinctMembers counts the DISTINCT live users on any of the teams, so a department's "people including sub-teams" does not double-count someone who is on two of its teams.

### `Store.ListTeamMembersMany`

ListTeamMembersMany returns the rosters of many teams in one query; each row carries its TeamID so the caller can say which team a transitive member came through.

### `Store.ListKinds`

ListKinds returns the system kinds plus the organization's own, live ones, ordered by sort_order then label.

### `Store.CountTeamsWithKind`

CountTeamsWithKind reports how many live teams carry the kind, so an in-use kind cannot be archived out from under them.

### `RBACMirror`

RBACMirror reports team membership changes to the auth service — the single writer of RBAC state — which derives the team-scope assignment (replace-at-scope, owner-floor guarded). The live implementation enqueues auth-sync outbox events; tests pass a stub.

Mirrors organization.RBACMirror deliberately: same contract, same failure semantics, so the two membership paths behave alike.

### `RBACMirror.PurgeScope`

PurgeScope drops every assignment at a deleted team's scope. Called on delete so a recycled scope id cannot inherit the old team's grants.

### `OrgMembershipReader`

OrgMembershipReader answers "is this user still in the organization?".

Team membership is a subset of org membership, so both the add and the ownership-transfer paths need that answer. The handler checks it too, but the invariant belongs on the domain method: a future caller — a job, the CLI, an admin tool — that reaches TransferOwnership directly must not be able to skip it.

Deliberately primitive in and out so the team package does not depend on the organization package. Nil is valid (tests, unwired environments) and the service then falls back to the team-roster check alone.

### `OwnershipTransferrer`

OwnershipTransferrer moves the team-scope owner role atomically.

Ownership deliberately does NOT travel RBACMirror. The owner floor (R8) refuses demote-then-promote, and promote-then-demote through the member path is worse than it looks: auth's SyncTeamMember leaves a current owner untouched and returns SUCCESS, so the demote silently does nothing and the two stores drift — core showing one owner, auth holding two. Auth's transfer endpoint does both sides in one transaction.

Nil is a valid value: deployments without the RBAC admin client wired fall back to refusing transfers rather than performing a half of one.

### `OwnershipTransferrer.TransferTeamOwnership`

organizationID is the team's organization: auth locks both members' memberships there and refuses a recipient disabled in it.
