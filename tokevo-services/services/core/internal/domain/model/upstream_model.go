package model

import "strings"

// UpstreamModelID is the provider's own model id a forward must carry.
//
// ProviderOriginalModelID is authoritative: it is what the provider listed,
// and what an administrator mapped a discovered row to. A row created before
// that column was populated (or built by hand) can have none; forwarding the
// public id then leaks the vendor namespace this catalog synthesises
// ("google/gemini-4-carbon-medium") to an upstream that only knows the bare
// id ("gemini-4-carbon-medium"). For the native Google, Anthropic and OpenAI
// families — and for a custom provider standing in for them, as the in-cluster
// CLI proxy is — the fallback strips that namespace. Every other id is
// returned unchanged, so an aggregator that really does take "owner/model"
// keeps it.
func UpstreamModelID(pm *ProviderModel) string {
	if pm == nil {
		return ""
	}
	if id := strings.TrimSpace(pm.ProviderOriginalModelID); id != "" {
		return id
	}
	return stripSyntheticVendor(pm.Kind, strings.TrimSpace(pm.ModelPublicID))
}

// FamilyVendor is the vendor a bare model id's family implies. It lets a
// namespaced request ("google/gemini-4-x") reach a row stored under the legacy
// bare spelling ("gemini-4-x") without letting a different vendor's namespace
// ("acme/gpt-6-x") claim another vendor's model.
func FamilyVendor(model string) (string, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	m = stripModelsPrefix(m)
	switch {
	case strings.HasPrefix(m, "gemini"), strings.HasPrefix(m, "gemma"):
		return "google", true
	case strings.HasPrefix(m, "claude"):
		return "anthropic", true
	case strings.HasPrefix(m, "gpt"), strings.HasPrefix(m, "o1"),
		strings.HasPrefix(m, "o3"), strings.HasPrefix(m, "o4"):
		return "openai", true
	}
	return "", false
}

// nativeBareModelKind reports whether a provider kind's API takes the bare
// model id rather than a namespaced one. Only these kinds are candidates for
// the fallback above; an aggregator kind keeps its public id.
func nativeBareModelKind(kind ProviderKind) bool {
	switch kind {
	case ProviderCustom, ProviderGoogle, ProviderOpenAI, ProviderAzureOpenAI, ProviderAnthropic:
		return true
	default:
		return false
	}
}

// stripSyntheticVendor removes a vendor prefix only when the prefix matches
// the model family the bare name already implies, so a name whose separator
// is part of the upstream id is left alone.
func stripSyntheticVendor(kind ProviderKind, publicID string) string {
	if !nativeBareModelKind(kind) {
		return publicID
	}
	vendor, model, ok := strings.Cut(publicID, "/")
	if !ok || vendor == "" || model == "" || strings.Contains(model, "/") {
		return publicID
	}
	lowerModel := strings.ToLower(model)
	switch strings.ToLower(vendor) {
	case "google":
		if strings.HasPrefix(lowerModel, "gemini") || strings.HasPrefix(lowerModel, "gemma") {
			return model
		}
	case "anthropic":
		if strings.HasPrefix(lowerModel, "claude") {
			return model
		}
	case "openai":
		if strings.HasPrefix(lowerModel, "gpt") || strings.HasPrefix(lowerModel, "o1") ||
			strings.HasPrefix(lowerModel, "o3") || strings.HasPrefix(lowerModel, "o4") {
			return model
		}
	}
	return publicID
}
