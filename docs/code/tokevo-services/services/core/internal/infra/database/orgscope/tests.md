# tokevo-services/services/core/internal/infra/database/orgscope: tests

## enforcement_test.go

Package orgscope holds the check that org-owned repositories scope their reads.

### `orgOwnedRepoFiles`

orgOwnedRepoFiles are the per-organization resource repositories whose rows are isolated by the caller's ACTIVE organization. A multi-row read in one of these files that does not apply the per-org filter is a cross-org data leak.

TestOrgOwnedReposScopeEveryListRead turns that class of regression into a CI failure: every multi-row read (gorm's .Find) must carry an organization_id predicate.

When you add a new per-organization resource repository, add its file here. A read that is intentionally cross-org (system/background path) or is scoped by a parent id (child/junction table whose parent is already org-scoped) must

### `exemptMarker`

exemptMarker opts a method out of the check (with a reason) when it reads across orgs by design (system/background) or is scoped by an already org-scoped parent id.

### `TestOrgOwnedReposScopeEveryListRead`

- `if !callsMethod(fn.Body, "Find") {`: gorm's .Find scans every matching row into a slice, so an unfiltered call enumerates across organizations. Detect it structurally (AST) so a chain that puts .Find on its own line is not missed. Single-row by-id reads (.First/.Take) are guarded by handler-level authorization and are intentionally not covered.
- `continue`: explicitly opted out, with a reason
- `continue`: scoped to the caller's org

### `callsMethod`

callsMethod reports whether n contains a call to a method named method (e.g. a `.Find(...)` selector call) anywhere in the subtree.
