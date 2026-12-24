package trafficlimit

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestPolicyAndTokenBounds(t *testing.T) {
	for _, raw := range []string{`{"user":{"rpm":-1}}`, `{"typo":1}`, `{} {}`} {
		if _, err := ParsePolicy(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	p, err := ParsePolicy(`{"user":{"concurrent":2,"rpm":10,"tpm":100}}`)
	if err != nil || p.User.Concurrent != 2 || p.Organization.Concurrent != 32 {
		t.Fatal(p, err)
	}
	for _, raw := range []string{`{}`, `{"max_tokens":-1}`, `{"max_tokens":5,"n":999}`, `{"max_tokens":3,"max_output_tokens":"bad"}`, `{"max_tokens":3,"previous_response_id":"external"}`} {
		if TokenReservation([]byte(raw)) != -1 {
			t.Fatalf("unbounded body accepted %s", raw)
		}
	}
	raw := []byte(`{"max_tokens":4,"max_output_tokens":9,"n":2}`)
	if TokenReservation(raw) != int64(len(raw))+18 {
		t.Fatal("output alias or n undercounted")
	}
}
func TestDetachedUsageCaptureHonorsLeaseLoss(t *testing.T) {
	failed := make(chan struct{})
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), failureSignals{}, []<-chan struct{}{failed}))
	detached, done := DetachedContext(ctx, time.Second)
	defer done()
	cancel()
	if detached.Err() != nil {
		t.Fatal("client cancellation dropped usage capture")
	}
	close(failed)
	select {
	case <-detached.Done():
	case <-time.After(time.Second):
		t.Fatal("lease loss did not stop upstream")
	}
}

func TestDetachedDrainStartsOnlyOnDisconnect(t *testing.T) {
	ctx, disconnect := context.WithCancel(context.Background())
	defer disconnect()
	detached, stop := DetachedContext(ctx, 50*time.Millisecond)
	defer stop()
	select {
	case <-detached.Done():
		t.Fatal("drain clock started before disconnect")
	case <-time.After(150 * time.Millisecond):
	}
	disconnect()
	select {
	case <-detached.Done():
	case <-time.After(time.Second):
		t.Fatal("disconnect did not start the bounded drain")
	}
}

func TestEnforcementDefaultsToEverythingEnforced(t *testing.T) {
	var zero Policy
	if zero.Enforce.DisableCooldown || zero.Enforce.DisableConcurrency || zero.Enforce.DisableRate {
		t.Fatalf("the zero Policy disables enforcement: %+v", zero.Enforce)
	}
	if d := DefaultPolicy().Enforce; d != (Enforcement{}) {
		t.Fatalf("DefaultPolicy() disables enforcement: %+v", d)
	}
	parsed, err := ParsePolicy("")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Enforce != (Enforcement{}) {
		t.Fatalf("an empty policy disables enforcement: %+v", parsed.Enforce)
	}
}

func TestParsePolicyCarriesTheSwitchesAndLeavesTheRestEnforced(t *testing.T) {
	parsed, err := ParsePolicy(`{"enforce":{"disable_cooldown":true}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.Enforce.DisableCooldown {
		t.Fatal("disable_cooldown was not carried")
	}
	if parsed.Enforce.DisableConcurrency || parsed.Enforce.DisableRate {
		t.Fatalf("naming one switch changed the others: %+v", parsed.Enforce)
	}
	if parsed.Organization != DefaultPolicy().Organization {
		t.Fatalf("organization = %+v, want the default", parsed.Organization)
	}
}

func TestPolicySwitchesSurviveTheStorageRoundTrip(t *testing.T) {
	want := DefaultPolicy()
	want.Enforce = Enforcement{DisableCooldown: true, DisableRate: true}
	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParsePolicy(string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	if got.Enforce != want.Enforce {
		t.Fatalf("enforce = %+v, want %+v", got.Enforce, want.Enforce)
	}
}

func TestBucketCarriesTheSwitchesToTheRepository(t *testing.T) {
	policy := DefaultPolicy()
	policy.Enforce = Enforcement{DisableCooldown: true, DisableConcurrency: true, DisableRate: true}
	s := New(nil, policy, func() string { return "id" })
	for _, kind := range []string{"organization", "user", "team", "key", "provider", "account"} {
		if got := s.Bucket(kind, "1").Enforcement; got != policy.Enforce {
			t.Fatalf("%s bucket enforcement = %+v, want %+v", kind, got, policy.Enforce)
		}
	}
	policy.Overrides = map[string]Limit{"organization:1": {Concurrent: 9}}
	s = New(nil, policy, func() string { return "id" })
	b := s.Bucket("organization", "1")
	if b.Limit.Concurrent != 9 {
		t.Fatalf("override limit lost: %+v", b.Limit)
	}
	if b.Enforcement != policy.Enforce {
		t.Fatalf("override dropped the switches: %+v", b.Enforcement)
	}
}

func TestDisablingRateAlsoRetiresTheUnboundedRefusal(t *testing.T) {
	policy := DefaultPolicy()
	policy.Organization = Limit{Concurrent: 0, RPM: 0, TPM: 1000}
	strict := New(nil, policy, func() string { return "id" })
	if _, err := strict.Acquire(context.Background(), []Bucket{strict.Bucket("organization", "1")}, -1); !errors.Is(err, ErrUnbounded) {
		t.Fatalf("with rate enforced, an unbounded request gave %v, want ErrUnbounded", err)
	}

	policy.Enforce.DisableRate = true
	relaxed := New(&countingRepo{}, policy, func() string { return "id" })
	if _, err := relaxed.Acquire(context.Background(), []Bucket{relaxed.Bucket("organization", "1")}, -1); errors.Is(err, ErrUnbounded) {
		t.Fatal("rate enforcement is off, but an unbounded request was still refused")
	}
}

type countingRepo struct{ acquired int }

func (r *countingRepo) Acquire(context.Context, string, []Bucket, int64, time.Duration) error {
	r.acquired++
	return nil
}
func (r *countingRepo) Renew(context.Context, string, time.Duration) error      { return nil }
func (r *countingRepo) Release(context.Context, string) error                   { return nil }
func (r *countingRepo) Cooldown(context.Context, []string, time.Duration) error { return nil }

func TestTheTokenBoundPredicatesSplitCountingFromRefusing(t *testing.T) {
	withTPM := Bucket{Key: "organization:1", Limit: Limit{TPM: 1000}}
	if !withTPM.CountsTokens() || !withTPM.EnforcesTokenBound() {
		t.Fatal("a TPM limit should both count and enforce")
	}

	switched := withTPM
	switched.Enforcement.DisableRate = true
	if !switched.CountsTokens() {
		t.Fatal("the rate switch stopped the token window counting; it must only stop refusals")
	}
	if switched.EnforcesTokenBound() {
		t.Fatal("the rate switch is on but an unbounded request would still be refused")
	}

	none := Bucket{Key: "organization:1"}
	if none.CountsTokens() || none.EnforcesTokenBound() {
		t.Fatal("a bucket with no TPM limit should neither count nor enforce")
	}
}
