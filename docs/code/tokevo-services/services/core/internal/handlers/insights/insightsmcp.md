# tokevo-services/services/core/internal/handlers/insights/insightsmcp

## activity.go

### `Route.readActivity`

- `delegated := ar.Permission == rbac.PermOrgAdmin && ar.Scope.Kind == contract.ScopeOrg && (ar.Scope.ID == 0 ...`: The gateway sends no scope id on an active-org route: auth decided the permission for the caller's active organization, orgID.

## handler.go

### `Input.UserEmailGiven`

UserEmailGiven records that the call carried user_email at all, so a supplied blank value is told apart from omission (UnmarshalJSON).

### `toolErrorCode`

- `if errors.Is(err, insightsummary.ErrNoPrompts) {`: A request-derived session no prompt will reach: the same code the analytics route answers, never a retryable outage.

### `Input.UnmarshalJSON`

UnmarshalJSON decodes tool arguments and records whether user_email was present: for a person's OAuth grant an omitted email means "the grant's account", while a supplied one, blank included, must match it.

### `inputSchema`

inputSchema is a tool's input schema. A person's tools take the caller's email as an optional check. A service token's take none: as its agent it reads the organization (its default) or one member; acting for the member its caller names in X-Tokevo-User-Email, "self" is that member (the default).

- `required := []string{}`: user_email is optional: a person's OAuth grant already names the caller, so a standard MCP client need not repeat it.

### `Route.serve`

- `if authorized.Principal.Email != "" || ginContext.GetHeader(grantaccess.EmailHeader) != "" || actFor != "" {`: A service token acts as its organization, never a person: it carries no email and may not assert one.
- `if !grant.ActsFor(actFor) || ginContext.GetHeader(grantaccess.EmailHeader) != "" || grantaccess.NormalizeEm...`: Acting for a member by their delegation: the header names that member's account, and no email may ride along.
- `if !grant.NamedBy(ginContext.GetHeader(grantaccess.EmailHeader)) || !grant.AliasConsistent() || grantaccess...`: Acting for a member, the header names that member: their own address, or the identity-domain alias auth resolved it from.
- `ginContext.JSON(http.StatusForbidden, gin.H{"code": "email_mismatch"})`: A person's OAuth grant already names its account: a standard MCP client sends no email header. One it does send, blank included, must still match.

## observability.go

### `observeProtocol`

Wrap SDK dispatch, including unknown tools and schema validation. Never emit SDK errors: validation errors can contain the caller's argument values.

### `protocolObservation.finish`

Exactly one protocol record for each POST reaching core, including messages the SDK rejects before receiving middleware runs.

- `outcome = "success"`: Stateless transport accepts these without invoking SDK middleware.

## queries.go

### `newEnvelope`

- `identity["account_id"] = actor.Grant.ActingFor`: The person asked; the application's token executed, under the person's recorded consent. Both are named.

### `serviceTokenOwner`

serviceTokenOwner names who a service token acts as: its organization, or the agent a token was issued to under the earlier agent-owned scheme.

### `Handler.access`

- `person := !actor.Grant.Service()`: An agent behind a service token has no "self" to read.
