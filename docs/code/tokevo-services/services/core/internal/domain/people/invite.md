# tokevo-services/services/core/internal/domain/people/invite

## invite.go

### `Status`

Status represents the state of an invite request

### `UserRole`

UserRole represents the role assigned based on email or invite

### `InternalEmailDomains`

InternalEmailDomains is the built-in list of email domains that grant the internal role. It is empty: deployments opt in through INTERNAL_EMAIL.

### `DefaultInviteExpiryHours`

DefaultInviteExpiryHours is the fallback expiry applied to approved invites when the admin doesn't specify an ExpiresIn. 14 days is generous enough for normal onboarding while keeping the credential lifetime bounded.

### `InviteRequest`

InviteRequest represents an invite request entity

### `InviteRequest.IsExpired`

IsExpired checks if the invite has expired

### `InviteRequest.IsUsed`

IsUsed checks if the invite has been used

### `InviteRequest.IsValid`

IsValid checks if the invite is valid for use

### `InviteResponse`

InviteResponse represents the API response for an invite

### `InviteRequest.ToResponse`

ToResponse converts an InviteRequest to API response

### `CreateInviteRequest`

CreateInviteRequest represents a request to create an invite

### `ApproveInviteRequest`

ApproveInviteRequest represents a request to approve an invite

### `RejectInviteRequest`

RejectInviteRequest represents a request to reject an invite

### `ListInvitesRequest`

ListInvitesRequest represents query parameters for listing invites

### `ListInvitesResponse`

ListInvitesResponse represents the response for listing invites

### `Repository`

Repository defines the interface for invite data operations

### `IsInternalEmail`

IsInternalEmail checks if the email belongs to an internal domain

## invite_service.go

### `Service`

Service handles invite business logic

### `NewService`

NewService creates a new invite service. baseURL is a provider rather than a captured string because OAUTH_FRONTEND_URL is hot-reloadable: the DI layer injects a config.Runtime() read so invite links follow the current setting without a restart (and this domain package stays config-free).

### `Service.base`

base resolves the current frontend base URL, normalized without a trailing slash. Trimming happens per call because the underlying value can change.

### `generateToken`

generateToken creates a secure random token for invites

### `Service.GetUserRole`

GetUserRole determines the role based on email or invite status

### `Service.CreateRequest`

CreateRequest creates a new invite request

### `Service.Approve`

Approve approves an invite request and generates an invite token

- `expiresIn := req.ExpiresIn`: Default to a 14-day expiry (336h) when admin doesn't specify. The audit flagged "expires_at defaults to never" — an approved invite token that never expires is a long-lived credential we can't easily revoke. 14 days is generous for normal onboarding, short enough to limit blast radius if the email is compromised. Admins can still pass ExpiresIn to override (including a deliberately long horizon for slow rollouts).

### `Service.Reject`

Reject rejects an invite request

### `Service.ValidateToken`

ValidateToken validates an invite token and returns the invite if valid

### `Service.MarkAsUsed`

MarkAsUsed marks an invite as used

### `Service.GetByID`

GetByID retrieves an invite by ID

### `Service.GetByEmail`

GetByEmail retrieves an invite by email

### `Service.List`

List retrieves invites with filters

### `Service.CountPending`

CountPending returns the count of pending invites

### `Service.Delete`

Delete removes an invite request

### `Service.GetBaseURL`

GetBaseURL returns the base URL for invite links

### `Service.HasApprovedInvite`

HasApprovedInvite checks if the given email has an approved invite. Implements the middlewares.InviteChecker interface.
