# tokevo-services/services/contract/authz/delegation

## claims.go

Package delegation is the verifier-only side of the gateway-minted X-Tokevo-Authz-Delegated-Token.

What lives here:

- Claim shape (Claims, plus the marshaling helpers)
- Public-key verification (Verify) backed by a JWKS the caller plugs in
- A small RevocationChecker interface so the gateway-owned Redis cache stays out of this package

What does NOT live here:

- Private keys
- Token minting
- Any Redis or HTTP transport

The split is intentional: this package is exposed under pkg/ so external consumers (the core binary, the auth binary, connector MCPs) can verify tokens without needing to import internal/ packages.

### `Issuer`

Issuer is the only permitted iss value — every gateway must self-identify with this string, every verifier must reject anything else.

### `MaxTTLSeconds`

MaxTTLSeconds caps `exp - iat`. Verifiers MUST reject tokens whose lifetime exceeds this, regardless of issuer claims.

### `PrincipalType`

PrincipalType mirrors contract.PrincipalType. The two constants live in separate packages because pkg/ cannot import internal/.

### `Claims`

Claims is the structured projection of the JWS payload. Fields beginning with `Tokevo` are the namespaced custom claims.

### `Claims.TokevoPrincipalAPIKeyID`

TokevoPrincipalAPIKeyID is the canonical tokevo_auth.api_keys id (UUID) of the key the caller authenticated with. Minted ONLY when the principal type is api_key; omitted entirely for session bearers and service tokens, so an absent claim is not a defaulted value. Carried so downstream services can attribute a request to one specific credential (billing plan: per-key spend limits, per-key cost rollups). It is NOT an authorization input.

### `Claims.TokevoPrincipalCredentialClass`

TokevoPrincipalCredentialClass is the CLASS of the credential that authorized the call — "inference" or "management" (A2a's api_keys.kind). Minted ONLY for api_key principals; absent for session bearers and service tokens, which have no class by construction.

Absent MUST NOT be read as "management" (contract PB-7). The gateway already refuses a classless API key on a classed route, so a core-side consumer seeing an absent class on an api_key principal is looking at version skew, not at a management key.

### `Claims.TokevoBillingSubjectID`

TokevoBillingSubjectID is the canonical billing_subject_id (the core organizations.public_id, `org_…`) of the org that PAYS for this request. Contract BS-1/PB-7.

It is deliberately independent of TokevoPrincipalOrganizationID (PB-8): one addresses an RBAC scope and an analytics dimension, the other addresses a payer. Empty/absent means the principal is UNBOUND and is therefore free-models-only (PB-3) — it must never be substituted with the numeric org claim, which is ambiguous between two independently-sequenced tables (BS-3).

### `Claims.TokevoPrincipalOrgID`

Deprecated: accepted while old delegation JWTs are still live. New gateway minters emit tokevo.principal.organization_id.

### `Claims.TokevoPrincipalTeamID`

TokevoPrincipalTeamID is the CREDENTIAL's container: the team a service-account key belongs to, or a personal key's validated default team. It is derived from the key at authentication time and signed here.

Distinct from TokevoScopeParentTeamID below, which is REQUEST-derived (resolved from the path, body and query) and answers "which entity is this request about". This one answers "which container is the caller acting in", and it is the only team attribution downstream services may trust for attribution or budget: caller-supplied values reach the gateway from untrusted input, which is why X-Tokevo-Team-ID is stripped on the way in.

Zero for a personal key with no default team, for session/JWT callers, and on tokens minted before this claim existed.

### `Claims.TokevoPrincipalAgentType`

TokevoPrincipalAgentType / AgentID / AgentRevision carry the API key's MANUAL agent classification (contract/agentattr) exactly as auth observed it when the credential was validated for this request. They are minted ONLY for api_key principals and omitted when the key is unassigned. Core persists them on the usage fact so a later reassignment changes future requests only; the revision says which assignment a row saw. They are attribution metadata, never an authorization input, and they never alter routing, payer or pricing.

### `Claims.TokevoPrincipalServiceAccountID`

TokevoPrincipalServiceAccountID is the owning agent's public id (sa_…) when the api_key principal is an agent key. The subject is then the agent's backing principal, which has no email: core admits it on this claim and mirrors it without the person-only bootstrap. Minted ONLY for api_key principals. Not an authorization input beyond that admission.

### `Claims.TokevoPrincipalCaptureCap`

TokevoPrincipalCaptureCap is the agent's own data-capture ceiling (contract/capturecap: "metadata_only" or "off"; absent = inherit) as auth read it when it validated the agent key. Minted ONLY alongside TokevoPrincipalServiceAccountID. Core applies it after the organization's capture decision and it can only lower that decision; it is never an authorization, routing or billing input.

### `Claims.TokevoPrincipalServiceAccountName`

TokevoPrincipalServiceAccountName is the agent's display name as auth read it when it validated the agent key (contract/serviceaccount ValidName). Minted ONLY alongside TokevoPrincipalServiceAccountID so core can label the agent's usage and follow a rename. A label, never an authorization, routing or billing input.

### `Claims.PrincipalOrganizationID`

PrincipalOrganizationID returns the explicit organization_id claim, falling back to the deprecated org_id claim while old tokens age out.

### `VerifyOptions`

VerifyOptions narrows what a particular consumer is willing to accept. Each consumer (core, tokevo-mcp, ...) configures its own.

### `VerifyOptions.AcceptedAudience`

AcceptedAudience is the single audience this verifier matches against. Multi-audience consumers should run multiple verifiers, not stuff a list here — keeping this scalar makes audit unambiguous.

### `VerifyOptions.AllowedPurposes`

AllowedPurposes is the closed set of tokevo.delegation.purpose values this consumer accepts. Each verifier must check the purpose against an allowlist.

### `VerifyOptions.PublicKeys`

PublicKeys resolves a JWS `kid` header to its Ed25519 public key. Gateway publishes these via /.well-known/tokevo-authz-jwks.json with two active keys during quarterly rotation.

### `VerifyOptions.Revocation`

Revocation is consulted with the token's jti. If nil, the verifier fails closed: any presented token is rejected with ErrRevocationUnavailable. A checker that is unavailable is a 401 too: a token whose revocation status cannot be established is never accepted.

### `VerifyOptions.Now`

Now returns the current time, injected so tests can pin clock skew. nil means time.Now().

### `KeyResolver`

KeyResolver maps a JWS `kid` to its public key. Implementations typically cache the JWKS document and refresh on rotation.

### `RevocationChecker`

RevocationChecker reports whether a jti has been revoked. The gateway owns the Redis-backed implementation; tests can pass an in-memory map.

### `NowFunc`

NowFunc abstracts time.Now for testing. Returning unix seconds keeps the math obvious next to exp/nbf/iat.

### `ErrMalformed`

Sentinel errors. Verifiers MUST translate these to HTTP 401, never 500.

## verify.go

### `Verify`

Verify parses a compact JWS, checks the EdDSA signature against a key resolved by `kid`, then enforces every gate: issuer, audience, purpose allowlist, hard 300s TTL cap, exp/nbf, jti revocation, and presence of required custom claims.

On any failure it returns one of the sentinel errors from claims.go so callers can map them to 401 without leaking implementation detail.

- `if errors.Is(err, ErrUnknownKey) {`: Distinguish signature failure from key-lookup failure so the caller can log the gateway/JWKS as the suspect.
- `if len(claims.TokevoDelegationPermissions) == 0 {`: TokevoPrincipalOrgID is intentionally allowed to be zero: service principals and routes that don't gate on org membership (the §3 frozen public API, for example) legitimately mint tokens without a resolved org. Consumers that require a non-zero org must enforce that themselves against claims.TokevoPrincipalOrgID after Verify returns.
