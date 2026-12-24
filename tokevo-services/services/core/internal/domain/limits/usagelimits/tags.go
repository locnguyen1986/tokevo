package usagelimits

import (
	"regexp"
	"sort"
	"strings"
)

const (
	TagSubjectPrefix = "tag:"
	MaxTagMatch      = 8

	TagRefusalMissing   = "missing"
	TagRefusalAmbiguous = "ambiguous"
	TagRefusalMalformed = "malformed"
)

var (
	tagShape    = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/@-]{0,63}$`)
	tagKeyShape = regexp.MustCompile(`^[a-z0-9][a-z0-9._/@-]{0,31}$`)
)

type TagRefusal struct {
	PolicyID   int64   `json:"policy_id"`
	PolicyName *string `json:"policy_name,omitempty"`
	TagKey     string  `json:"tag_key"`
	Reason     string  `json:"reason"`
}

func (r *TagRefusal) Message() string {
	switch r.Reason {
	case TagRefusalAmbiguous:
		return "this agent's budget allows one allowance per " + r.TagKey + ": tag, and the request carries more than one; send exactly one X-Tokevo-Tag " + r.TagKey + ":<value>"
	case TagRefusalMalformed:
		return "this agent's budget allows one allowance per " + r.TagKey + ": tag, and the request's " + r.TagKey + ": tag is malformed; tags must match ^[a-z0-9][a-z0-9._:/@-]{0,63}$"
	default:
		return "this agent's budget allows one allowance per " + r.TagKey + ": tag, and the request carries none; send X-Tokevo-Tag " + r.TagKey + ":<value>"
	}
}

func TagValue(policy Policy, subject Subject) (string, string) {
	if policy.TagKey == nil {
		return "", TagRefusalMissing
	}
	key := *policy.TagKey
	for _, malformed := range subject.MalformedTagKeys {
		if malformed == key {
			return "", TagRefusalMalformed
		}
	}
	prefix := key + ":"
	found, count := "", 0
	for _, tag := range subject.Tags {
		if strings.HasPrefix(tag, prefix) && len(tag) > len(prefix) {
			found = tag
			count++
		}
	}
	switch count {
	case 0:
		return "", TagRefusalMissing
	case 1:
		return found, ""
	default:
		return "", TagRefusalAmbiguous
	}
}

func CheckTagValues(policies []Policy, subject Subject) *TagRefusal {
	for _, policy := range policies {
		if policy.Allocation != AllocationPerTag {
			continue
		}
		if _, reason := TagValue(policy, subject); reason != "" {
			key := ""
			if policy.TagKey != nil {
				key = *policy.TagKey
			}
			return &TagRefusal{PolicyID: policy.ID, PolicyName: policy.Name, TagKey: key, Reason: reason}
		}
	}
	return nil
}

func ParseRequestTags(values []string) (tags []string, malformedKeys []string) {
	seenTag, seenKey := map[string]bool{}, map[string]bool{}
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			v := strings.ToLower(strings.TrimSpace(part))
			if v == "" {
				continue
			}
			if tagShape.MatchString(v) {
				if !seenTag[v] {
					seenTag[v] = true
					tags = append(tags, v)
				}
				continue
			}
			if i := strings.IndexByte(v, ':'); i > 0 {
				if key := v[:i]; !seenKey[key] {
					seenKey[key] = true
					malformedKeys = append(malformedKeys, key)
				}
			}
		}
	}
	sort.Strings(tags)
	sort.Strings(malformedKeys)
	return tags, malformedKeys
}

func NormalizeTagMatch(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, tag := range tags {
		v := strings.ToLower(strings.TrimSpace(tag))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func NormalizeTagKey(key *string) *string {
	if key == nil {
		return nil
	}
	v := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(*key)), ":")
	if v == "" {
		return nil
	}
	return &v
}

func validateTagFields(policy Policy) error {
	if policy.ScopeKind != ScopeAgent {
		if len(policy.TagMatch) > 0 || policy.TagKey != nil {
			return NewValidationError("tag_match and tag_key are only valid on agent budgets")
		}
		if policy.Allocation == AllocationPerTag {
			return NewValidationError("per_tag allocation is only valid on agent budgets")
		}
		return nil
	}
	if policy.Allocation != AllocationShared && policy.Allocation != AllocationPerTag {
		return NewValidationError("agent budgets use shared or per_tag allocation")
	}
	if (policy.Allocation == AllocationPerTag) != (policy.TagKey != nil) {
		return NewValidationError("per_tag allocation requires tag_key, and tag_key requires per_tag allocation")
	}
	if policy.TagKey != nil && !tagKeyShape.MatchString(*policy.TagKey) {
		return NewValidationError("tag_key must match ^[a-z0-9][a-z0-9._/@-]{0,31}$ (the part of a tag before ':')")
	}
	if len(policy.TagMatch) > MaxTagMatch {
		return NewValidationError("tag_match accepts at most %d tags", MaxTagMatch)
	}
	for _, tag := range policy.TagMatch {
		if !tagShape.MatchString(tag) {
			return NewValidationError("tag_match: every tag must match ^[a-z0-9][a-z0-9._:/@-]{0,63}$")
		}
		if policy.TagKey != nil && strings.HasPrefix(tag, *policy.TagKey+":") {
			return NewValidationError("tag_match may not name a value of tag_key %q; the per-tag allowance already separates them", *policy.TagKey)
		}
	}
	return nil
}

func tagSubset(sub, super []string) bool {
	set := make(map[string]bool, len(super))
	for _, tag := range super {
		set[tag] = true
	}
	for _, tag := range sub {
		if !set[tag] {
			return false
		}
	}
	return true
}
