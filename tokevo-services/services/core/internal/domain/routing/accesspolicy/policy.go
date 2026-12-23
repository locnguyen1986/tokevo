package accesspolicy

import "sort"

type ScopeKind string

const (
	ScopePlatform ScopeKind = "platform"
	ScopeOrg      ScopeKind = "org"
	ScopeTeam     ScopeKind = "team"
	ScopeUser     ScopeKind = "user"
	ScopeAPIKey   ScopeKind = "api_key"
)

type EnforcementMode string

const (
	ModeObserve EnforcementMode = "observe"
	ModeBlock   EnforcementMode = "block"
)

func (p Policy) enforces() bool { return p.EnforcementMode != ModeObserve }

type Policy struct {
	ScopeKind        ScopeKind
	AllowedModels    []string
	AllowedProviders []string
	EnforcementMode  EnforcementMode
}

type Decision struct {
	Allowed  bool
	Reason   ScopeKind
	Enforced bool
}

type Set struct {
	policies []Policy
}

func NewSet(policies ...Policy) Set {
	ordered := make([]Policy, len(policies))
	copy(ordered, policies)
	sort.SliceStable(ordered, func(i, j int) bool {
		return scopeRank(ordered[i].ScopeKind) < scopeRank(ordered[j].ScopeKind)
	})
	return Set{policies: ordered}
}

func scopeRank(k ScopeKind) int {
	switch k {
	case ScopePlatform:
		return 0
	case ScopeOrg:
		return 1
	case ScopeTeam:
		return 2
	case ScopeUser:
		return 3
	case ScopeAPIKey:
		return 4
	default:
		return 5
	}
}

func (s Set) AllowsModel(modelPublicID, providerPublicID string) Decision {
	var observed *Decision
	for _, p := range s.policies {
		if permits(p.AllowedModels, modelPublicID) && permits(p.AllowedProviders, providerPublicID) {
			continue
		}
		if p.enforces() {
			return refusal(p)
		}
		if observed == nil {
			d := refusal(p)
			observed = &d
		}
	}
	if observed != nil {
		return *observed
	}
	return Decision{Allowed: true, Enforced: true}
}

func refusal(p Policy) Decision {
	return Decision{
		Allowed:  false,
		Reason:   p.ScopeKind,
		Enforced: p.enforces(),
	}
}

func permits(allowed []string, candidate string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, a := range allowed {
		if a == candidate {
			return true
		}
	}
	return false
}

func (s Set) FilterModels(candidates []Candidate) []Candidate {
	out := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		if d := s.AllowsModel(c.ModelPublicID, c.ProviderPublicID); d.Allowed || !d.Enforced {
			out = append(out, c)
		}
	}
	return out
}

type Candidate struct {
	ModelPublicID    string
	ProviderPublicID string
}
