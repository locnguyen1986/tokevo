package rbac

import "time"

func NewEmptySnapshot(userID uint, isAPIKey bool) *Snapshot {
	return &Snapshot{
		UserID:      userID,
		IsAPIKey:    isAPIKey,
		Assignments: []Assignment{},
		Permissions: map[string]map[string]bool{},
		LoadedAt:    time.Now(),
	}
}

func NewAPIKeySnapshot(userID uint) *Snapshot {
	return &Snapshot{
		UserID:      userID,
		IsAPIKey:    true,
		Assignments: []Assignment{},
		Permissions: map[string]map[string]bool{
			(Scope{Kind: ScopePlatform}).Key(): {
				"platform.organization.view": true,
			},
		},
		LoadedAt: time.Now(),
	}
}

func NewAPIKeySnapshotForOrg(userID, orgID uint, owner map[string]map[string]bool, version int) *Snapshot {
	snap := NewAPIKeySnapshot(userID)
	snap.Version = version
	if orgID == 0 || owner == nil {
		return snap
	}
	key := (Scope{Kind: ScopeOrg, ID: &orgID}).Key()
	grants, ok := owner[key]
	if !ok || len(grants) == 0 {
		return snap
	}
	bucket := make(map[string]bool, len(grants))
	for perm, allowed := range grants {
		bucket[perm] = allowed
	}
	snap.Permissions[key] = bucket
	return snap
}

func NewSnapshotFromPermissions(userID uint, permissions map[string]map[string]bool, version int) *Snapshot {
	if permissions == nil {
		permissions = map[string]map[string]bool{}
	}
	return &Snapshot{
		UserID:      userID,
		IsAPIKey:    false,
		Assignments: []Assignment{},
		Permissions: permissions,
		LoadedAt:    time.Now(),
		Version:     version,
	}
}
