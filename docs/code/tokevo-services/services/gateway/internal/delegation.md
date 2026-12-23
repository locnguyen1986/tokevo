# tokevo-services/services/gateway/internal/delegation

## jwks.go

### `JWKS`

JWKS publishes the public keys downstream verifiers consume to validate delegated tokens, served at /.well-known/tokevo-authz-jwks.json. Two kids are active while a rotation overlaps.

### `NewJWKS`

NewJWKS constructs a JWKS with the given starter keys. Pass at least one entry so verifiers have something to resolve.

### `JWKS.Add`

Add registers an additional key. A rotation uses it to publish the next kid alongside the current one.

### `JWKS.PublicKey`

PublicKey resolves a kid to its public key. Implements pkgdelegation.KeyResolver so the verifier can plug straight in for in-process flows (gateway minting + verifying for unit tests).

### `_`

Compile-time assertion that JWKS satisfies the verifier resolver.

### `jwksDocument`

jwksDocument is the on-the-wire JWKS shape. RFC 7517 §5.

### `JWKS.Snapshot`

Snapshot returns the JWKS document as it would be served over HTTP. Useful for tests; the HTTP handler wraps it with caching headers.

### `JWKS.Handler`

Handler serves the JWKS document at /.well-known/tokevo-authz-jwks.json. Cache-Control: 5 minutes; verifiers typically cache longer based on the kid lookup, but the public-facing endpoint stays cool.

## keys.go

### `KeyMaterial.Ephemeral`

Ephemeral reports that this key was generated at boot because no key was supplied. Callers surface it as a metric and, in production, refuse to start on it.

### `Options`

Options controls key loading.

### `Options.RequirePersistent`

RequirePersistent turns the "generated an ephemeral key" warning into a hard boot failure.

The warning alone is not enough once the gateway runs more than one replica. Verifiers resolve a kid by fetching the gateway's published JWKS over HTTP and caching it; with per-process ephemeral keys, every replica publishes a different kid and whether a token verifies depends on which replica answered the fetch. That is not a degraded mode, it is intermittent total failure, and it is invisible in a single-replica staging environment — exactly the shape of defect that should stop a boot rather than log a line.

### `loadKeyMaterial`

loadKeyMaterial builds key material from values the CALLER has already read from the environment. keyVar is carried only so diagnostics can name the variable an operator has to set.

### `loadNextKeyMaterial`

loadNextKeyMaterial loads the OPTIONAL rotation key.

Rotation needs two kids published at once, which takes two deploys:

1. Set NEXT_\* to the incoming key. Both kids are published; the primary still signs. Wait for every verifier's JWKS cache to refresh (core caches for 5 minutes and keeps serving a stale snapshot, so the overlap only has to exceed the refresh interval, not the token TTL).
2. Promote: the old NEXT becomes the primary, and the retiring key becomes NEXT for the remainder of the overlap so tokens already in flight still verify.
3. Clear NEXT_\*.

Signing never uses the next key. A verifier that has not yet seen a kid rejects tokens signed with it, so publishing must always lead signing.

- `if strings.TrimSpace(rawKID) != "" {`: A kid with no key is a half-applied rotation — a typo, or step 1 done and the key forgotten. Booting quietly with only the primary published is the worst outcome available: it looks like a successful rotation start, so step 2 promotes a key no verifier ever learned, and every token minted afterwards fails to verify.
- `km, err := loadKeyMaterial(rawKey, rawKID, "AUTHZ_DELEGATION_NEXT_PRIVATE_KEY", "next", Options{RequirePers...`: RequirePersistent regardless of the primary's setting: a rotation key is operator-supplied by definition, so an unreadable one is a configuration error, never a reason to generate a second key nobody published.

### `NewMinterAndJWKSWithOptions`

NewMinterAndJWKSWithOptions builds the minter and the published key set, returning the primary key material so the caller can report on it.

The os.Getenv calls take STRING LITERALS: scripts/configuration/catalog.py builds the service configuration contract by scanning this source for `Getenv("NAME")`, and a name that reaches the call through a parameter is invisible to it, so the key would drop out of the documented configuration.

## minter.go

Package delegation is the gateway-private side of the X-Tokevo-Authz-Delegated-Token machinery defined in contract/authz/delegation/.

What lives here:

- Minter (issues compact JWS, alg EdDSA)
- JWKS publisher (serves the public key set the verifier consumes)
- Key loading and rotation from the environment

What does NOT live here:

- Verification — that lives in contract/authz/delegation/ so external consumers (today core, connector MCPs, tomorrow other binaries) can import without crossing internal/.
- Revocation. Core does not check it, and billing reads its own table.

A token lives 60 seconds by default and never longer than 300.

### `MintRequest`

MintRequest is the input to Minter.Mint. Every field is required EXCEPT Email (only meaningful for user principals) and TTL (defaults to 60 seconds when zero).

### `MintRequest.Subject`

- `Subject            string`: numeric principal ID as string

### `MintRequest.Type`

- `Type               pkgdelegation.PrincipalType`: user | api_key | service

### `MintRequest.Email`

- `Email              string`: empty for non-user

### `MintRequest.OrganizationID`

- `OrganizationID     int64`: the principal's verified organization; 0 for none, never defaulted from the scope

### `MintRequest.Audience`

- `Audience           string`: tokevo-mcp, tokevo-llm-api, ...

### `MintRequest.Purpose`

- `Purpose            string`: mcp.connector.outbound, responses.tool-call, ...

### `MintRequest.Permissions`

- `Permissions        []string`: permissions the gateway already verified

### `MintRequest.Snapshot`

- `Snapshot           int64`: rbac_meta.schema_version at issuance

### `MintRequest.APIKeyID`

APIKeyID is the canonical tokevo_auth.api_keys id (UUID) the caller authenticated with. Set it ONLY for Type == PrincipalAPIKey; Mint refuses the combination of a non-api_key principal carrying a key id so the claim can never mislabel a session request as key-authenticated.

### `MintRequest.CredentialClass`

CredentialClass is the API key's class ("inference" | "management", api_keys.kind). Like APIKeyID it is valid ONLY for api_key principals, and Mint refuses the other combination for the same reason: a class on a session principal would let a downstream consumer believe it had verified something about a credential that has no class.

### `MintRequest.AgentType`

AgentType / AgentID / AgentRevision are the API key's manual agent classification (contract/agentattr) as auth reported it for this request. Valid ONLY for api_key principals, like APIKeyID, and for the same reason: an agent on a session principal would attribute traffic to a credential the caller never presented. Empty means unassigned and the claims are omitted.

### `MintRequest.ServiceAccountID`

ServiceAccountID is the owning agent (sa_…) of an agent key. Valid ONLY for api_key principals, like APIKeyID.

### `MintRequest.CaptureCap`

CaptureCap is that agent's data-capture ceiling (contract/capturecap: "metadata_only" or "off"; empty = inherit). Valid ONLY with ServiceAccountID: the ceiling belongs to an agent, never to a person.

### `MintRequest.ServiceAccountName`

ServiceAccountName is that agent's display name, minted so core can label the agent's usage. Only with ServiceAccountID; never an authorization input.

### `MintRequest.BillingSubjectID`

BillingSubjectID is the canonical billing subject (core organizations.public_id, `org_…`) that pays for this request — contract BS-1/PB-7.

Unlike APIKeyID this is valid for EVERY principal type, because a session bearer has a payer too (their active org). Empty means the principal is unbound ⇒ free-models-only (PB-3), and Mint leaves the claim out entirely rather than emitting an empty string.

Mint does NOT fall back to OrganizationID when this is empty. That substitution is the whole hazard BS-3 exists to prevent: the numeric org id is ambiguous between core's and auth's independently-sequenced tables, and for an API key it can resolve to an org the key does not bill.

### `MintRequest.PrincipalTeamID`

PrincipalTeamID is the CREDENTIAL's container — the team a service-account key belongs to, or a personal key's validated default team — as opposed to ScopeParentTeamID, which is request-derived. Only this one may be trusted for attribution and budget.

Present on BOTH minters deliberately. The standalone gateway binary has its own copy of this type, and wiring population into only the core-internal minter would make tokens from this deployment path carry no team at all: Principal.TeamID would read 0 and usage attribution would silently degrade to NULL there, on one path and not the other.

### `MintRequest.TTL`

TTL is the desired token lifetime. Capped at MaxTTLSeconds. Zero means default (60 seconds).

### `Minter`

Minter signs delegated tokens with an Ed25519 private key. Construct once at startup and reuse. Never share the private key with anything outside the gateway binary.

### `NewMinter`

NewMinter builds a Minter with the given key id and Ed25519 private key. kid must match the public key the gateway publishes via JWKS so verifiers can resolve it.

### `Minter.Mint`

Mint signs a token for the given request and returns the compact JWS. Every required claim is populated; the verifier in pkg/authz/delegation rejects anything missing.

- `TokevoPrincipalCredentialClass: strings.TrimSpace(req.CredentialClass),`: The class gate's input, and the subject the key is bound to.
- `TokevoPrincipalAgentType:     strings.TrimSpace(req.AgentType),`: Manual agent classification, attribution only (contract/agentattr).
- `TokevoPrincipalServiceAccountID:   strings.TrimSpace(req.ServiceAccountID),`: The agent behind an agent key: lets core admit its emailless backing principal, and that agent's capture ceiling (core can only lower capture with it).

### `validateMintRequest`

- `agent := grant.ServiceAccountID != ""`: A service grant names its owner — its organization, or (for a token issued to an agent earlier) an agent — and carries no email unless it acts for a member, whose email it then carries; a person's grant names no owner.
- `return errors.New("delegation.Minter.Mint: api key id is only valid for api_key principals")`: A key id on a non-api_key principal would let a downstream service bill a session request against somebody's key. Refuse to sign it.
- `return errors.New("delegation.Minter.Mint: credential class is only valid for api_key principals")`: Same argument as the key id: only API keys have a class, so a class on any other principal is a claim that asserts something the gateway never verified.
- `return errors.New("delegation.Minter.Mint: service account id is only valid for api_key principals")`: An agent is reached only through its key. A session or service principal naming one would be admitted as somebody else's machine.
- `return errors.New("delegation.Minter.Mint: capture cap is only valid for agent keys")`: A capture ceiling describes an agent. On any other principal it would let a person's credential claim an exemption nobody granted.
- `return errors.New("delegation.Minter.Mint: service account name is only valid for agent keys")`: A name labels an agent; on any other principal it would let a person's usage be shown under a name nobody verified.
- `return errors.New("delegation.Minter.Mint: agent attribution is only valid for api_key principals")`: Agent classification describes a KEY. A session or service principal carrying one would attribute traffic to a tool the caller never authenticated as.
- `if err := validateAgentAttribution(strings.TrimSpace(req.AgentType), strings.TrimSpace(req.AgentID), req.Ag...`: The signing boundary enforces the claim's shape itself instead of trusting every caller to have pre-validated it (server.go does, but a second caller might not).

### `validateAgentAttribution`

validateAgentAttribution is the minter's own check on the agent claims: a well-formed identity (contract/agentattr), a type that is the identity's own, a positive revision, and all three present together. Anything else is refused rather than signed, so a downstream service never binds usage to a value the gateway did not verify.

### `validCaptureCapClaim`

validCaptureCapClaim accepts exactly the values capturecap mints: inherit is never a claim, it is the claim's absence.

### `ValidServiceAccountName`

ValidServiceAccountName is contract/serviceaccount's agent-name rule, the shape auth enforces on service_accounts.name.

### `ValidServiceAccountID`

validServiceAccountID mirrors auth's serviceaccount.ValidPublicID: sa_ followed by lowercase hex. ValidServiceAccountID reports whether id has the agent's sa_… shape.

### `emailVerified`

emailVerified reports whether the token may say that the address is the caller's: a person's session, or a key that belongs to a person. An agent's key and a service carry no person's address.
