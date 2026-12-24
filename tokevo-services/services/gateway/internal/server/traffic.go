package server

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/rs/zerolog/log"
)

type trafficSettings struct {
	Mode                    rateLimitMode
	FailOpen                bool
	DisableRateLimitHeaders bool

	AnonIPRPM         int
	AuthFailIPRPM     int
	KeyInferenceRPM   int
	KeyInferenceBurst int
	KeyManagementRPM  int
	SessionRPM        int
	OrgRPM            int
	BillingMutateRPM  int
	IngestKeyRPM      int

	MaxInflight          int
	MaxInflightInference int
}

type trafficSource interface {
	traffic() *trafficSettings
}

func (c Config) traffic() *trafficSettings {
	return &trafficSettings{
		Mode:                    c.RateLimitMode,
		FailOpen:                c.RateLimitFailOpen,
		DisableRateLimitHeaders: c.DisableRateLimitHeaders,
		AnonIPRPM:               c.RLAnonIPRPM,
		AuthFailIPRPM:           c.RLAuthFailIPRPM,
		KeyInferenceRPM:         c.RLKeyInferenceRPM,
		KeyInferenceBurst:       c.RLKeyInferenceBurst,
		KeyManagementRPM:        c.RLKeyManagementRPM,
		SessionRPM:              c.RLSessionRPM,
		OrgRPM:                  c.RLOrgRPM,
		BillingMutateRPM:        c.RLBillingMutateRPM,
		IngestKeyRPM:            c.RLIngestKeyRPM,
		MaxInflight:             c.MaxInflight,
		MaxInflightInference:    c.MaxInflightInference,
	}
}

const (
	rtRateLimitMode        = "TOKEVO_GATEWAY_RATELIMIT_MODE"
	rtRateLimitFailMode    = "TOKEVO_GATEWAY_RATELIMIT_FAIL_MODE"
	rtAnonIPRPM            = "TOKEVO_GATEWAY_RL_ANON_IP_RPM"
	rtAuthFailIPRPM        = "TOKEVO_GATEWAY_RL_AUTHFAIL_IP_RPM"
	rtKeyInferenceRPM      = "TOKEVO_GATEWAY_RL_KEY_INFERENCE_RPM"
	rtKeyInferenceBurst    = "TOKEVO_GATEWAY_RL_KEY_INFERENCE_BURST"
	rtKeyManagementRPM     = "TOKEVO_GATEWAY_RL_KEY_MANAGEMENT_RPM"
	rtSessionRPM           = "TOKEVO_GATEWAY_RL_SESSION_RPM"
	rtOrgRPM               = "TOKEVO_GATEWAY_RL_ORG_RPM"
	rtBillingMutationRPM   = "TOKEVO_GATEWAY_RL_BILLING_MUTATION_RPM"
	rtIngestKeyRPM         = "TOKEVO_GATEWAY_RL_INGEST_KEY_RPM"
	rtMaxInflight          = "TOKEVO_GATEWAY_MAX_INFLIGHT"
	rtMaxInflightInference = "TOKEVO_GATEWAY_MAX_INFLIGHT_INFERENCE"
)

func (t *trafficSettings) intField(name string) (*int, bool) {
	switch name {
	case rtAnonIPRPM:
		return &t.AnonIPRPM, true
	case rtAuthFailIPRPM:
		return &t.AuthFailIPRPM, true
	case rtKeyInferenceRPM:
		return &t.KeyInferenceRPM, true
	case rtKeyInferenceBurst:
		return &t.KeyInferenceBurst, true
	case rtKeyManagementRPM:
		return &t.KeyManagementRPM, true
	case rtSessionRPM:
		return &t.SessionRPM, true
	case rtOrgRPM:
		return &t.OrgRPM, true
	case rtBillingMutationRPM:
		return &t.BillingMutateRPM, true
	case rtIngestKeyRPM:
		return &t.IngestKeyRPM, true
	case rtMaxInflight:
		return &t.MaxInflight, true
	case rtMaxInflightInference:
		return &t.MaxInflightInference, true
	}
	return nil, false
}

func (t *trafficSettings) set(name, raw string) error {
	v := strings.TrimSpace(raw)
	switch name {
	case rtRateLimitMode:
		mode := parseRateLimitMode(v)
		if mode == rateLimitOff && !strings.EqualFold(v, "off") {
			return fmt.Errorf("not a rate limit mode: %q", v)
		}
		t.Mode = mode
		return nil
	case rtRateLimitFailMode:
		switch strings.ToLower(v) {
		case "open":
			t.FailOpen = true
		case "closed":
			t.FailOpen = false
		default:
			return fmt.Errorf("not a fail mode: %q", v)
		}
		return nil
	}
	target, ok := t.intField(name)
	if !ok {
		return fmt.Errorf("not a gateway traffic setting")
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fmt.Errorf("not a whole number: %q", v)
	}
	if n < 0 {
		return fmt.Errorf("negative limit: %d", n)
	}
	*target = n
	return nil
}

func (t *trafficSettings) sanitize() {
	if t.Mode == "" {
		t.Mode = rateLimitOff
	}
	if t.MaxInflight <= 0 {
		t.MaxInflight = 2000
	}
	if t.MaxInflightInference <= 0 {
		t.MaxInflightInference = 500
	}
}

type trafficPlane struct {
	base    trafficSettings
	current atomic.Pointer[trafficSettings]

	limiter     *rateLimiter
	concurrency *concurrencyLimiter
}

func newTrafficPlane(cfg Config, limiter *rateLimiter, concurrency *concurrencyLimiter) *trafficPlane {
	base := *cfg.traffic()
	base.sanitize()
	p := &trafficPlane{base: base, limiter: limiter, concurrency: concurrency}
	published := base
	p.current.Store(&published)
	return p
}

func (p *trafficPlane) traffic() *trafficSettings { return p.current.Load() }

func (p *trafficPlane) apply(overrides map[string]string) {
	next := p.base
	rejected := 0
	for name, raw := range overrides {
		if err := next.set(name, raw); err != nil {
			rejected++
			log.Warn().Str("setting", name).Str("value", raw).Err(err).
				Msg("runtime traffic config: keeping the deployed value for this setting")
		}
	}
	next.sanitize()
	p.current.Store(&next)
	if p.limiter != nil {
		p.limiter.setFailOpen(next.FailOpen)
	}
	if p.concurrency != nil {
		p.concurrency.setLimits(next.MaxInflight, next.MaxInflightInference)
	}
	log.Info().
		Int("overrides", len(overrides)).
		Int("rejected", rejected).
		Str("ratelimit_mode", string(next.Mode)).
		Msg("runtime traffic config: applied")
}
