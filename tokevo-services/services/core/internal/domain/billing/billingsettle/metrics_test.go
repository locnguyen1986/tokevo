package billingsettle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
)

func counterSnapshot(t *testing.T) map[string]float64 {
	t.Helper()
	reg := prometheus.NewRegistry()
	reg.MustRegister(PrometheusCollectors()...)
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	out := map[string]float64{}
	for _, fam := range families {
		for _, m := range fam.GetMetric() {
			var pairs []string
			for _, l := range m.GetLabel() {
				pairs = append(pairs, l.GetName()+"="+l.GetValue())
			}
			sort.Strings(pairs)
			key := fam.GetName()
			if len(pairs) > 0 {
				key += "{" + strings.Join(pairs, ",") + "}"
			}
			out[key] = m.GetCounter().GetValue()
		}
	}
	return out
}

func delta(before, after map[string]float64, key string) float64 {
	return after[key] - before[key]
}

func settlementKey(resolution, outcome, evidence, downgraded string) string {
	return fmt.Sprintf(
		"tokevo_billing_settlements_total{downgraded=%s,evidence_kind=%s,outcome=%s,resolution=%s}",
		downgraded, evidence, outcome, resolution)
}

const chargeSeries = "tokevo_billing_settled_charge_usd_total"

func loggingSettler(s *memStores, w *bytes.Buffer) *Settler {
	return NewSettler(Deps{
		Attempts:     memAttempts{s: s},
		UOW:          memUOW{s: s},
		Resolutions:  memResolutions{s: s},
		Observations: memObservations{s: s},
		Usage:        memUsage{s: s},
		Limits:       memLimits{s: s},
		Outbox:       memOutbox{s: s},
		Breaker:      memBreaker{s: s},
		BreakerWork:  memBreakerWork{s: s},
		Clock:        &fixedClock{at: testNow},
	}, zerolog.New(w))
}

func keysOf(m map[string]float64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestADowngradedCaptureIsCountedAndLogged(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	var logged bytes.Buffer
	settler := loggingSettler(s, &logged)

	before := counterSnapshot(t)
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
	after := counterSnapshot(t)

	if res.Resolution.Kind != billingcontract.ResolutionRelease {
		t.Fatalf("resolution = %s, want RELEASE", res.Resolution.Kind)
	}

	key := settlementKey(
		string(billingcontract.ResolutionRelease),
		string(OutcomeProviderSuccess),
		string(billingcontract.EvidenceAbsent),
		"true")
	if got := delta(before, after, key); got != 1 {
		t.Errorf("%s moved by %v, want 1.\nA downgraded capture with no counter is exactly "+
			"the bug this branch shipped: correct, self-consistent, and invisible.\nSeries "+
			"seen: %v", key, got, keysOf(after))
	}

	plain := settlementKey(
		string(billingcontract.ResolutionRelease),
		string(OutcomeProviderSuccess),
		string(billingcontract.EvidenceAbsent),
		"false")
	if got := delta(before, after, plain); got != 0 {
		t.Errorf("%s moved by %v, want 0", plain, got)
	}

	if got := delta(before, after, chargeSeries); got != 0 {
		t.Errorf("%s moved by %v on a settlement that charged nothing", chargeSeries, got)
	}

	line := logged.String()
	if !strings.Contains(line, SettlementDowngradedEvent) {
		t.Fatalf("no %q line; `no_provider_evidence` is then findable only by scanning the "+
			"resolutions table. Log was:\n%s", SettlementDowngradedEvent, line)
	}
	if !strings.Contains(line, `"level":"warn"`) {
		t.Errorf("the downgrade was not logged at warn level; log was:\n%s", line)
	}
	for _, want := range []string{
		`"provider":"openai"`,
		`"route_producer":"chat.completions"`,
		`"outcome":"provider_success"`,
		`"evidence_kind":"absent"`,
		`"release_reason":"no_provider_evidence"`,
		a.ExecutionID.String(),
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the downgrade line is missing %s; an operator cannot tell which route "+
				"is being served for free. Log was:\n%s", want, line)
		}
	}
	if n := strings.Count(line, SettlementDowngradedEvent); n != 1 {
		t.Errorf("the downgrade was logged %d times, want exactly one per settlement", n)
	}
}

func TestALawfulDowngradeIsCountedButNotWarned(t *testing.T) {
	for _, outcome := range []Outcome{
		OutcomeClientDisconnect,
		OutcomeProviderErrorAfterWork,
		OutcomeSafetyKillAfterWork,
	} {
		t.Run(string(outcome), func(t *testing.T) {
			if !downgradeIsExpectedFor(outcome) {
				t.Fatalf("%s must be classified as an expected downgrade", outcome)
			}
			s := newStores()
			a := billableAttempt(s, "2.000000000000")
			var logged bytes.Buffer
			settler := loggingSettler(s, &logged)

			before := counterSnapshot(t)
			res, err := settler.Settle(context.Background(), SettleRequest{
				Attempt: a,
				Outcome: outcome,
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
				t.Fatalf("resolution = %s, want RELEASE", res.Resolution.Kind)
			}
			after := counterSnapshot(t)

			key := settlementKey(
				string(billingcontract.ResolutionRelease), string(outcome),
				string(billingcontract.EvidenceAbsent), "true")
			if got := delta(before, after, key); got != 1 {
				t.Errorf("%s moved by %v, want 1.\nSeries seen: %v", key, got, keysOf(after))
			}

			line := logged.String()
			if !strings.Contains(line, SettlementDowngradedEvent) {
				t.Errorf("a lawful downgrade must still be greppable by event name; "+
					"log was:\n%s", line)
			}
			if !strings.Contains(line, `"downgrade_expected":true`) {
				t.Errorf("the line does not mark the downgrade as expected, so an operator "+
					"will chase a cancelled stream; log was:\n%s", line)
			}
			if strings.Contains(line, `"level":"warn"`) {
				t.Errorf("%s downgraded at WARN. Every cancelled stream would raise one, "+
					"burying the provider_success downgrades that matter; log was:\n%s",
					outcome, line)
			}
			if !strings.Contains(line, `"level":"info"`) {
				t.Errorf("the downgrade was not logged at info level; log was:\n%s", line)
			}
		})
	}
}

func TestOnlyAnUnevidencedSuccessIsTreatedAsSuspicious(t *testing.T) {
	if downgradeIsExpectedFor(OutcomeProviderSuccess) {
		t.Error("a provider_success downgrade must stay suspicious: the provider served the " +
			"WHOLE request and reported nothing, which is the shape of the defect this " +
			"branch fixed")
	}
	for _, o := range []Outcome{
		OutcomeProviderRejectedBeforeWork,
		OutcomeLocalPolicyRejection,
		OutcomeEvidenceWindowExpired,
	} {
		if downgradeIsExpectedFor(o) {
			t.Errorf("%s is not chargeable, so it cannot downgrade; exempting it in advance "+
				"would hide the change if its policy row ever became chargeable", o)
		}
	}
}

func TestAnEvidencedCaptureCountsTheChargeAndDoesNotWarn(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	var logged bytes.Buffer
	settler := loggingSettler(s, &logged)

	before := counterSnapshot(t)
	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.500000000000"),
		ServingProvider: "openai",
		Now:             testNow,
	}); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	after := counterSnapshot(t)

	key := settlementKey(
		string(billingcontract.ResolutionCapture),
		string(OutcomeProviderSuccess),
		"unspecified", "false")
	if got := delta(before, after, key); got != 1 {
		t.Errorf("%s moved by %v, want 1.\nSeries seen: %v", key, got, keysOf(after))
	}
	if got := delta(before, after, chargeSeries); got != 1.5 {
		t.Errorf("%s moved by %v, want 1.5 — a collapse in captured amount is only "+
			"detectable if the healthy case moves it", chargeSeries, got)
	}
	if strings.Contains(logged.String(), SettlementDowngradedEvent) {
		t.Errorf("a fully evidenced capture logged a downgrade; log was:\n%s", logged.String())
	}
}

func TestARolledBackSettlementEmitsNothing(t *testing.T) {
	for _, failAt := range []string{
		"attempts.Apply",
		"resolutions.Insert",
		"usage.Record",
		"limits.Finalize",
		"outbox.Append",
	} {
		t.Run(failAt, func(t *testing.T) {
			s := newStores()
			a := billableAttempt(s, "2.000000000000")
			s.failAt = failAt
			var logged bytes.Buffer
			settler := loggingSettler(s, &logged)

			before := counterSnapshot(t)
			_, err := settler.Settle(context.Background(), SettleRequest{
				Attempt: a,
				Outcome: OutcomeProviderSuccess,
				Observed: Observed{
					RatedActualKnown: false,
					EvidenceKind:     billingcontract.EvidenceAbsent,
				},
				ServingProvider: "openai",
				Now:             testNow,
			})
			if err == nil {
				t.Fatalf("the injected failure at %s did not fail the settlement", failAt)
			}
			if !errors.Is(err, errBoom) {
				t.Fatalf("Settle returned %v, want the injected crash", err)
			}
			if _, settled := s.resolutions[a.ExecutionID]; settled {
				t.Fatal("the fake committed a resolution the transaction rolled back")
			}
			after := counterSnapshot(t)

			for key, v := range after {
				if v != before[key] {
					t.Errorf("%s moved from %v to %v on a settlement that ROLLED BACK; a "+
						"counter that outlives its transaction reports money that no row "+
						"supports", key, before[key], v)
				}
			}
			if strings.Contains(logged.String(), SettlementDowngradedEvent) {
				t.Errorf("a rolled-back settlement announced a downgrade that never "+
					"committed; log was:\n%s", logged.String())
			}
		})
	}
}

func TestAnAlreadySettledAttemptEmitsNothing(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)
	req := SettleRequest{
		Attempt:         a,
		Outcome:         OutcomeProviderSuccess,
		Observed:        observedCost("1.500000000000"),
		ServingProvider: "openai",
		Now:             testNow,
	}
	if _, err := settler.Settle(context.Background(), req); err != nil {
		t.Fatalf("first Settle: %v", err)
	}

	before := counterSnapshot(t)
	res, err := settler.Settle(context.Background(), req)
	if err != nil {
		t.Fatalf("second Settle: %v", err)
	}
	if !res.Stored {
		t.Fatal("the second call should have answered from the stored resolution")
	}
	after := counterSnapshot(t)
	for key, v := range after {
		if v != before[key] {
			t.Errorf("%s moved from %v to %v on an idempotent replay; the series would then "+
				"count handler retries rather than settlements", key, before[key], v)
		}
	}
}

func TestASettlementRefusedBeforeTheTransactionEmitsNothing(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	zero := decimal.Zero
	a.AuthorizedAmount = &zero
	s.attempts[a.ExecutionID] = *a
	settler := testSettler(s)

	before := counterSnapshot(t)
	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt: a,
		Outcome: OutcomeProviderSuccess,
		Observed: Observed{
			RatedActualKnown: false,
			EvidenceKind:     billingcontract.EvidenceAbsent,
		},
		ServingProvider: "openai",
		Now:             testNow,
	}); err == nil {
		t.Fatal("a zero ceiling with no rated figure must be refused (AT-28h)")
	}
	after := counterSnapshot(t)
	for key, v := range after {
		if v != before[key] {
			t.Errorf("%s moved on a settlement refused before the transaction opened", key)
		}
	}
}

func TestTheOutcomeLabelsAreABoundedClosedSet(t *testing.T) {
	if maxSettlementSeries != 3*7*4*2 {
		t.Fatalf("maxSettlementSeries = %d; the enumerations changed shape, so re-check "+
			"that the label set is still bounded", maxSettlementSeries)
	}
	if maxSettlementSeries > 1000 {
		t.Errorf("maxSettlementSeries = %d, which is no longer a bounded label set",
			maxSettlementSeries)
	}
	if evidenceLabel(billingcontract.EvidenceUnspecified) == "" {
		t.Error("the unspecified evidence kind renders as an empty label value, which every " +
			"dashboard shows as a blank — indistinguishable from a label nobody set")
	}
	for _, k := range billingcontract.AllEvidenceKinds() {
		if evidenceLabel(k) != string(k) {
			t.Errorf("evidenceLabel(%q) = %q; a named evidence kind must render verbatim",
				k, evidenceLabel(k))
		}
	}
}

const chargeWithoutUsageSeriesPrefix = "tokevo_billing_settlements_charge_without_usage_total"

func chargeWithoutUsageKey(outcome string) string {
	return fmt.Sprintf("%s{outcome=%s}", chargeWithoutUsageSeriesPrefix, outcome)
}

func TestAChargeOverNoObservedUsageIsCountedAndLogged(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	var logged bytes.Buffer
	settler := loggingSettler(s, &logged)

	obs := observedCost("1.500000000000")
	obs.PromptTokens, obs.CompletionTokens = 0, 0

	before := counterSnapshot(t)
	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt: a, Outcome: OutcomeProviderSuccess, Observed: obs,
		ServingProvider: "openai", Now: testNow,
	}); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	after := counterSnapshot(t)

	key := chargeWithoutUsageKey(string(OutcomeProviderSuccess))
	if got := delta(before, after, key); got != 1 {
		t.Errorf("%s moved by %v, want 1.\nSeries seen: %v", key, got, keysOf(after))
	}
	if !strings.Contains(logged.String(), ChargeWithoutUsageEvent) {
		t.Errorf("no %s line was logged; log was:\n%s", ChargeWithoutUsageEvent, logged.String())
	}
}

func TestAnImageChargeIsNotAChargeWithoutUsage(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	var logged bytes.Buffer
	settler := loggingSettler(s, &logged)

	obs := observedCost("1.500000000000")
	obs.PromptTokens, obs.CompletionTokens = 0, 0
	obs.Images = 2

	before := counterSnapshot(t)
	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt: a, Outcome: OutcomeProviderSuccess, Observed: obs,
		ServingProvider: "openai", Now: testNow,
	}); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	after := counterSnapshot(t)
	if got := delta(before, after, chargeWithoutUsageKey(string(OutcomeProviderSuccess))); got != 0 {
		t.Errorf("an image charge moved the charge-without-usage counter by %v; it must not", got)
	}
	if strings.Contains(logged.String(), ChargeWithoutUsageEvent) {
		t.Errorf("an image charge logged %s", ChargeWithoutUsageEvent)
	}
}

func TestAnOrdinaryTokenChargeIsNotAChargeWithoutUsage(t *testing.T) {
	s := newStores()
	a := billableAttempt(s, "2.000000000000")
	settler := testSettler(s)

	before := counterSnapshot(t)
	if _, err := settler.Settle(context.Background(), SettleRequest{
		Attempt: a, Outcome: OutcomeProviderSuccess, Observed: observedCost("1.500000000000"),
		ServingProvider: "openai", Now: testNow,
	}); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	after := counterSnapshot(t)
	if got := delta(before, after, chargeWithoutUsageKey(string(OutcomeProviderSuccess))); got != 0 {
		t.Errorf("a token charge moved the charge-without-usage counter by %v", got)
	}
}
