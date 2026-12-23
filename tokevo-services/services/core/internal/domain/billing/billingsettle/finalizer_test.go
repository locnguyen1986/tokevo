package billingsettle

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingroute"
)

type stubEvidence struct {
	queryable bool
	found     bool
	obs       Observed
	err       error

	calls int
}

func (s *stubEvidence) Lookup(context.Context, string, string) (Observed, bool, bool, error) {
	s.calls++
	return s.obs, s.queryable, s.found, s.err
}

func testFinalizer(st *memStores, providers *memProviders, ev ProviderEvidence, clock Clock) *Finalizer {
	return NewFinalizer(testSettler(st), memAttempts{s: st}, providers, ev, clock,
		FinalizerConfig{Batch: 10, Lease: time.Minute, OwnerID: "finalizer-test"}, zerolog.Nop())
}

func annotatedChild(p *memProviders, a *billingattempt.Attempt, provider, rated string, requestID *string) {
	amount := decimal.RequireFromString(rated)
	prompt, completion := 80, 40
	child := &billingattempt.ProviderAttempt{
		ExecutionID:       a.ExecutionID,
		ProviderKey:       provider,
		ProviderRequestID: requestID,
		PricingVersion:    "pv1",
		RatedActualKnown:  true,
		RatedActual:       &amount,
		Billable:          true,
		PromptTokens:      &prompt,
		CompletionTokens:  &completion,
		StartedAt:         testNow,
	}
	if _, err := p.AppendProvider(context.Background(), child); err != nil {
		panic(err)
	}
}

func TestTheFinalizerAndALiveHandlerCannotBothSettle(t *testing.T) {
	t.Run("the finalizer wins the race", func(t *testing.T) {
		s := newStores()
		providers := newProviders()
		a := abandon(s, billableAttempt(s, "2.000000000000"))
		annotatedChild(providers, a, "openai", "1.000000000000", nil)
		handlerCopy := *a

		fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
		out, err := fin.Sweep(context.Background())
		if err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		if out.Settled != 1 {
			t.Fatalf("the finalizer settled %d attempts, want 1 (result %+v)", out.Settled, out)
		}

		_, err = testSettler(s).Settle(context.Background(), SettleRequest{
			Attempt:         &handlerCopy,
			Outcome:         OutcomeProviderSuccess,
			Observed:        observedCost("1.900000000000"),
			ServingProvider: "openai",
			Now:             testNow,
		})
		if err != nil && !errors.Is(err, ErrFencedOut) {
			t.Fatalf("the handler must either lose the fence or find the stored resolution, "+
				"got %v", err)
		}
		if len(s.resolutions) != 1 || len(s.envelopes) != 1 {
			t.Fatalf("%d resolutions and %d envelopes; exactly one of each may exist "+
				"(AT-18, AT-I11)", len(s.resolutions), len(s.envelopes))
		}
	})

	t.Run("the handler wins the race", func(t *testing.T) {
		s := newStores()
		providers := newProviders()
		a := abandon(s, billableAttempt(s, "2.000000000000"))
		annotatedChild(providers, a, "openai", "1.000000000000", nil)

		if _, err := testSettler(s).Settle(context.Background(), SettleRequest{
			Attempt:         a,
			Outcome:         OutcomeProviderSuccess,
			Observed:        observedCost("1.900000000000"),
			ServingProvider: "openai",
			Now:             testNow,
		}); err != nil {
			t.Fatalf("the handler's settlement: %v", err)
		}

		fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
		out, err := fin.Sweep(context.Background())
		if err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		if out.Claimed != 0 || out.Settled != 0 {
			t.Fatalf("the finalizer touched a settled attempt: %+v", out)
		}
		if len(s.resolutions) != 1 || len(s.envelopes) != 1 {
			t.Fatalf("%d resolutions and %d envelopes, want one of each",
				len(s.resolutions), len(s.envelopes))
		}
	})
}

func TestALiveRequestIsNotTheFinalizersBusiness(t *testing.T) {
	s := newStores()
	providers := newProviders()
	live := billableAttempt(s, "2.000000000000")
	annotatedChild(providers, live, "openai", "1.000000000000", nil)
	stale := abandon(s, billableAttempt(s, "2.000000000000"))
	annotatedChild(providers, stale, "openai", "1.000000000000", nil)

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	out, err := fin.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if out.Claimed != 1 || out.Settled != 1 {
		t.Fatalf("the pass must claim ONLY the abandoned attempt: %+v", out)
	}
	if _, ok := s.resolutions[live.ExecutionID]; ok {
		t.Fatal("the finalizer settled a request that may still be streaming; its handler is " +
			"about to settle it with better evidence and would now be fenced out")
	}
	if got := s.attempts[live.ExecutionID].SettlementFenceToken; got != 0 {
		t.Fatalf("the live attempt's fence was raised to %d, so its handler's settle will "+
			"match zero rows", got)
	}
	if _, ok := s.resolutions[stale.ExecutionID]; !ok {
		t.Fatal("the abandoned attempt was not settled, so its hold is still standing")
	}

	later := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow.Add(12 * time.Minute)})
	out2, err := later.Sweep(context.Background())
	if err != nil {
		t.Fatalf("later sweep: %v", err)
	}
	if out2.Settled != 1 {
		t.Fatalf("an attempt past its stale_after must be finalized: %+v", out2)
	}
}

func TestALiveLeaseExcludesASecondFinalizer(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := abandon(s, billableAttempt(s, "2.000000000000"))
	a.EvidenceWindowUntil = ptrTime(testNow.Add(time.Hour))
	s.attempts[a.ExecutionID] = *a

	first := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	out, err := first.Sweep(context.Background())
	if err != nil {
		t.Fatalf("first sweep: %v", err)
	}
	if out.Claimed != 1 || out.Deferred != 1 {
		t.Fatalf("the first pass should claim and defer: %+v", out)
	}

	second := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow.Add(time.Second)})
	out2, err := second.Sweep(context.Background())
	if err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if out2.Claimed != 0 {
		t.Fatalf("a live lease must exclude a second worker: %+v", out2)
	}

	third := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow.Add(2 * time.Minute)})
	out3, err := third.Sweep(context.Background())
	if err != nil {
		t.Fatalf("third sweep: %v", err)
	}
	if out3.Claimed != 1 {
		t.Fatalf("an expired lease must be re-claimable: %+v", out3)
	}
}

func TestTheFinalizerPrefersAuthoritativeEvidence(t *testing.T) {
	requestID := "prov-req-1"

	t.Run("the provider's own figure wins over the child record", func(t *testing.T) {
		s := newStores()
		providers := newProviders()
		a := abandon(s, billableAttempt(s, "2.000000000000"))
		annotatedChild(providers, a, "openai", "0.500000000000", &requestID)

		ev := &stubEvidence{
			queryable: true, found: true,
			obs: Observed{
				RatedActualKnown: true,
				RatedActual:      decimal.RequireFromString("1.250000000000"),
				PromptTokens:     111,
			},
		}
		fin := testFinalizer(s, providers, ev, &fixedClock{at: testNow})
		if _, err := fin.Sweep(context.Background()); err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		res := s.resolutions[a.ExecutionID]
		if !res.Money.CustomerCharge.Equal(decimal.RequireFromString("1.25")) {
			t.Errorf("charged %s; the provider's authoritative figure must win over the "+
				"child's annotation (AT-26)", res.Money.CustomerCharge)
		}
		if ev.calls != 1 {
			t.Errorf("the provider was queried %d times, want exactly 1", ev.calls)
		}
	})

	t.Run("a queryable provider that never billed us yields a known ZERO", func(t *testing.T) {
		s := newStores()
		providers := newProviders()
		a := abandon(s, billableAttempt(s, "2.000000000000"))
		annotatedChild(providers, a, "openai", "0.500000000000", &requestID)

		fin := testFinalizer(s, providers, &stubEvidence{queryable: true, found: false},
			&fixedClock{at: testNow})
		if _, err := fin.Sweep(context.Background()); err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		res := s.resolutions[a.ExecutionID]
		if res.Kind != billingcontract.ResolutionCapture {
			t.Errorf("resolution = %s, want CAPTURE of zero: the provider positively "+
				"stated it never billed us", res.Kind)
		}
		if !res.Money.CustomerCharge.IsZero() {
			t.Errorf("charged %s, want zero", res.Money.CustomerCharge)
		}
	})

	t.Run("with no queryable provider the child record is used and recorded as PARTIAL", func(t *testing.T) {
		s := newStores()
		providers := newProviders()
		a := abandon(s, billableAttempt(s, "2.000000000000"))
		annotatedChild(providers, a, "openai", "0.750000000000", &requestID)

		fin := testFinalizer(s, providers, &stubEvidence{queryable: false},
			&fixedClock{at: testNow})
		if _, err := fin.Sweep(context.Background()); err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		res := s.resolutions[a.ExecutionID]
		if !res.Money.CustomerCharge.Equal(decimal.RequireFromString("0.75")) {
			t.Errorf("charged %s, want the child's figure 0.75", res.Money.CustomerCharge)
		}
		if got := s.usage[a.ExecutionID].Source; got != "settlement_finalizer" {
			t.Errorf("usage source = %q, want settlement_finalizer so an operator can tell a "+
				"finalizer-written row from a handler-written one", got)
		}
		if got := s.usage[a.ExecutionID]; got.UserID != 7 || got.Model != "gpt-5" ||
			got.Provider != "openai" {
			t.Errorf("the finalizer's usage row is not attributable: %+v", got)
		}
	})
}

func TestNoEvidenceInsideTheWindowIsDeferredRatherThanAbsorbed(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := billableAttempt(s, "2.000000000000")
	a.State = billingcontract.AttemptUncertain
	a.EvidenceWindowUntil = ptrTime(testNow.Add(time.Hour))
	s.attempts[a.ExecutionID] = *a

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	out, err := fin.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if out.Deferred != 1 || out.Settled != 0 {
		t.Fatalf("an attempt with no evidence inside its window must be deferred: %+v", out)
	}
	if len(s.resolutions) != 0 {
		t.Fatal("nothing may be settled")
	}
	if got := s.attempts[a.ExecutionID].State; got != billingcontract.AttemptUncertain {
		t.Errorf("the attempt is %s, want UNCERTAIN so it keeps alarming (AT-11)", got)
	}
	if out.Backlog != 1 {
		t.Errorf("backlog = %d, want 1", out.Backlog)
	}
}

func TestTheEvidenceWindowExpiryIsAnAuditedRelease(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := billableAttempt(s, "2.000000000000")
	a.State = billingcontract.AttemptUncertain
	a.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s.attempts[a.ExecutionID] = *a

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	out, err := fin.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if out.Settled != 1 {
		t.Fatalf("an expired window must be resolved rather than left: %+v", out)
	}
	res := s.resolutions[a.ExecutionID]
	if res.Kind != billingcontract.ResolutionRelease {
		t.Errorf("resolution = %s, want RELEASE", res.Kind)
	}
	if !res.Money.CustomerCharge.IsZero() {
		t.Errorf("the customer was charged %s for a generation nobody could evidence",
			res.Money.CustomerCharge)
	}
	if res.Money.LossKind != billingcontract.LossExposureOnly {
		t.Errorf("loss kind = %s, want EXPOSURE_ONLY: AT-29 forbids aggregating an "+
			"evidence-free ceiling as realized loss", res.Money.LossKind)
	}
	if !res.Money.ExposureBound.Equal(*a.AuthorizedAmount) {
		t.Errorf("exposure bound = %s, want the full ceiling %s", res.Money.ExposureBound,
			a.AuthorizedAmount)
	}
	if res.ReleaseReason != "evidence_window_expired" {
		t.Errorf("release reason = %q, want evidence_window_expired", res.ReleaseReason)
	}
	if _, ok := s.envelopes[a.ExecutionID]; !ok {
		t.Fatal("no envelope: the hold would stand forever and the customer stays blocked")
	}
}

func TestANilEvidenceWindowIsNotTreatedAsExpired(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := billableAttempt(s, "2.000000000000")
	a.State = billingcontract.AttemptUncertain
	a.EvidenceWindowUntil = nil
	s.attempts[a.ExecutionID] = *a

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow.Add(365 * 24 * time.Hour)})
	out, err := fin.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if out.Settled != 0 || out.Deferred != 1 {
		t.Fatalf("a nil window must defer rather than release: %+v", out)
	}
}

func TestOneResolutionForAnUncertainAttemptAcrossManyPasses(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := billableAttempt(s, "2.000000000000")
	a.State = billingcontract.AttemptUncertain
	a.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s.attempts[a.ExecutionID] = *a
	requestID := "prov-req-2"
	annotatedChild(providers, a, "openai", "1.000000000000", &requestID)

	for i := 0; i < 5; i++ {
		fin := testFinalizer(s, providers, &stubEvidence{},
			&fixedClock{at: testNow.Add(time.Duration(i) * 5 * time.Minute)})
		if _, err := fin.Sweep(context.Background()); err != nil {
			t.Fatalf("sweep %d: %v", i, err)
		}
	}
	if len(s.resolutions) != 1 {
		t.Fatalf("%d resolutions after five passes; AT-34 permits exactly one",
			len(s.resolutions))
	}
	if len(s.envelopes) != 1 {
		t.Fatalf("%d envelopes after five passes; AT-I11 permits exactly one",
			len(s.envelopes))
	}
	if len(s.usage) != 1 {
		t.Fatalf("%d usage rows; two would double-count the cost in three "+
			"trigger-maintained rollups", len(s.usage))
	}
}

func TestOneFailingAttemptDoesNotAbortThePass(t *testing.T) {
	s := newStores()
	providers := newProviders()

	broken := billableAttempt(s, "2.000000000000")
	broken.State = billingcontract.AttemptUncertain
	broken.SettlementPolicyVersion = "bm-v0-unknown-to-this-build"
	broken.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s.attempts[broken.ExecutionID] = *broken

	healthy := billableAttempt(s, "2.000000000000")
	healthy.State = billingcontract.AttemptUncertain
	healthy.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s.attempts[healthy.ExecutionID] = *healthy

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	out, err := fin.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep returned an error; one bad attempt must not abort the pass: %v", err)
	}
	if out.Failed != 1 || out.Settled != 1 {
		t.Fatalf("want one failure and one settlement, got %+v", out)
	}
	if _, ok := s.resolutions[healthy.ExecutionID]; !ok {
		t.Error("the healthy attempt was not settled, so its customer's hold is still standing")
	}
	if _, ok := s.resolutions[broken.ExecutionID]; ok {
		t.Error("the attempt naming an unknown policy version must stay unsettled (AT-40)")
	}
}

func TestTheServingChildIsTheLastOne(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := billableAttempt(s, "2.000000000000")
	a.State = billingcontract.AttemptUncertain
	a.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s.attempts[a.ExecutionID] = *a

	failed := &billingattempt.ProviderAttempt{
		ExecutionID: a.ExecutionID, ProviderKey: "anthropic",
		PricingVersion: "pv1", StartedAt: testNow, Outcome: "rate_limited",
	}
	if _, err := providers.AppendProvider(context.Background(), failed); err != nil {
		t.Fatalf("append: %v", err)
	}
	annotatedChild(providers, a, "minimax", "1.000000000000", nil)

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	if _, err := fin.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	res, ok := s.resolutions[a.ExecutionID]
	if !ok {
		t.Fatal("the attempt was not settled")
	}
	if res.PricingVersion == "" {
		t.Error("the resolution carries no pricing version")
	}

	s2 := newStores()
	providers2 := newProviders()
	b := abandon(s2, billableAttempt(s2, "1.000000000000"))
	b.State = billingcontract.AttemptUncertain
	b.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s2.attempts[b.ExecutionID] = *b
	failedPrimary := &billingattempt.ProviderAttempt{
		ExecutionID: b.ExecutionID, ProviderKey: "anthropic",
		PricingVersion: "pv-primary", StartedAt: testNow, Outcome: "rate_limited",
	}
	if _, err := providers2.AppendProvider(context.Background(), failedPrimary); err != nil {
		t.Fatalf("append: %v", err)
	}
	fallback := &billingattempt.ProviderAttempt{
		ExecutionID: b.ExecutionID, ProviderKey: "minimax",
		PricingVersion:   "pv-fallback",
		RatedActualKnown: true,
		RatedActual:      ptrDecimal("2.500000000000"),
		Billable:         true,
		StartedAt:        testNow,
	}
	if _, err := providers2.AppendProvider(context.Background(), fallback); err != nil {
		t.Fatalf("append: %v", err)
	}
	fin2 := testFinalizer(s2, providers2, &stubEvidence{}, &fixedClock{at: testNow})
	if _, err := fin2.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(s2.trips) != 1 {
		t.Fatalf("%d breaker trips, want 1 for a capped capture", len(s2.trips))
	}
	if got := s2.trips[0]; got.provider != "minimax" || got.pricingVersion != "pv-fallback" {
		t.Errorf("the trip named (%s, %s); it must name the FALLBACK that served, or a "+
			"mispriced fallback takes the primary's healthy route offline",
			got.provider, got.pricingVersion)
	}
	if got := s2.resolutions[b.ExecutionID].PricingVersion; got != "pv-fallback" {
		t.Errorf("the resolution's pricing version is %q, want the serving child's", got)
	}
}

func ptrDecimal(v string) *decimal.Decimal {
	d := decimal.RequireFromString(v)
	return &d
}

func TestSweepWithNothingToDoIsCheap(t *testing.T) {
	s := newStores()
	fin := testFinalizer(s, newProviders(), &stubEvidence{}, &fixedClock{at: testNow})
	out, err := fin.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if out.Claimed != 0 || out.Settled != 0 || out.Backlog != 0 {
		t.Fatalf("an empty sweep did something: %+v", out)
	}
	var nilFin *Finalizer
	if _, err := nilFin.Sweep(context.Background()); err != nil {
		t.Fatalf("a nil finalizer must be inert, got %v", err)
	}
	if _, err := (&Finalizer{}).Sweep(context.Background()); err != nil {
		t.Fatalf("a zero finalizer must be inert, got %v", err)
	}
	_ = uuid.Nil
}

func TestAFailedProviderTripsItsOwnBreaker(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := abandon(s, billableAttempt(s, "1.000000000000"))
	a.State = billingcontract.AttemptUncertain
	a.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s.attempts[a.ExecutionID] = *a

	failedPrimary := &billingattempt.ProviderAttempt{
		ExecutionID: a.ExecutionID, ProviderKey: "anthropic",
		PricingVersion:   "pv-primary",
		RatedActualKnown: true,
		RatedActual:      ptrDecimal("4.000000000000"),
		Outcome:          "upstream_timeout",
		StartedAt:        testNow,
	}
	if _, err := providers.AppendProvider(context.Background(), failedPrimary); err != nil {
		t.Fatalf("append: %v", err)
	}
	annotatedChild(providers, a, "minimax", "0.500000000000", nil)

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	if _, err := fin.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	res, ok := s.resolutions[a.ExecutionID]
	if !ok {
		t.Fatal("the attempt was not settled")
	}
	if !res.Money.CustomerCharge.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("charged %s; the failed primary's cost must not reach the customer",
			res.Money.CustomerCharge)
	}
	if len(s.breakerWork) != 1 {
		t.Fatalf("%d owed trips recorded, want exactly 1 — the failed primary's",
			len(s.breakerWork))
	}
	if len(s.trips) != 0 {
		t.Fatalf("%d trips were attempted inside the settlement; the work is committed "+
			"with it and discharged after", len(s.trips))
	}

	drained, failed, err := testSettler(s).DrainBreakerWork(context.Background(), 10)
	if err != nil {
		t.Fatalf("DrainBreakerWork: %v", err)
	}
	if drained != 1 || failed != 0 {
		t.Fatalf("drained %d and failed %d, want 1 and 0", drained, failed)
	}
	if len(s.trips) != 1 {
		t.Fatalf("%d breaker trips after the drain, want 1", len(s.trips))
	}
	got := s.trips[0]
	if got.provider != "anthropic" || got.pricingVersion != "pv-primary" {
		t.Errorf("the trip named (%s, %s); it must name the FAILED interaction's own "+
			"triple, not the fallback that rescued the request",
			got.provider, got.pricingVersion)
	}
	if !got.excess.Equal(decimal.RequireFromString("3")) {
		t.Errorf("the excess is %s, want 4 - 1 = 3", got.excess)
	}

	drained, _, err = testSettler(s).DrainBreakerWork(context.Background(), 10)
	if err != nil {
		t.Fatalf("second drain: %v", err)
	}
	if drained != 0 {
		t.Fatalf("the second drain discharged %d rows; the work was already closed", drained)
	}
}

func TestABreakerStoreOutageDoesNotHoldTheCustomersCredit(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := abandon(s, billableAttempt(s, "1.000000000000"))
	a.State = billingcontract.AttemptUncertain
	a.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s.attempts[a.ExecutionID] = *a

	failedPrimary := &billingattempt.ProviderAttempt{
		ExecutionID: a.ExecutionID, ProviderKey: "anthropic",
		PricingVersion:   "pv-primary",
		RatedActualKnown: true,
		RatedActual:      ptrDecimal("4.000000000000"),
		Outcome:          "upstream_timeout",
		StartedAt:        testNow,
	}
	if _, err := providers.AppendProvider(context.Background(), failedPrimary); err != nil {
		t.Fatalf("append: %v", err)
	}
	annotatedChild(providers, a, "minimax", "0.500000000000", nil)

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	if _, err := fin.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if _, ok := s.resolutions[a.ExecutionID]; !ok {
		t.Fatal("the settlement did not commit, so the customer's credit is still held")
	}

	s.failAt = "breaker.Trip"
	drained, failed, err := testSettler(s).DrainBreakerWork(context.Background(), 10)
	if err != nil {
		t.Fatalf("DrainBreakerWork: %v", err)
	}
	if drained != 0 || failed != 1 {
		t.Fatalf("drained %d and failed %d, want 0 and 1", drained, failed)
	}
	if len(s.breakerDeferred) != 1 {
		t.Fatal("the failure must be recorded on the row so the next pass backs off")
	}

	drained, failed, err = testSettler(s).DrainBreakerWork(context.Background(), 10)
	if err != nil {
		t.Fatalf("second drain: %v", err)
	}
	if drained != 1 || failed != 0 {
		t.Fatalf("drained %d and failed %d after recovery, want 1 and 0", drained, failed)
	}
}

func TestTheOwedTripSurvivesARetriedSettlement(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "1.000000000000")
	settler := testSettler(s)
	req := SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("0.500000000000"),
		ServingProvider: "minimax",
		FailedInteractions: []FailedInteraction{{
			ChildSeq: 1, ProviderKey: "anthropic", PricingVersion: "pv-primary",
			RatedActual: decimal.RequireFromString("4.000000000000"),
		}},
		Now: testNow,
	}

	s.failAt = "outbox.Append"
	if _, err := settler.Settle(context.Background(), req); err == nil {
		t.Fatal("the injected crash must surface")
	}
	if len(s.breakerWork) != 0 {
		t.Fatal("the owed trip must roll back with the settlement that recorded it")
	}

	if _, err := settler.Settle(context.Background(), req); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(s.breakerWork) != 1 {
		t.Fatalf("%d owed trips after one settlement, want 1", len(s.breakerWork))
	}
}

type hangingBreaker struct{ started chan struct{} }

func (b *hangingBreaker) Trip(ctx context.Context, _ billingroute.Producer,
	_, _ string, _ decimal.Decimal, _ string) error {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return ctx.Err()
}

type ctxAwareWork struct{ memBreakerWork }

func (w ctxAwareWork) Defer(ctx context.Context, id uuid.UUID, seq int, reason string,
	next time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return w.memBreakerWork.Defer(ctx, id, seq, reason, next)
}

func TestAHungBreakerStoreCannotStarveTheSweepBehindIt(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "1.000000000000")
	breaker := &hangingBreaker{started: make(chan struct{}, 1)}
	settler := NewSettler(Deps{
		Attempts:     memAttempts{s: s},
		UOW:          memUOW{s: s},
		Resolutions:  memResolutions{s: s},
		Observations: memObservations{s: s},
		Usage:        memUsage{s: s},
		Limits:       memLimits{s: s},
		Outbox:       memOutbox{s: s},
		Breaker:      breaker,
		BreakerWork:  ctxAwareWork{memBreakerWork{s: s}},
		Clock:        &fixedClock{at: testNow},
	}, zerolog.Nop())

	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("0.500000000000"),
		ServingProvider: "minimax",
		FailedInteractions: []FailedInteraction{{
			ChildSeq: 1, ProviderKey: "anthropic", PricingVersion: "pv-primary",
			RatedActual: decimal.RequireFromString("4.000000000000"),
		}},
		Now: testNow,
	}); err != nil {
		t.Fatalf("Settle: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	var drained, failed int
	var err error
	go func() {
		drained, failed, err = settler.DrainBreakerWork(ctx, 10)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the drain did not return; a hung breaker store must cost one row's " +
			"timeout and not the pass")
	}
	if err != nil {
		t.Fatalf("DrainBreakerWork: %v", err)
	}
	if drained != 0 || failed != 1 {
		t.Fatalf("drained %d and failed %d, want 0 and 1", drained, failed)
	}

	if len(s.breakerDeferred) != 1 {
		t.Fatal("the failed attempt must be recorded so the row backs off; writing it " +
			"under the exhausted context is what made the stall permanent")
	}
}

func TestADrainStopsWhenItsDeadlineIsGoneRatherThanStartingAnotherTrip(t *testing.T) {
	s := newStores()
	breaker := &hangingBreaker{started: make(chan struct{}, 1)}
	settler := NewSettler(Deps{
		Attempts:    memAttempts{s: s},
		UOW:         memUOW{s: s},
		Breaker:     breaker,
		BreakerWork: ctxAwareWork{memBreakerWork{s: s}},
		Clock:       &fixedClock{at: testNow},
	}, zerolog.Nop())

	for i := 1; i <= 3; i++ {
		s.breakerWork[uuid.Nil.String()+":"+strconv.Itoa(i)] = PendingTrip{
			ExecutionID: uuid.Nil, ChildSeq: i,
			RouteProducer: billingroute.ProducerChatCompletions, ProviderKey: "anthropic",
			PricingVersion: "pv", Excess: decimal.RequireFromString("1"), Reason: "hung",
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-breaker.started
		cancel()
	}()
	_, failed, err := settler.DrainBreakerWork(ctx, 10)
	if err != nil {
		t.Fatalf("DrainBreakerWork: %v", err)
	}
	if failed != 1 {
		t.Fatalf("failed %d, want 1: a cancelled pass must stop rather than start trips "+
			"it cannot finish", failed)
	}
}

func TestAFailedProviderUnderTheHoldTripsNothing(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := abandon(s, billableAttempt(s, "5.000000000000"))
	a.State = billingcontract.AttemptUncertain
	a.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s.attempts[a.ExecutionID] = *a

	cheapFailure := &billingattempt.ProviderAttempt{
		ExecutionID: a.ExecutionID, ProviderKey: "anthropic",
		PricingVersion:   "pv-primary",
		RatedActualKnown: true,
		RatedActual:      ptrDecimal("0.200000000000"),
		Outcome:          "upstream_timeout",
		StartedAt:        testNow,
	}
	if _, err := providers.AppendProvider(context.Background(), cheapFailure); err != nil {
		t.Fatalf("append: %v", err)
	}
	annotatedChild(providers, a, "minimax", "0.500000000000", nil)

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	if _, err := fin.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(s.breakerWork) != 0 {
		t.Fatalf("%d owed trips; a failed interaction inside the ceiling is not evidence "+
			"of a mispriced route", len(s.breakerWork))
	}
}

func TestAFailedChildWithNoEvidencedCostTripsNothing(t *testing.T) {
	s := newStores()
	providers := newProviders()
	a := abandon(s, billableAttempt(s, "1.000000000000"))
	a.State = billingcontract.AttemptUncertain
	a.EvidenceWindowUntil = ptrTime(testNow.Add(-time.Minute))
	s.attempts[a.ExecutionID] = *a

	unratedFailure := &billingattempt.ProviderAttempt{
		ExecutionID: a.ExecutionID, ProviderKey: "anthropic",
		PricingVersion: "pv-primary", Outcome: "connection_reset", StartedAt: testNow,
	}
	if _, err := providers.AppendProvider(context.Background(), unratedFailure); err != nil {
		t.Fatalf("append: %v", err)
	}
	annotatedChild(providers, a, "minimax", "0.500000000000", nil)

	fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})
	if _, err := fin.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(s.breakerWork) != 0 {
		t.Fatalf("%d owed trips for an interaction with no rated figure", len(s.breakerWork))
	}
}
