package config

import (
	"strings"
	"testing"
	"time"
)

func loadWithBilling(t *testing.T, env map[string]string) (*Config, error) {
	t.Helper()
	t.Setenv("DB_POSTGRESQL_WRITE_DSN", "postgres://test:test@localhost:5432/test")
	for k, v := range env {
		t.Setenv(k, v)
	}
	return Load()
}

func TestBillingDefaultsAreInert(t *testing.T) {
	cfg, err := loadWithBilling(t, nil)
	if err != nil {
		t.Fatalf("Load with no billing env: %v", err)
	}
	if cfg.BillingMode != BillingModeDisabled {
		t.Errorf("BillingMode = %q, want %q", cfg.BillingMode, BillingModeDisabled)
	}
	if cfg.BillingURL != "" || cfg.BillingServiceToken != "" {
		t.Errorf("there must be NO default billing URL or token (%q / %q): a default URL makes a "+
			"missing configuration look like a working one, and the failure mode is free "+
			"inference or a 503 on every request",
			cfg.BillingURL, cfg.BillingServiceToken)
	}
}

func TestBillingLifetimeCoversTheEnforcedStream(t *testing.T) {
	for _, mode := range []string{BillingModeShadow, BillingModeAuthority} {
		t.Run(mode, func(t *testing.T) {
			env := map[string]string{
				"TOKEVO_BILLING_MODE":          mode,
				"TOKEVO_BILLING_URL":           "http://billing:8093",
				"TOKEVO_BILLING_SERVICE_TOKEN": "svc_fixture",
			}
			cfg, err := loadWithBilling(t, env)
			if err != nil || cfg.BillingMaxRequestDuration != time.Hour || cfg.BillingMaxRequestDuration < cfg.StreamTimeout {
				t.Fatalf("unsafe defaults: %v", err)
			}
			env["TOKEVO_BILLING_MAX_REQUEST_DURATION"] = "10m"
			if _, err := loadWithBilling(t, env); err == nil || !strings.Contains(err.Error(), "must cover STREAM_TIMEOUT") {
				t.Fatalf("accepted a stream longer than its reservation: %v", err)
			}
			env["STREAM_TIMEOUT"] = "10m"
			if _, err := loadWithBilling(t, env); err != nil {
				t.Fatalf("aligned shorter bounds refused: %v", err)
			}
		})
	}
}

func TestBillingModeRejectsThePerOrgStates(t *testing.T) {
	for _, mode := range []string{"ENFORCING", "ENFORCED", "PAUSED_CLOSED"} {
		t.Run(mode, func(t *testing.T) {
			_, err := loadWithBilling(t, map[string]string{
				"TOKEVO_BILLING_MODE":          mode,
				"TOKEVO_BILLING_URL":           "http://billing:8093",
				"TOKEVO_BILLING_SERVICE_TOKEN": "svc_billing",
			})
			if err == nil {
				t.Fatalf("TOKEVO_BILLING_MODE=%s must be refused at boot", mode)
			}
			if !strings.Contains(err.Error(), "per-organization") {
				t.Errorf("the refusal must say WHY; got %v", err)
			}
			if !strings.Contains(err.Error(), BillingModeAuthority) {
				t.Errorf("the refusal must name the setting that DOES act on billing's "+
					"per-org answer (%s); got %v", BillingModeAuthority, err)
			}
		})
	}
}

func TestBillingModeAcceptsAuthority(t *testing.T) {
	t.Run("with a peer", func(t *testing.T) {
		cfg, err := loadWithBilling(t, map[string]string{
			"TOKEVO_BILLING_MODE":          "authority",
			"TOKEVO_BILLING_URL":           "http://billing:8093",
			"TOKEVO_BILLING_SERVICE_TOKEN": "svc_billing",
		})
		if err != nil {
			t.Fatalf("AUTHORITY must be settable: %v", err)
		}
		if cfg.BillingMode != BillingModeAuthority {
			t.Errorf("BillingMode = %q, want %q", cfg.BillingMode, BillingModeAuthority)
		}
	})

	t.Run("without a peer", func(t *testing.T) {
		if _, err := loadWithBilling(t, map[string]string{
			"TOKEVO_BILLING_MODE": "AUTHORITY",
		}); err == nil {
			t.Fatal("AUTHORITY with no billing peer must be refused at boot")
		}
	})
}

func TestBillingC1KnobsAreValidatedRatherThanTrusted(t *testing.T) {
	if _, err := loadWithBilling(t, map[string]string{
		"TOKEVO_BILLING_MAX_EXPOSURE_PER_SUBJECT": "not-a-number",
	}); err == nil {
		t.Fatal("a malformed exposure cap must be refused, not read as 'no cap'")
	}
	if _, err := loadWithBilling(t, map[string]string{
		"TOKEVO_BILLING_MAX_EXPOSURE_PER_SUBJECT": "-1",
	}); err == nil {
		t.Fatal("a negative exposure cap would refuse every request")
	}

	cfg, err := loadWithBilling(t, map[string]string{
		"TOKEVO_BILLING_MAX_EXPOSURE_PER_SUBJECT":  "250.5",
		"TOKEVO_BILLING_MAX_IN_FLIGHT_PER_SUBJECT": "-3",
		"TOKEVO_BILLING_MAX_IMAGES_PER_REQUEST":    "0",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cfg.BillingMaxExposurePerSubjectDecimal().String(); got != "250.5" {
		t.Errorf("exposure cap = %s, want 250.5", got)
	}
	if cfg.BillingMaxInFlightPerSubject != 0 {
		t.Errorf("in-flight cap = %d, want 0", cfg.BillingMaxInFlightPerSubject)
	}
	if cfg.BillingMaxImagesPerRequest <= 0 {
		t.Errorf("image cap = %d; 0 must not disable it", cfg.BillingMaxImagesPerRequest)
	}
}

func TestBillingModeRejectsAnUnknownValue(t *testing.T) {
	_, err := loadWithBilling(t, map[string]string{"TOKEVO_BILLING_MODE": "SHADOWW"})
	if err == nil {
		t.Fatal("an unknown billing mode must be refused, not defaulted")
	}
	if !strings.Contains(err.Error(), "expected DISABLED or SHADOW") ||
		!strings.Contains(err.Error(), BillingModeAuthority) {
		t.Errorf("the refusal must name all three valid values; got %v", err)
	}
}

func TestBillingModeIsCaseInsensitive(t *testing.T) {
	cfg, err := loadWithBilling(t, map[string]string{
		"TOKEVO_BILLING_MODE":          "shadow",
		"TOKEVO_BILLING_URL":           "http://billing:8093/",
		"TOKEVO_BILLING_SERVICE_TOKEN": "  svc_billing  ",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.BillingMode != BillingModeShadow {
		t.Errorf("BillingMode = %q, want SHADOW", cfg.BillingMode)
	}
	if cfg.BillingURL != "http://billing:8093" {
		t.Errorf("the trailing slash must be trimmed so path joins do not double it; got %q", cfg.BillingURL)
	}
	if cfg.BillingServiceToken != "svc_billing" {
		t.Errorf("the token must be trimmed; got %q", cfg.BillingServiceToken)
	}
}

func TestShadowRequiresAPeer(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"neither": {"TOKEVO_BILLING_MODE": "SHADOW"},
		"url only": {
			"TOKEVO_BILLING_MODE": "SHADOW",
			"TOKEVO_BILLING_URL":  "http://billing:8093",
		},
		"token only": {
			"TOKEVO_BILLING_MODE":          "SHADOW",
			"TOKEVO_BILLING_SERVICE_TOKEN": "svc_billing",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadWithBilling(t, env)
			if err == nil {
				t.Fatalf("SHADOW with %v must be refused", env)
			}
			if !strings.Contains(err.Error(), "TOKEVO_BILLING_URL") {
				t.Errorf("the refusal must name what is missing; got %v", err)
			}
		})
	}
}

func TestEvidenceWindowMustOutlastTheStaleDeadline(t *testing.T) {
	for _, tooLong := range []string{"23h59m", "24h", "48h"} {
		_, err := loadWithBilling(t, map[string]string{"TOKEVO_BILLING_MAX_REQUEST_DURATION": tooLong})
		if err == nil {
			t.Fatalf("a request of %s leaves no time to resolve inside the evidence window", tooLong)
		}
		if !strings.Contains(err.Error(), "AT-34") || !strings.Contains(err.Error(), "AT-36") {
			t.Errorf("the refusal must explain the consequence; got %v", err)
		}
	}
	if _, err := loadWithBilling(t, map[string]string{"TOKEVO_BILLING_MAX_REQUEST_DURATION": "23h"}); err != nil {
		t.Fatalf("a duration the window outlasts must be accepted: %v", err)
	}
}

func TestFixedBillingValuesFitEachOther(t *testing.T) {
	cfg := fixed()
	if cfg.BillingChargeClaimLease <= cfg.BillingHTTPTimeout {
		t.Errorf("charge claim %s must exceed the call timeout %s", cfg.BillingChargeClaimLease, cfg.BillingHTTPTimeout)
	}
	if cfg.BillingFinalizerLease <= cfg.BillingHTTPTimeout {
		t.Errorf("finalizer claim %s must exceed the call timeout %s", cfg.BillingFinalizerLease, cfg.BillingHTTPTimeout)
	}
}

func TestZeroRequestDurationTakesTheDefault(t *testing.T) {
	cfg, err := loadWithBilling(t, map[string]string{"TOKEVO_BILLING_MAX_REQUEST_DURATION": "0s"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.BillingMaxRequestDuration != time.Hour {
		t.Errorf("BillingMaxRequestDuration = %s, want 1h", cfg.BillingMaxRequestDuration)
	}
}
