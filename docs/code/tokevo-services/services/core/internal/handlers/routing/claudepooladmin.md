# tokevo-services/services/core/internal/handlers/routing/claudepooladmin

## handler.go

Package claudepooladmin is the platform-admin surface of the Claude Pool: per-organization enable/disable with its policy, and credential registration. It is mounted under the /v1/admin/organizations/:id family, so the gateway's admin.workspace.manage / platform-scope policy already gates it.

Only admins add credentials (decision D3). End users have no pool surface at all: the pool is invisible to them by design.

This package must not import infra/inference: it reaches no provider, so it needs no entry in the billingroute registry, and the conformance test that discovers provider-reaching handler packages stays untouched.

### `Handler`

Handler serves the admin routes.

### `NewHandler`

NewHandler wires the handler. audit may be nil.

### `settingsDTO.PlatformEnabled`

PlatformEnabled tells the console whether the switch can be turned on at all; when false the UI explains that the operator has to set the env var.

### `credentialDTO.Today`

Today is pooled usage attributed to this credential since 00:00 UTC.

### `addCredentialRequest.UserID`

UserID optionally names the member whose own requests prefer this token.

### `addCredentialRequest.Shared`

Shared (default true) makes the token usable by every member; false limits it to UserID.

### `Handler.platformGate`

platformGate answers 404 when the pool is off platform-wide, so the surface does not exist on a deployment that never enabled it.

### `Handler.GetSettings`

GetSettings — GET /v1/admin/organizations/:id/claude-pool

### `Handler.UpdateSettings`

UpdateSettings — PUT /v1/admin/organizations/:id/claude-pool

This is the admin's ONE decision surface: on/off plus the policy (which clients the pool serves, and whether the pool or the provider key goes first). Users never see any of it.

### `Handler.ListCredentials`

ListCredentials — GET /v1/admin/organizations/:id/claude-pool/credentials

### `Handler.AddCredential`

AddCredential — POST /v1/admin/organizations/:id/claude-pool/credentials

The token is validated upstream, encrypted and stored. The response never carries it — alias, last four characters and status only.

- `h.auditLog(c, "claude_pool.credential.add", strconv.FormatUint(uint64(orgID), 10),`: The audit payload deliberately omits the token.

### `Handler.SetCredentialStatus`

SetCredentialStatus — POST /v1/admin/organizations/:id/claude-pool/credentials/:credentialId/{pause,resume,revoke}

### `Handler.Summary`

Summary — GET /v1/admin/organizations/:id/claude-pool/summary

### `LegacyLaunchAuthStub`

LegacyLaunchAuthStub answers an older CLI's GET /v1/agent-pool/launch-auth with 404 and an upgrade hint. It NEVER returns a token: the pool is server-side now, and the older CLI treats a 404 as "no pooled credential" and offers the router path. Remove once older CLIs have upgraded.
