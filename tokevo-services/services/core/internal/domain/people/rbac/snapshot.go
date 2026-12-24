package rbac

func (s *Snapshot) Can(scope Scope, permission string) bool {
	if s == nil {
		return false
	}
	bucket, ok := s.Permissions[scope.Key()]
	if !ok {
		return false
	}
	return bucket[permission]
}

func (s *Snapshot) CanAny(scope Scope, permissions ...string) bool {
	if s == nil || len(permissions) == 0 {
		return false
	}
	bucket, ok := s.Permissions[scope.Key()]
	if !ok {
		return false
	}
	for _, p := range permissions {
		if bucket[p] {
			return true
		}
	}
	return false
}

func (s *Snapshot) Resolve(scope Scope) RoleName {
	if s == nil {
		return ""
	}
	var best RoleName
	bestRank := -1
	for _, a := range s.Assignments {
		if a.ScopeKind != scope.Kind {
			continue
		}
		if !scopeIDMatches(a.ScopeID, scope.ID) {
			continue
		}
		if rank := a.RoleName.Rank(); rank > bestRank {
			bestRank = rank
			best = a.RoleName
		}
	}
	return best
}

func (s *Snapshot) HasMinimumRole(scope Scope, min RoleName) bool {
	if !min.IsSystem() {
		return false
	}
	return s.Resolve(scope).Rank() >= min.Rank()
}

func (s *Snapshot) AssignmentsAt(scope Scope) []Assignment {
	if s == nil {
		return nil
	}
	out := make([]Assignment, 0)
	for _, a := range s.Assignments {
		if a.ScopeKind != scope.Kind {
			continue
		}
		if !scopeIDMatches(a.ScopeID, scope.ID) {
			continue
		}
		out = append(out, a)
	}
	return out
}

func (s *Snapshot) Scopes() []Scope {
	if s == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(s.Assignments))
	out := make([]Scope, 0, len(s.Assignments))
	for _, a := range s.Assignments {
		sc := Scope{Kind: a.ScopeKind, ID: a.ScopeID}
		k := sc.Key()
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, sc)
	}
	return out
}

func scopeIDMatches(a, b *uint) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
