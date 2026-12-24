# tokevo-services/services/auth/internal/domain/invite

## invite.go

Package invite owns the invite-request lifecycle in Auth.

The table is `tokevo_auth.invite_requests`. It holds two kinds of row: platform access requests, and organization invitations, which name their organization.

### `Status`

Status enumerates the persistable invite states. Mirrors the legacy Core strings so a future backfill is a column-for-column copy.

### `Status.IsValid`

IsValid reports whether s is a known status.

### `DefaultExpiry`

DefaultExpiry is the time-to-validate window applied when an invite is approved without an explicit expiry. Two weeks balances email latency with token-leak blast radius.

### `ErrInvalidEmail`

Errors returned by the package. The HTTP layer maps these to status codes.

### `Role`

Role is the organization role an invitation confers on acceptance.

'owner' is deliberately not a member of this set. Ownership moves only through auth's atomic transfer-ownership endpoint, which promotes and demotes inside one transaction so the owner floor is never momentarily empty; an invitation that could mint a second owner would defeat that.

### `Role.IsValid`

IsValid reports whether r is a role an invitation may confer.

### `Invite`

Invite is one row of tokevo_auth.invite_requests.

### `Invite.OrganizationID`

OrganizationID is set when this row is an invitation INTO an organization rather than a request for platform access. Nil keeps the pre-existing access-request behaviour untouched.

### `Invite.RoleName`

RoleName is the org role acceptance confers. Meaningless (and left at its 'member' default) on a platform access request.

### `Invite.InvitedByUserID`

InvitedByUserID is the org admin who issued the invitation. Nil on a self-submitted access request, and cleared if that account is deleted.

### `EmailSender`

EmailSender is supplied by infrastructure. Delivery failure never erases the invitation; its persisted state lets the organizer retry the same link.

### `Invite.IsOrganizationInvite`

IsOrganizationInvite reports whether this row invites into an organization.

### `CreateRequestInput`

CreateRequestInput is the validated payload for the public submission endpoint.

### `ApproveInput`

ApproveInput captures optional admin notes when approving an invite. The reviewer id is provided separately by the handler from the auth context.

### `RejectInput`

RejectInput captures optional notes when rejecting an invite.

### `CreateOrgInviteInput`

CreateOrgInviteInput is the validated payload for inviting an address into an organization. Unlike a platform access request — which the prospective user submits and an admin approves — this is issued BY an org admin and is therefore born approved: there is nobody left to approve it.

### `ErrInvalidRole`

Errors specific to the organization-invite lifecycle.

### `CreateOrgInviteInput.Validate`

Validate normalises and validates the CreateOrgInviteInput. An empty role defaults to member — the least-privileged choice, so a caller that omits it cannot accidentally hand out admin.

### `NormalizeEmail`

NormalizeEmail trims whitespace, lowercases, and validates the address.

- `if parsed, err := mail.ParseAddress(value); err != nil || parsed.Address != value {`: The value is compared with the account's address later, so a form with a display name ("Ann \<ann@example.com>") would never match anyone.

### `CreateRequestInput.Validate`

Validate normalises and validates the CreateRequestInput.
