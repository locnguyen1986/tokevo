package billingsettle

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
)

type settlementPlan struct {
	kind  billingcontract.SettlementResolution
	money Money

	releaseReason string
	obligations   Obligations

	downgraded bool
}

func (s *Settler) plan(a *billingattempt.Attempt, row Row, req SettleRequest) (settlementPlan, error) {
	if a.AdmissionKind != billingcontract.AdmissionCreditAuthorized {
		return s.planShadow(a, req)
	}

	ceiling := decimal.Zero
	if a.AuthorizedAmount != nil {
		ceiling = *a.AuthorizedAmount
	}

	plan := settlementPlan{kind: row.Resolution}
	m := Money{
		RatedActualKnown: req.Observed.RatedActualKnown,
		EvidenceKind:     req.Observed.EvidenceKind,
		RatedActual:      req.Observed.RatedActual,
		AuthorizedAmount: ceiling,
	}
	if !m.RatedActualKnown {
		m.RatedActual = decimal.Zero
	}

	chargeable := row.Chargeable && m.RatedActualKnown
	if row.Chargeable && !m.RatedActualKnown {
		plan.downgraded = true
		plan.kind = billingcontract.ResolutionRelease
	}

	switch {
	case chargeable:
		m.CustomerCharge = decimal.Min(m.RatedActual, ceiling)
		if m.RatedActual.GreaterThan(ceiling) {
			m.LossKind = billingcontract.LossRealized
			m.LossAmount = m.RatedActual.Sub(m.CustomerCharge)
		} else {
			m.LossKind = billingcontract.LossNone
		}
		m.EvidenceKind = billingcontract.EvidenceUnspecified

	case plan.kind == billingcontract.ResolutionRelease && !m.RatedActualKnown:
		if !ceiling.IsPositive() {
			return settlementPlan{}, fmt.Errorf(
				"billingsettle: attempt %s has no rated figure and a ceiling of %s, so there is "+
					"nothing to bound the platform's exposure with; AT-28h makes the ceiling the "+
					"bound and a zero ceiling cannot describe this outcome",
				a.ExecutionID, Canonical(ceiling))
		}
		if req.Observed.EvidenceKind == billingcontract.EvidencePartial {
			m.LossKind = billingcontract.LossEstimated
			m.LossEstimate = ceiling
			m.EvidenceKind = billingcontract.EvidencePartial
		} else {
			m.LossKind = billingcontract.LossExposureOnly
			m.ExposureBound = ceiling
			m.EvidenceKind = billingcontract.EvidenceAbsent
		}

	default:
		if m.RatedActual.IsPositive() {
			m.LossKind = billingcontract.LossRealized
			m.LossAmount = m.RatedActual
		} else {
			m.LossKind = billingcontract.LossNone
		}
		if m.EvidenceKind == billingcontract.EvidenceUnspecified {
			m.EvidenceKind = billingcontract.EvidenceAuthoritative
		}
	}

	if plan.kind == billingcontract.ResolutionRelease {
		plan.releaseReason = releaseReasonFor(req, plan.downgraded)
	}

	problem, obligations, ok := m.Validate(plan.kind)
	plan.money = m
	plan.obligations = obligations
	if !ok {
		s.log.Error().
			Str("execution_id", a.ExecutionID.String()).
			Str("resolution", string(plan.kind)).
			Str("outcome", string(req.Outcome)).
			Str("problem_scaled_1e6", problem).
			Msg("the settlement money record does not validate; nothing is written and the " +
				"attempt stays unsettled for the finalizer")
		return plan, fmt.Errorf(
			"billingsettle: the settlement money record for attempt %s does not satisfy AT-28; "+
				"see the logged diagnostic. Nothing was written, so the attempt is still "+
				"resolvable", a.ExecutionID)
	}
	return plan, nil
}

func (s *Settler) planShadow(a *billingattempt.Attempt, req SettleRequest) (settlementPlan, error) {
	m := Money{
		RatedActualKnown: req.Observed.RatedActualKnown,
		EvidenceKind:     req.Observed.EvidenceKind,
		RatedActual:      req.Observed.RatedActual,
		LossKind:         billingcontract.LossNone,
	}
	if !m.RatedActualKnown {
		m.RatedActual = decimal.Zero
		m.EvidenceKind = billingcontract.EvidenceAbsent
	}
	plan := settlementPlan{kind: billingcontract.ResolutionShadowObservation, money: m}
	problem, obligations, ok := m.Validate(plan.kind)
	plan.obligations = obligations
	if !ok {
		s.log.Error().
			Str("execution_id", a.ExecutionID.String()).
			Str("problem_scaled_1e6", problem).
			Msg("the shadow observation does not validate; nothing is written")
		return plan, fmt.Errorf(
			"billingsettle: the shadow observation for attempt %s does not satisfy AT-28",
			a.ExecutionID)
	}
	return plan, nil
}

func releaseReasonFor(req SettleRequest, downgraded bool) string {
	if r := strings.TrimSpace(req.ReleaseReasonHint); r != "" {
		return truncateReason(r)
	}
	if downgraded {
		return "no_provider_evidence"
	}
	return truncateReason(string(req.Outcome))
}

const maxReleaseReason = 64

func truncateReason(s string) string {
	if len(s) <= maxReleaseReason {
		return s
	}
	return s[:maxReleaseReason]
}
