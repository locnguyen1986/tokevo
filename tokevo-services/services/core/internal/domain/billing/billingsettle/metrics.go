package billingsettle

import (
	"github.com/prometheus/client_golang/prometheus"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
)

const SettlementDowngradedEvent = "billing_settlement_capture_downgraded"

func downgradeIsExpectedFor(o Outcome) bool {
	switch o {
	case OutcomeClientDisconnect, OutcomeProviderErrorAfterWork, OutcomeSafetyKillAfterWork:
		return true
	default:
		return false
	}
}

var (
	settlementsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_billing_settlements_total",
		Help: "Committed settlements by resolution, outcome, recorded evidence kind and whether a CAPTURE was downgraded for want of provider evidence. downgraded=\"true\" means the platform could not prove a charge and absorbed the ceiling as exposure.",
	}, []string{"resolution", "outcome", "evidence_kind", "downgraded"})

	settledChargeUSDTotal = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "tokevo_billing_settled_charge_usd_total",
		Help: "Sum of customer_charge over committed settlements, in USD. A rate of zero while requests are being served means the platform is serving for free.",
	})
)

var chargeWithoutUsageTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "tokevo_billing_settlements_charge_without_usage_total",
	Help: "Committed settlements with a positive customer_charge and no observed usage at all (zero tokens, zero images, zero web searches). Expected to stay at zero; a rise means token figures are being lost between the producer and the settlement.",
}, []string{"outcome"})

const ChargeWithoutUsageEvent = "billing_settlement_charge_without_usage"

func PrometheusCollectors() []prometheus.Collector {
	return []prometheus.Collector{settlementsTotal, settledChargeUSDTotal, chargeWithoutUsageTotal, negativeMarginTotal, negativeMarginUSDTotal}
}

func chargeWithoutUsage(o Observed) bool {
	return o.PromptTokens == 0 && o.CompletionTokens == 0 &&
		o.CacheReadTokens == 0 && o.CacheWriteTokens == 0 &&
		o.Images == 0 && o.WebSearches == 0 &&
		o.VoiceInputTokens == 0 && o.VoiceCacheReadTokens == 0 && o.VoiceOutputTokens == 0 &&
		o.AudioInputSeconds == 0
}

var maxSettlementSeries = len(billingcontract.AllSettlementResolutions()) *
	len(AllOutcomes()) *
	(len(billingcontract.AllEvidenceKinds()) + 1) *
	2

func evidenceLabel(k billingcontract.EvidenceKind) string {
	if k == billingcontract.EvidenceUnspecified {
		return "unspecified"
	}
	return string(k)
}

func boolLabel(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func (s *Settler) observeCommitted(a *billingattempt.Attempt, plan settlementPlan, req SettleRequest) {
	if s == nil {
		return
	}
	s.observeNegativeMargin(a, plan, req)
	evidence := evidenceLabel(plan.money.EvidenceKind)
	settlementsTotal.WithLabelValues(
		string(plan.kind), string(req.Outcome), evidence, boolLabel(plan.downgraded),
	).Inc()

	if charge := plan.money.CustomerCharge; charge.IsPositive() {
		settledChargeUSDTotal.Add(charge.InexactFloat64())
		if chargeWithoutUsage(req.Observed) {
			chargeWithoutUsageTotal.WithLabelValues(string(req.Outcome)).Inc()
			s.log.Warn().
				Str("event", ChargeWithoutUsageEvent).
				Str("execution_id", a.ExecutionID.String()).
				Str("billing_subject_id", a.BillingSubjectID).
				Str("route_producer", string(a.RouteProducer)).
				Str("provider", req.ServingProvider).
				Str("outcome", string(req.Outcome)).
				Str("resolution", string(plan.kind)).
				Str("customer_charge", Canonical(charge)).
				Str("evidence_kind", evidence).
				Msg("a customer was charged over a settlement that observed no usage at all — no " +
					"tokens, no images, no web searches. Either the token figures were lost between " +
					"the producer and the settlement, or the rating priced something the settlement " +
					"did not record; image generation carries its image count and does not reach here")
		}
	}

	if !plan.downgraded {
		return
	}
	expected := downgradeIsExpectedFor(req.Outcome)
	ev := s.log.Warn()
	if expected {
		ev = s.log.Info()
	}
	ev.
		Str("event", SettlementDowngradedEvent).
		Bool("downgrade_expected", expected).
		Str("execution_id", a.ExecutionID.String()).
		Str("billing_subject_id", a.BillingSubjectID).
		Str("route_producer", string(a.RouteProducer)).
		Str("provider", req.ServingProvider).
		Str("outcome", string(req.Outcome)).
		Str("resolution", string(plan.kind)).
		Str("evidence_kind", evidence).
		Str("release_reason", plan.releaseReason).
		Str("loss_kind", string(plan.money.LossKind)).
		Str("authorized_amount", Canonical(plan.money.AuthorizedAmount)).
		Str("exposure_bound", Canonical(plan.money.ExposureBound)).
		Msg("a CAPTURE was downgraded to a RELEASE because no provider evidence supported a " +
			"charge (AT-39); the customer was not debited and the ceiling is booked as platform " +
			"exposure. downgrade_expected=false on a provider_success is the one to chase: " +
			"either that provider reports no usage at all, or core is failing to READ the usage " +
			"it was sent and every request on the route is being served for free")
}
