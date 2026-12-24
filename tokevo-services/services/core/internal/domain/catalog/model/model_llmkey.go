package model

import (
	"regexp"
	"strings"
)

func NormalizeModelKey(pk ProviderKind, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	if v, m, ok := splitPair(raw, ":"); ok && likelyVendor(v) {
		return joinKM(slug(v), slug(m))
	}

	if pk == ProviderGoogle && strings.HasPrefix(strings.ToLower(raw), "models/") {
		name := strings.TrimPrefix(raw, "models/")
		return joinKM("google", slug(name))
	}

	if pk == ProviderAWSBedrock {
		return normalizeBedrockModel(raw)
	}

	fallbackVendor := ""
	switch pk {
	case ProviderJan, ProviderOpenRouter, ProviderTogetherAI, ProviderVercelAI, ProviderDeepInfra, ProviderReplicate, ProviderHuggingFace:
		fallbackVendor = getProviderVendorName(pk)
	default:
	}
	if vendor, model, ok := parseOwnerModelPair(raw, fallbackVendor); ok {
		return joinKM(vendor, model)
	}

	if pk == ProviderOllama && strings.Contains(raw, ":") {
		return normalizeOllamaModel(raw)
	}

	return normalizeByProvider(pk, raw)
}

func normalizeBedrockModel(raw string) string {
	main := strings.SplitN(raw, ":", 2)[0]
	if segs := strings.SplitN(main, ".", 2); len(segs) == 2 {
		vendor := slug(segs[0])
		model := slug(segs[1])
		vendor = remapVendorFromFamily(vendor, model)
		return joinKM(vendor, model)
	}
	return inferFromFamily(raw)
}

func normalizeOllamaModel(raw string) string {
	base, tag, _ := splitPair(raw, ":")
	model := slug(base + "-" + tag)
	vendor := vendorFromFamilyPrefix(base)
	return joinKM(vendor, model)
}

func normalizeByProvider(pk ProviderKind, raw string) string {
	switch pk {
	case ProviderOpenAI, ProviderAzureOpenAI:
		return joinKM("openai", slug(raw))
	case ProviderAnthropic:
		return joinKM("anthropic", slug(raw))
	case ProviderGoogle:
		return joinKM("google", slug(stripModelsPrefix(raw)))
	case ProviderMistral:
		return joinKM("mistral", slug(raw))
	case ProviderCohere:
		return joinKM("cohere", slug(raw))
	case ProviderGroq:
		return inferFromFamily(raw)
	case ProviderPerplexity:
		r := strings.ToLower(raw)
		if strings.HasPrefix(r, "pplx") || strings.Contains(r, "sonar") {
			return joinKM("perplexity", slug(raw))
		}
		return inferFromFamily(raw)
	case ProviderJan, ProviderOpenRouter, ProviderTogetherAI, ProviderVercelAI, ProviderDeepInfra, ProviderReplicate, ProviderHuggingFace:
		return joinKM(getProviderVendorName(pk), slug(raw))
	case ProviderJev:
		return joinKM("jev", slug(raw))
	case ProviderCustom:
		return inferFromFamily(raw)
	default:
		return inferFromFamily(raw)
	}
}

const unknownVendor = "unknown"

var knownVendors = map[string]bool{
	"openai":     true,
	"anthropic":  true,
	"gemini":     true,
	"google":     true,
	"mistral":    true,
	"mistralai":  true,
	"meta":       true,
	"meta-llama": true,
	"cohere":     true,
	"qwen":       true,
	"qwen2":      true,
	"qwen2.5":    true,
	"qwen3":      true,
	"tii":        true,
	"tiiuae":     true,
	"databricks": true,
	"aws":        true,
	"azure":      true,
	"perplexity": true,
	"microsoft":  true,
	"deepmind":   true,
	"01-ai":      true,
	"zhipu":      true,
	"jev":        true,
}

var bareFamilyVendors = []struct{ prefix, vendor string }{
	{"deepseek", "deepseek"},
	{"minimax", "minimax"},
	{"kimi", "moonshot"},
	{"moonshot", "moonshot"},
	{"grok", "xai"},
}

var dottedVendors = map[string]string{
	"anthropic": "anthropic", "openai": "openai", "meta": "meta", "mistral": "mistral",
	"cohere": "cohere", "amazon": "amazon", "ai21": "ai21", "deepseek": "deepseek",
	"minimax": "minimax", "moonshot": "moonshot", "moonshotai": "moonshot", "qwen": "qwen",
	"google": "google", "writer": "writer", "xai": "xai",
}

func parseOwnerModelPair(raw string, fallbackVendor string) (vendor, model string, ok bool) {
	owner, name, found := splitPair(raw, "/")
	if !found || owner == "" || name == "" || strings.Contains(owner, " ") {
		return "", "", false
	}

	ownerSlug := slug(owner)
	if n, ver, has := splitPair(name, ":"); has && n != "" {
		name = n + "-" + ver
	}
	modelSlug := slug(strings.ReplaceAll(name, ":", "-"))

	vendor = remapVendorFromFamily(ownerSlug, modelSlug)
	if vendor == ownerSlug && !isKnownVendor(vendor) && fallbackVendor != "" {
		vendor = fallbackVendor
	}

	return vendor, modelSlug, true
}

var nonAlnumDashDot = regexp.MustCompile(`[^a-z0-9\-\.:\/]`)

func slug(input string) string {
	output := strings.TrimSpace(strings.ToLower(input))
	output = strings.ReplaceAll(output, "_", "-")
	output = strings.Join(strings.Fields(output), "-")
	output = nonAlnumDashDot.ReplaceAllString(output, "")
	return output
}

func joinKM(vendor, model string) string {
	vendor = strings.Trim(vendor, "/")
	model = strings.Trim(model, "/")
	if vendor == "" {
		vendor = "unknown"
	}
	return vendor + "/" + model
}

func splitPair(s, sep string) (string, string, bool) {
	i := strings.Index(s, sep)
	if i < 0 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

func likelyVendor(s string) bool {
	v := strings.ToLower(s)
	switch v {
	case "openai", "anthropic", "gemini", "google", "mistral", "meta", "cohere":
		return true
	default:
		return isKnownVendor(v)
	}
}

func isKnownVendor(s string) bool {
	return knownVendors[strings.ToLower(s)]
}

func getProviderVendorName(pk ProviderKind) string {
	switch pk {
	case ProviderJan:
		return "jan"
	case ProviderOpenRouter:
		return "openrouter"
	case ProviderTogetherAI:
		return "together"
	case ProviderVercelAI:
		return "vercel"
	case ProviderDeepInfra:
		return "deepinfra"
	case ProviderReplicate:
		return "replicate"
	case ProviderHuggingFace:
		return "huggingface"
	default:
		return strings.ToLower(string(pk))
	}
}

func stripModelsPrefix(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "models/") {
		return s[7:]
	}
	return s
}

func vendorFromFamilyPrefix(modelBase string) string {
	m := strings.ToLower(modelBase)
	switch {
	case strings.HasPrefix(m, "llama"):
		return "meta"
	case strings.HasPrefix(m, "gemma"):
		return "google"
	case strings.HasPrefix(m, "mixtral"), strings.HasPrefix(m, "mistral"):
		return "mistral"
	case strings.HasPrefix(m, "qwen"):
		return "qwen"
	case strings.HasPrefix(m, "phi"):
		return "microsoft"
	case strings.HasPrefix(m, "yi"):
		return "01-ai"
	case strings.HasPrefix(m, "glm"), strings.HasPrefix(m, "chatglm"):
		return "zhipu"
	default:
		return unknownVendor
	}
}

func remapVendorFromFamily(owner, model string) string {
	switch owner {
	case "meta-llama", "meta":
		return "meta"
	case "google", "deepmind":
		return "google"
	case "mistralai", "mistral":
		return "mistral"
	case "anthropic":
		return "anthropic"
	case "qwen", "qwen2", "qwen2.5", "qwen3":
		return "qwen"
	case "tiiuae", "tii":
		return "tii"
	case "openai":
		return "openai"
	case "cohere":
		return "cohere"
	default:
		v := vendorFromFamilyPrefix(model)
		if v != "unknown" {
			return v
		}
		return owner
	}
}

var bedrockRegionPrefixes = []string{"us.", "eu.", "apac.", "global.", "jp.", "au.", "ca.", "us-gov."}

func dottedVendorModel(raw string) (string, bool) {
	r := strings.ToLower(strings.TrimSpace(raw))
	for _, region := range bedrockRegionPrefixes {
		if rest, ok := strings.CutPrefix(r, region); ok && strings.Contains(rest, ".") {
			r = rest
			break
		}
	}
	prefix, model, ok := strings.Cut(r, ".")
	vendor, known := dottedVendors[prefix]
	if !ok || model == "" || !known {
		return "", false
	}
	if base, _, hasVersion := strings.Cut(model, ":"); hasVersion && base != "" {
		model = base
	}
	return joinKM(vendor, slug(model)), true
}

func inferFromFamily(raw string) string {
	if id, ok := dottedVendorModel(raw); ok {
		return id
	}
	r := strings.ToLower(raw)
	if base, tag, ok := splitPair(r, ":"); ok {
		r = base + "-" + tag
	}
	r = stripModelsPrefix(r)
	model := slug(strings.ReplaceAll(r, "/", "-"))
	family := model
	if i := strings.IndexAny(model, "-_."); i > 0 {
		family = model[:i]
	}
	vendor := vendorFromFamilyPrefix(family)
	if vendor == unknownVendor {
		for _, f := range bareFamilyVendors {
			if strings.HasPrefix(family, f.prefix) {
				vendor = f.vendor
				break
			}
		}
	}
	if strings.Contains(model, "claude") {
		vendor = "anthropic"
	}
	if !strings.Contains(model, "claude") &&
		(strings.Contains(model, "gpt") || family == "o1" || family == "o3" || family == "o4" ||
			strings.HasPrefix(model, "o1-") || strings.HasPrefix(model, "o3-") || strings.HasPrefix(model, "o4-")) {
		vendor = "openai"
	}
	if strings.HasPrefix(model, "gemini") || strings.HasPrefix(model, "google") {
		vendor = "google"
	}
	if vendor == "" || vendor == unknownVendor {
		return model
	}
	return joinKM(vendor, model)
}
