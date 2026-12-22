package model

import (
	"regexp"
	"strings"

	"github.com/rs/zerolog/log"

	"tokevo/core/internal/utils/httpclients/chat"
)

// ExcludeSyncedModels drops the listed models whose upstream id matches the
// provider's sync_exclude_pattern (MetadataKeySyncExcludePattern). A pattern
// that no longer compiles (it was validated when saved) excludes nothing and
// is logged, rather than failing the sync.
func ExcludeSyncedModels(provider *Provider, models []chat.Model) []chat.Model {
	if provider == nil || len(models) == 0 {
		return models
	}
	pattern := strings.TrimSpace(provider.Metadata[MetadataKeySyncExcludePattern])
	if pattern == "" {
		return models
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		log.Warn().Err(err).Str("provider", provider.PublicID).Msg("[sync] sync_exclude_pattern does not compile; excluding nothing")
		return models
	}
	kept := make([]chat.Model, 0, len(models))
	for _, m := range models {
		if re.MatchString(strings.TrimSpace(m.ID)) {
			continue
		}
		kept = append(kept, m)
	}
	return kept
}

// keepUnlisted returns a predicate over a provider's offerings that sync keeps
// running while its listing omits them (MetadataKeySyncKeepUnlistedPattern),
// matched on the upstream id the offering forwards to (its model key when it
// stores none). Nil when the provider sets no usable pattern.
func keepUnlisted(provider *Provider) func(*ProviderModel) bool {
	if provider == nil {
		return nil
	}
	pattern := strings.TrimSpace(provider.Metadata[MetadataKeySyncKeepUnlistedPattern])
	if pattern == "" {
		return nil
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		log.Warn().Err(err).Str("provider", provider.PublicID).Msg("[sync] sync_keep_unlisted_pattern does not compile; keeping nothing")
		return nil
	}
	return func(pm *ProviderModel) bool {
		if pm == nil {
			return false
		}
		id := strings.TrimSpace(pm.ProviderOriginalModelID)
		if id == "" {
			id = pm.ModelPublicID
		}
		return re.MatchString(id)
	}
}

// withoutKept drops the offerings keep reports.
func withoutKept(offerings []*ProviderModel, keep func(*ProviderModel) bool) []*ProviderModel {
	if keep == nil {
		return offerings
	}
	out := make([]*ProviderModel, 0, len(offerings))
	for _, pm := range offerings {
		if !keep(pm) {
			out = append(out, pm)
		}
	}
	return out
}
