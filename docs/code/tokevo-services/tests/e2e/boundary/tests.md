# tokevo-services/tests/e2e/boundary: tests

## boundary_test.go

Wiring A route that 404s is a route nobody can call. These assert the new surfaces are mounted and reachable, without depending on any particular data.

Organization invitations

An organization's front door. These assert the surface is mounted and that the wall covers it: inviting into an organization is an org-admin act, so platform standing must not reach it.

### `TestSetOrgOwnerEndpointIsMounted`

- `resp, body := testclient.Post(t, "/v1/admin/organizations/0/owner", map[string]any{`: Org 0 never exists, so a mounted route answers 400/404 — never 404 with gin's "route not found" shape, which is what an unregistered path gives.

### `TestSingletonOrganizationSurfaceIsGone`

The platform-scoped singleton family is gone. If it answers again, the wall has a hole: it read and wrote one organization's internals from a platform grant.

### `TestEveryOrganizationHasAnOwner`

Every organization the platform can see should report an owner. One that does not is ORPHANED: nobody can administer it, and impersonate-owner has no target — the state the core backfill and the auth self-heal exist to prevent.

- `fixture := strings.TrimSpace(os.Getenv("E2E_ORPHAN_ORG_ID"))`: E2E_ORPHAN_ORG_ID, when set, names an org deliberately left ownerless to drive TestImpersonateOwnerRefusesOrphanedOrg. It is a fixture, not a finding.

### `TestImpersonateOwnerRefusesOrphanedOrg`

An org with no owner must refuse impersonation with `no_owner` rather than falling back to some other member. Needs an org id that is genuinely ownerless, so it is env-gated.

### `TestHardWallRefusesPlatformOnlyTokenAtOrgScope`

A platform-only operator — platform admin, no standing in any org — must be refused at an org-scoped surface. This is the wall's whole point, so it skips loudly rather than passing vacuously under the suite's default (platform admin) token.

- `for _, tc := range []struct {`: Reads AND writes: a wall that only blocks GET would still let a platform operator change an organization's roster and settings.

### `TestHardWallRefusesPlatformOnlyTokenWritingOrgScopedRBAC`

The RBAC admin surface is the one org-scoped prefix a platform admin may reach — but reaching it must not mean writing into an organization. A platform admin granting themselves org.admin there would walk straight through the wall.

- `resp, body := testclient.Do(t, http.MethodGet,`: Reading the surface is allowed (that is the exemption)...
- `resp, body = testclient.Do(t, http.MethodPost,`: ...but writing an ORG-scope grant through it is not.

### `TestPlatformSurfacesStayOpenToPlatformToken`

The wall must not become an outage: platform operations stay open to the same platform-only operator.

### `TestImpersonatedOwnerPassesOrgScopedCheck`

The door: impersonating an org's owner yields a session that DOES pass the org-scoped checks the platform token was refused at. Needs the platform-only token plus an org whose owner is set.

### `isRouteMissing`

isRouteMissing distinguishes "this path is not registered" from a handler's own 404 (e.g. "organization not found"), which is a mounted route working.

### `TestInviteRedemptionSurfaceIsMounted`

- `resp, body := testclient.Get(t, "/v1/invites/tok_definitely_not_a_real_invitation")`: A token that cannot exist: a mounted route answers 404 "invitation not found" from the handler, not gin's unregistered-route shape.

### `TestHardWallRefusesPlatformOnlyTokenInvitingIntoAnOrg`

The wall, applied to the front door. A platform operator who administers no organization must not be able to invite themselves — or anyone — into one: that would convert platform standing into org standing in one step, which is precisely what impersonate-owner exists to do on the record instead.

## main_test.go

Package boundary_test holds end-to-end coverage for the Platform -> Organization access boundary: the wall (platform standing never satisfies an org-scoped check), the door through it (audited owner impersonation), and org ownership (assign / transfer / recover).

The wiring assertions run against any stack with a seeded admin token. The assertions that need a SECOND identity — proving a platform-only operator is refused, and that an org's own admin is not — are env-gated so they skip loudly rather than pass vacuously as a platform admin.
