package config

import (
	"strings"
	"testing"
	"time"
)

// loadWithBilling sets the one env var Load requires unconditionally, applies
// the given billing settings, and loads.
func loadWithBilling(t *testing.T, env map[string]string) (*Config, error) {
	t.Helper()
	// The only notEmpty var in the struct; everything else defaults.
	t.Setenv("DB_POSTGRESQL_WRITE_DSN", "postgres://test:test@localhost:5432/test")
	for k, v := range env {
		t.Setenv(k, v)
	}
	return Load()
}

// TestBillingDefaultsAreInert is the safety property of the whole PR: an
// existing deployment that sets nothing gets a configuration in which the
// admission coordinator writes no attempt row and contacts no peer.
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

// TestBillingModeRejectsThePerOrgStates. ENFORCING, ENFORCED and PAUSED_CLOSED
// are per-organization states reached through the two-phase cutover.
// A process-wide setting cannot express "this org is enforced and that one is
// not", and a blanket ENFORCED would enrol every org at once — including ones
// with no wallet, which is exactly what staged enrolment exists to prevent.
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
			// C1 gave the refusal something to point AT. Before it, the message
			// said the capability "arrives in a later PR", which is now false and
			// would send an operator looking for a release that has already shipped.
			if !strings.Contains(err.Error(), BillingModeAuthority) {
				t.Errorf("the refusal must name the setting that DOES act on billing's "+
					"per-org answer (%s); got %v", BillingModeAuthority, err)
			}
		})
	}
}

// TestBillingModeAcceptsAuthority is the C1 addition: the ceiling that acts on
// billing's per-org answer verbatim.
//
// It is a separate value from the per-org state names on purpose. "This process
// will act on what billing decides" and "every org is enforced" are different
// statements, and only the first is something a process-wide setting can
// truthfully make.
// The two halves are SUBTESTS rather than sequential calls, for the reason the
// SHADOW peer test already documents: t.Setenv unsets at the end of the TEST, not
// at the end of an iteration, so a second load in the same function would still
// see the first one's TOKEVO_BILLING_URL.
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

	// It needs a peer, for the same reason SHADOW does: without one it would 503
	// every billable request and the operator would find out from traffic.
	t.Run("without a peer", func(t *testing.T) {
		if _, err := loadWithBilling(t, map[string]string{
			"TOKEVO_BILLING_MODE": "AUTHORITY",
		}); err == nil {
			t.Fatal("AUTHORITY with no billing peer must be refused at boot")
		}
	})
}

// TestBillingC1KnobsAreValidatedRatherThanTrusted.
//
// Each of the four is a value that decides money or bounds risk, so each has a
// stated behaviour for a bad input rather than an implicit one.
func TestBillingC1KnobsAreValidatedRatherThanTrusted(t *testing.T) {
	// The exposure cap is MONEY, so it is a decimal string rather than a float —
	// a float64 env value would put a rounding error into a figure compared
	// against numeric(24,12) sums. A malformed one is refused rather than
	// silently disabling the bound.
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
	// A negative in-flight cap becomes 0, which the coordinator reads as "no cap".
	if cfg.BillingMaxInFlightPerSubject != 0 {
		t.Errorf("in-flight cap = %d, want 0", cfg.BillingMaxInFlightPerSubject)
	}
	// The image cap is the one that CANNOT mean "no cap": an unbounded image count
	// is an unbounded cost, which AZ-27 refuses rather than authorizes.
	if cfg.BillingMaxImagesPerRequest <= 0 {
		t.Errorf("image cap = %d; 0 must not disable it", cfg.BillingMaxImagesPerRequest)
	}
}

// TestBillingModeRejectsAnUnknownValue. A typo must not silently fall back to
// DISABLED: an operator who wrote SHADOWW believes billing is observing.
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

// TestBillingModeIsCaseInsensitive keeps a lower-case env value from being read
// as a typo.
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

// TestShadowRequiresAPeer. SHADOW without a reachable billing service writes
// attempt rows that nothing will ever settle, and the operator would discover
// that from a growing table rather than from a startup error.
func TestShadowRequiresAPeer(t *testing.T) {
	// Subtests, not a bare loop: t.Setenv unsets at the end of the TEST, not the
	// iteration, so a loop would leak the previous case's URL into the next one
	// and the "token but no URL" case would silently pass for the wrong reason.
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

// TestEvidenceWindowMustOutlastTheStaleDeadline is the cross-field check, and it
// is the one that protects a customer's money rather than an operator's
// convenience.
//
// AT-9 derives stale_after from the maximum request duration plus a clock-skew
// allowance. AT-34's evidence window has to outlast that, or an attempt's single
// resolution window can expire before it is even eligible to be swept — and AT-36
// would then release a hold the finalizer never had a chance to resolve, booking
// the whole authorization as an evidence-free platform loss.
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

// TestFixedBillingValuesFitEachOther pins the relations between the values in
// fixed.go. A dispatch or finalizer claim that expires while its own call is in
// flight lets a second worker repeat or discard the work.
func TestFixedBillingValuesFitEachOther(t *testing.T) {
	cfg := fixed()
	if cfg.BillingChargeClaimLease <= cfg.BillingHTTPTimeout {
		t.Errorf("charge claim %s must exceed the call timeout %s", cfg.BillingChargeClaimLease, cfg.BillingHTTPTimeout)
	}
	if cfg.BillingFinalizerLease <= cfg.BillingHTTPTimeout {
		t.Errorf("finalizer claim %s must exceed the call timeout %s", cfg.BillingFinalizerLease, cfg.BillingHTTPTimeout)
	}
}

// TestZeroRequestDurationTakesTheDefault. Zero would make stale_after earlier
// than the request could finish.
func TestZeroRequestDurationTakesTheDefault(t *testing.T) {
	cfg, err := loadWithBilling(t, map[string]string{"TOKEVO_BILLING_MAX_REQUEST_DURATION": "0s"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.BillingMaxRequestDuration != time.Hour {
		t.Errorf("BillingMaxRequestDuration = %s, want 1h", cfg.BillingMaxRequestDuration)
	}
}
