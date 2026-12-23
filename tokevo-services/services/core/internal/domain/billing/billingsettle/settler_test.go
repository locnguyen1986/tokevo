package billingsettle

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingroute"
)

func TestSettleWritesEveryHalfOfTheOneTransaction(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	res, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.500000000000"),
		ServingProvider: "openai",
		Usage:           UsageRow{Model: "gpt-5", Provider: "openai"},
		Now:             testNow,
	})
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if res.Stored {
		t.Fatal("this was the first settlement, so it cannot be a stored answer")
	}
	if !res.Queued {
		t.Fatal("a billable settlement must queue an envelope, or billing is never told")
	}

	if got := s.attempts[a.ExecutionID].State; got != billingcontract.AttemptSettled {
		t.Errorf("attempt state = %s, want SETTLED", got)
	}
	if got := s.attempts[a.ExecutionID].SettlementFenceToken; got != 1 {
		t.Errorf("attempt fence = %d, want the raised value 1", got)
	}
	stored, ok := s.resolutions[a.ExecutionID]
	if !ok {
		t.Fatal("no resolution was written (AT-I3)")
	}
	if stored.FenceToken != 1 {
		t.Errorf("resolution fence = %d, want 1 — AT-25 has all three rows agree",
			stored.FenceToken)
	}
	if stored.Kind != billingcontract.ResolutionCapture {
		t.Errorf("resolution kind = %s, want CAPTURE", stored.Kind)
	}
	if !stored.Money.CustomerCharge.Equal(decimal.RequireFromString("1.5")) {
		t.Errorf("customer charge = %s, want 1.5", stored.Money.CustomerCharge)
	}
	if stored.ReleaseReason != "" {
		t.Errorf("a CAPTURE carries an EMPTY release reason (AZ-6b), got %q", stored.ReleaseReason)
	}
	if !stored.OperationEpoch.Equal(testNow) {
		t.Errorf("operation epoch = %s, want the settlement instant %s",
			stored.OperationEpoch, testNow)
	}

	env, ok := s.envelopes[a.ExecutionID]
	if !ok {
		t.Fatal("no envelope was appended (AT-I11)")
	}
	if env.FenceToken != 1 {
		t.Errorf("envelope fence = %d, want 1", env.FenceToken)
	}

	usage, ok := s.usage[a.ExecutionID]
	if !ok {
		t.Fatal("no usage row was written (AT-17)")
	}
	if !usage.Cost.Equal(stored.Money.CustomerCharge) {
		t.Errorf("usage cost = %s, want the customer charge %s", usage.Cost,
			stored.Money.CustomerCharge)
	}
	if usage.ExecutionID != a.ExecutionID {
		t.Errorf("usage execution id = %s, want %s", usage.ExecutionID, a.ExecutionID)
	}
	if usage.PromptTokens != 100 || usage.CompletionTokens != 50 {
		t.Errorf("usage token counts came from somewhere other than the evidence: %+v", usage)
	}
	if _, ok := s.finalized[*a.UsageLimitReservationGroupID]; !ok {
		t.Error("the usage-limit reservation was not finalized, so the quota stays reserved " +
			"until the window rolls")
	}
	if len(s.observations) != 0 {
		t.Error("a billable settlement must not also write a shadow observation")
	}
	if len(s.trips) != 0 {
		t.Error("a capture under its ceiling trips nothing")
	}
}

func TestTheKillMatrix(t *testing.T) {
	points := []string{
		"attempts.Apply",
		"resolutions.Insert",
		"usage.Record",
		"limits.Finalize",
		"outbox.Append",
	}
	for _, point := range points {
		t.Run("crash at "+point, func(t *testing.T) {
			s := newStores()
			a := billableAttempt(s, "2.000000000000")
			settler := testSettler(s)
			s.failAt = point

			_, err := settler.Settle(context.Background(), SettleRequest{
				Attempt:         a,
				Outcome:         OutcomeProviderSuccess,
				Observed:        observedCost("1.000000000000"),
				ServingProvider: "openai",
				Now:             testNow,
			})
			if !errors.Is(err, errBoom) {
				t.Fatalf("expected the injected crash to surface, got %v", err)
			}

			if got := s.attempts[a.ExecutionID].State; got != billingcontract.AttemptProviderAccepted {
				t.Errorf("the attempt moved to %s despite the crash; a half-settled attempt is "+
					"one no worker can finish", got)
			}
			if got := s.attempts[a.ExecutionID].SettlementFenceToken; got != 0 {
				t.Errorf("the fence was raised to %d despite the crash, so the next writer "+
					"cannot present the token the row expects", got)
			}
			if len(s.resolutions) != 0 || len(s.envelopes) != 0 ||
				len(s.usage) != 0 || len(s.finalized) != 0 {
				t.Errorf("partial settlement is observable: %d resolutions, %d envelopes, "+
					"%d usage rows, %d finalizes", len(s.resolutions), len(s.envelopes),
					len(s.usage), len(s.finalized))
			}

			res, err := settler.Settle(context.Background(), SettleRequest{
				Attempt:         &[]billingattempt.Attempt{s.attempts[a.ExecutionID]}[0],
				Outcome:         OutcomeProviderSuccess,
				Observed:        observedCost("1.000000000000"),
				ServingProvider: "openai",
				Now:             testNow,
			})
			if err != nil {
				t.Fatalf("the retry after the crash must succeed, got %v", err)
			}
			if !res.Queued || len(s.envelopes) != 1 || len(s.resolutions) != 1 {
				t.Fatalf("the retry must produce exactly one resolution and one envelope, got "+
					"%d and %d", len(s.resolutions), len(s.envelopes))
			}
		})
	}
}

func TestASecondSettlementIsTheStoredAnswer(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)
	req := SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.000000000000"),
		ServingProvider: "openai",
		Now:             testNow,
	}
	first, err := settler.Settle(context.Background(), req)
	if err != nil {
		t.Fatalf("first settle: %v", err)
	}

	req.Observed = observedCost("1.900000000000")
	second, err := settler.Settle(context.Background(), req)
	if err != nil {
		t.Fatalf("second settle: %v", err)
	}
	if !second.Stored {
		t.Fatal("the second settlement must report the STORED resolution (AT-38)")
	}
	if !second.Resolution.Money.CustomerCharge.Equal(first.Resolution.Money.CustomerCharge) {
		t.Errorf("the stored charge was revised: %s then %s — AT-38 makes the resolution "+
			"immutable", first.Resolution.Money.CustomerCharge,
			second.Resolution.Money.CustomerCharge)
	}
	if len(s.envelopes) != 1 {
		t.Errorf("%d envelopes for one attempt; AT-I11 permits one", len(s.envelopes))
	}
}

func TestAFencedOutWriterProducesNoEnvelope(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	claimed, err := memAttempts{s: s}.ClaimFence(context.Background(), billingattempt.FenceClaim{
		ExecutionID: a.ExecutionID,
		NewToken:    5,
		OwnerID:     "finalizer-1",
		LeaseUntil:  testNow.Add(time.Minute),
		Now:         testNow,
	})
	if err != nil || !claimed {
		t.Fatalf("the finalizer must be able to claim an unleased fence (claimed=%v err=%v)",
			claimed, err)
	}

	_, err = settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.000000000000"),
		ServingProvider: "openai",
		Now:             testNow,
	})
	if !errors.Is(err, ErrFencedOut) {
		t.Fatalf("a writer that no longer holds the fence must be refused with ErrFencedOut, "+
			"got %v", err)
	}
	if len(s.envelopes) != 0 || len(s.resolutions) != 0 {
		t.Fatal("a fenced-out worker must produce NO envelope and NO resolution (AT-19a)")
	}
}

func TestAnUnevidencedSuccessIsDowngradedToAConservativeRelease(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	res, err := settler.Settle(context.Background(), SettleRequest{
		Attempt: a,
		Outcome: OutcomeProviderSuccess,
		Observed: Observed{
			RatedActualKnown: false,
			EvidenceKind:     billingcontract.EvidenceAbsent,
		},
		ServingProvider: "openai",
		Now:             testNow,
	})
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if res.Resolution.Kind != billingcontract.ResolutionRelease {
		t.Fatalf("resolution = %s, want RELEASE: a chargeable row with no evidence is "+
			"downgraded (AT-39)", res.Resolution.Kind)
	}
	if !res.Resolution.Money.CustomerCharge.IsZero() {
		t.Errorf("the customer was charged %s with no evidence at all",
			res.Resolution.Money.CustomerCharge)
	}
	if res.Resolution.Money.LossKind != billingcontract.LossExposureOnly {
		t.Errorf("loss kind = %s, want EXPOSURE_ONLY: not knowing the cost is not the same as "+
			"there being none (AT-28l)", res.Resolution.Money.LossKind)
	}
	if !res.Resolution.Money.ExposureBound.Equal(*a.AuthorizedAmount) {
		t.Errorf("exposure bound = %s, want the ceiling %s (AT-28h)",
			res.Resolution.Money.ExposureBound, a.AuthorizedAmount)
	}
	if res.Resolution.ReleaseReason != "no_provider_evidence" {
		t.Errorf("release reason = %q, want no_provider_evidence: a route whose provider keeps "+
			"failing to report usage is a route somebody should look at",
			res.Resolution.ReleaseReason)
	}
}

func TestACappedCaptureTripsTheBreakerInsideTheTransaction(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	res, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:               a,
		Outcome:               OutcomeProviderSuccess,
		Observed:              observedCost("3.250000000000"),
		ServingProvider:       "minimax",
		ServingPricingVersion: "pv-fallback",
		Now:                   testNow,
	})
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if !res.Resolution.Money.CustomerCharge.Equal(*a.AuthorizedAmount) {
		t.Errorf("charge = %s, want the ceiling %s", res.Resolution.Money.CustomerCharge,
			a.AuthorizedAmount)
	}
	if res.Resolution.Money.LossKind != billingcontract.LossRealized {
		t.Errorf("loss kind = %s, want REALIZED", res.Resolution.Money.LossKind)
	}
	if !res.Resolution.Money.LossAmount.Equal(decimal.RequireFromString("1.25")) {
		t.Errorf("loss amount = %s, want 1.25", res.Resolution.Money.LossAmount)
	}
	if len(s.trips) != 1 {
		t.Fatalf("%d breaker trips, want exactly 1 (AZ-29a)", len(s.trips))
	}
	got := s.trips[0]
	if got.provider != "minimax" || got.pricingVersion != "pv-fallback" {
		t.Errorf("the trip named (%s, %s); it must name the SERVING interaction, or a "+
			"mispriced fallback takes a healthy route offline", got.provider, got.pricingVersion)
	}
	if !got.excess.Equal(decimal.RequireFromString("1.25")) {
		t.Errorf("the excess recorded is %s, want rated minus authorized = 1.25", got.excess)
	}
	if res.Resolution.PricingVersion != "pv-fallback" {
		t.Errorf("resolution pricing version = %q, want the serving one",
			res.Resolution.PricingVersion)
	}
}

func TestAFailedBreakerTripFailsTheSettlement(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)
	s.failAt = "breaker.Trip"

	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("3.000000000000"),
		ServingProvider: "openai",
		Now:             testNow,
	}); !errors.Is(err, errBoom) {
		t.Fatalf("a settlement whose owed trip could not be recorded must fail, got %v", err)
	}
	if len(s.resolutions) != 0 || len(s.envelopes) != 0 {
		t.Fatal("the capped capture must not be observable without its trip")
	}
	if got := s.attempts[a.ExecutionID].State; got != billingcontract.AttemptProviderAccepted {
		t.Errorf("the attempt is %s; it must stay resolvable", got)
	}
}

func TestAMalformedCappedCaptureStillTripsTheBreaker(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	_, err := settler.Settle(context.Background(), SettleRequest{
		Attempt: a,
		Outcome: OutcomeProviderSuccess,
		Observed: Observed{
			RatedActualKnown: true,
			EvidenceKind:     billingcontract.EvidenceAuthoritative,
			RatedActual:      decimal.RequireFromString("3.2500000000005"),
		},
		ServingProvider: "openai",
		Now:             testNow,
	})
	if err == nil {
		t.Fatal("a money record finer than storage must be refused")
	}
	if len(s.resolutions) != 0 {
		t.Fatal("a refused settlement writes nothing")
	}
	if len(s.trips) != 1 {
		t.Fatalf("%d trips; a malformed capped capture still owes its AZ-29 trip (AT-28f), "+
			"or a mispriced route keeps serving on the strength of a formatting error",
			len(s.trips))
	}
}

func TestAShadowSettlementWritesAnObservationAndNeverAnEnvelope(t *testing.T) {
	s := newStores()
	a := shadowAttempt(s)
	settler := testSettler(s)

	res, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.000000000000"),
		ServingProvider: "openai",
		Now:             testNow,
	})
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if res.Resolution.Kind != billingcontract.ResolutionShadowObservation {
		t.Fatalf("resolution = %s, want SHADOW_OBSERVATION whatever the outcome was (AT-18)",
			res.Resolution.Kind)
	}
	if res.Queued || len(s.envelopes) != 0 {
		t.Fatal("a shadow settlement must never queue an envelope (AT-22, AT-I10)")
	}
	obs, ok := s.observations[a.ExecutionID]
	if !ok {
		t.Fatal("no observation was written, so the soak has no counterfactual")
	}
	if !obs.WouldHaveCharged.Equal(decimal.RequireFromString("1")) {
		t.Errorf("would_have_charged = %s, want the full rated cost 1", obs.WouldHaveCharged)
	}
	if !res.Resolution.Money.CustomerCharge.IsZero() {
		t.Errorf("a shadow settlement charged %s", res.Resolution.Money.CustomerCharge)
	}
	if res.Resolution.ChargeEventID != nil {
		t.Error("a shadow resolution must carry no charge_event_id: a money key attached to " +
			"something that must never be debited (AT-3, AT-I10)")
	}
}

func TestARejectionBeforeWorkReleasesWithoutLoss(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	res, err := settler.Settle(context.Background(), SettleRequest{
		Attempt: a,
		Outcome: OutcomeProviderRejectedBeforeWork,
		Observed: Observed{
			RatedActualKnown: true,
			EvidenceKind:     billingcontract.EvidenceAuthoritative,
			RatedActual:      decimal.Zero,
		},
		ServingProvider:   "openai",
		ReleaseReasonHint: "provider_400_bad_request",
		Now:               testNow,
	})
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if res.Resolution.Kind != billingcontract.ResolutionRelease {
		t.Errorf("resolution = %s, want RELEASE", res.Resolution.Kind)
	}
	if res.Resolution.Money.LossKind != billingcontract.LossNone {
		t.Errorf("loss kind = %s, want NONE: the provider said it cost nothing",
			res.Resolution.Money.LossKind)
	}
	if res.Resolution.ReleaseReason != "provider_400_bad_request" {
		t.Errorf("release reason = %q, want the caller's hint", res.Resolution.ReleaseReason)
	}
	if len(s.trips) != 0 {
		t.Error("a release under the ceiling trips nothing")
	}
}

func TestAnUnknownPolicyVersionOnTheAttemptRefusesTheSettlement(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	a.SettlementPolicyVersion = "bm-v0-from-a-previous-release"
	s.attempts[a.ExecutionID] = *a
	settler := testSettler(s)

	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.000000000000"),
		ServingProvider: "openai",
		Now:             testNow,
	}); err == nil {
		t.Fatal("an attempt naming a policy version this build does not carry must be refused")
	}
	if got := s.attempts[a.ExecutionID].State; got != billingcontract.AttemptProviderAccepted {
		t.Errorf("the attempt is %s; a refused settlement leaves it visible and unsettled", got)
	}
}

func TestAnUnclassifiedOutcomeIsRefused(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         Outcome("something_new"),
		Observed:        observedCost("1.000000000000"),
		ServingProvider: "openai",
		Now:             testNow,
	}); err == nil {
		t.Fatal("an outcome outside the closed set must be refused")
	}
	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         nil,
		Outcome:         OutcomeProviderSuccess,
		ServingProvider: "openai",
	}); err == nil {
		t.Fatal("Settle with no attempt must be refused rather than silently doing nothing")
	}
	if _, ok := s.resolutions[uuid.Nil]; ok {
		t.Fatal("a refused settlement wrote something")
	}
}

func TestADispatchingAttemptHasNoSettlementEdge(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	a.State = billingcontract.AttemptDispatching
	s.attempts[a.ExecutionID] = *a
	settler := testSettler(s)

	_, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.000000000000"),
		ServingProvider: "openai",
		Now:             testNow,
	})
	if err == nil {
		t.Fatal("a DISPATCHING attempt has no SETTLED edge (AT-8)")
	}
	if !errors.Is(err, billingattempt.ErrStateConflict) {
		t.Errorf("the refusal must be a state conflict so the caller can tell it from a fence "+
			"loss, got %v", err)
	}
	if len(s.resolutions) != 0 {
		t.Fatal("nothing may be written")
	}
}

func TestAShadowSettlementNeverTripsTheBreakerOnAFailedSibling(t *testing.T) {
	s := newStores()
	a := shadowAttempt(s)
	settler := testSettler(s)

	res, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.000000000000"),
		ServingProvider: "openai",
		FailedInteractions: []FailedInteraction{{
			ChildSeq: 1, ProviderKey: "anthropic", PricingVersion: "pv-primary",
			RatedActual: decimal.RequireFromString("4.000000000000"),
		}},
		Now: testNow,
	})
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if res.Resolution.Kind != billingcontract.ResolutionShadowObservation {
		t.Fatalf("resolution = %s, want SHADOW_OBSERVATION", res.Resolution.Kind)
	}
	if len(res.FailedTrips) != 0 {
		t.Errorf("a shadow settlement enqueued %d failed-interaction breaker trip(s); "+
			"observational traffic must never close the AZ-29 breaker against real "+
			"ENFORCED admissions, by any path", len(res.FailedTrips))
	}
	if n := len(s.breakerWork); n != 0 {
		t.Errorf("breaker work rows written = %d, want 0 for a shadow settlement", n)
	}
}

func TestARefusedReportKeepsTheProvidersFiguresOnTheUsageRow(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	res, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        Observed{RatedActualKnown: false, EvidenceKind: billingcontract.EvidenceAbsent},
		ServingProvider: "openai",
		Usage: UsageRow{Model: "gpt-5", Provider: "openai",
			PromptTokens: 700, CompletionTokens: 30, CacheReadTokens: 900},
		Now: testNow,
	})
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if res.Resolution.Kind != billingcontract.ResolutionRelease {
		t.Fatalf("resolution = %s, want a RELEASE: a refused report still charges nothing", res.Resolution.Kind)
	}
	usage, ok := s.usage[a.ExecutionID]
	if !ok {
		t.Fatal("no usage row was written")
	}
	if usage.PromptTokens != 700 || usage.CompletionTokens != 30 || usage.CacheReadTokens != 900 {
		t.Errorf("the usage row lost the provider's figures: %+v (want 700/30/900)", usage)
	}
	if !usage.Cost.IsZero() {
		t.Errorf("usage cost = %s, want zero: no rated figure means no charge", usage.Cost)
	}
	total, ok := s.finalizedTotal[*a.UsageLimitReservationGroupID]
	if !ok {
		t.Fatal("the reservation was not finalized")
	}
	if total != 730 {
		t.Errorf("the reservation was finalized at %d tokens, want 730 (prompt + completion): "+
			"zero lets real usage through every limit, and 1630 counts the cached tokens twice", total)
	}
}

func TestARefusedAnthropicReportCountsTheCacheReadAgainstTheLimit(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	a.RouteProducer = billingroute.ProducerMessages
	a.UsageModel, a.UsageProvider = "claude-sonnet-4-5", "anthropic"
	s.attempts[a.ExecutionID] = *a
	settler := testSettler(s)

	res, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        Observed{RatedActualKnown: false, EvidenceKind: billingcontract.EvidenceAbsent},
		ServingProvider: "anthropic",
		Usage: UsageRow{Model: "claude-sonnet-4-5", Provider: "anthropic",
			PromptTokens: 4, CompletionTokens: 30, CacheReadTokens: 120000, CacheWriteTokens: 8000},
		Now: testNow,
	})
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if res.Resolution.Kind != billingcontract.ResolutionRelease {
		t.Fatalf("resolution = %s, want a RELEASE: a refused report still charges nothing", res.Resolution.Kind)
	}
	usage, ok := s.usage[a.ExecutionID]
	if !ok {
		t.Fatal("no usage row was written")
	}
	if usage.PromptTokens != 4 || usage.CompletionTokens != 30 ||
		usage.CacheReadTokens != 120000 || usage.CacheWriteTokens != 8000 {
		t.Errorf("the usage row lost the provider's figures: %+v (want 4/30/120000/8000)", usage)
	}
	if !usage.Cost.IsZero() {
		t.Errorf("usage cost = %s, want zero: no rated figure means no charge", usage.Cost)
	}
	total, ok := s.finalizedTotal[*a.UsageLimitReservationGroupID]
	if !ok {
		t.Fatal("the reservation was not finalized")
	}
	if total != 128034 {
		t.Errorf("the reservation was finalized at %d tokens, want 128034 (all four classes): "+
			"8034 lets the 120000 cache-read tokens through the limit, because under "+
			"Anthropic's schema they were never inside the prompt", total)
	}
}

func TestLimitTotalForBranchesOnTheReportsShape(t *testing.T) {
	usage := UsageRow{PromptTokens: 100, CompletionTokens: 10, CacheReadTokens: 1000, CacheWriteTokens: 5}
	for producer, want := range map[billingroute.Producer]int{
		billingroute.ProducerMessages:        1115,
		billingroute.ProducerMessagesCount:   1115,
		billingroute.ProducerChatCompletions: 115,
		billingroute.ProducerResponses:       115,
		billingroute.ProducerPassthrough:     115,
		billingroute.Producer(""):            115,
	} {
		if got := limitTotalFor(false, producer, usage); got != want {
			t.Errorf("limitTotalFor(unrated, %q) = %d, want %d", producer, got, want)
		}
		if got := limitTotalFor(true, producer, usage); got != 1115 {
			t.Errorf("limitTotalFor(rated, %q) = %d, want 1115", producer, got)
		}
	}
}

func TestARatedReportPutsTheRatedFiguresOnTheUsageRow(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.500000000000"),
		ServingProvider: "openai",
		Usage:           UsageRow{Model: "gpt-5", Provider: "openai", PromptTokens: 140, CompletionTokens: 50, CacheReadTokens: 40},
		Now:             testNow,
	}); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	usage := s.usage[a.ExecutionID]
	if usage.PromptTokens != 100 || usage.CompletionTokens != 50 || usage.CacheReadTokens != 0 {
		t.Errorf("a rated settlement must write the RATED figures, got %+v", usage)
	}
	if total := s.finalizedTotal[*a.UsageLimitReservationGroupID]; total != 150 {
		t.Errorf("the reservation was finalized at %d tokens, want 150", total)
	}
}
