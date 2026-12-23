package billingcontract

import (
	"errors"
	"math"
)

type AdmissionKind string

const (
	AdmissionShadow             AdmissionKind = "SHADOW"
	AdmissionFreeStatusApproved AdmissionKind = "FREE_STATUS_APPROVED"
	AdmissionCreditAuthorized   AdmissionKind = "CREDIT_AUTHORIZED"
)

func AllAdmissionKinds() []AdmissionKind {
	return []AdmissionKind{AdmissionShadow, AdmissionFreeStatusApproved, AdmissionCreditAuthorized}
}

func (k AdmissionKind) RequiresChargeEventID() bool {
	return k == AdmissionCreditAuthorized
}

type AttemptState string

const (
	AttemptAbsent AttemptState = ""

	AttemptCreated          AttemptState = "CREATED"
	AttemptLimitReserved    AttemptState = "LIMIT_RESERVED"
	AttemptAdmitted         AttemptState = "ADMITTED"
	AttemptDispatching      AttemptState = "DISPATCHING"
	AttemptProviderAccepted AttemptState = "PROVIDER_ACCEPTED"
	AttemptSettling         AttemptState = "SETTLING"
	AttemptUncertain        AttemptState = "UNCERTAIN"
	AttemptSettled          AttemptState = "SETTLED"
	AttemptCancelled        AttemptState = "CANCELLED"
)

func AllAttemptStates() []AttemptState {
	return []AttemptState{
		AttemptCreated, AttemptLimitReserved, AttemptAdmitted, AttemptDispatching,
		AttemptProviderAccepted, AttemptSettling, AttemptUncertain,
		AttemptSettled, AttemptCancelled,
	}
}

func (s AttemptState) IsTerminal() bool {
	return s == AttemptSettled || s == AttemptCancelled
}

func (s AttemptState) ProviderContactPossible() bool {
	switch s {
	case AttemptCreated, AttemptLimitReserved, AttemptAdmitted:
		return false
	default:
		return true
	}
}

type AttemptTransition struct {
	From     AttemptState
	To       AttemptState
	Requires string
	Rule     string
}

func AttemptTransitions() []AttemptTransition {
	return []AttemptTransition{
		{AttemptCreated, AttemptAdmitted, "admission granted", "AT-6"},
		{AttemptCreated, AttemptCancelled, "admission refused or pre-admission compensation", "AT-32 K1/K12"},
		{AttemptLimitReserved, AttemptAdmitted, "admission granted", "AT-6"},
		{AttemptLimitReserved, AttemptCancelled, "admission refused or pre-admission compensation", "AT-32 K1/K12"},

		{AttemptAdmitted, AttemptDispatching, "committed before the outbound call", "AT-7"},
		{AttemptAdmitted, AttemptCancelled, "non-contact structurally proven (never reached DISPATCHING)", "AT-32 K3"},

		{AttemptDispatching, AttemptProviderAccepted, "provider accepted; request id persisted", "AT-7"},
		{AttemptDispatching, AttemptUncertain, "stale, or any failure at or beyond DISPATCHING", "AT-8"},

		{AttemptProviderAccepted, AttemptSettling, "finalizer claimed the fence", "AT-23"},
		{AttemptProviderAccepted, AttemptSettled, "settlement in one transaction", "AT-17"},
		{AttemptProviderAccepted, AttemptUncertain, "stale", "AT-9"},

		{AttemptSettling, AttemptSettled, "resolution determined under the held fence", "AT-24"},
		{AttemptSettling, AttemptUncertain, "finalizer could not determine an outcome", "AT-34"},

		{AttemptUncertain, AttemptSettled, "single final resolution within the evidence window", "AT-34"},
	}
}

func AllowAttemptTransition(from, to AttemptState) (rule string, ok bool) {
	for _, t := range AttemptTransitions() {
		if t.From == from && t.To == to {
			return t.Rule, true
		}
	}
	return "", false
}

type SettlementResolution string

const (
	ResolutionCapture           SettlementResolution = "CAPTURE"
	ResolutionRelease           SettlementResolution = "RELEASE"
	ResolutionShadowObservation SettlementResolution = "SHADOW_OBSERVATION"
)

func AllSettlementResolutions() []SettlementResolution {
	return []SettlementResolution{ResolutionCapture, ResolutionRelease, ResolutionShadowObservation}
}

func ResolutionAllowedFor(kind AdmissionKind, res SettlementResolution) bool {
	switch kind {
	case AdmissionCreditAuthorized:
		return res == ResolutionCapture || res == ResolutionRelease
	case AdmissionShadow, AdmissionFreeStatusApproved:
		return res == ResolutionShadowObservation
	default:
		return false
	}
}

type LossKind string

const (
	LossNone         LossKind = "NONE"
	LossRealized     LossKind = "REALIZED"
	LossEstimated    LossKind = "ESTIMATED"
	LossExposureOnly LossKind = "EXPOSURE_ONLY"
)

func (k LossKind) FinancialStatementEligible() bool {
	return k == LossRealized
}

type EvidenceKind string

const (
	EvidenceUnspecified   EvidenceKind = ""
	EvidenceAbsent        EvidenceKind = "absent"
	EvidencePartial       EvidenceKind = "partial"
	EvidenceAuthoritative EvidenceKind = "authoritative"
)

func AllEvidenceKinds() []EvidenceKind {
	return []EvidenceKind{EvidenceAbsent, EvidencePartial, EvidenceAuthoritative}
}

type SettlementMoney struct {
	RatedActualKnown bool
	EvidenceKind     EvidenceKind
	RatedActual      Amount
	CustomerCharge   Amount
	AuthorizedAmount Amount
	LossKind         LossKind
	LossAmount       Amount
	LossEstimate     Amount
	ExposureBound    Amount
}

func LossKindAllowedFor(res SettlementResolution, k LossKind) bool {
	switch res {
	case ResolutionCapture:
		return k == LossNone || k == LossRealized || k == LossEstimated
	case ResolutionRelease:
		return k == LossNone || k == LossRealized || k == LossEstimated || k == LossExposureOnly
	case ResolutionShadowObservation:
		return k == LossNone
	default:
		return false
	}
}

type SettlementObligations struct {
	TripOverageBreaker  bool
	RecordRealizedLoss  Amount
	ReduceBookedLoss    Amount
	IssueCustomerCredit Amount
	AlertPlatformLoss   bool
}

func (o SettlementObligations) Any() bool {
	return o.TripOverageBreaker || o.RecordRealizedLoss != 0 ||
		o.ReduceBookedLoss != 0 || o.IssueCustomerCredit != 0 || o.AlertPlatformLoss
}

func (m SettlementMoney) CappedRated() Amount {
	if m.RatedActual > m.AuthorizedAmount {
		return m.AuthorizedAmount
	}
	return m.RatedActual
}

func (m SettlementMoney) tripsOverageBreaker(res SettlementResolution) bool {
	if res == ResolutionShadowObservation {
		return false
	}
	return m.RatedActual > m.AuthorizedAmount
}

func (m SettlementMoney) overageOperandsCorrupt() bool {
	return m.RatedActual < 0 || m.AuthorizedAmount < 0 || !m.RatedActualKnown
}

func (m SettlementMoney) negativeMoneyField() string {
	for _, f := range []struct {
		name string
		v    Amount
	}{
		{"rated_actual", m.RatedActual},
		{"customer_charge", m.CustomerCharge},
		{"authorized_amount", m.AuthorizedAmount},
		{"loss_amount", m.LossAmount},
		{"loss_estimate", m.LossEstimate},
		{"exposure_bound", m.ExposureBound},
	} {
		if f.v < 0 {
			return f.name
		}
	}
	return ""
}

func (m SettlementMoney) validateEvidenceCoherence(res SettlementResolution) (problem string, ok bool) {
	if !m.RatedActualKnown && m.RatedActual != 0 {
		return "rated_actual must be zero when no rated figure exists (AT-28l)", false
	}

	if res == ResolutionCapture && !m.RatedActualKnown {
		return "a CAPTURE always has a rated figure — it is what was charged — so rated_actual_known must be true (AT-28l)", false
	}

	switch m.EvidenceKind {
	case EvidenceUnspecified:
		if res == ResolutionRelease {
			return "a RELEASE must state its evidence_kind (AT-19c, AT-28l)", false
		}
	case EvidenceAbsent:
		if m.RatedActualKnown {
			return "evidence_kind ABSENT contradicts a known rated figure (AT-28l)", false
		}
	case EvidenceAuthoritative:
		if !m.RatedActualKnown {
			return "evidence_kind AUTHORITATIVE means the provider reported usage, so a rated figure must exist (AT-28l)", false
		}
	case EvidencePartial:
	default:
		return "unknown evidence_kind " + string(m.EvidenceKind), false
	}

	switch m.LossKind {
	case LossRealized:
		if !m.RatedActualKnown {
			return "loss_kind REALIZED needs a rated figure to have realized; with none, the outcome is ESTIMATED or EXPOSURE_ONLY (AT-28l)", false
		}
	case LossEstimated:
		if m.EvidenceKind != EvidenceUnspecified && m.EvidenceKind != EvidencePartial {
			return "loss_kind ESTIMATED is the heuristic-evidence outcome, so a stated evidence_kind must be PARTIAL (AT-28b, AT-28l)", false
		}
	case LossExposureOnly:
		if m.EvidenceKind != EvidenceAbsent {
			return "loss_kind EXPOSURE_ONLY is the evidence-FREE outcome and requires evidence_kind ABSENT (AT-28l)", false
		}
	case LossNone:
	}

	if res == ResolutionRelease && m.LossKind == LossNone && !m.RatedActualKnown {
		return "a RELEASE with no rated figure cannot claim loss_kind NONE — not knowing the cost is not the same as there being none; use ESTIMATED or EXPOSURE_ONLY (AT-28l)", false
	}
	return "", true
}

func (m SettlementMoney) Validate(res SettlementResolution) (problem string, ok bool) {
	if problem, ok := m.validateEvidenceCoherence(res); !ok {
		return problem, false
	}
	if bad := m.negativeMoneyField(); bad != "" {
		return bad + " must be non-negative (AT-27)", false
	}
	if m.CustomerCharge > m.AuthorizedAmount {
		return "customer_charge exceeds authorized_amount (AT-I6)", false
	}
	if res != ResolutionCapture && m.CustomerCharge != 0 {
		return "customer_charge must be zero for RELEASE and SHADOW_OBSERVATION (AT-I6)", false
	}
	if !LossKindAllowedFor(res, m.LossKind) {
		return "loss_kind " + string(m.LossKind) + " is not coherent with resolution " + string(res) + " (AT-28a)", false
	}
	populated := 0
	if m.LossAmount != 0 {
		populated++
	}
	if m.LossEstimate != 0 {
		populated++
	}
	if m.ExposureBound != 0 {
		populated++
	}
	switch m.LossKind {
	case LossNone:
		if populated != 0 {
			return "loss_kind NONE must leave every loss amount zero (AT-I7)", false
		}
	case LossRealized:
		if populated != 1 || m.LossAmount == 0 {
			return "loss_kind REALIZED must populate loss_amount only (AT-I7)", false
		}
	case LossEstimated:
		if populated != 1 || m.LossEstimate == 0 {
			return "loss_kind ESTIMATED must populate loss_estimate only (AT-I7)", false
		}
	case LossExposureOnly:
		if populated != 1 || m.ExposureBound == 0 {
			return "loss_kind EXPOSURE_ONLY must populate exposure_bound only (AT-I7)", false
		}
		if m.ExposureBound != m.AuthorizedAmount {
			return "exposure_bound must equal authorized_amount (AT-28)", false
		}
	default:
		return "unknown loss_kind", false
	}
	switch res {
	case ResolutionCapture:
		if m.CustomerCharge != m.CappedRated() {
			return "customer_charge must equal min(rated_actual, authorized_amount) = " +
				m.CappedRated().String() + ", got " + m.CustomerCharge.String() +
				" (AT-28d); an under-charge must be booked as loss, not absorbed silently", false
		}
		if m.tripsOverageBreaker(res) {
			want, err := SubAmount(m.RatedActual, m.CustomerCharge)
			if err != nil {
				return "rated_actual − customer_charge overflowed", false
			}
			if m.LossKind != LossRealized {
				return "rated_actual exceeds authorized_amount, so the capped excess must be recorded as loss_kind REALIZED and trip the overage breaker (AT-28d, AZ-29)", false
			}
			if m.LossAmount != want {
				return "loss_amount must equal rated_actual − customer_charge = " +
					want.String() + ", got " + m.LossAmount.String() + " (AT-28d)", false
			}
		} else if m.LossKind == LossRealized {
			return "loss_kind REALIZED on a capture that charged the full rated amount: there is no realized difference (AT-28d)", false
		}
	case ResolutionRelease:
		if m.RatedActual != 0 && m.LossKind == LossNone {
			return "a RELEASE with an evidenced rated cost of " + m.RatedActual.String() +
				" absorbs that cost, so it MUST be classified as REALIZED or ESTIMATED loss, not NONE (AT-28d)", false
		}
		if m.LossKind == LossNone && m.RatedActual != 0 {
			return "loss_kind NONE requires rated_actual to be zero on a RELEASE (AT-28d)", false
		}
		if m.LossKind == LossRealized && m.LossAmount != m.RatedActual {
			return "on a RELEASE the whole evidenced cost is the realized loss, so loss_amount must equal rated_actual = " +
				m.RatedActual.String() + ", got " + m.LossAmount.String() + " (AT-28d)", false
		}
		if m.LossKind == LossExposureOnly {
			if m.RatedActual != 0 {
				return "loss_kind EXPOSURE_ONLY asserts there is no evidence, so rated_actual must be zero (AT-28b)", false
			}
			if m.AuthorizedAmount <= 0 {
				return "loss_kind EXPOSURE_ONLY bounds the loss by the authorization ceiling, so authorized_amount must be positive (AT-28h)", false
			}
			if m.ExposureBound != m.AuthorizedAmount {
				return "exposure_bound must equal authorized_amount = " + m.AuthorizedAmount.String() +
					", got " + m.ExposureBound.String() + " (AT-28h)", false
			}
		}
	case ResolutionShadowObservation:
		if m.AuthorizedAmount != 0 {
			return "a shadow observation has no authorization, so authorized_amount must be zero (AT-3)", false
		}
	}

	if m.LossKind == LossEstimated {
		switch {
		case m.LossEstimate <= 0:
			return "loss_kind ESTIMATED must carry a positive loss_estimate (AT-28k)", false
		case m.RatedActualKnown && m.RatedActual == 0:
			return "the rated cost is KNOWN to be zero, so there is no loss to estimate; use loss_kind NONE (AT-28l)", false
		case m.RatedActualKnown && m.LossEstimate > m.RatedActual:
			return "an estimated loss cannot exceed the evidenced rated cost it bounds = " +
				m.RatedActual.String() + ", got " + m.LossEstimate.String() + " (AT-28k)", false
		case !m.RatedActualKnown && m.LossEstimate > m.AuthorizedAmount:
			return "with no rated figure, an estimated loss is bounded by the authorization ceiling = " +
				m.AuthorizedAmount.String() + ", got " + m.LossEstimate.String() + " (AT-28k)", false
		}
	}
	return "", true
}

func (m SettlementMoney) ValidateWithObligations(res SettlementResolution) (problem string, obligations SettlementObligations, ok bool) {
	if !m.overageOperandsCorrupt() && m.tripsOverageBreaker(res) {
		obligations.TripOverageBreaker = true
		obligations.AlertPlatformLoss = true
	}
	if problem, ok := m.Validate(res); !ok {
		return problem, obligations, false
	}
	if m.LossKind == LossRealized {
		obligations.RecordRealizedLoss = m.LossAmount
		obligations.AlertPlatformLoss = true
	}
	if m.LossKind == LossExposureOnly {
		obligations.AlertPlatformLoss = true
	}
	return "", obligations, true
}

type LateEvidenceRecord struct {
	EvidenceID string

	ExecutionID   string
	ChargeEventID string

	RevisedRated Amount

	LossKind   LossKind
	LossAmount Amount
}

type ChargeCorrectionState struct {
	ChargeEventID string
	ExecutionID   string

	Version int64

	SettledRated     Amount
	SettledCharge    Amount
	AuthorizedAmount Amount

	BookedLoss   Amount
	IssuedCredit Amount

	Applied map[string]LateEvidenceResult
}

type LateEvidenceResult struct {
	ChargeEventID string

	EvidenceID   string
	RevisedRated Amount

	StateVersion int64

	CumulativeCredit    Amount
	EffectiveNetPayment Amount
	CumulativeLoss      Amount
	Obligations         SettlementObligations
}

type LateEvidenceOutcome struct {
	HTTPStatus int
	Code       string
	Alert      AlertLevel
	Problem    string
	Stored     bool
}

const (
	CodeEvidenceApplied  = "late_evidence_applied"
	CodeEvidenceStored   = "late_evidence_stored_result"
	CodeEvidenceConflict = "late_evidence_conflict"
	CodeEvidenceInvalid  = "late_evidence_invalid"
)

func DeriveCorrection(st ChargeCorrectionState, revisedRated Amount) (LateEvidenceResult, error) {
	if revisedRated < 0 {
		return LateEvidenceResult{}, ErrCorrectionMalformed
	}

	revisedCapped := revisedRated
	if revisedCapped > st.AuthorizedAmount {
		revisedCapped = st.AuthorizedAmount
	}

	credit, err := SubAmount(st.SettledCharge, revisedCapped)
	if err != nil {
		return LateEvidenceResult{}, err
	}
	if credit < 0 {
		credit = 0
	}
	if st.IssuedCredit > credit {
		credit = st.IssuedCredit
	}

	netPayment, err := SubAmount(st.SettledCharge, credit)
	if err != nil {
		return LateEvidenceResult{}, err
	}

	loss, err := SubAmount(revisedRated, netPayment)
	if err != nil {
		return LateEvidenceResult{}, err
	}
	if loss < 0 {
		loss = 0
	}

	creditDelta, err := SubAmount(credit, st.IssuedCredit)
	if err != nil {
		return LateEvidenceResult{}, err
	}
	lossDelta, err := SubAmount(loss, st.BookedLoss)
	if err != nil {
		return LateEvidenceResult{}, err
	}

	obligations := SettlementObligations{IssueCustomerCredit: creditDelta}
	switch {
	case lossDelta > 0:
		obligations.RecordRealizedLoss = lossDelta
		obligations.AlertPlatformLoss = true
	case lossDelta < 0:
		neg, err := SubAmount(0, lossDelta)
		if err != nil {
			return LateEvidenceResult{}, err
		}
		obligations.ReduceBookedLoss = neg
		obligations.AlertPlatformLoss = true
	}
	obligations.TripOverageBreaker = revisedRated > st.AuthorizedAmount

	return LateEvidenceResult{
		ChargeEventID:       st.ChargeEventID,
		RevisedRated:        revisedRated,
		StateVersion:        st.Version,
		CumulativeCredit:    credit,
		EffectiveNetPayment: netPayment,
		CumulativeLoss:      loss,
		Obligations:         obligations,
	}, nil
}

func (r LateEvidenceRecord) ValidateShape(st ChargeCorrectionState) (problem string, ok bool) {
	if r.EvidenceID == "" {
		return "late evidence must carry an immutable evidence id; without one a redelivery books its loss twice (AT-37b)", false
	}
	if r.ExecutionID == "" {
		return "late evidence must name its execution_id (EX-3)", false
	}
	if r.ChargeEventID == "" {
		return "late evidence must name its charge_event_id; a correction that cannot be attributed to an authorization cannot be reconciled (AT-37b)", false
	}
	if st.ChargeEventID != "" && st.ChargeEventID != r.ChargeEventID {
		return "late evidence charge_event_id does not match the loaded state", false
	}
	if st.ExecutionID != "" && st.ExecutionID != r.ExecutionID {
		return "late evidence execution_id does not match the loaded state", false
	}
	if r.RevisedRated < 0 || r.LossAmount < 0 {
		return "late evidence amounts must be non-negative", false
	}
	if st.AuthorizedAmount <= 0 {
		return "authorized_amount must be positive; late evidence against an unauthorized attempt has nothing to correct (AT-37b)", false
	}
	for _, f := range []struct {
		name string
		v    Amount
	}{
		{"settled_rated", st.SettledRated},
		{"settled_charge", st.SettledCharge},
		{"booked_loss", st.BookedLoss},
		{"issued_credit", st.IssuedCredit},
	} {
		if f.v < 0 {
			return "state field " + f.name + " must be non-negative", false
		}
	}
	if st.SettledCharge > st.AuthorizedAmount {
		return "settled_charge exceeded the authorization ceiling, which AT-I6 forbids; the settlement record is corrupt", false
	}
	capped := st.SettledRated
	if capped > st.AuthorizedAmount {
		capped = st.AuthorizedAmount
	}
	if st.SettledCharge != capped {
		return "settled_charge (" + st.SettledCharge.String() +
			") is not min(settled_rated, authorized_amount) = " + capped.String() +
			"; the baseline settlement violated AT-28d", false
	}
	return "", true
}

const maxCorrectionVersion int64 = math.MaxInt64

func lossKindForCumulative(loss Amount) LossKind {
	if loss > 0 {
		return LossRealized
	}
	return LossNone
}

func ProcessLateEvidence(st ChargeCorrectionState, r LateEvidenceRecord) (LateEvidenceResult, LateEvidenceOutcome) {
	if problem, ok := r.ValidateShape(st); !ok {
		return LateEvidenceResult{}, LateEvidenceOutcome{
			HTTPStatus: 422, Code: CodeEvidenceInvalid, Alert: AlertPage, Problem: problem,
		}
	}

	if prior, seen := st.Applied[r.EvidenceID]; seen {
		priorKind := lossKindForCumulative(prior.CumulativeLoss)
		if prior.RevisedRated != r.RevisedRated {
			return prior, LateEvidenceOutcome{
				HTTPStatus: 409, Code: CodeEvidenceConflict, Alert: AlertPage,
				Problem: "evidence id " + r.EvidenceID + " was already applied with revised_rated " +
					prior.RevisedRated.String() + ", now asserting " + r.RevisedRated.String(),
				Stored: true,
			}
		}
		if r.LossKind != priorKind || r.LossAmount != prior.CumulativeLoss {
			return prior, LateEvidenceOutcome{
				HTTPStatus: 409, Code: CodeEvidenceConflict, Alert: AlertPage,
				Problem: "evidence id " + r.EvidenceID + " was already applied asserting loss_kind " +
					string(priorKind) + " of " + prior.CumulativeLoss.String() + ", now asserting " +
					string(r.LossKind) + " of " + r.LossAmount.String(),
				Stored: true,
			}
		}
		return prior, LateEvidenceOutcome{
			HTTPStatus: 200, Code: CodeEvidenceStored, Alert: AlertNone, Stored: true,
		}
	}

	derived, err := DeriveCorrection(st, r.RevisedRated)
	if err != nil {
		return LateEvidenceResult{}, LateEvidenceOutcome{
			HTTPStatus: 422, Code: CodeEvidenceInvalid, Alert: AlertPage,
			Problem: "correction arithmetic overflowed: " + err.Error(),
		}
	}
	derived.EvidenceID = r.EvidenceID

	wantKind := lossKindForCumulative(derived.CumulativeLoss)
	if r.LossKind != wantKind {
		return LateEvidenceResult{}, LateEvidenceOutcome{
			HTTPStatus: 422, Code: CodeEvidenceInvalid, Alert: AlertPage,
			Problem: "cumulative loss is " + derived.CumulativeLoss.String() +
				", so loss_kind must be " + string(wantKind) + ", got " + string(r.LossKind),
		}
	}
	if r.LossAmount != derived.CumulativeLoss {
		return LateEvidenceResult{}, LateEvidenceOutcome{
			HTTPStatus: 422, Code: CodeEvidenceInvalid, Alert: AlertPage,
			Problem: "loss_amount is the CUMULATIVE loss and must equal " +
				derived.CumulativeLoss.String() + ", got " + r.LossAmount.String(),
		}
	}

	return derived, LateEvidenceOutcome{
		HTTPStatus: 200, Code: CodeEvidenceApplied, Alert: AlertNone,
	}
}

var (
	ErrCorrectionStale              = errors.New("billingcontract: correction state version moved after this result was derived (AT-37j)")
	ErrCorrectionDivergent          = errors.New("billingcontract: an applied evidence id cannot be overwritten with a different assertion (AT-37g)")
	ErrCorrectionObligationMismatch = errors.New("billingcontract: the change in cumulative totals does not match the emitted obligations (AT-37k)")
	ErrCorrectionNotDerived         = errors.New("billingcontract: the result's cumulative figures are not the ones this assertion derives from this state (AT-37h)")
	ErrCorrectionUnkeyed            = errors.New("billingcontract: a correction must name both halves of its key (charge_event_id, evidence_id) (AT-37g)")
	ErrCorrectionMalformed          = errors.New("billingcontract: revised_rated must be non-negative (AT-28c)")
	ErrCorrectionVersionExhausted   = errors.New("billingcontract: the correction state version cannot advance without wrapping (AT-37j)")
	ErrCorrectionForeignCharge      = errors.New("billingcontract: a correction can only be committed against the charge it was derived for, which both sides must name (AT-37g)")
)

func (st ChargeCorrectionState) Apply(res LateEvidenceResult) (ChargeCorrectionState, error) {
	if st.ChargeEventID == "" || res.ChargeEventID != st.ChargeEventID {
		return ChargeCorrectionState{}, ErrCorrectionForeignCharge
	}
	if res.EvidenceID == "" {
		return ChargeCorrectionState{}, ErrCorrectionUnkeyed
	}

	if prior, seen := st.Applied[res.EvidenceID]; seen {
		if prior.RevisedRated != res.RevisedRated {
			return ChargeCorrectionState{}, ErrCorrectionDivergent
		}
		return st, nil
	}

	if res.StateVersion != st.Version {
		return ChargeCorrectionState{}, ErrCorrectionStale
	}

	if res.RevisedRated < 0 {
		return ChargeCorrectionState{}, ErrCorrectionMalformed
	}
	if res.CumulativeLoss < 0 || res.CumulativeCredit < 0 {
		return ChargeCorrectionState{}, errors.New("billingcontract: cumulative correction totals must never be negative (AT-37c)")
	}
	if res.CumulativeCredit < st.IssuedCredit {
		return ChargeCorrectionState{}, errors.New("billingcontract: a customer credit is never clawed back (AT-37c)")
	}

	want, err := DeriveCorrection(st, res.RevisedRated)
	if err != nil {
		return ChargeCorrectionState{}, err
	}
	if res.CumulativeLoss != want.CumulativeLoss ||
		res.CumulativeCredit != want.CumulativeCredit ||
		res.EffectiveNetPayment != want.EffectiveNetPayment {
		return ChargeCorrectionState{}, ErrCorrectionNotDerived
	}

	lossDelta, err := SubAmount(res.CumulativeLoss, st.BookedLoss)
	if err != nil {
		return ChargeCorrectionState{}, err
	}
	creditDelta, err := SubAmount(res.CumulativeCredit, st.IssuedCredit)
	if err != nil {
		return ChargeCorrectionState{}, err
	}
	var wantRecord, wantReduce Amount
	switch {
	case lossDelta > 0:
		wantRecord = lossDelta
	case lossDelta < 0:
		neg, err := SubAmount(0, lossDelta)
		if err != nil {
			return ChargeCorrectionState{}, err
		}
		wantReduce = neg
	}
	if res.Obligations.RecordRealizedLoss != wantRecord ||
		res.Obligations.ReduceBookedLoss != wantReduce ||
		res.Obligations.IssueCustomerCredit != creditDelta {
		return ChargeCorrectionState{}, ErrCorrectionObligationMismatch
	}
	if res.Obligations != want.Obligations {
		return ChargeCorrectionState{}, ErrCorrectionObligationMismatch
	}

	if st.Version == maxCorrectionVersion {
		return ChargeCorrectionState{}, ErrCorrectionVersionExhausted
	}

	next := st
	next.Applied = make(map[string]LateEvidenceResult, len(st.Applied)+1)
	for k, v := range st.Applied {
		next.Applied[k] = v
	}
	next.Applied[res.EvidenceID] = res
	next.BookedLoss = res.CumulativeLoss
	next.IssuedCredit = res.CumulativeCredit
	next.Version = st.Version + 1
	return next, nil
}

func ApplyLateEvidence(st ChargeCorrectionState, r LateEvidenceRecord) (ChargeCorrectionState, LateEvidenceResult, LateEvidenceOutcome) {
	res, outcome := ProcessLateEvidence(st, r)
	if outcome.HTTPStatus != 200 {
		return st, res, outcome
	}
	next, err := st.Apply(res)
	if err != nil {
		return st, res, LateEvidenceOutcome{
			HTTPStatus: 409, Code: CodeEvidenceConflict, Alert: AlertPage,
			Problem: err.Error(),
		}
	}
	return next, res, outcome
}

type DeliveryPhase string

const (
	DeliveryNotStarted DeliveryPhase = "not_started"
	DeliveryInFlight   DeliveryPhase = "in_flight"
	DeliveryAcked      DeliveryPhase = "acked"
)

type RecoveryAction struct {
	Op                  AuthorizationOp
	AuthorizationStates []AuthorizationState
}

type CrashPoint struct {
	ID        string
	SagaStep  int
	Delivery  DeliveryPhase
	Recovered AttemptState
	Actions   []RecoveryAction
	Resolves  AttemptState
	Note      string
}

func (c CrashPoint) Compensations() []AuthorizationOp {
	var out []AuthorizationOp
	for _, a := range c.Actions {
		if a.Op != "" {
			out = append(out, a.Op)
		}
	}
	return out
}

func CompensationLattice() []CrashPoint {
	liveHold := []AuthorizationState{AuthorizationActive, AuthorizationStranded}

	freshResolution := []RecoveryAction{
		{OpCapture, liveHold},
		{OpRelease, liveHold},
	}

	committedNotDelivered := []RecoveryAction{
		{OpCapture, liveHold},
		{OpRelease, liveHold},
	}

	deliveredAckLost := []RecoveryAction{
		{OpCapture, []AuthorizationState{AuthorizationCaptured}},
		{OpRelease, []AuthorizationState{AuthorizationReleased}},
	}

	deliveryInFlight := []RecoveryAction{
		{OpCapture, append(append([]AuthorizationState{}, liveHold...), AuthorizationCaptured)},
		{OpRelease, append(append([]AuthorizationState{}, liveHold...), AuthorizationReleased)},
	}

	cancelFrom := func(states ...AuthorizationState) []RecoveryAction {
		return []RecoveryAction{{OpCancel, states}}
	}

	return []CrashPoint{
		{"K0", 1, DeliveryNotStarted, AttemptAbsent,
			[]RecoveryAction{{"", []AuthorizationState{AuthorizationAbsent}}},
			AttemptAbsent, "tx1 never committed: no attempt row, no authorization, nothing to compensate"},

		{"K1-CREATED", 1, DeliveryNotStarted, AttemptCreated,
			cancelFrom(AuthorizationAbsent),
			AttemptCancelled, "route needed no limit reservation; no authorize was sent"},
		{"K1", 1, DeliveryNotStarted, AttemptLimitReserved,
			cancelFrom(AuthorizationAbsent),
			AttemptCancelled, "no authorize was sent; cancel is harmless and tombstones"},

		{"K2-CREATED", 3, DeliveryNotStarted, AttemptCreated,
			cancelFrom(AuthorizationAbsent, AuthorizationActive),
			AttemptCancelled, "authorize outcome unknown on an unreserved route"},
		{"K2", 3, DeliveryNotStarted, AttemptLimitReserved,
			cancelFrom(AuthorizationAbsent, AuthorizationActive),
			AttemptCancelled, "authorize outcome unknown; cancel terminates both possibilities"},

		{"K3", 4, DeliveryNotStarted, AttemptAdmitted,
			cancelFrom(AuthorizationActive),
			AttemptCancelled, "never reached DISPATCHING, so non-contact is structural"},

		{"K4", 5, DeliveryNotStarted, AttemptDispatching,
			[]RecoveryAction{{OpStrand, liveHold}},
			AttemptUncertain, "no cancellation path exists past DISPATCHING (AT-8); the hold must stay"},
		{"K5", 6, DeliveryNotStarted, AttemptDispatching,
			[]RecoveryAction{{OpStrand, liveHold}},
			AttemptUncertain, "call in flight"},

		{"K6", 7, DeliveryNotStarted, AttemptProviderAccepted, freshResolution,
			AttemptSettled, "finalizer queries by provider request id; Release if no work was done"},
		{"K7", 8, DeliveryNotStarted, AttemptProviderAccepted,
			[]RecoveryAction{{OpCapture, liveHold}},
			AttemptSettled, "mid-stream; evidenced partial output is captured"},

		{"K8", 10, DeliveryNotStarted, AttemptSettled, committedNotDelivered,
			AttemptSettled, "envelope committed, dispatcher has not sent it: the authorization cannot be terminal"},
		{"K9", 10, DeliveryAcked, AttemptSettled, deliveredAckLost,
			AttemptSettled, "billing committed and answered, ack lost: only the MATCHING terminal is reachable"},
		{"K10", 10, DeliveryInFlight, AttemptSettled, deliveryInFlight,
			AttemptSettled, "billing crashed mid-capture; capture is one transaction, so live or matching terminal"},

		{"K11", 9, DeliveryNotStarted, AttemptSettling, freshResolution,
			AttemptSettled, "lease expires; the next finalizer claims a higher fence token (SETTLING is claimable, AT-23)"},

		{"K12-CREATED", 3, DeliveryNotStarted, AttemptCreated,
			cancelFrom(AuthorizationAbsent, AuthorizationActive),
			AttemptCancelled, "admission refused on an unreserved route"},
		{"K12", 3, DeliveryNotStarted, AttemptLimitReserved,
			cancelFrom(AuthorizationAbsent, AuthorizationActive),
			AttemptCancelled, "admission refused, possibly after obtaining an authorization"},

		{"K13-CREATED", 3, DeliveryNotStarted, AttemptCreated,
			[]RecoveryAction{{"", []AuthorizationState{AuthorizationCancelled}}},
			AttemptCancelled, "authorize refused over a tombstone on an unreserved route"},
		{"K13", 3, DeliveryNotStarted, AttemptLimitReserved,
			[]RecoveryAction{{"", []AuthorizationState{AuthorizationCancelled}}},
			AttemptCancelled, "authorize returned 409 over a tombstone; MUST NOT dispatch; client gets 503"},

		{"K14", 7, DeliveryNotStarted, AttemptProviderAccepted,
			[]RecoveryAction{{OpRelease, liveHold}},
			AttemptSettled, "provider rejected before doing work"},

		{"K15", 7, DeliveryNotStarted, AttemptDispatching,
			[]RecoveryAction{{OpStrand, liveHold}},
			AttemptUncertain, "core persistence failed after provider success; re-derive or go uncertain"},
		{"K15-PROVIDER_ACCEPTED", 7, DeliveryNotStarted, AttemptProviderAccepted,
			[]RecoveryAction{{OpStrand, liveHold}},
			AttemptUncertain, "same failure after the provider id was persisted: the finalizer has evidence to re-derive from"},
	}
}

func ReachableAuthorizationStates(step int, delivery DeliveryPhase, attempt AttemptState) []AuthorizationState {
	live := []AuthorizationState{AuthorizationActive, AuthorizationStranded}
	switch {
	case step < 3:
		return []AuthorizationState{AuthorizationAbsent}
	case step == 3:
		return []AuthorizationState{AuthorizationAbsent, AuthorizationActive}
	case step < 10:
		out := []AuthorizationState{AuthorizationActive}
		if attempt.ProviderContactPossible() {
			out = append(out, AuthorizationStranded)
		}
		return out
	}
	switch delivery {
	case DeliveryNotStarted:
		return live
	case DeliveryAcked:
		return []AuthorizationState{AuthorizationCaptured, AuthorizationReleased}
	default:
		return append(append([]AuthorizationState{}, live...),
			AuthorizationCaptured, AuthorizationReleased)
	}
}

type FenceClaim struct {
	HeldToken     int64
	LeaseUntilSec int64
	OwnerID       string
}

func FenceClaimableStates() []AttemptState {
	return []AttemptState{
		AttemptDispatching,
		AttemptProviderAccepted,
		AttemptSettling,
		AttemptUncertain,
	}
}

func IsFenceClaimable(s AttemptState) bool {
	for _, c := range FenceClaimableStates() {
		if c == s {
			return true
		}
	}
	return false
}

func MayClaimFence(state AttemptState, current FenceClaim, newToken, nowUnix int64) bool {
	if !IsFenceClaimable(state) {
		return false
	}
	if newToken <= current.HeldToken {
		return false
	}
	return current.LeaseUntilSec <= nowUnix
}

func FenceWriteAllowed(current FenceClaim, heldToken int64) bool {
	return current.HeldToken == heldToken
}

func MayCommitResolution(current FenceClaim, heldToken int64, alreadyResolved bool) (problem string, ok bool) {
	if alreadyResolved {
		return "the attempt already carries a resolution; resolutions are immutable (AT-38)", false
	}
	if !FenceWriteAllowed(current, heldToken) {
		return "the committing worker no longer holds the current fence (AT-24)", false
	}
	return "", true
}

type ResolutionPayload struct {
	Resolution              SettlementResolution
	ExecutionID             string
	ClientRequestID         string
	Currency                string
	Money                   SettlementMoney
	PricingVersion          string
	SettlementPolicyVersion string
	ReleaseReason           string
}

func (p ResolutionPayload) EvidenceKind() EvidenceKind { return p.Money.EvidenceKind }

func (p ResolutionPayload) SemanticCore() map[string]string {
	return map[string]string{
		"resolution":                string(p.Resolution),
		"execution_id":              p.ExecutionID,
		"client_request_id":         p.ClientRequestID,
		"currency":                  p.Currency,
		"rated_actual":              p.Money.RatedActual.String(),
		"customer_charge":           p.Money.CustomerCharge.String(),
		"authorized_amount":         p.Money.AuthorizedAmount.String(),
		"pricing_version":           p.PricingVersion,
		"settlement_policy_version": p.SettlementPolicyVersion,
		"loss_kind":                 string(p.Money.LossKind),
		"loss_amount":               p.Money.LossAmount.String(),
		"loss_estimate":             p.Money.LossEstimate.String(),
		"exposure_bound":            p.Money.ExposureBound.String(),
		"release_reason":            p.ReleaseReason,
		"evidence_kind":             string(p.Money.EvidenceKind),
		"rated_actual_known":        boolField(p.Money.RatedActualKnown),
	}
}

func boolField(v bool) string {
	if v {
		return "known"
	}
	return "unknown"
}

func (p ResolutionPayload) ValidateShape(op AuthorizationOp) (problem string, ok bool) {
	want := ResolutionCapture
	if op == OpRelease {
		want = ResolutionRelease
	}
	if p.Resolution != want {
		return "operation " + string(op) + " carries a " + string(p.Resolution) +
			" payload; the two must agree (AZ-20f)", false
	}
	if p.ExecutionID == "" {
		return "every resolution must carry execution_id (EX-3, AZ-6a)", false
	}
	if p.Currency == "" {
		return "every resolution must carry a currency", false
	}
	if p.PricingVersion == "" || p.SettlementPolicyVersion == "" {
		return "every resolution must carry its pricing and settlement-policy versions", false
	}
	switch want {
	case ResolutionRelease:
		if p.ReleaseReason == "" || p.EvidenceKind() == EvidenceUnspecified {
			return "a RELEASE must carry release_reason and evidence_kind (AZ-I3, AT-19c)", false
		}
	case ResolutionCapture:
		if p.ReleaseReason != "" || p.EvidenceKind() != EvidenceUnspecified {
			return "a CAPTURE leaves release_reason and evidence_kind empty (AT-19c)", false
		}
	case ResolutionShadowObservation:
	}
	return "", true
}

type ResolutionEnvelope struct {
	Version                 int
	ChargeEventID           string
	Resolution              SettlementResolution
	Money                   SettlementMoney
	Currency                string
	ExecutionID             string
	ClientRequestID         string
	PricingVersion          string
	SettlementPolicyVersion string
	FenceToken              int64
	OperationEpochUnix      int64
	OccurredAtUnix          int64
}

func (e ResolutionEnvelope) Validate(kind AdmissionKind) (problem string, ok bool) {
	if !ResolutionAllowedFor(kind, e.Resolution) {
		return "resolution is not allowed for this admission_kind (AT-18)", false
	}
	if kind.RequiresChargeEventID() && e.ChargeEventID == "" {
		return "charge_event_id is required for CREDIT_AUTHORIZED (AT-3)", false
	}
	if !kind.RequiresChargeEventID() && e.ChargeEventID != "" {
		return "charge_event_id must be NULL unless CREDIT_AUTHORIZED (AT-3)", false
	}
	if e.ExecutionID == "" {
		return "execution_id is required on every resolution (A0 EX-3)", false
	}
	if e.FenceToken <= 0 && e.Resolution != ResolutionShadowObservation {
		return "a fence token is required on CAPTURE/RELEASE (AT-19)", false
	}
	return e.Money.Validate(e.Resolution)
}

type BillabilityOutcome struct {
	Outcome    string
	Charge     string
	Resolution SettlementResolution
	Loss       LossKind
}

func BillabilityMatrix() []BillabilityOutcome {
	return []BillabilityOutcome{
		{"not contacted (pre-DISPATCHING, durable proof)", "0", ResolutionRelease, LossNone},
		{"provider rejected before work / local policy rejection post-authorization", "0", ResolutionRelease, LossNone},
		{"provider 4xx that provably incurred work / accepted then failed with known prompt usage", "prompt-side evidenced cost", ResolutionCapture, LossNone},
		{"partial output / client cancel / disconnect / timeout (queryable)", "evidenced cost", ResolutionCapture, LossNone},
		{"provider success, usage missing or malformed", "evidenced cost via finalizer query, else platform-loss default", ResolutionCapture, LossEstimated},
		{"success plus late downward usage correction", "linked credit", ResolutionCapture, LossNone},
		{"success plus late upward usage correction", "unchanged; platform loss", ResolutionCapture, LossRealized},
		{"multi-provider fallback then success", "serving provider only", ResolutionCapture, LossRealized},
		{"safety/moderation kill after provider work", "evidenced cost", ResolutionCapture, LossNone},
		{"stale DISPATCHING / UNCERTAIN, evidence window expires empty", "0", ResolutionRelease, LossExposureOnly},
	}
}
