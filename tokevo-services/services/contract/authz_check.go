package contract

type AuthorizationCheckRequest struct {
	Service        Service  `json:"service"`
	Method         string   `json:"method"`
	Path           string   `json:"path"`
	Permission     string   `json:"permission,omitempty"`
	Scope          ScopeRef `json:"scope"`
	OrganizationID int64    `json:"organization_id,omitempty"`
	ParentTeamID   int64    `json:"parent_team_id,omitempty"`
	Permissions    []string `json:"permissions,omitempty"`
}

type AuthorizationCheckResponse struct {
	Allowed         bool     `json:"allowed"`
	Reason          string   `json:"reason,omitempty"`
	Permission      string   `json:"permission,omitempty"`
	Permissions     []string `json:"permissions,omitempty"`
	SnapshotVersion int64    `json:"snapshot_version,omitempty"`
	OrganizationID  int64    `json:"organization_id,omitempty"`
}
