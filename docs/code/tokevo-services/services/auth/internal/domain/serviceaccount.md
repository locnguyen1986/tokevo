# tokevo-services/services/auth/internal/domain/serviceaccount

## serviceaccount.go

Package serviceaccount is the agent entity: a service account an organization owns (owner-scoped ownership and agent attributes).

An agent outlives the person who created it. It is owned by its organization, optionally inside one team, and that container is fixed at creation. It authenticates only through inference API keys it holds; the keys resolve to the account's backing principal (users.principal_kind = 'service'), which has no membership and no role, so it is never a person in any list and never an owner.

The package is pure: no HTTP, no SQL (R1).

### `PublicIDPrefix`

PublicIDPrefix marks an agent's public id. The Agents page routes on it: /agents/sa_… is a managed agent, anything else is a personal-key label.

### `PrincipalIssuer`

PrincipalIssuer is the issuer recorded on the backing users row. No identity provider uses it, so no sign-in can resolve to the row.

### `MaxDescriptionRunes`

MaxDescriptionRunes bounds the free-text purpose.

### `MaxActiveKeys`

MaxActiveKeys bounds the live keys one agent may hold. Two is the rotation case; the headroom covers staged rollouts.

### `PermManage`

PermManage is the org-scope permission (owner and admin) that manages every agent of the organization, organization-owned ones included.

### `PermTeamManage`

PermTeamManage is the team-scope permission (the team's owner and admin) that manages the agents that team owns, and only those.

### `PermView`

PermView lets a member see the agent list (names, owner, status). Key names and costs need more.

### `ErrOrgAgentNotPermitted`

ErrOrgAgentNotPermitted refuses an organization-owned agent to anyone below organization owner or admin.

### `ErrTeamAgentNotPermitted`

ErrTeamAgentNotPermitted refuses a team-owned agent to anyone who is neither an owner or admin of that team nor an organization owner or admin.

### `Authority`

Authority is what one caller may do with the agents of their active organization. Authority follows the agent's owner, which is fixed at creation:

```text
organization-owned agent  -> org owner/admin (org.agents.manage)
agent owned by team T     -> org owner/admin, or an owner/admin OF T
                             (team.admin at T, the exact team; a parent
                             team's admins get nothing)
```

Viewing the list is separate (PermView, every member).

### `Authority.Organization`

Organization: the caller holds org.agents.manage in the active org.

### `Authority.Teams`

Teams: the teams of the active org where the caller holds team.admin.

### `Authority.CanCreateIn`

CanCreateIn reports whether the caller may create an agent owned by teamID (0 = the organization itself).

### `Authority.CanManage`

CanManage reports whether the caller may change acct, its keys or its lifecycle, or read its key list and audit trail.

### `Authority.Any`

Any reports whether the caller may create an agent anywhere.

### `Authority.Refusal`

Refusal is the error for a create or manage attempt on an agent owned by teamID that the caller may not make, or nil when it is allowed.

### `Account`

Account is one agent as stored. Read models add counts.

### `Account.CaptureMode`

CaptureMode is the agent's data-capture ceiling. It can only lower the organization's capture decision for this agent's keys.

### `Account.Status`

Status is the single state the UI shows.

### `NormalizeName`

NormalizeName lower-cases and validates an agent name.

### `NormalizeDescription`

NormalizeDescription trims and bounds the purpose text.

### `NormalizeCaptureMode`

NormalizeCaptureMode validates a requested capture ceiling. Empty is inherit, the default.

### `NewPublicID`

NewPublicID returns a fresh sa_… id.

### `ValidPublicID`

ValidPublicID reports whether s has the sa_… shape.
