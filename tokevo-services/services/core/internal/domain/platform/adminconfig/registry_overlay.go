package adminconfig

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/limits/trafficlimit"
)

var hiddenNames = map[string]bool{
	"ADMIN_BYPASS":                                        true,
	"DISABLE_ADMIN_AUTH":                                  true,
	"ENABLE_PREVIEW_BYPASS":                               true,
	"PREVIEW_AUTH_MODE":                                   true,
	"INTERNAL_EMAIL":                                      true,
	"WORKSPACE_ORGANIZATION":                              true,
	"ADMIN_IMPERSONATION_ENABLED":                         true,
	"TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY_ID":          true,
	"TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY_ID_PREVIOUS": true,
	"TOKEVO_GITHUB_APP_ID":                                true,
	"TOKEVO_GITHUB_APPROVED_BINDINGS":                     true,
}

var hiddenPrefixes = []string{
	"TOKEVO_MCP_",
	"JWT_",
	"AUTH_",
	"KEYCLOAK_",
	"TOKEVO_OIDC_",
	"TOKEVO_DELEGATION_",
	"OAUTH_REDIRECT_",
	"CORS_",
	"TOKEVO_BILLING_",
}

var readonlyNames = map[string]bool{
	"HTTP_PORT":                           true,
	"HTTP_HOST":                           true,
	"METRICS_PORT":                        true,
	"PPROF_ADDR":                          true,
	"PPROF_ENABLED":                       true,
	"ENVIRONMENT":                         true,
	"GIT_SHA":                             true,
	"VERSION_TAG":                         true,
	"TOKEVO_RUN_MODE":                     true,
	"AUTO_MIGRATE":                        true,
	"TOKEVO_CORE_DB_SCHEMA":               true,
	"TOKEVO_AUTH_URL":                     true,
	"TOKEVO_BILLING_URL":                  true,
	"CATALOG_SYNC_MODE":                   true,
	"PRICE_SOURCE":                        true,
	"TOKEVO_CLAUDE_POOL_ALLOWED_HOSTS":    true,
	"TOKEVO_BYOK_ALLOW_ENDPOINT_OVERRIDE": true,
	"TOKEVO_BYOK_ENDPOINT_OVERRIDES":      true,
	"CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS": true,
	"TOKEVO_INSIGHTS_SUMMARY_BASE_URL":            true,

	"REFERENCE_PRICES_URL":                 true,
	"TOKEVO_NOTIFICATION_APP_URL":          true,
	"TOKEVO_NOTIFICATION_SMTP_FROM":        true,
	"TOKEVO_NOTIFICATION_SMTP_HOST":        true,
	"TOKEVO_NOTIFICATION_SMTP_PORT":        true,
	"TOKEVO_NOTIFICATION_SMTP_REQUIRE_TLS": true,
	"TOKEVO_NOTIFICATION_SMTP_USERNAME":    true,
	"MEDIA_STORAGE_BACKEND":                true,
	"MEDIA_LOCAL_STORAGE_PATH":             true,
	"MEDIA_LOCAL_STORAGE_BASE_URL":         true,
	"USAGE_JOURNAL_DIR":                    true,
	"CAPTURE_LOCAL_STORAGE_PATH":           true,
	"BILLING_UI_DISABLED":                  true,
	"USAGE_JOURNAL_MODE":                   true,
	"SWAGGER_ASSETS_DIR":                   true,
	"INFERENCE_DIALECT_REFUSALS":           true,
}

var readonlyPrefixes = []string{
	"REDIS_",
	"OTEL_",
	"PYROSCOPE_",
	"ARCHIVE_S3_",
	"MEDIA_S3_",
}

var editableExceptions = map[string]bool{
	"MEDIA_S3_URL_ENABLED": true,
}

var hotKeys = map[string]bool{
	"MODEL_SYNC_ENABLED":          true,
	"OAUTH_FRONTEND_URL":          true,
	"LOGIN_METHODS":               true,
	"CLI_COMMAND":                 true,
	"INFERENCE_TRAFFIC_POLICY":    true,
	"INFERENCE_COOLDOWN_MAX":      true,
	"STREAM_KEEPALIVE_INTERVAL":   true,
	"STREAM_IDLE_TIMEOUT":         true,
	"STREAM_EARLY_COMMIT_AFTER":   true,
	KeySpeechEnabled:              true,
	KeySpeechModel:                true,
	KeySpeechFallbackModel:        true,
	KeySpeechVoice:                true,
	KeySpeechFormat:               true,
	KeySpeechRetries:              true,
	KeySpeechMaxInputChars:        true,
	KeyRealtimeEnabled:            true,
	KeyRealtimeMaxSessionSeconds:  true,
	KeyRealtimeIdleTimeoutSeconds: true,
	KeyRealtimeOutputCap:          true,
	KeyRealtimeMaxSessionsPerOrg:  true,
	KeyRealtimeTranscriptionModel: true,
}

var maskedDisplay = map[string]bool{
	"REDIS_URL": true,
}

type overlayEntry struct {
	Category    string
	Description string
	Options     []string
	Validate    func(value string) error
}

const (
	MinInferenceCooldown     = trafficlimit.MinCooldown
	MaxInferenceCooldown     = trafficlimit.MaxCooldown
	DefaultInferenceCooldown = 60 * time.Second
)

var overlay = map[string]overlayEntry{
	KeySpeechEnabled: {Category: "Audio", Description: "Serve POST /v1/audio/speech (text read aloud by a Realtime model). Off answers 404."},
	KeySpeechModel: {Category: "Audio", Validate: audioModel(true),
		Description: "The catalog Realtime model that reads speech when a request names an OpenAI TTS model (tts-1, gpt-4o-mini-tts) or none."},
	KeySpeechFallbackModel: {Category: "Audio", Validate: audioModel(false),
		Description: "A second Realtime model tried for a sentence the default model did not read back verbatim. Empty retries on the default model only."},
	KeySpeechVoice: {Category: "Audio", Options: SpeechVoices,
		Description: "The voice used when a speech request names none."},
	KeySpeechFormat: {Category: "Audio", Options: SpeechFormats,
		Description: "The response format used when a speech request names none (OpenAI's default, mp3, is not served)."},
	KeySpeechRetries: {Category: "Audio", Validate: audioInt(KeySpeechRetries),
		Description: "Attempts per sentence after the first when the read-back does not match the text. Every attempt is billed."},
	KeySpeechMaxInputChars: {Category: "Audio", Validate: audioInt(KeySpeechMaxInputChars),
		Description: "The longest speech input accepted, in characters."},
	KeyRealtimeEnabled: {Category: "Audio", Description: "Serve the Realtime API (WebSocket, WebRTC calls, client secrets). Off answers 404; open sessions run on."},
	KeyRealtimeTranscriptionModel: {Category: "Audio", Validate: audioModel(false),
		Description: "The transcription model a transcription-only Realtime session is admitted on before its client names one. Empty tries gpt-live-transcribe, gpt-realtime-whisper, then gpt-transcribe."},
	KeyRealtimeMaxSessionSeconds: {Category: "Audio", Validate: audioInt(KeyRealtimeMaxSessionSeconds),
		Description: "A Realtime session or call closes after this many seconds. Applies to sessions opened after a change."},
	KeyRealtimeIdleTimeoutSeconds: {Category: "Audio", Validate: audioInt(KeyRealtimeIdleTimeoutSeconds),
		Description: "A WebSocket session with no event in either direction for this many seconds is closed."},
	KeyRealtimeOutputCap: {Category: "Audio", Validate: audioInt(KeyRealtimeOutputCap),
		Description: "The most output tokens one Realtime response may produce, and the bound its credit hold is priced at."},
	KeyRealtimeMaxSessionsPerOrg: {Category: "Audio", Validate: audioInt(KeyRealtimeMaxSessionsPerOrg),
		Description: "Open WebRTC calls per organization (across replicas) and WebSocket sessions per organization on each replica. 0 is no cap."},
	"INFERENCE_TRAFFIC_POLICY": {
		Category: "Traffic",
		Description: "Admission limits per scope: concurrent leases, requests per minute and tokens per minute. " +
			"Zero in any dimension means that dimension is not enforced, not that it is blocked.",
		Validate: func(value string) error {
			if _, err := trafficlimit.ParsePolicy(value); err != nil {
				return fmt.Errorf("traffic policy is not valid: %w", err)
			}
			return nil
		},
	},
	"LOGIN_METHODS": {
		Category:    "OAuth",
		Description: "Identity-provider buttons on the sign-in page, in order: google, microsoft, or none. Only draws buttons; the providers are enabled in the Keycloak realm. Email sign-in methods are set on the Sign-in methods page.",
		Validate: func(value string) error {
			if _, err := config.ParseLoginMethods(value); err != nil {
				return errors.New("setting requires a comma-separated list of google, microsoft, or none")
			}
			return nil
		},
	},
	"CLI_COMMAND": {
		Category:    "Command line",
		Description: "The name people type in a terminal, next to tokevo: acme gives acme launch claude. The setup page installs it.",
		Validate: func(value string) error {
			_, err := config.ParseCLICommand(value)
			return err
		},
	},
	"OAUTH_FRONTEND_URL": {
		Category:    "OAuth",
		Description: "Frontend URL for OAuth callbacks",
		Validate: func(value string) error {
			u, err := url.Parse(value)
			if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return errors.New("setting requires an HTTP(S) URL without credentials, query or fragment")
			}
			return nil
		},
	},
	"MODEL_SYNC_ENABLED": {Category: "Models", Description: "Enable periodic model catalog sync"},
	"MODEL_SYNC_INTERVAL_MINUTES": {
		Category:    "Models",
		Description: "Minutes between model catalog sync runs",
	},
	"LOG_LEVEL":  {Category: "Logging", Description: "Minimum log level", Options: []string{"trace", "debug", "info", "warn", "error"}},
	"LOG_FORMAT": {Category: "Logging", Description: "Log output format", Options: []string{"console", "json"}},
	"INFERENCE_COOLDOWN_MAX": {
		Category:    "Inference",
		Description: "Upper bound on how long one upstream 429 parks a provider for every caller",
		Validate: func(value string) error {
			d, err := time.ParseDuration(strings.TrimSpace(value))
			if err != nil {
				return errors.New("setting requires a duration such as 15m or 90s")
			}
			if d < MinInferenceCooldown {
				return fmt.Errorf("setting must be at least %s", MinInferenceCooldown)
			}
			if d > MaxInferenceCooldown {
				return fmt.Errorf("setting cannot exceed %s, which is the longest cooldown the router will apply", MaxInferenceCooldown)
			}
			return nil
		},
	},
	"STREAM_TIMEOUT": {Category: "Inference", Description: "Maximum duration of one upstream exchange, streaming or not; a backstop for runaway responses"},
	"STREAM_IDLE_TIMEOUT": {
		Category:    "Inference",
		Description: "End an upstream exchange after this long with nothing from the upstream (no headers, then no body bytes); 0 turns the check off",
		Validate:    streamSetting(config.MinStreamIdleTimeout, config.MaxStreamIdleTimeout),
	},
	"STREAM_KEEPALIVE_INTERVAL": {
		Category:    "Inference",
		Description: "Write an SSE keep-alive comment when a stream has been silent this long, so edge proxies keep it open; 0 turns keep-alives off, and with them early commit (STREAM_EARLY_COMMIT_AFTER)",
		Validate:    streamSetting(config.MinStreamKeepAliveInterval, config.MaxStreamKeepAliveInterval),
	},
	"STREAM_EARLY_COMMIT_AFTER": {
		Category: "Inference",
		Description: "How long a streaming request waits for the provider's first response before core starts the stream itself " +
			"(a 200 plus keep-alives, with a later provider error sent as an error event). Keep it under the shortest idle " +
			"timeout in front of core; 0 turns it off, and so does STREAM_KEEPALIVE_INTERVAL=0",
		Validate: streamSetting(config.MinStreamEarlyCommitAfter, config.MaxStreamEarlyCommitAfter),
	},
}

func streamSetting(lo, hi time.Duration) func(string) error {
	return func(value string) error {
		d, err := time.ParseDuration(strings.TrimSpace(value))
		if err != nil {
			return errors.New("setting requires a duration such as 15s or 5m")
		}
		if d == 0 {
			return nil
		}
		if d < lo || d > hi {
			return fmt.Errorf("setting must be 0 (off) or between %s and %s", lo, hi)
		}
		return nil
	}
}

var categoryPrefixes = []struct {
	prefix   string
	category string
}{
	{"API_KEY_", "API keys"},
	{"MEDIA_", "Media"},
	{"MODEL_SYNC_", "Models"},
	{"ORG_PROVISIONING_", "Organizations"},
	{"ORG_DOMAIN_", "Organizations"},
	{"USAGE_", "Usage"},
	{"LOG_", "Logging"},
	{"LLM_API_LOG_", "Logging"},
	{"REDIS_", "Redis"},
	{"OTEL_", "Observability"},
	{"PYROSCOPE_", "Observability"},
	{"TOKEVO_CLAUDE_POOL_", "Claude Pool"},
	{"REMOTE_LLM_", "Providers"},
	{"RESPONSE_ROUTE_", "Inference"},
	{"STREAM_", "Inference"},
	{"TOKEVO_", "Platform"},
	{"HTTP_", "Runtime"},
	{"METRICS_", "Runtime"},
	{"PPROF_", "Runtime"},
}

func deriveCategory(key string) string {
	best := ""
	bestLen := 0
	for _, cp := range categoryPrefixes {
		if strings.HasPrefix(key, cp.prefix) && len(cp.prefix) > bestLen {
			best, bestLen = cp.category, len(cp.prefix)
		}
	}
	if best == "" {
		return "General"
	}
	return best
}

func hasAnyPrefix(key string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}
