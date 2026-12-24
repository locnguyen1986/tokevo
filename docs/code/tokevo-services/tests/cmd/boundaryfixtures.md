# tokevo-services/tests/cmd/boundaryfixtures

## main.go

Command boundaryfixtures provisions the identities and organizations the Platform -> Organization boundary suite needs, and prints them as shell exports.

Why this exists: the suite's denial cases are the whole point of the wall, and they skip loudly when their env knobs are unset. Skipping is the right default for a developer running against an arbitrary stack, but it leaves the wall untested; this command sets those knobs.

It needs a stack in preview-auth mode (for the platform-admin session) and direct Postgres access, because the platform-only operator — a platform admin who belongs to no organization — is an identity the product deliberately offers no API to create.

Usage:

```text
eval "$(cd tests && go run ./cmd/boundaryfixtures)"
make test-e2e-boundary
```

### `platformOnlyUserID`

platformOnlyUserID is fixed so re-running is idempotent, and far above any id a test stack allocates naturally.

### `platformOnlyAddress`

platformOnlyAddress derives the fixture identity's address from the preview admin's domain.

The internal/invited access gate admits internal-domain addresses, and anything else only via an approved invite — which core resolves by calling auth over a SERVICE TOKEN, and fails closed when it cannot. A stack that has not seeded that token therefore refuses every non-internal address with "Access restricted to internal and invited users only".

Borrowing the preview admin's domain sidesteps that entirely: that identity demonstrably clears the gate, or nothing in this suite would run. The gate is about product access and is orthogonal to the platform-vs-organization boundary under test, so it should not be a variable here.

### `run`

- `if err := bootstrap(gateway, adminToken); err != nil {`: Preview login upserts into AUTH's users table. Core keeps its own, and creating an organization resolves owner_email against core's — so on a fresh database the freshly-logged-in admin is "no user found with that email". /v1/me/bootstrap is the product's own answer: it is what the SPA calls after login, and ensureCoreUser materialises the core row.
- `if err := waitForOwnerGrant(db, authSchema, ownedOrg, ownerID); err != nil {`: Core writes the roster row synchronously but mirrors the RBAC grant to auth through an ASYNCHRONOUS outbox. Until that lands the owner holds no org-scope standing, so impersonating them yields a session that fails the very check it is supposed to pass. Handing back a fixture that is not ready yet is the tool's bug, not the suite's — so wait for the grant rather than leaving the suite to race it.

### `bootstrap`

bootstrap materialises the caller in core. Idempotent, and safe on a stack with no default organization — auto-enrollment simply has no target there.

### `ensureOwnedOrg`

ensureOwnedOrg returns an organization that HAS an owner, creating one if the stack has none. The suite impersonates this org's owner, and impersonating yourself is refused, so the owner must not be the platform-only operator — it is the preview admin, which the platform-only identity never is.

- `orgs, err = listOrgs(gateway, token)`: Re-read: the create response carries the owner, but re-reading also proves the org is visible on the surface the suite will query.

### `waitForOwnerGrant`

waitForOwnerGrant blocks until the owner's org-scope RBAC assignment appears in auth, or gives up with an error naming exactly what never arrived.

### `ensureOrphanOrg`

ensureOrphanOrg returns an organization with NO owner, which TestImpersonateOwnerRefusesOrphanedOrg needs. There is deliberately no API that produces one — POST /v1/admin/organizations requires owner_email precisely so an ownerless org cannot be created — so it is made by creating a normal org and then clearing its owner directly.

### `ensurePlatformOnlyUser`

ensurePlatformOnlyUser mints a platform admin who is a member of NO organization — the operator the wall is designed around.

- `` grant := fmt.Sprintf(` ``: Platform-scope admin, and nothing at org scope. The suite asserts this identity is refused everywhere org-scoped and served everywhere platform-scoped, so any org grant here would silently void the denials.
- `` invite := fmt.Sprintf(` ``: The internal/invited access gate admits internal-domain addresses and anyone holding an approved invite. This fixture's address is deliberately on an unroutable domain, so it needs the invite — without it every request answers "Access restricted to internal and invited users only" and the suite's denials pass for the wrong reason.

### `mintToken`

mintToken builds the same HS256 access token the auth service issues. Signed with JWT_SIGNING_SECRET, so it is only ever valid against the stack under test.
