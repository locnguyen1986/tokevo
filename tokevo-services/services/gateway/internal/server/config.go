package server

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/contract/serviceruntime"
)

type Config struct {
	MCPPublicURL   string
	HTTPPort       int
	MetricsPort    int
	CoreURL        string
	AuthURL        string
	BillingURL     string
	AllowedOrigins []string
	CORSStrict     bool

	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	MaxHeaderBytes    int

	ShutdownDrainDelay time.Duration
	ShutdownGrace      time.Duration

	ResponseHeaderTimeout  time.Duration
	UpstreamConnectTimeout time.Duration
	TimeoutInference       time.Duration
	TimeoutControl         time.Duration

	AuthTimeout             time.Duration
	AuthMaxIdleConnsPerHost int
	AuthMaxConnsPerHost     int
	AuthIdleConnTimeout     time.Duration

	MaxBodyDefault   int64
	MaxBodyInference int64
	MaxBodyUpload    int64
	MaxBodyIngest    int64
	ScopePeekBytes   int64

	ReadyzPeers       []string
	ReadyzPeerTimeout time.Duration

	RateLimitMode           rateLimitMode
	RateLimitFailOpen       bool
	DisableRateLimitHeaders bool
	RLAnonIPRPM             int
	RLKeyInferenceRPM       int
	RLKeyInferenceBurst     int
	RLKeyManagementRPM      int
	RLSessionRPM            int
	RLOrgRPM                int
	RLBillingMutateRPM      int
	RLIngestKeyRPM          int
	RLAuthFailIPRPM         int
	RateLimitMaxKeys        int

	NotFoundLimitMode rateLimitMode
	RLKeyNotFoundRPM  int

	MaxInflight          int
	MaxInflightInference int

	RuntimeConfigEnabled      bool
	RuntimeConfigPollInterval time.Duration

	RetryMax           int
	RetryBackoffBase   time.Duration
	DisableBreaker     bool
	BreakerErrorRatio  float64
	BreakerMinRequests int
	BreakerOpenFor     time.Duration

	TrustedProxies         []string
	DisableSecurityHeaders bool
	HSTSMaxAge             int
	IPAllow                []string
	IPDeny                 []string

	PolicyUnmatched unmatchedMode

	RequirePersistentKey bool

	Issues []string
}

const (
	defaultReadHeaderTimeout     = 10 * time.Second
	minRuntimeConfigPollInterval = 5 * time.Second
	defaultReadTimeout           = 10 * time.Minute
	defaultWriteTimeout          = 0
	defaultIdleTimeout           = 120 * time.Second
	defaultMaxHeaderBytes        = 64 << 10
	defaultAuthTimeout           = 3 * time.Second
	defaultAuthIdleConns         = 200
	defaultAuthMaxConns          = 400
	defaultAuthIdleTimeout       = 90 * time.Second
	defaultScopePeekBytes        = 1 << 20
	defaultPeerTimeout           = 2 * time.Second
	defaultRateLimitKeys         = 200000
	defaultConnectTimeout        = 2 * time.Second
	defaultRetryBackoff          = 50 * time.Millisecond
	defaultBreakerMinReqs        = 20
	defaultBreakerOpenFor        = 10 * time.Second
	defaultDrainDelay            = 5 * time.Second
)

func LoadConfig() Config {
	var issues []string
	allowedOrigins := splitAndTrimCSV(serviceruntime.Env("CORS_ALLOWED_ORIGINS", ""))
	if len(allowedOrigins) == 0 {
		allowedOrigins = []string{
			"http://localhost:3001", "http://127.0.0.1:3001",
			"http://localhost:3000", "http://127.0.0.1:3000",
		}
	}
	return Config{
		MCPPublicURL:   strings.TrimRight(serviceruntime.Env("TOKEVO_MCP_PUBLIC_URL", ""), "/"),
		HTTPPort:       serviceruntime.IntEnv("HTTP_PORT", 8080),
		MetricsPort:    serviceruntime.IntEnv("METRICS_PORT", 9092),
		CoreURL:        serviceruntime.Env("TOKEVO_CORE_URL", "http://tokevo-core:8090"),
		AuthURL:        serviceruntime.Env("TOKEVO_AUTH_URL", "http://tokevo-auth:8092"),
		BillingURL:     serviceruntime.Env("TOKEVO_BILLING_URL", ""),
		AllowedOrigins: allowedOrigins,
		CORSStrict:     strictBoolEnv("GATEWAY_CORS_STRICT", false, &issues),

		ReadHeaderTimeout: defaultReadHeaderTimeout,
		ShutdownGrace:     durationEnv("GATEWAY_SHUTDOWN_GRACE", 300*time.Second),

		ResponseHeaderTimeout: responseHeaderTimeout(),
		TimeoutInference:      durationEnv("GATEWAY_TIMEOUT_INFERENCE", responseHeaderTimeout()),
		TimeoutControl:        30 * time.Second,

		AuthTimeout: defaultAuthTimeout,

		MaxBodyDefault:   10 << 20,
		MaxBodyInference: bytesEnv("GATEWAY_MAX_BODY_INFERENCE", 32<<20),
		MaxBodyUpload:    bytesEnv("GATEWAY_MAX_BODY_UPLOAD", 256<<20),
		MaxBodyIngest:    4 << 20,

		ReadyzPeers: readyzPeers(),

		RateLimitMode:       parseRateLimitMode(checkedEnumEnv("GATEWAY_RATELIMIT_MODE", "off", []string{"off", "observe", "enforce"}, &issues)),
		RateLimitFailOpen:   !strings.EqualFold(checkedEnumEnv("GATEWAY_RATELIMIT_FAIL_MODE", "open", []string{"open", "closed"}, &issues), "closed"),
		RLAnonIPRPM:         intEnv("GATEWAY_RL_ANON_IP_RPM", 60),
		RLKeyInferenceRPM:   intEnv("GATEWAY_RL_KEY_INFERENCE_RPM", 600),
		RLKeyInferenceBurst: intEnv("GATEWAY_RL_KEY_INFERENCE_BURST", 60),
		RLKeyManagementRPM:  intEnv("GATEWAY_RL_KEY_MANAGEMENT_RPM", 120),
		RLSessionRPM:        intEnv("GATEWAY_RL_SESSION_RPM", 600),
		RLOrgRPM:            intEnv("GATEWAY_RL_ORG_RPM", 3000),
		RLBillingMutateRPM:  intEnv("GATEWAY_RL_BILLING_MUTATION_RPM", 20),
		RLIngestKeyRPM:      intEnv("GATEWAY_RL_INGEST_KEY_RPM", 1200),
		RLAuthFailIPRPM:     intEnv("GATEWAY_RL_AUTHFAIL_IP_RPM", 20),

		NotFoundLimitMode: parseRateLimitMode(checkedEnumEnv("GATEWAY_NOTFOUND_LIMIT_MODE", "observe", []string{"off", "observe", "enforce"}, &issues)),
		RLKeyNotFoundRPM:  intEnv("GATEWAY_RL_KEY_NOTFOUND_RPM", 120),

		MaxInflight:          intEnv("GATEWAY_MAX_INFLIGHT", 2000),
		MaxInflightInference: intEnv("GATEWAY_MAX_INFLIGHT_INFERENCE", 500),

		RuntimeConfigEnabled:      true,
		RuntimeConfigPollInterval: 30 * time.Second,

		RetryMax:          2,
		BreakerErrorRatio: 0.5,

		TrustedProxies:         splitAndTrimCSV(serviceruntime.Env("GATEWAY_TRUSTED_PROXIES", "")),
		DisableSecurityHeaders: !boolEnvDefault("GATEWAY_SECURITY_HEADERS", true),
		HSTSMaxAge:             intEnv("GATEWAY_HSTS_MAX_AGE", 0),
		IPAllow:                splitAndTrimCSV(serviceruntime.Env("GATEWAY_IP_ALLOW", "")),
		IPDeny:                 splitAndTrimCSV(serviceruntime.Env("GATEWAY_IP_DENY", "")),

		PolicyUnmatched: parseUnmatchedMode(checkedEnumEnv("GATEWAY_POLICY_UNMATCHED", "authenticated", []string{"authenticated", "warn", "deny"}, &issues)),

		RequirePersistentKey: strictBoolEnv("GATEWAY_REQUIRE_PERSISTENT_KEY", false, &issues),
		Issues:               issues,
	}
}

func readyzPeers() []string {
	peers := splitAndTrimCSV(serviceruntime.Env("GATEWAY_READYZ_PEERS", ""))
	if len(peers) == 0 {
		return []string{"core", "auth"}
	}
	return peers
}

func splitAndTrimCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func durationEnv(name string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(serviceruntime.Env(name, ""))
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		log.Warn().Str("var", name).Str("value", raw).Dur("using", fallback).Msg("invalid duration; using default")
		return fallback
	}
	return d
}

func bytesEnv(name string, fallback int64) int64 {
	raw := strings.TrimSpace(serviceruntime.Env(name, ""))
	if raw == "" {
		return fallback
	}
	n, err := parseBytes(raw)
	if err != nil || n < 0 {
		log.Warn().Str("var", name).Str("value", raw).Int64("using", fallback).Msg("invalid byte size; using default")
		return fallback
	}
	return n
}

func parseBytes(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	upper := strings.ToUpper(s)
	multipliers := []struct {
		suffix string
		mult   int64
	}{
		{"KIB", 1 << 10}, {"MIB", 1 << 20}, {"GIB", 1 << 30},
		{"KB", 1000}, {"MB", 1000 * 1000}, {"GB", 1000 * 1000 * 1000},
		{"K", 1 << 10}, {"M", 1 << 20}, {"G", 1 << 30},
	}
	for _, m := range multipliers {
		if strings.HasSuffix(upper, m.suffix) {
			num := strings.TrimSpace(upper[:len(upper)-len(m.suffix)])
			v, err := strconv.ParseInt(num, 10, 64)
			if err != nil {
				return 0, err
			}
			return v * m.mult, nil
		}
	}
	v, err := strconv.ParseInt(upper, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse bytes %q: %w", raw, err)
	}
	return v, nil
}

func checkedEnumEnv(name, fallback string, allowed []string, issues *[]string) string {
	raw := strings.TrimSpace(serviceruntime.Env(name, ""))
	if raw == "" {
		return fallback
	}
	for _, a := range allowed {
		if strings.EqualFold(raw, a) {
			return raw
		}
	}
	*issues = append(*issues, fmt.Sprintf("%s: %q is not one of %s", name, raw, strings.Join(allowed, ", ")))
	return fallback
}

func strictBoolEnv(name string, fallback bool, issues *[]string) bool {
	raw := strings.ToLower(strings.TrimSpace(serviceruntime.Env(name, "")))
	switch raw {
	case "":
		return fallback
	case "1", "t", "true", "yes", "y", "on":
		return true
	case "0", "f", "false", "no", "n", "off":
		return false
	default:
		*issues = append(*issues, fmt.Sprintf("%s: %q is not a boolean", name, raw))
		return fallback
	}
}

func intEnv(name string, fallback int) int {
	raw := strings.TrimSpace(serviceruntime.Env(name, ""))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		log.Warn().Str("var", name).Str("value", raw).Int("using", fallback).
			Msg("invalid integer; using the default")
		return fallback
	}
	if v < 0 {
		log.Warn().Str("var", name).Str("value", raw).Int("using", fallback).
			Msg("negative limit; using the default")
		return fallback
	}
	return v
}

func boolEnvDefault(name string, fallback bool) bool {
	raw := strings.ToLower(strings.TrimSpace(serviceruntime.Env(name, "")))
	if raw == "" {
		return fallback
	}
	switch raw {
	case "1", "t", "true", "yes", "y", "on":
		return true
	case "0", "f", "false", "no", "n", "off":
		return false
	default:
		log.Warn().Str("var", name).Str("value", raw).Bool("using", fallback).
			Msg("unrecognized boolean value; using the default")
		return fallback
	}
}

func responseHeaderTimeout() time.Duration {
	d := durationEnv("GATEWAY_RESPONSE_HEADER_TIMEOUT", 5*time.Minute)
	if d <= 0 {
		return 5 * time.Minute
	}
	return d
}

func (c Config) normalize() Config {
	if c.ReadHeaderTimeout <= 0 {
		c.ReadHeaderTimeout = defaultReadHeaderTimeout
	}
	if c.ReadTimeout <= 0 {
		c.ReadTimeout = defaultReadTimeout
	}
	c.WriteTimeout = defaultWriteTimeout
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = defaultIdleTimeout
	}
	if c.MaxHeaderBytes <= 0 {
		c.MaxHeaderBytes = defaultMaxHeaderBytes
	}
	if c.ShutdownDrainDelay <= 0 {
		c.ShutdownDrainDelay = defaultDrainDelay
	}
	if c.ShutdownGrace <= 0 {
		c.ShutdownGrace = 300 * time.Second
	}
	if c.ResponseHeaderTimeout <= 0 {
		c.ResponseHeaderTimeout = 5 * time.Minute
	}
	if c.UpstreamConnectTimeout <= 0 {
		c.UpstreamConnectTimeout = defaultConnectTimeout
	}
	if c.TimeoutInference <= 0 {
		c.TimeoutInference = c.ResponseHeaderTimeout
	}
	if c.TimeoutControl <= 0 {
		c.TimeoutControl = 30 * time.Second
	}
	if c.AuthTimeout <= 0 {
		c.AuthTimeout = defaultAuthTimeout
	}
	if c.AuthMaxIdleConnsPerHost <= 0 {
		c.AuthMaxIdleConnsPerHost = defaultAuthIdleConns
	}
	if c.AuthMaxConnsPerHost <= 0 {
		c.AuthMaxConnsPerHost = defaultAuthMaxConns
	}
	if c.AuthIdleConnTimeout <= 0 {
		c.AuthIdleConnTimeout = defaultAuthIdleTimeout
	}
	if c.MaxBodyDefault <= 0 {
		c.MaxBodyDefault = 10 << 20
	}
	if c.MaxBodyInference <= 0 {
		c.MaxBodyInference = 32 << 20
	}
	if c.MaxBodyUpload <= 0 {
		c.MaxBodyUpload = 256 << 20
	}
	if c.MaxBodyIngest <= 0 {
		c.MaxBodyIngest = 4 << 20
	}
	if c.ScopePeekBytes <= 0 {
		c.ScopePeekBytes = defaultScopePeekBytes
	}
	for _, ceiling := range []int64{c.MaxBodyDefault, c.MaxBodyInference, c.MaxBodyUpload, c.MaxBodyIngest} {
		if ceiling > 0 && ceiling < c.ScopePeekBytes {
			c.ScopePeekBytes = ceiling
		}
	}
	if len(c.ReadyzPeers) == 0 {
		c.ReadyzPeers = []string{"core", "auth"}
	}
	if c.ReadyzPeerTimeout <= 0 {
		c.ReadyzPeerTimeout = defaultPeerTimeout
	}
	if c.NotFoundLimitMode == "" {
		c.NotFoundLimitMode = rateLimitOff
	}
	if c.RateLimitMode == "" {
		c.RateLimitMode = rateLimitOff
	}
	if c.RateLimitMaxKeys <= 0 {
		c.RateLimitMaxKeys = defaultRateLimitKeys
	}
	if c.MaxInflight <= 0 {
		c.MaxInflight = 2000
	}
	if c.MaxInflightInference <= 0 {
		c.MaxInflightInference = 500
	}
	if c.RuntimeConfigPollInterval < minRuntimeConfigPollInterval {
		if c.RuntimeConfigPollInterval > 0 {
			log.Warn().
				Dur("configured", c.RuntimeConfigPollInterval).
				Dur("using", minRuntimeConfigPollInterval).
				Msg("runtime config poll interval below the floor; using the floor")
		}
		c.RuntimeConfigPollInterval = minRuntimeConfigPollInterval
	}
	if math.IsNaN(c.BreakerErrorRatio) || math.IsInf(c.BreakerErrorRatio, 0) || c.BreakerErrorRatio <= 0 {
		c.BreakerErrorRatio = 0.5
	}
	if c.BreakerErrorRatio > 1 {
		log.Warn().
			Float64("configured", c.BreakerErrorRatio).
			Msg("breaker error ratio above 1 can never trip; clamping to 1")
		c.BreakerErrorRatio = 1
	}
	if c.BreakerMinRequests <= 0 {
		c.BreakerMinRequests = defaultBreakerMinReqs
	}
	if c.BreakerOpenFor <= 0 {
		c.BreakerOpenFor = defaultBreakerOpenFor
	}
	if c.RetryBackoffBase <= 0 {
		c.RetryBackoffBase = defaultRetryBackoff
	}
	if c.PolicyUnmatched == "" {
		c.PolicyUnmatched = unmatchedAuthenticated
	}
	return c
}

func (m rateLimitMode) active() bool {
	return m == rateLimitObserve || m == rateLimitEnforce
}
