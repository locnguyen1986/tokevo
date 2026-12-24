package usagelimits

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

type LimitDimension string

const (
	DimensionUSD         LimitDimension = "usd"
	DimensionRequests    LimitDimension = "requests"
	DimensionTotalTokens LimitDimension = "total_tokens"
)

var allDimensions = []LimitDimension{DimensionUSD, DimensionRequests, DimensionTotalTokens}

type ClampViolation struct {
	PolicyID               int64           `json:"policy_id,omitempty"`
	Dimension              LimitDimension  `json:"dimension"`
	RequestedLimit         decimal.Decimal `json:"requested_limit"`
	RequestedWindowKind    WindowKind      `json:"requested_window_kind"`
	ParentWindowKind       WindowKind      `json:"parent_window_kind"`
	RequestedWindowSeconds int             `json:"requested_window_seconds"`
	ParentPolicyID         int64           `json:"parent_policy_id"`
	ParentScopeKind        ScopeKind       `json:"parent_scope_kind"`
	ParentLimit            decimal.Decimal `json:"parent_limit"`
	ParentWindowSeconds    int             `json:"parent_window_seconds"`
	WindowsDiffer          bool            `json:"windows_differ,omitempty"`
}

type ClampError struct {
	Violations []ClampViolation
}

func (e *ClampError) Error() string {
	if e == nil || len(e.Violations) == 0 {
		return "usage limit exceeds parent policy"
	}
	v := e.Violations[0]
	return fmt.Sprintf("%s limit %s exceeds %s policy %d limit %s",
		v.Dimension, v.RequestedLimit.String(), v.ParentScopeKind, v.ParentPolicyID, v.ParentLimit.String())
}

type WriteWarnings struct {
	ChildrenExceeding []ClampViolation `json:"children_exceeding,omitempty"`
}

type PolicyWriteResult struct {
	Policy   *Policy        `json:"policy"`
	Warnings *WriteWarnings `json:"warnings,omitempty"`
}

type EffectiveDimension struct {
	Dimension        LimitDimension  `json:"dimension"`
	Limit            decimal.Decimal `json:"limit"`
	WindowKind       WindowKind      `json:"window_kind"`
	WindowSeconds    int             `json:"window_seconds"`
	SourcePolicyID   int64           `json:"source_policy_id"`
	SourceScopeKind  ScopeKind       `json:"source_scope_kind"`
	SourceAllocation Allocation      `json:"source_allocation"`
	EnforcementMode  EnforcementMode `json:"enforcement_mode"`
}

type EffectiveLimitGroup struct {
	Provider      *string              `json:"provider,omitempty"`
	Model         *string              `json:"model,omitempty"`
	ModelIDs      []string             `json:"model_ids,omitempty"`
	ModelPatterns []string             `json:"model_patterns,omitempty"`
	Source        *string              `json:"source,omitempty"`
	TagMatch      []string             `json:"tag_match,omitempty"`
	Dimensions    []EffectiveDimension `json:"dimensions"`
}

type EffectiveLimitsResult struct {
	ScopeKind ScopeKind             `json:"scope_kind"`
	ScopeID   *uint                 `json:"scope_id,omitempty"`
	Groups    []EffectiveLimitGroup `json:"groups"`
}

func AncestorChain(kind ScopeKind) []ScopeKind {
	switch kind {
	case ScopeAgent:
		return []ScopeKind{ScopeAgent, ScopeOrganization, ScopePlatform}
	case ScopeUser, ScopeTeam:
		return []ScopeKind{ScopeOrganization, ScopePlatform}
	case ScopeOrganization:
		return []ScopeKind{ScopePlatform}
	default:
		return nil
	}
}

func IsComparableAncestor(child, candidate Policy) bool {
	if !samePeriod(child, candidate) {
		return false
	}
	if !candidate.Enabled {
		return false
	}
	chain := AncestorChain(child.ScopeKind)
	at := -1
	for i, kind := range chain {
		if candidate.ScopeKind == kind {
			at = i
			break
		}
	}
	if at < 0 {
		return false
	}
	if candidate.ScopeKind == ScopeAgent && !agentBudgetCovers(candidate, child) {
		return false
	}
	if !filterCovers(candidate.Provider, child.Provider) ||
		!modelFilterCovers(candidate, child) ||
		!filterCovers(candidate.Source, child.Source) {
		return false
	}
	return allocationClamps(candidate, child)
}

func filterCovers(ancestor, child *string) bool {
	if ancestor == nil {
		return true
	}
	return child != nil && strings.EqualFold(*ancestor, *child)
}

func allocationClamps(ancestor, child Policy) bool {
	if ancestor.Allocation == AllocationShared {
		return true
	}
	if child.ScopeKind == ScopeAgent && ancestor.ScopeKind != ScopeAgent {
		return true
	}
	return child.ScopeKind == ScopeUser || child.Allocation == AllocationPerUser ||
		(ancestor.Allocation == AllocationPerTag && child.Allocation == AllocationPerTag)
}

func agentBudgetCovers(ancestor, child Policy) bool {
	if child.ScopeKind != ScopeAgent || ancestor.ScopeID == nil || child.ScopeID == nil || *ancestor.ScopeID != *child.ScopeID {
		return false
	}
	if ancestor.ID != 0 && ancestor.ID == child.ID {
		return false
	}
	if !tagSubset(ancestor.TagMatch, child.TagMatch) {
		return false
	}
	broader := len(ancestor.TagMatch) < len(child.TagMatch)
	switch ancestor.Allocation {
	case AllocationShared:
		return broader || child.Allocation == AllocationPerTag
	case AllocationPerTag:
		return broader && child.Allocation == AllocationPerTag && ancestor.TagKey != nil && child.TagKey != nil && *ancestor.TagKey == *child.TagKey
	default:
		return false
	}
}

func ValidateAgainstAncestors(child Policy, candidates []Policy) []ClampViolation {
	var violations []ClampViolation
	for _, dimension := range allDimensions {
		childLimit := dimensionLimit(child, dimension)
		if childLimit == nil {
			continue
		}
		for _, candidate := range orderNearestFirst(child, candidates) {
			if candidate.ID != 0 && candidate.ID == child.ID {
				continue
			}
			if !IsComparableAncestor(child, candidate) {
				continue
			}
			parentLimit := dimensionLimit(candidate, dimension)
			if parentLimit == nil {
				continue
			}
			windowsDiffer := NormalizedWindowKind(child.WindowKind) == WindowFixed && candidate.WindowSeconds != child.WindowSeconds
			exceeds := false
			if windowsDiffer {
				exceeds = rate(*childLimit, child.WindowSeconds).GreaterThan(rate(*parentLimit, candidate.WindowSeconds))
			} else {
				exceeds = childLimit.GreaterThan(*parentLimit)
			}
			if !exceeds {
				continue
			}
			violations = append(violations, ClampViolation{
				Dimension:              dimension,
				RequestedLimit:         *childLimit,
				RequestedWindowSeconds: child.WindowSeconds,
				RequestedWindowKind:    NormalizedWindowKind(child.WindowKind),
				ParentWindowKind:       NormalizedWindowKind(candidate.WindowKind),
				ParentPolicyID:         candidate.ID,
				ParentScopeKind:        candidate.ScopeKind,
				ParentLimit:            *parentLimit,
				ParentWindowSeconds:    candidate.WindowSeconds,
				WindowsDiffer:          windowsDiffer,
			})
		}
	}
	return violations
}

func ValidateDescendants(parent Policy, descendants []Policy) []ClampViolation {
	var violations []ClampViolation
	for _, descendant := range descendants {
		if !descendant.Enabled {
			continue
		}
		for _, violation := range ValidateAgainstAncestors(descendant, []Policy{parent}) {
			violation.PolicyID = descendant.ID
			violations = append(violations, violation)
		}
	}
	return violations
}

func ResolveEffective(policies []Policy) []EffectiveLimitGroup {
	enabled := make([]Policy, 0, len(policies))
	for _, p := range policies {
		if p.Enabled {
			enabled = append(enabled, p)
		}
	}

	groups := make([]EffectiveLimitGroup, 0)
	seen := make(map[string]bool)
	for _, p := range enabled {
		key := filterKey(p) + "\x00" + periodKey(p) + "\x00" + string(p.EnforcementMode) + "\x00" + string(p.Allocation)
		if seen[key] {
			continue
		}
		seen[key] = true

		applicable := make([]Policy, 0, len(enabled))
		for _, q := range enabled {
			if q.EnforcementMode == p.EnforcementMode && q.Allocation == p.Allocation && samePeriod(q, p) && filterCovers(q.Provider, p.Provider) &&
				modelFilterCovers(q, p) &&
				filterCovers(q.Source, p.Source) &&
				tagSubset(q.TagMatch, p.TagMatch) {
				applicable = append(applicable, q)
			}
		}

		group := EffectiveLimitGroup{Provider: p.Provider, Model: p.Model, ModelIDs: p.ModelIDs, ModelPatterns: p.ModelPatterns, Source: p.Source, TagMatch: p.TagMatch}
		for _, dimension := range allDimensions {
			var best *EffectiveDimension
			var bestRate decimal.Decimal
			for _, q := range applicable {
				limit := dimensionLimit(q, dimension)
				if limit == nil {
					continue
				}
				qRate := rate(*limit, q.WindowSeconds)
				if NormalizedWindowKind(q.WindowKind) != WindowFixed {
					qRate = *limit
				}
				better := best == nil || qRate.LessThan(bestRate) ||
					(qRate.Equal(bestRate) && scopeSpecificity(q.ScopeKind) > scopeSpecificity(best.SourceScopeKind))
				if !better {
					continue
				}
				bestRate = qRate
				best = &EffectiveDimension{
					Dimension:        dimension,
					Limit:            *limit,
					WindowKind:       NormalizedWindowKind(q.WindowKind),
					WindowSeconds:    q.WindowSeconds,
					SourcePolicyID:   q.ID,
					SourceScopeKind:  q.ScopeKind,
					SourceAllocation: q.Allocation,
					EnforcementMode:  q.EnforcementMode,
				}
			}
			if best != nil {
				group.Dimensions = append(group.Dimensions, *best)
			}
		}
		if len(group.Dimensions) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

func ApplyPatch(policy *Policy, patch PolicyPatch) {
	if policy == nil {
		return
	}
	if patch.ScopeKind != nil {
		policy.ScopeKind = *patch.ScopeKind
	}
	if patch.ScopeID != nil {
		policy.ScopeID = clonePtr(*patch.ScopeID)
	}
	if patch.Allocation != nil {
		policy.Allocation = *patch.Allocation
	}
	if patch.WindowKind != nil {
		policy.WindowKind = *patch.WindowKind
	}
	if patch.WindowSeconds != nil {
		policy.WindowSeconds = *patch.WindowSeconds
	}
	if patch.RollingDays != nil {
		policy.RollingDays = clonePtr(*patch.RollingDays)
	}
	if patch.StartsAt != nil {
		policy.StartsAt = clonePtr(*patch.StartsAt)
	}
	if patch.EndsAt != nil {
		policy.EndsAt = clonePtr(*patch.EndsAt)
	}
	if patch.TimeZone != nil {
		policy.TimeZone = strings.TrimSpace(*patch.TimeZone)
	}
	if patch.ModelIDs != nil {
		policy.ModelIDs = normalizedList(*patch.ModelIDs)
	}
	if patch.ModelPatterns != nil {
		policy.ModelPatterns = normalizedList(*patch.ModelPatterns)
	}
	if patch.Name != nil {
		policy.Name = NormalizeStringPtr(*patch.Name)
	}
	if patch.LimitUSD != nil {
		policy.LimitUSD = clonePtr(*patch.LimitUSD)
	}
	if patch.LimitRequests != nil {
		policy.LimitRequests = clonePtr(*patch.LimitRequests)
	}
	if patch.LimitTotalTokens != nil {
		policy.LimitTotalTokens = clonePtr(*patch.LimitTotalTokens)
	}
	if patch.Provider != nil {
		policy.Provider = NormalizeStringPtr(*patch.Provider)
	}
	if patch.Model != nil {
		policy.Model = NormalizeStringPtr(*patch.Model)
	}
	if patch.Source != nil {
		policy.Source = NormalizeStringPtr(*patch.Source)
	}
	if patch.ExcludeOrgKey != nil {
		policy.ExcludeOrgKey = *patch.ExcludeOrgKey
	}
	if patch.Enabled != nil {
		policy.Enabled = *patch.Enabled
	}
	if patch.EnforcementMode != nil {
		policy.EnforcementMode = *patch.EnforcementMode
	}
	if patch.AlertThresholds != nil {
		policy.AlertThresholds = NormalizeAlertThresholds(*patch.AlertThresholds)
	}
	if patch.Description != nil {
		policy.Description = NormalizeStringPtr(*patch.Description)
	}
	if patch.TagMatch != nil {
		policy.TagMatch = NormalizeTagMatch(*patch.TagMatch)
	}
	if patch.TagKey != nil {
		policy.TagKey = NormalizeTagKey(*patch.TagKey)
	}
}

func dimensionLimit(p Policy, dimension LimitDimension) *decimal.Decimal {
	switch dimension {
	case DimensionUSD:
		return clonePtr(p.LimitUSD)
	case DimensionRequests:
		if p.LimitRequests != nil {
			v := decimal.NewFromInt(*p.LimitRequests)
			return &v
		}
	case DimensionTotalTokens:
		if p.LimitTotalTokens != nil {
			v := decimal.NewFromInt(*p.LimitTotalTokens)
			return &v
		}
	}
	return nil
}

func rate(limit decimal.Decimal, windowSeconds int) decimal.Decimal {
	if windowSeconds <= 0 {
		windowSeconds = DefaultWindowSeconds
	}
	return limit.Div(decimal.NewFromInt(int64(windowSeconds)))
}

func orderNearestFirst(child Policy, candidates []Policy) []Policy {
	chain := AncestorChain(child.ScopeKind)
	ordered := make([]Policy, 0, len(candidates))
	for _, kind := range chain {
		for _, candidate := range candidates {
			if candidate.ScopeKind == kind {
				ordered = append(ordered, candidate)
			}
		}
	}
	return ordered
}

func scopeSpecificity(kind ScopeKind) int {
	switch kind {
	case ScopeAgent:
		return 4
	case ScopeUser:
		return 3
	case ScopeTeam:
		return 2
	case ScopeOrganization:
		return 1
	default:
		return 0
	}
}

func filterKey(p Policy) string {
	part := func(v *string) string {
		if v == nil {
			return ""
		}
		return strings.ToLower(strings.TrimSpace(*v))
	}
	return part(p.Provider) + "\x00" + modelSetKey(p) + "\x00" + part(p.Source) + "\x00" + strings.Join(p.TagMatch, ",")
}

func periodKey(p Policy) string {
	kind := NormalizedWindowKind(p.WindowKind)
	key := string(kind)
	if IsZoned(kind) {
		key += "@" + p.Location().String()
	}
	switch kind {
	case WindowRolling:
		if p.RollingDays != nil {
			key += fmt.Sprintf("/%dd", *p.RollingDays)
		}
	case WindowDateRange:
		if p.StartsAt != nil && p.EndsAt != nil {
			key += "/" + p.StartsAt.UTC().Format("20060102T150405") + "-" + p.EndsAt.UTC().Format("20060102T150405")
		}
	default:
	}
	return key
}

func clonePtr[T any](in *T) *T {
	if in == nil {
		return nil
	}
	v := *in
	return &v
}
