package server

import (
	"sync"
	"testing"
)

func deployedTraffic() Config {
	return Config{
		RateLimitMode:        rateLimitEnforce,
		RateLimitFailOpen:    true,
		RLAnonIPRPM:          60,
		RLAuthFailIPRPM:      20,
		RLKeyInferenceRPM:    600,
		RLKeyInferenceBurst:  60,
		RLKeyManagementRPM:   120,
		RLSessionRPM:         600,
		RLOrgRPM:             3000,
		RLBillingMutateRPM:   20,
		RLIngestKeyRPM:       1200,
		MaxInflight:          2000,
		MaxInflightInference: 500,
	}
}

func testPlane(t *testing.T) *trafficPlane {
	t.Helper()
	cfg := deployedTraffic()
	limiter := newRateLimiter(1000, cfg.RateLimitFailOpen)
	t.Cleanup(limiter.close)
	return newTrafficPlane(cfg, limiter, newConcurrencyLimiter(cfg))
}

func TestTrafficPlanePublishesDeployedSettingsAtBoot(t *testing.T) {
	p := testPlane(t)
	got := p.traffic()
	want := deployedTraffic().traffic()
	want.sanitize()
	if *got != *want {
		t.Fatalf("boot snapshot is not the deployed configuration:\n got %+v\nwant %+v", *got, *want)
	}
}

func TestTrafficPlaneAppliesOverrides(t *testing.T) {
	p := testPlane(t)
	p.apply(map[string]string{
		rtRateLimitMode:        "observe",
		rtRateLimitFailMode:    "closed",
		rtOrgRPM:               "5000",
		rtKeyInferenceRPM:      "0",
		rtMaxInflight:          "50",
		rtMaxInflightInference: "10",
	})

	got := p.traffic()
	if got.Mode != rateLimitObserve {
		t.Errorf("mode: got %q", got.Mode)
	}
	if got.FailOpen {
		t.Error("fail mode: closed was delivered but the snapshot still fails open")
	}
	if got.OrgRPM != 5000 {
		t.Errorf("org rpm: got %d", got.OrgRPM)
	}
	if got.KeyInferenceRPM != 0 {
		t.Errorf("key inference rpm: got %d, a delivered 0 must disable the dimension", got.KeyInferenceRPM)
	}
	if got.SessionRPM != 600 {
		t.Errorf("session rpm: an undelivered key must keep its deployed value, got %d", got.SessionRPM)
	}

	if p.limiter.failOpen.Load() {
		t.Error("limiter did not take the new fail mode")
	}
	if p.concurrency.global.Load() != 50 || p.concurrency.inference.Load() != 10 {
		t.Errorf("concurrency ceilings not retuned: %d/%d",
			p.concurrency.global.Load(), p.concurrency.inference.Load())
	}
}

func TestTrafficPlaneResetReturnsToDeployedValue(t *testing.T) {
	p := testPlane(t)
	p.apply(map[string]string{rtOrgRPM: "9999", rtRateLimitMode: "off"})
	if p.traffic().OrgRPM != 9999 {
		t.Fatal("override did not apply")
	}

	p.apply(map[string]string{})
	got := p.traffic()
	if got.OrgRPM != 3000 {
		t.Errorf("reset must revert to the deployed value, got %d", got.OrgRPM)
	}
	if got.Mode != rateLimitEnforce {
		t.Errorf("reset must revert the mode to the deployed one, got %q", got.Mode)
	}
	if p.concurrency.global.Load() != 2000 {
		t.Errorf("reset must revert the ceiling, got %d", p.concurrency.global.Load())
	}
}

func TestTrafficPlaneRejectsBadValuesIndividually(t *testing.T) {
	p := testPlane(t)
	p.apply(map[string]string{
		rtOrgRPM:                       "lots",
		rtSessionRPM:                   "-1",
		rtRateLimitMode:                "sideways",
		rtRateLimitFailMode:            "ajar",
		rtAnonIPRPM:                    "120",
		"TOKEVO_GATEWAY_NOT_A_SETTING": "1",
	})

	got := p.traffic()
	if got.OrgRPM != 3000 {
		t.Errorf("a non-numeric value must keep the deployed one, got %d", got.OrgRPM)
	}
	if got.SessionRPM != 600 {
		t.Errorf("a negative value must keep the deployed one, got %d", got.SessionRPM)
	}
	if got.Mode != rateLimitEnforce {
		t.Errorf("an unrecognized mode must keep the deployed one, got %q", got.Mode)
	}
	if !got.FailOpen {
		t.Error("an unrecognized fail mode must keep the deployed one")
	}
	if got.AnonIPRPM != 120 {
		t.Errorf("a valid row alongside bad ones must still apply, got %d", got.AnonIPRPM)
	}
}

func TestTrafficSettingsSanitizeFloorsCeilings(t *testing.T) {
	p := testPlane(t)
	p.apply(map[string]string{rtMaxInflight: "0", rtMaxInflightInference: "0"})
	got := p.traffic()
	if got.MaxInflight != 2000 || got.MaxInflightInference != 500 {
		t.Fatalf("delivered zero ceilings not floored: %d/%d", got.MaxInflight, got.MaxInflightInference)
	}
	if p.concurrency.global.Load() != 2000 || p.concurrency.inference.Load() != 500 {
		t.Fatalf("limiter left unbounded: %d/%d",
			p.concurrency.global.Load(), p.concurrency.inference.Load())
	}
}

func TestConcurrencyReleaseSurvivesLimitChange(t *testing.T) {
	l := newConcurrencyLimiter(Config{MaxInflight: 10, MaxInflightInference: 5})

	release, ok := l.acquire(classInference)
	if !ok {
		t.Fatal("first acquire refused")
	}
	l.setLimits(1000, 1000)
	release()

	if got := l.inFlightGlobal.Load(); got != 0 {
		t.Errorf("global in-flight leaked: %d", got)
	}
	if got := l.inFlightInference.Load(); got != 0 {
		t.Errorf("inference in-flight leaked: %d", got)
	}
}

func TestTrafficPlaneConcurrentReadWrite(t *testing.T) {
	p := testPlane(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if t := p.traffic(); t == nil || t.Mode == "" {
					panic("published snapshot is not usable")
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 200; j++ {
			p.apply(map[string]string{rtOrgRPM: "4000"})
			p.apply(map[string]string{})
		}
	}()
	wg.Wait()
}
