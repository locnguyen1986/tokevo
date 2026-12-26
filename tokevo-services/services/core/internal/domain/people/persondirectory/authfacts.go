package persondirectory

import "time"

type AuthAPIKey struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Prefix         string     `json:"prefix"`
	Suffix         string     `json:"suffix"`
	Source         string     `json:"source"`
	Kind           string     `json:"kind"`
	IsSystem       bool       `json:"is_system"`
	Status         string     `json:"status"`
	OrganizationID int64      `json:"organization_id,omitempty"`
	DefaultTeamID  int64      `json:"default_team_id,omitempty"`
	ClientName     string     `json:"client_name,omitempty"`
	AgentType      string     `json:"agent_type,omitempty"`
	AgentLabel     string     `json:"agent_label,omitempty"`
	AgentID        string     `json:"agent_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	DisabledAt     *time.Time `json:"disabled_at,omitempty"`
}

type AuthSession struct {
	ID        string     `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	Live      bool       `json:"live"`
}

type AuthCLILogin struct {
	ID         string     `json:"id"`
	ClientName string     `json:"client_name,omitempty"`
	Status     string     `json:"status"`
	ApprovedAt *time.Time `json:"approved_at,omitempty"`
	ClaimedAt  *time.Time `json:"claimed_at,omitempty"`
	ExpiresAt  time.Time  `json:"expires_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

type AuthSessions struct {
	Sessions     []AuthSession  `json:"data"`
	Live         int            `json:"live"`
	CLILogins    []AuthCLILogin `json:"cli_logins"`
	CLIEphemeral bool           `json:"cli_ephemeral"`
	SecondFactor bool           `json:"second_factor"`
}

type AuthOrg struct {
	ID         int64  `json:"id"`
	PublicID   string `json:"public_id"`
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	Role       string `json:"role"`
	Active     bool   `json:"active"`
	IsPersonal bool   `json:"is_personal"`
}

type AuthSummary struct {
	UserID             string     `json:"user_id"`
	KeysTotal          int64      `json:"keys_total"`
	KeysLive           int64      `json:"keys_live"`
	LastKeyUsedAt      *time.Time `json:"last_key_used_at,omitempty"`
	FirstKeyCreatedAt  *time.Time `json:"first_key_created_at,omitempty"`
	Disabled           bool       `json:"disabled"`
	OrgCount           int64      `json:"org_count"`
	PrimaryOrgName     string     `json:"primary_org_name,omitempty"`
	PrimaryOrgRole     string     `json:"primary_org_role,omitempty"`
	PrimaryOrgPersonal bool       `json:"primary_org_is_personal"`
	LiveSessions       int64      `json:"live_sessions"`
	PlatformAdmin      bool       `json:"platform_admin"`
	PlatformRoles      []string   `json:"platform_roles"`
}
