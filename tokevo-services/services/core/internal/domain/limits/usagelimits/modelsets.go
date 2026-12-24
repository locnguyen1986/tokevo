package usagelimits

import (
	"errors"
	"sort"
	"strings"
)

const MaxModelSetEntries = 50

const maxModelIDLength = 128

type UnknownModelsError struct {
	Models []string `json:"unknown_models"`
}

func (e *UnknownModelsError) Error() string {
	return "unknown_model: " + strings.Join(e.Models, ", ")
}

func IsUnknownModels(err error) (*UnknownModelsError, bool) {
	var target *UnknownModelsError
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

func (p Policy) HasModelSet() bool {
	return len(p.ModelIDs) > 0 || len(p.ModelPatterns) > 0
}

func PatternPrefix(pattern string) string {
	return strings.TrimSuffix(pattern, "*")
}

func (p Policy) MatchesModel(model string) bool {
	model = strings.ToLower(strings.TrimSpace(model))
	if !p.HasModelSet() {
		return p.Model == nil || strings.EqualFold(*p.Model, model)
	}
	for _, id := range p.ModelIDs {
		if id == model {
			return true
		}
	}
	for _, pattern := range p.ModelPatterns {
		if strings.HasPrefix(model, PatternPrefix(pattern)) {
			return true
		}
	}
	return false
}

func NormalizeModelSet(policy *Policy) {
	policy.ModelIDs = normalizedList(policy.ModelIDs)
	policy.ModelPatterns = normalizedList(policy.ModelPatterns)
}

func normalizedList(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func validateModelSet(policy Policy) error {
	if len(policy.ModelIDs) > MaxModelSetEntries || len(policy.ModelPatterns) > MaxModelSetEntries {
		return NewValidationError("a budget may list at most %d models and %d patterns", MaxModelSetEntries, MaxModelSetEntries)
	}
	for _, id := range policy.ModelIDs {
		if len(id) > maxModelIDLength || !validModelChars(id) {
			return NewValidationError("invalid model id %q", id)
		}
	}
	for _, pattern := range policy.ModelPatterns {
		prefix := PatternPrefix(pattern)
		if !strings.HasSuffix(pattern, "*") || strings.Contains(prefix, "*") {
			return NewValidationError("model pattern %q must end with a single '*', like anthropic/claude-opus-*", pattern)
		}
		if len(prefix) < 3 || len(pattern) > maxModelIDLength || !validModelChars(prefix) {
			return NewValidationError("invalid model pattern %q", pattern)
		}
	}
	if policy.HasModelSet() && policy.Model != nil {
		return NewValidationError("use model_ids or model_patterns, not the legacy model field, on the same budget")
	}
	return nil
}

func validModelChars(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '/', r == '.', r == '-', r == '_', r == ':', r == '@', r == '+':
		default:
			return false
		}
	}
	return true
}

func modelFilterCovers(ancestor, child Policy) bool {
	if !ancestor.HasModelSet() {
		if ancestor.Model == nil {
			return true
		}
		if !child.HasModelSet() {
			return filterCovers(ancestor.Model, child.Model)
		}
		if len(child.ModelPatterns) > 0 {
			return false
		}
		for _, id := range child.ModelIDs {
			if !strings.EqualFold(id, *ancestor.Model) {
				return false
			}
		}
		return true
	}
	childIDs := child.ModelIDs
	if !child.HasModelSet() {
		if child.Model == nil {
			return false
		}
		childIDs = []string{strings.ToLower(*child.Model)}
	}
	for _, id := range childIDs {
		if !ancestor.MatchesModel(id) {
			return false
		}
	}
	for _, pattern := range child.ModelPatterns {
		covered := false
		for _, candidate := range ancestor.ModelPatterns {
			if strings.HasPrefix(PatternPrefix(pattern), PatternPrefix(candidate)) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

func modelSetKey(p Policy) string {
	if !p.HasModelSet() {
		if p.Model == nil {
			return ""
		}
		return strings.ToLower(strings.TrimSpace(*p.Model))
	}
	return "ids:" + strings.Join(p.ModelIDs, ",") + "|patterns:" + strings.Join(p.ModelPatterns, ",")
}
