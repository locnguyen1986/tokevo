package headers

const (
	PrincipalID = "X-Tokevo-Authz-Principal-ID"

	PrincipalType = "X-Tokevo-Authz-Principal-Type"

	PrincipalEmail = "X-Tokevo-Authz-Principal-Email"

	Subject = "X-Tokevo-Authz-Subject"

	OrgID = "X-Tokevo-Authz-Org-ID"

	SnapshotVersion = "X-Tokevo-Authz-Snapshot-Version"

	Permission = "X-Tokevo-Authz-Permission"

	ScopeKind = "X-Tokevo-Authz-Scope-Kind"

	ScopeID = "X-Tokevo-Authz-Scope-ID"

	DelegatedToken = "X-Tokevo-Authz-Delegated-Token" //nolint:gosec // G101: a header name, not a credential

	Authorization = "Authorization"

	APIKey = "X-API-Key" //nolint:gosec // G101: a header name, not a credential
)

func All() []string {
	return []string{
		PrincipalID,
		PrincipalType,
		PrincipalEmail,
		Subject,
		OrgID,
		SnapshotVersion,
		Permission,
		ScopeKind,
		ScopeID,
		DelegatedToken,
	}
}
