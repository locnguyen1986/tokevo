package persondirectory

import "strings"

const (
	OrgRoleOwner        = "owner"
	OrgRoleAdmin        = "admin"
	OrgRoleBillingAdmin = "billing_admin"
	OrgRoleMember       = "member"
)

const PlatformRoleNone = "none"

func ValidOrgRole(role string) bool {
	switch role {
	case OrgRoleOwner, OrgRoleAdmin, OrgRoleBillingAdmin, OrgRoleMember:
		return true
	}
	return false
}

type PlatformRoleFilter struct {
	Exclude bool
	IDs     []uint
}

func ResolvePlatformRoleFilter(roles []string, holders map[uint][]string) PlatformRoleFilter {
	wanted := map[string]bool{}
	none := false
	for _, r := range roles {
		if r == PlatformRoleNone {
			none = true
			continue
		}
		wanted[r] = true
	}
	matches := func(held []string) bool {
		for _, r := range held {
			if wanted[r] {
				return true
			}
		}
		return false
	}
	out := PlatformRoleFilter{Exclude: none, IDs: []uint{}}
	for id, held := range holders {
		hit := matches(held)
		if none {
			if !hit {
				out.IDs = append(out.IDs, id)
			}
		} else if hit {
			out.IDs = append(out.IDs, id)
		}
	}
	return out
}

type OrgTeam struct {
	ID       uint   `json:"id"`
	PublicID string `json:"public_id"`
	Name     string `json:"name"`
	ParentID *uint  `json:"parent_id,omitempty"`
	Archived bool   `json:"archived"`
	Path     string `json:"path"`
	Depth    int    `json:"depth"`
}

type TeamRef struct {
	ID       uint   `json:"id"`
	PublicID string `json:"public_id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
}

func JoinTeamPath(ancestors string, name string) string {
	ancestors = strings.TrimSpace(ancestors)
	if ancestors == "" {
		return name
	}
	return ancestors + " / " + name
}
