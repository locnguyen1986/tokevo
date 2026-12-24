# tokevo-services/services/gateway/internal/delegation: tests

## keys_test.go

### `TestLoadKeyMaterial_RequirePersistentRefusesEphemeral`

With more than one replica an ephemeral key is intermittent total failure, not a degraded mode: each pod publishes a different kid and verification depends on which pod answered the JWKS fetch.

### `TestRotation_PublishesBothKids`

Rotation publishes two kids at once. JWKS.Add existed for this from the start with nothing calling it, so the documented overlap was a comment describing a mechanism that did not exist.

### `TestRotation_SigningStaysOnPrimary`

Signing must always lag publishing: a verifier that has not yet seen a kid rejects tokens signed with it.

### `TestRotation_NextKeyMustBePersistent`

The rotation key is operator-supplied by definition, so an unset-but- referenced NEXT key is a configuration error rather than a reason to silently generate one.

### `TestRotation_KidWithoutKeyFailsBoot`

A kid with no key is a half-applied rotation. Booting quietly with only the primary published looks like a successful rotation start, so the promote step later swaps in a key no verifier ever learned.

### `TestRotation_NeitherSetIsFine`

No rotation configured at all stays the ordinary, silent case.

## mcp_test.go

### `TestMCPOrganizationGrantMintRestrictions`

An organization's service token names its organization as owner and no agent; it carries no email unless it acts for a member.

## minter_agent_test.go

### `TestMintCarriesAgentAttributionForAPIKeys`

The agent classification rides only on api_key principals: minted when auth reported one, omitted entirely for an unassigned key, and refused outright on any other principal type.

- `req.AgentType, req.AgentID, req.AgentRevision = "", "", 0`: Unassigned key: the claims are absent, never defaulted.

### `TestMintRefusesMalformedAgentAttribution`

The minter validates the agent claim's shape itself: a caller that skipped server.go's agentAttribution() cannot get a malformed or inconsistent classification signed.

- `req := baseReq()`: The well-formed built-in shape still mints.

## minter_apikeyid_test.go

### `TestMint_APIKeyIDClaimOnlyForAPIKeyPrincipals`

- `req := baseReq()`: api_key principal: the claim is minted verbatim (whitespace trimmed).
- `req.APIKeyID = ""`: api_key principal with no key id: claim is omitted, not defaulted.
- `for _, pType := range []pkgdelegation.PrincipalType{`: A key id on any other principal type is refused outright: signing it would let a downstream service bill a session request to a key.

### `TestMint_ExistingClaimsUnchanged`

TestMint_ExistingClaimsUnchanged guards the "do not change any existing claim" constraint: adding api_key_id must not perturb the claims the verifier and downstream services already depend on.

## minter_audience_test.go

### `TestMint_ScopeNeverBecomesThePrincipalOrganization`

Core and billing read the principal's organization as authenticated, so a scope the caller may have named must never fill it in.

## minter_billing_test.go

### `parseBillingClaims`

parseBillingClaims reads the minted token WITHOUT verifying it. The signature is not what these tests are about, and the verifier has its own suite; what matters here is exactly which claims reached the payload.

### `TestMintCarriesBillingSubjectAndClass`

TestMintCarriesBillingSubjectAndClass is the A2b acceptance for the gate row "JWT carries key id/org".

- `if got := claims["tokevo.principal.organization_id"]; got != float64(77) {`: PB-8: the numeric org claim stays, and it is NOT the subject. A reader that conflated them would attribute money to an id whose meaning depends on which of two org tables produced it (BS-3).

### `TestMintOmitsBillingSubjectWhenUnbound`

TestMintOmitsBillingSubjectWhenUnbound: an unbound principal must produce a payload with NO subject claim. PB-3 keys "free-models-only" on absence, and an empty-string claim is a different fact from a missing one.

- `if got := claims[billingcontract.ClaimBillingSubjectID]; got != nil {`: And it must NOT have been back-filled from the numeric org id — that substitution is the whole hazard BS-3 exists to prevent.

### `TestMintRefusesCredentialClassOnNonAPIKeyPrincipal`

TestMintRefusesCredentialClassOnNonAPIKeyPrincipal: a class asserts something about a credential the gateway verified. A session bearer has no class, so signing one would be an unverified assertion — the same argument that already refuses an api_key_id on a session principal.

### `TestMintAllowsBillingSubjectOnSessionPrincipal`

TestMintAllowsBillingSubjectOnSessionPrincipal is the deliberate asymmetry: unlike the key id and the class, a subject IS valid for a session bearer, because a session has a payer (the caller's active org). Refusing it here would leave every web-app request unattributable.

### `TestMintTrimsBillingClaims`

TestMintTrimsBillingClaims: a whitespace-only value must vanish rather than become a present-but-blank claim, which would read as "bound to nothing".

## minter_capture_cap_test.go

### `TestMintCaptureCapClaim`

An agent key carries its agent's capture ceiling. Inherit is the claim's absence; the ceiling never rides without the agent it belongs to, and an unknown value is refused rather than signed.

## minter_service_account_name_test.go

### `TestMintServiceAccountNameClaim`

An agent key carries its agent's display name so core can label its usage. The name never rides without the agent it names, and a malformed one is refused rather than signed.

## minter_service_account_test.go

### `TestMintServiceAccountClaim`

An agent key carries its agent's id; nothing else may, and the minter refuses a malformed one rather than signing it.

## onboarding_test.go

### `TestMintVerifiedEmailBelongsToAPerson`

Core admits a caller by address only when the token says the address is theirs: a person's session or key, never an agent's key or a service.
