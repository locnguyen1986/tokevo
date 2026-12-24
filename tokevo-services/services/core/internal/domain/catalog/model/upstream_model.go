package model

import "strings"

func UpstreamModelID(pm *ProviderModel) string {
	if pm == nil {
		return ""
	}
	if id := strings.TrimSpace(pm.ProviderOriginalModelID); id != "" {
		return id
	}
	return stripSyntheticVendor(pm.Kind, strings.TrimSpace(pm.ModelPublicID))
}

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

func nativeBareModelKind(kind ProviderKind) bool {
	switch kind {
	case ProviderCustom, ProviderGoogle, ProviderOpenAI, ProviderAzureOpenAI, ProviderAnthropic:
		return true
	default:
		return false
	}
}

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
