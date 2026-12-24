package adminconfig

import (
	"errors"
	"strconv"
)

type peerEntry struct {
	Category    string
	Description string
	Options     []string
	Validate    func(value string) error
	Reload      ReloadClass
}

func nonNegativeRate(value string) error {
	n, err := strconv.Atoi(value)
	if err != nil {
		return errors.New("setting requires a whole number")
	}
	if n < 0 {
		return errors.New("setting cannot be negative")
	}
	return nil
}

func positiveCeiling(value string) error {
	n, err := strconv.Atoi(value)
	if err != nil {
		return errors.New("setting requires a whole number")
	}
	if n < 1 {
		return errors.New("concurrency ceiling must admit at least one request; zero does not mean unlimited")
	}
	return nil
}

const (
	catRateLimiting     = "Rate limiting"
	catAdmissionControl = "Admission control"
)

var peerEditable = map[string]peerEntry{
	"TOKEVO_GATEWAY_RATELIMIT_MODE": {
		Category:    catRateLimiting,
		Description: "Gateway rate limiting: off, observe (count only), or enforce",
		Options:     []string{"off", "observe", "enforce"},
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RATELIMIT_FAIL_MODE": {
		Category:    catRateLimiting,
		Description: "Behaviour when the limiter itself cannot decide: open (allow) or closed (refuse)",
		Options:     []string{"open", "closed"},
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RL_ANON_IP_RPM": {
		Category:    catRateLimiting,
		Description: "Requests per minute per client IP for unauthenticated traffic (0 disables)",
		Validate:    nonNegativeRate,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RL_AUTHFAIL_IP_RPM": {
		Category:    catRateLimiting,
		Description: "Failed-credential attempts per minute per client IP (0 disables)",
		Validate:    nonNegativeRate,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RL_KEY_INFERENCE_RPM": {
		Category:    catRateLimiting,
		Description: "Inference requests per minute per API key (0 disables)",
		Validate:    nonNegativeRate,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RL_KEY_INFERENCE_BURST": {
		Category:    catRateLimiting,
		Description: "Burst allowance for the per-key inference limit (0 falls back to the RPM)",
		Validate:    nonNegativeRate,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RL_KEY_MANAGEMENT_RPM": {
		Category:    catRateLimiting,
		Description: "Management-API requests per minute per API key (0 disables)",
		Validate:    nonNegativeRate,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RL_SESSION_RPM": {
		Category:    catRateLimiting,
		Description: "Requests per minute per browser session (0 disables)",
		Validate:    nonNegativeRate,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RL_ORG_RPM": {
		Category:    catRateLimiting,
		Description: "Requests per minute aggregated across one organization (0 disables)",
		Validate:    nonNegativeRate,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RL_BILLING_MUTATION_RPM": {
		Category:    catRateLimiting,
		Description: "Billing mutations per minute per principal (0 disables)",
		Validate:    nonNegativeRate,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_RL_INGEST_KEY_RPM": {
		Category:    catRateLimiting,
		Description: "Usage-ingest requests per minute per ingest key (0 disables)",
		Validate:    nonNegativeRate,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_MAX_INFLIGHT": {
		Category:    catAdmissionControl,
		Description: "Maximum concurrent in-flight requests across the gateway; excess is shed with 503 (minimum 1)",
		Validate:    positiveCeiling,
		Reload:      ReloadHot,
	},
	"TOKEVO_GATEWAY_MAX_INFLIGHT_INFERENCE": {
		Category:    catAdmissionControl,
		Description: "Maximum concurrent in-flight inference requests, nested inside the global ceiling (minimum 1)",
		Validate:    positiveCeiling,
		Reload:      ReloadHot,
	},
}
