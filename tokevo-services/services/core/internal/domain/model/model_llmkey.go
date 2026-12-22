package model

import (
	"regexp"
	"strings"
)

// NormalizeModelKey returns a canonical "<vendor>/<model>" key.
// It tries to infer the underlying vendor from the raw name and provider kind.
//
// Examples:
//
//	NormalizeModelKey(ProviderOpenRouter, "anthropic/claude-3.5-sonnet") => "anthropic/claude-3.5-sonnet"
//	NormalizeModelKey(ProviderAWSBedrock, "anthropic.claude-3-5-sonnet-20240620-v1:0") => "anthropic/claude-3-5-sonnet-20240620-v1"
//	NormalizeModelKey(ProviderOllama, "llama3:8b-instruct") => "meta/llama3-8b-instruct"
//	NormalizeModelKey(ProviderVercelAI, "openai:gpt-4o-mini") => "openai/gpt-4o-mini"
//	NormalizeModelKey(ProviderGoogle, "models/gemini-1.5-flash-001") => "google/gemini-1.5-flash-001"
//	NormalizeModelKey(ProviderGroq, "mixtral-8x7b-32768") => "mistral/mixtral-8x7b-32768"
//
// Additional test cases:
//
//	# Aggregator with unknown owner - falls back to provider vendor
//	NormalizeModelKey(ProviderJan, "aibrix/jan-v1-4b") => "jan/jan-v1-4b"
//	NormalizeModelKey(ProviderJan, "jan-v1-4b") => "jan/jan-v1-4b"
//
//	# Aggregator with known vendor - preserves vendor
//	NormalizeModelKey(ProviderOpenRouter, "meta-llama/Llama-3-8B-Instruct") => "meta/llama-3-8b-instruct"
//	NormalizeModelKey(ProviderReplicate, "anthropic/claude-3.5-sonnet") => "anthropic/claude-3.5-sonnet"
//
//	# Version handling
//	NormalizeModelKey(ProviderReplicate, "owner/model:v1.0") => "vendor/model-v1.0"
//
//	# Family inference
//	NormalizeModelKey(ProviderGroq, "llama-3.1-70b-versatile") => "meta/llama-3.1-70b-versatile"
//	NormalizeModelKey(ProviderCustom, "mixtral-8x7b") => "mistral/mixtral-8x7b"
//
//	# Special prefixes
//	NormalizeModelKey(ProviderGoogle, "models/gemini-pro") => "google/gemini-pro"
//	NormalizeModelKey(ProviderAWSBedrock, "meta.llama3-70b-instruct-v1:0") => "meta/llama3-70b-instruct-v1"
//
//	# Colon-separated vendor:model pattern
//	NormalizeModelKey(ProviderVercelAI, "anthropic:claude-3-opus") => "anthropic/claude-3-opus"
//	NormalizeModelKey(ProviderOllama, "qwen2:7b") => "qwen/qwen2-7b"
func NormalizeModelKey(pk ProviderKind, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	// 1) Try cross-provider patterns first (highest priority)

	// Pattern: "vendor:model" where vendor is a known vendor
	if v, m, ok := splitPair(raw, ":"); ok && likelyVendor(v) {
		return joinKM(slug(v), slug(m))
	}

	// Pattern: Google's "models/model-name" format
	if pk == ProviderGoogle && strings.HasPrefix(strings.ToLower(raw), "models/") {
		name := strings.TrimPrefix(raw, "models/")
		return joinKM("google", slug(name))
	}

	// Pattern: AWS Bedrock "vendor.model-name:version" format
	if pk == ProviderAWSBedrock {
		return normalizeBedrockModel(raw)
	}

	// Pattern: "owner/model[:version]" - common for aggregators and repos
	// For aggregators, use provider as fallback vendor for unknown owners
	fallbackVendor := ""
	switch pk {
	case ProviderJan, ProviderOpenRouter, ProviderTogetherAI, ProviderVercelAI, ProviderDeepInfra, ProviderReplicate, ProviderHuggingFace:
		fallbackVendor = getProviderVendorName(pk)
	default:
		// values not listed above need no handling here
	}
	if vendor, model, ok := parseOwnerModelPair(raw, fallbackVendor); ok {
		return joinKM(vendor, model)
	}

	// Pattern: Ollama "family:tag" format
	if pk == ProviderOllama && strings.Contains(raw, ":") {
		return normalizeOllamaModel(raw)
	}

	// 2) Provider-specific defaults (no owner prefix detected)
	return normalizeByProvider(pk, raw)
}

// normalizeBedrockModel handles AWS Bedrock's "vendor.model:version" format.
func normalizeBedrockModel(raw string) string {
	main := strings.SplitN(raw, ":", 2)[0] // drop ":0" etc
	if segs := strings.SplitN(main, ".", 2); len(segs) == 2 {
		vendor := slug(segs[0])
		model := slug(segs[1])
		vendor = remapVendorFromFamily(vendor, model)
		return joinKM(vendor, model)
	}
	// fallback: infer from family
	return inferFromFamily(raw)
}

// normalizeOllamaModel handles Ollama's "family:tag" format.
func normalizeOllamaModel(raw string) string {
	base, tag, _ := splitPair(raw, ":")
	model := slug(base + "-" + tag)
	vendor := vendorFromFamilyPrefix(base)
	return joinKM(vendor, model)
}

// normalizeByProvider applies provider-specific normalization rules.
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
		// Groq hosts many families; infer vendor by family prefix
		return inferFromFamily(raw)
	case ProviderPerplexity:
		// Prefer perplexity for their own models (pplx/sonar)
		r := strings.ToLower(raw)
		if strings.HasPrefix(r, "pplx") || strings.Contains(r, "sonar") {
			return joinKM("perplexity", slug(raw))
		}
		return inferFromFamily(raw)
	case ProviderJan, ProviderOpenRouter, ProviderTogetherAI, ProviderVercelAI, ProviderDeepInfra, ProviderReplicate, ProviderHuggingFace:
		// Aggregators: use provider name as vendor for bare model names
		return joinKM(getProviderVendorName(pk), slug(raw))
	case ProviderJev:
		// TypeSafe serves only its own models (jev-latest, jev-preview,
		// jev-1.13.0); the canonical key is jev/<model>.
		return joinKM("jev", slug(raw))
	case ProviderCustom:
		// Custom providers: best effort family inference
		return inferFromFamily(raw)
	default:
		return inferFromFamily(raw)
	}
}

// ---- helpers ----

// unknownVendor is the sentinel vendorFromFamilyPrefix returns when a model's
// family matches no known vendor.
const unknownVendor = "unknown"

// knownVendors is the single source of truth for all recognized AI model vendors.
// This prevents duplication and makes it easier to add new vendors.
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

// bareFamilyVendors name the vendor of a BARE model id by its family, for
// vendors whose own ids carry no namespace ("deepseek-flash"). They apply
// only in inferFromFamily: an owner-qualified id ("minimaxai/minimax-m3")
// keeps the owner it was listed under, so existing catalog ids never move.
var bareFamilyVendors = []struct{ prefix, vendor string }{
	{"deepseek", "deepseek"},
	{"minimax", "minimax"},
	{"kimi", "moonshot"},
	{"moonshot", "moonshot"},
	{"grok", "xai"},
}

// dottedVendors are the vendor prefixes of the "vendor.model" ids Bedrock (and
// gateways in front of it) list. An explicit list, because a family token
// with a version dot ("qwen2.5-7b") must never be split as one.
var dottedVendors = map[string]string{
	"anthropic": "anthropic", "openai": "openai", "meta": "meta", "mistral": "mistral",
	"cohere": "cohere", "amazon": "amazon", "ai21": "ai21", "deepseek": "deepseek",
	"minimax": "minimax", "moonshot": "moonshot", "moonshotai": "moonshot", "qwen": "qwen",
	"google": "google", "writer": "writer", "xai": "xai",
}

// parseOwnerModelPair extracts and normalizes owner/model from "owner/model[:version]" format.
// Returns empty strings if the format doesn't match or if the owner contains spaces.
// If vendor is unrecognized and fallbackVendor is provided, uses fallback instead.
func parseOwnerModelPair(raw string, fallbackVendor string) (vendor, model string, ok bool) {
	owner, name, found := splitPair(raw, "/")
	if !found || owner == "" || name == "" || strings.Contains(owner, " ") {
		return "", "", false
	}

	ownerSlug := slug(owner)
	// Handle version tags: "name:version" -> "name-version"
	if n, ver, has := splitPair(name, ":"); has && n != "" {
		name = n + "-" + ver
	}
	modelSlug := slug(strings.ReplaceAll(name, ":", "-"))

	vendor = remapVendorFromFamily(ownerSlug, modelSlug)
	// If vendor is unrecognized, use fallback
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
	// collapse "meta-llama" common HF owner; keep dots/colons until we normalize them out above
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

// likelyVendor checks if a string is likely a vendor name that appears as a prefix.
// This is a subset of known vendors commonly used in "vendor:model" patterns.
func likelyVendor(s string) bool {
	v := strings.ToLower(s)
	// Common vendors that appear as prefixes in aggregator APIs
	switch v {
	case "openai", "anthropic", "gemini", "google", "mistral", "meta", "cohere":
		return true
	default:
		return isKnownVendor(v)
	}
}

// isKnownVendor checks if a string matches any recognized AI model vendor.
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

// Maps family hints to real vendors (e.g., "llama3" -> "meta")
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

// If owner looks like a family (meta-llama) prefer the brand vendor; else use owner.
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
		// Try infer from model family prefix
		v := vendorFromFamilyPrefix(model)
		if v != "unknown" {
			return v
		}
		return owner
	}
}

// bedrockRegionPrefixes are the cross-region inference-profile prefixes Bedrock
// puts before "vendor.model" ("us.anthropic.claude-…").
var bedrockRegionPrefixes = []string{"us.", "eu.", "apac.", "global.", "jp.", "au.", "ca.", "us-gov."}

// dottedVendorModel reads a "vendor.model" id, the shape Bedrock and gateways
// in front of it list ("minimax.minimax-m2.5", "anthropic.claude-sonnet-5",
// "us.anthropic.claude-…:0"), when the part before the first dot is a known
// vendor. A trailing ":version" is dropped, as normalizeBedrockModel does.
// Ids whose first dot is part of a version ("gpt-6.2-sol", "qwen2.5-7b")
// never match: their prefix is no vendor.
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

// As a last resort, infer vendor from recognizable family in a bare model name.
func inferFromFamily(raw string) string {
	if id, ok := dottedVendorModel(raw); ok {
		return id
	}
	r := strings.ToLower(raw)
	// Handle name:tag patterns (ollama-like)
	if base, tag, ok := splitPair(r, ":"); ok {
		r = base + "-" + tag
	}
	r = stripModelsPrefix(r)
	model := slug(strings.ReplaceAll(r, "/", "-"))
	// Try to extract first token as family base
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
	// Special cases
	if strings.Contains(model, "claude") {
		vendor = "anthropic"
	}
	// OpenAI by family, not by substring: "o1" inside another vendor's id
	// ("deepseek-coder-o1x") is not an OpenAI model, and a Claude id that
	// mentions gpt stays Anthropic's.
	if !strings.Contains(model, "claude") &&
		(strings.Contains(model, "gpt") || family == "o1" || family == "o3" || family == "o4" ||
			strings.HasPrefix(model, "o1-") || strings.HasPrefix(model, "o3-") || strings.HasPrefix(model, "o4-")) {
		vendor = "openai"
	}
	if strings.HasPrefix(model, "gemini") || strings.HasPrefix(model, "google") {
		vendor = "google"
	}
	// No vendor could be inferred. Return the bare model id rather than
	// inventing an "unknown/" namespace.
	//
	// model_public_id is the client-visible id: it is what /v1/models lists and
	// what a caller must send back in `model`. Prefixing an unrecognized
	// self-hosted model with "unknown/" makes it unaddressable by the only name
	// its upstream advertises — a request for "tokevo-1-preview" would 404
	// while the catalogue advertised "unknown/tokevo-1-preview". Bare ids are
	// already valid here (the schema seeds tokevo-1-preview with no
	// vendor prefix), so this keeps the id the upstream actually serves.
	//
	// Only this path changes. Ids that already carry an owner ("minimaxai/
	// minimax-m3") go through parseOwnerModelPair, and recognized families
	// still get their brand vendor.
	if vendor == "" || vendor == unknownVendor {
		return model
	}
	return joinKM(vendor, model)
}
