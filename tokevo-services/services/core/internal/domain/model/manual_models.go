package model

import (
	"strings"

	"tokevo/core/internal/utils/httpclients/chat"
)

// maxManualModelIDs bounds how many ids one provider can name by hand.
const maxManualModelIDs = 100

// ManualModelIDs is the provider's MetadataKeyManualModelIDs value as a list
// without blanks or repeats.
func ManualModelIDs(provider *Provider) []string {
	if provider == nil {
		return nil
	}
	fields := strings.FieldsFunc(provider.Metadata[MetadataKeyManualModelIDs], func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	})
	ids := make([]string, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		id := strings.TrimSpace(field)
		if _, repeated := seen[id]; id == "" || repeated {
			continue
		}
		if len(ids) == maxManualModelIDs {
			break
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

// WithManualModels adds the ids missing from the provider's own list.
func WithManualModels(listed []chat.Model, ids []string) []chat.Model {
	if len(ids) == 0 {
		return listed
	}
	known := make(map[string]struct{}, len(listed))
	for _, m := range listed {
		known[strings.TrimSpace(m.ID)] = struct{}{}
	}
	out := append(make([]chat.Model, 0, len(listed)+len(ids)), listed...)
	for _, id := range ids {
		if _, ok := known[id]; !ok {
			out = append(out, chat.Model{ID: id, Object: "model", Raw: map[string]any{"id": id}})
		}
	}
	return out
}
