package billingcontract

type AuthorizationState string

const (
	AuthorizationAbsent AuthorizationState = ""

	AuthorizationActive AuthorizationState = "ACTIVE"

	AuthorizationStranded AuthorizationState = "STRANDED"

	AuthorizationCaptured AuthorizationState = "CAPTURED"

	AuthorizationReleased AuthorizationState = "RELEASED"

	AuthorizationCancelled AuthorizationState = "CANCELLED"
)

func AllAuthorizationStates() []AuthorizationState {
	return []AuthorizationState{
		AuthorizationAbsent,
		AuthorizationActive,
		AuthorizationStranded,
		AuthorizationCaptured,
		AuthorizationReleased,
		AuthorizationCancelled,
	}
}

func (s AuthorizationState) IsTerminal() bool {
	switch s {
	case AuthorizationCaptured, AuthorizationReleased, AuthorizationCancelled:
		return true
	default:
		return false
	}
}

func (s AuthorizationState) HoldsReservation() bool {
	return s == AuthorizationActive || s == AuthorizationStranded
}

type AuthorizationOp string

const (
	OpAuthorize AuthorizationOp = "authorize"
	OpCapture   AuthorizationOp = "capture"
	OpRelease   AuthorizationOp = "release"
	OpCancel    AuthorizationOp = "cancel"
	OpStrand    AuthorizationOp = "strand"
)

func AllAuthorizationOps() []AuthorizationOp {
	return []AuthorizationOp{OpAuthorize, OpCapture, OpRelease, OpCancel, OpStrand}
}

type PayloadRelation string

const (
	PayloadNA        PayloadRelation = "n/a"
	PayloadEqual     PayloadRelation = "equal"
	PayloadDivergent PayloadRelation = "divergent"
)

func ComparePayloads(fields []string, stored, incoming map[string]string) PayloadRelation {
	if stored == nil {
		return PayloadNA
	}
	for _, f := range fields {
		sv, sok := stored[f]
		iv, iok := incoming[f]
		if !sok || !iok || sv != iv {
			return PayloadDivergent
		}
	}
	return PayloadEqual
}

func SemanticCoreFor(op AuthorizationOp) []string {
	for _, s := range AuthorizationIdempotency() {
		if s.Op == op {
			return s.SemanticCore
		}
	}
	return nil
}

type AlertLevel string

const (
	AlertNone  AlertLevel = "none"
	AlertCount AlertLevel = "counter"
	AlertWarn  AlertLevel = "alert"
	AlertPage  AlertLevel = "page"
)

type AuthorizationOutcome struct {
	Next       AuthorizationState
	HTTPStatus int
	Code       string
	Alert      AlertLevel
	MovesMoney bool
	Rule       string
}

type transitionKey struct {
	From    AuthorizationState
	Op      AuthorizationOp
	Payload PayloadRelation
}

const (
	CodeAuthorized               = "authorized"
	CodeStoredResult             = "stored_result"
	CodeCaptured                 = "captured"
	CodeReleased                 = "released"
	CodeCancelled                = "cancelled"
	CodeCancelledTombstone       = "cancelled_tombstone"
	CodeStranded                 = "stranded"
	CodeSemanticsConflict        = "authorization_semantics_conflict"
	CodeAuthorizationCancelled   = "authorization_cancelled"
	CodeStrandedNeedsResolution  = "stranded_requires_resolution"
	CodeAlreadyCaptured          = "already_captured"
	CodeAlreadyReleased          = "already_released"
	CodeCaptureConflict          = "capture_conflict"
	CodeReleaseConflict          = "release_conflict"
	CodeCancelOverCapture        = "cancel_over_capture"
	CodeUnknownAuthorization     = "unknown_authorization"
	CodeAlreadyTerminal          = "already_terminal"
	CodeCaptureExceedsAuthorized = "capture_exceeds_authorization"
	CodeOutsideReplayHorizon     = "outside_replay_horizon"
	CodeOperationEpochInvalid    = "operation_epoch_invalid"
	CodeFencedOut                = "fenced_out"
	CodeNotSafelyBillable        = "not_safely_billable"
	CodeContinueProcessing       = "continue_processing"
	CodeNoncanonicalPayload      = "noncanonical_payload"
)

var authorizationTransitions = map[transitionKey]AuthorizationOutcome{
	{AuthorizationAbsent, OpAuthorize, PayloadNA}: {
		Next: AuthorizationActive, HTTPStatus: 200, Code: CodeAuthorized,
		Alert: AlertNone, Rule: "AZ-3",
	},
	{AuthorizationAbsent, OpCancel, PayloadNA}: {
		Next: AuthorizationCancelled, HTTPStatus: 200, Code: CodeCancelledTombstone,
		Alert: AlertNone, Rule: "AZ-7",
	},
	{AuthorizationAbsent, OpCapture, PayloadNA}: {
		Next: AuthorizationAbsent, HTTPStatus: 409, Code: CodeUnknownAuthorization,
		Alert: AlertPage, Rule: "AZ-16",
	},
	{AuthorizationAbsent, OpRelease, PayloadNA}: {
		Next: AuthorizationAbsent, HTTPStatus: 409, Code: CodeUnknownAuthorization,
		Alert: AlertWarn, Rule: "AZ-16",
	},
	{AuthorizationAbsent, OpStrand, PayloadNA}: {
		Next: AuthorizationAbsent, HTTPStatus: 409, Code: CodeUnknownAuthorization,
		Alert: AlertWarn, Rule: "AZ-16",
	},

	{AuthorizationActive, OpAuthorize, PayloadEqual}: {
		Next: AuthorizationActive, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertNone, Rule: "AZ-12",
	},
	{AuthorizationActive, OpAuthorize, PayloadDivergent}: {
		Next: AuthorizationActive, HTTPStatus: 409, Code: CodeSemanticsConflict,
		Alert: AlertWarn, Rule: "AZ-13",
	},
	{AuthorizationActive, OpCapture, PayloadNA}: {
		Next: AuthorizationCaptured, HTTPStatus: 200, Code: CodeCaptured,
		Alert: AlertNone, MovesMoney: true, Rule: "AZ-4",
	},
	{AuthorizationActive, OpRelease, PayloadNA}: {
		Next: AuthorizationReleased, HTTPStatus: 200, Code: CodeReleased,
		Alert: AlertNone, Rule: "AZ-5",
	},
	{AuthorizationActive, OpCancel, PayloadNA}: {
		Next: AuthorizationCancelled, HTTPStatus: 200, Code: CodeCancelled,
		Alert: AlertNone, Rule: "AZ-10",
	},
	{AuthorizationActive, OpStrand, PayloadNA}: {
		Next: AuthorizationStranded, HTTPStatus: 200, Code: CodeStranded,
		Alert: AlertWarn, Rule: "AZ-1",
	},

	{AuthorizationStranded, OpAuthorize, PayloadEqual}: {
		Next: AuthorizationStranded, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertNone, Rule: "AZ-12",
	},
	{AuthorizationStranded, OpAuthorize, PayloadDivergent}: {
		Next: AuthorizationStranded, HTTPStatus: 409, Code: CodeSemanticsConflict,
		Alert: AlertWarn, Rule: "AZ-13",
	},
	{AuthorizationStranded, OpCapture, PayloadNA}: {
		Next: AuthorizationCaptured, HTTPStatus: 200, Code: CodeCaptured,
		Alert: AlertNone, MovesMoney: true, Rule: "AZ-24",
	},
	{AuthorizationStranded, OpRelease, PayloadNA}: {
		Next: AuthorizationReleased, HTTPStatus: 200, Code: CodeReleased,
		Alert: AlertWarn, Rule: "AZ-25",
	},
	{AuthorizationStranded, OpCancel, PayloadNA}: {
		Next: AuthorizationStranded, HTTPStatus: 409, Code: CodeStrandedNeedsResolution,
		Alert: AlertWarn, Rule: "AZ-9",
	},
	{AuthorizationStranded, OpStrand, PayloadNA}: {
		Next: AuthorizationStranded, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertNone, Rule: "AZ-12",
	},

	{AuthorizationCaptured, OpAuthorize, PayloadEqual}: {
		Next: AuthorizationCaptured, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertNone, Rule: "AZ-12",
	},
	{AuthorizationCaptured, OpAuthorize, PayloadDivergent}: {
		Next: AuthorizationCaptured, HTTPStatus: 409, Code: CodeSemanticsConflict,
		Alert: AlertWarn, Rule: "AZ-13",
	},
	{AuthorizationCaptured, OpCapture, PayloadEqual}: {
		Next: AuthorizationCaptured, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertNone, Rule: "AZ-12",
	},
	{AuthorizationCaptured, OpCapture, PayloadDivergent}: {
		Next: AuthorizationCaptured, HTTPStatus: 409, Code: CodeCaptureConflict,
		Alert: AlertPage, Rule: "AZ-15",
	},
	{AuthorizationCaptured, OpRelease, PayloadNA}: {
		Next: AuthorizationCaptured, HTTPStatus: 409, Code: CodeAlreadyCaptured,
		Alert: AlertPage, Rule: "AZ-15",
	},
	{AuthorizationCaptured, OpCancel, PayloadNA}: {
		Next: AuthorizationCaptured, HTTPStatus: 409, Code: CodeCancelOverCapture,
		Alert: AlertPage, Rule: "AZ-15",
	},
	{AuthorizationCaptured, OpStrand, PayloadNA}: {
		Next: AuthorizationCaptured, HTTPStatus: 409, Code: CodeAlreadyTerminal,
		Alert: AlertWarn, Rule: "AZ-15",
	},

	{AuthorizationReleased, OpAuthorize, PayloadEqual}: {
		Next: AuthorizationReleased, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertNone, Rule: "AZ-12",
	},
	{AuthorizationReleased, OpAuthorize, PayloadDivergent}: {
		Next: AuthorizationReleased, HTTPStatus: 409, Code: CodeSemanticsConflict,
		Alert: AlertWarn, Rule: "AZ-13",
	},
	{AuthorizationReleased, OpCapture, PayloadNA}: {
		Next: AuthorizationReleased, HTTPStatus: 409, Code: CodeAlreadyReleased,
		Alert: AlertPage, Rule: "AZ-15/AZ-26",
	},
	{AuthorizationReleased, OpRelease, PayloadEqual}: {
		Next: AuthorizationReleased, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertNone, Rule: "AZ-12",
	},
	{AuthorizationReleased, OpRelease, PayloadDivergent}: {
		Next: AuthorizationReleased, HTTPStatus: 409, Code: CodeReleaseConflict,
		Alert: AlertWarn, Rule: "AZ-13",
	},
	{AuthorizationReleased, OpCancel, PayloadNA}: {
		Next: AuthorizationReleased, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertCount, Rule: "AZ-14",
	},
	{AuthorizationReleased, OpStrand, PayloadNA}: {
		Next: AuthorizationReleased, HTTPStatus: 409, Code: CodeAlreadyTerminal,
		Alert: AlertWarn, Rule: "AZ-15",
	},

	{AuthorizationCancelled, OpAuthorize, PayloadNA}: {
		Next: AuthorizationCancelled, HTTPStatus: 409, Code: CodeAuthorizationCancelled,
		Alert: AlertWarn, Rule: "AZ-8",
	},
	{AuthorizationCancelled, OpCapture, PayloadNA}: {
		Next: AuthorizationCancelled, HTTPStatus: 409, Code: CodeAuthorizationCancelled,
		Alert: AlertPage, Rule: "AZ-15",
	},
	{AuthorizationCancelled, OpRelease, PayloadNA}: {
		Next: AuthorizationCancelled, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertPage, Rule: "AZ-14a",
	},
	{AuthorizationCancelled, OpCancel, PayloadNA}: {
		Next: AuthorizationCancelled, HTTPStatus: 200, Code: CodeStoredResult,
		Alert: AlertNone, Rule: "AZ-12",
	},
	{AuthorizationCancelled, OpStrand, PayloadNA}: {
		Next: AuthorizationCancelled, HTTPStatus: 409, Code: CodeAlreadyTerminal,
		Alert: AlertWarn, Rule: "AZ-15",
	},
}

func TransitionAuthorization(from AuthorizationState, op AuthorizationOp, payload PayloadRelation) (AuthorizationOutcome, bool) {
	for _, rel := range []PayloadRelation{payload, PayloadNA, PayloadDivergent} {
		if out, ok := authorizationTransitions[transitionKey{from, op, rel}]; ok {
			return out, true
		}
	}
	return AuthorizationOutcome{}, false
}

type RowPresence string

const (
	RowAbsent   RowPresence = "absent"
	RowLive     RowPresence = "live"
	RowTerminal RowPresence = "terminal"
)

func PresenceOf(s AuthorizationState) RowPresence {
	switch {
	case s == AuthorizationAbsent:
		return RowAbsent
	case s.IsTerminal():
		return RowTerminal
	default:
		return RowLive
	}
}

type OperationRequest struct {
	From AuthorizationState
	Op   AuthorizationOp

	StoredResolution   *ResolutionPayload
	IncomingResolution *ResolutionPayload

	StoredCore   map[string]string
	IncomingCore map[string]string

	AgeSeconds       int64
	HorizonSeconds   int64
	ClockSkewSeconds int64

	FenceToken       int64
	HighestFenceSeen int64
}

func (r OperationRequest) cores() (stored, incoming map[string]string) {
	if isFencedOp(r.Op) {
		if r.StoredResolution != nil {
			stored = r.StoredResolution.SemanticCore()
		}
		if r.IncomingResolution != nil {
			incoming = r.IncomingResolution.SemanticCore()
		}
		return stored, incoming
	}
	return r.StoredCore, r.IncomingCore
}

func (r OperationRequest) PayloadRelationOf() PayloadRelation {
	stored, incoming := r.cores()
	return ComparePayloads(SemanticCoreFor(r.Op), stored, incoming)
}

func (r OperationRequest) Money() SettlementMoney {
	if r.IncomingResolution == nil {
		return SettlementMoney{}
	}
	return r.IncomingResolution.Money
}

type ResolvedOperation struct {
	AuthorizationOutcome
	DecidedBy           string
	Payload             PayloadRelation
	CacheControlNoStore bool
	Obligations         SettlementObligations
	HighestFenceAfter   int64
}

const (
	StepEpochSanity   = "1_operation_epoch_sanity"
	StepCanonicality  = "1b_payload_canonicality"
	StepStoredResult  = "2_stored_terminal_result"
	StepUnknownRow    = "3_unknown_authorization"
	StepReplayHorizon = "4_replay_horizon"
	StepFence         = "5_fence_precedence"
	StepTransition    = "6_state_transition"
	StepAmountGuard   = "7_amount_guard"
)

func ResolveOperation(r OperationRequest) ResolvedOperation {
	presence := PresenceOf(r.From)
	rel := r.PayloadRelationOf()

	highestAfter := r.HighestFenceSeen
	if isFencedOp(r.Op) && presence != RowAbsent && r.FenceToken > highestAfter {
		highestAfter = r.FenceToken
	}

	wrap := func(out AuthorizationOutcome, step string) ResolvedOperation {
		return ResolvedOperation{
			AuthorizationOutcome: out,
			DecidedBy:            step,
			Payload:              rel,
			HighestFenceAfter:    highestAfter,
		}
	}

	if r.AgeSeconds < -r.ClockSkewSeconds {
		out := wrap(AuthorizationOutcome{
			Next: r.From, HTTPStatus: 422, Code: CodeOperationEpochInvalid,
			Alert: AlertWarn, Rule: "AZ-20",
		}, StepEpochSanity)
		out.CacheControlNoStore = true
		out.HighestFenceAfter = r.HighestFenceSeen
		return out
	}

	if isFencedOp(r.Op) {
		if r.IncomingResolution == nil {
			out := wrap(AuthorizationOutcome{
				Next: r.From, HTTPStatus: 422, Code: CodeNoncanonicalPayload,
				Alert: AlertPage, Rule: "AZ-20f: a resolution must carry its typed payload",
			}, StepCanonicality)
			return out
		}
		if problem, ok := r.IncomingResolution.ValidateShape(r.Op); !ok {
			return wrap(AuthorizationOutcome{
				Next: r.From, HTTPStatus: 422, Code: CodeNoncanonicalPayload,
				Alert: AlertPage, Rule: "AZ-20f: " + problem,
			}, StepCanonicality)
		}
	}

	if presence == RowTerminal && rel == PayloadEqual && !fencedOut(r) {
		if out, ok := TransitionAuthorization(r.From, r.Op, PayloadEqual); ok && out.HTTPStatus < 400 {
			return wrap(out, StepStoredResult)
		}
	}

	if presence == RowAbsent && r.Op != OpAuthorize && r.Op != OpCancel {
		out, _ := TransitionAuthorization(AuthorizationAbsent, r.Op, PayloadNA)
		return wrap(out, StepUnknownRow)
	}

	if presence == RowAbsent && r.AgeSeconds > r.HorizonSeconds {
		out := wrap(AuthorizationOutcome{
			Next: r.From, HTTPStatus: 410, Code: CodeOutsideReplayHorizon,
			Alert: AlertWarn, Rule: "AZ-18",
		}, StepReplayHorizon)
		out.CacheControlNoStore = true
		return out
	}

	if fencedOut(r) {
		return wrap(AuthorizationOutcome{
			Next: r.From, HTTPStatus: 409, Code: CodeFencedOut,
			Alert: AlertPage, Rule: "AZ-22",
		}, StepFence)
	}

	out, ok := TransitionAuthorization(r.From, r.Op, rel)
	if !ok {
		return wrap(AuthorizationOutcome{
			Next: r.From, HTTPStatus: 409, Code: CodeAlreadyTerminal,
			Alert: AlertPage, Rule: "AZ-I1",
		}, StepTransition)
	}
	if out.HTTPStatus >= 400 || !isFencedOp(r.Op) {
		return wrap(out, StepTransition)
	}

	res := wrap(out, StepTransition)
	resolution := ResolutionCapture
	if r.Op == OpRelease {
		resolution = ResolutionRelease
	}

	problem, obligations, valid := r.Money().ValidateWithObligations(resolution)
	res.Obligations = obligations
	if !valid {
		code := CodeCaptureConflict
		switch {
		case r.Money().CustomerCharge > r.Money().AuthorizedAmount:
			code = CodeCaptureExceedsAuthorized
		case r.Op == OpRelease:
			code = CodeReleaseConflict
		}
		res.AuthorizationOutcome = AuthorizationOutcome{
			Next: r.From, HTTPStatus: 409, Code: code,
			Alert: AlertPage, Rule: "AZ-28: " + problem,
		}
		res.DecidedBy = StepAmountGuard
		return res
	}
	return res
}

func isFencedOp(op AuthorizationOp) bool {
	return op == OpCapture || op == OpRelease
}

func fencedOut(r OperationRequest) bool {
	if !isFencedOp(r.Op) {
		return false
	}
	return r.FenceToken < r.HighestFenceSeen
}

type IdempotencyKind string

const (
	IdempotencyRowPK         IdempotencyKind = "row_primary_key"
	IdempotencyTerminalState IdempotencyKind = "terminal_state_and_payload"
	IdempotencyStateFlag     IdempotencyKind = "state_flag"
	IdempotencyEffectUnique  IdempotencyKind = "effect_type_source_id_unique"
)

type IdempotencySpec struct {
	Op           AuthorizationOp
	Key          string
	EnforcedBy   IdempotencyKind
	SemanticCore []string
}

func AuthorizationIdempotency() []IdempotencySpec {
	resolutionCore := []string{
		"resolution",
		"execution_id", "client_request_id", "currency",
		"rated_actual", "customer_charge", "authorized_amount",
		"pricing_version", "settlement_policy_version",
		"loss_kind", "loss_amount", "loss_estimate", "exposure_bound",
		"release_reason",
		"evidence_kind", "rated_actual_known",
	}
	return []IdempotencySpec{
		{OpAuthorize, "charge_event_id", IdempotencyRowPK,
			[]string{"billing_subject_id", "max_amount", "currency", "pricing_version"}},
		{OpCapture, "charge_event_id + 'capture'", IdempotencyTerminalState,
			resolutionCore},
		{OpRelease, "charge_event_id + 'release'", IdempotencyTerminalState,
			resolutionCore},
		{OpCancel, "charge_event_id + 'cancel'", IdempotencyTerminalState,
			[]string{}},
		{OpStrand, "charge_event_id + 'strand'", IdempotencyStateFlag,
			[]string{}},
	}
}

type NonSemanticField struct {
	Field  string
	Reason string
}

func NonSemanticFields() []NonSemanticField {
	return []NonSemanticField{
		{"op_id", "per-attempt transport identity; a retry is a NEW op_id of the SAME operation, so comparing it would make every retry divergent"},
		{"operation_epoch", "the creation instant is evaluated by the replay-horizon guard (AZ-18) before comparison, and a redelivery legitimately carries the original epoch"},
		{"fence_token", "evaluated by fence precedence (AZ-22a) BEFORE comparison, so folding it into equality would conflate an authority failure with a payload difference"},
		{"received_at", "receiver-side clock, not part of the sender's assertion"},
		{"occurred_at", "informational timestamp; the money assertion is carried by the amounts and versions, and clock skew between core replicas must not make an identical resolution look divergent"},
		{"trace_id", "observability correlation only"},
		{"idempotency_header", "transport-level retry hint, not a financial field"},
		{"deadline_at", "informational only: AZ-23 gives expiry no financial meaning and billing has no timer that releases a hold, so two authorizations differing only in deadline assert the SAME money. Listed rather than left out, because AZ-20d makes an unlisted field that is also absent from every core indistinguishable from an oversight"},
	}
}

func IsDeclaredNonSemantic(field string) bool {
	for _, f := range NonSemanticFields() {
		if f.Field == field {
			return true
		}
	}
	return false
}

type ReplayDecision struct {
	Admit               bool
	HTTPStatus          int
	Code                string
	Rule                string
	CacheControlNoStore bool
}

func CheckReplayHorizon(ageSeconds, horizonSeconds, clockSkewSeconds int64, presence RowPresence) ReplayDecision {
	if ageSeconds < -clockSkewSeconds {
		return ReplayDecision{
			HTTPStatus: 422, Code: CodeOperationEpochInvalid, Rule: "AZ-20",
			CacheControlNoStore: true,
		}
	}
	switch presence {
	case RowTerminal:
		return ReplayDecision{Admit: true, HTTPStatus: 200, Code: CodeStoredResult, Rule: "AZ-19"}
	case RowLive:
		return ReplayDecision{Admit: true, HTTPStatus: 200, Code: CodeContinueProcessing, Rule: "AZ-18a"}
	case RowAbsent:
	}
	if ageSeconds > horizonSeconds {
		return ReplayDecision{
			HTTPStatus: 410, Code: CodeOutsideReplayHorizon, Rule: "AZ-18",
			CacheControlNoStore: true,
		}
	}
	return ReplayDecision{Admit: true, HTTPStatus: 200, Code: CodeAuthorized, Rule: "AZ-18"}
}

type RetentionPolicy struct {
	ReplayHorizonSeconds     int64
	TombstoneRetentionSecond int64
	ClientRetryBudgetSeconds int64
	DispatcherRetentionSec   int64
	DisasterReplayWindowSec  int64
}

func (p RetentionPolicy) Validate() (problem string, ok bool) {
	for _, c := range []struct {
		name string
		v    int64
	}{
		{"replay_horizon", p.ReplayHorizonSeconds},
		{"tombstone_retention", p.TombstoneRetentionSecond},
		{"client_retry_budget", p.ClientRetryBudgetSeconds},
		{"dispatcher_retention", p.DispatcherRetentionSec},
		{"disaster_replay_window", p.DisasterReplayWindowSec},
	} {
		if c.v <= 0 {
			return c.name + " must be positive (AZ-11)", false
		}
	}
	if p.TombstoneRetentionSecond < p.ReplayHorizonSeconds {
		return "tombstone_retention < replay_horizon (AZ-11): a reaped tombstone inside the horizon lets a delayed authorize resurrect a compensated operation", false
	}
	for _, c := range []struct {
		name string
		v    int64
	}{
		{"client_retry_budget", p.ClientRetryBudgetSeconds},
		{"dispatcher_retention", p.DispatcherRetentionSec},
		{"disaster_replay_window", p.DisasterReplayWindowSec},
	} {
		if p.TombstoneRetentionSecond < c.v {
			return "tombstone_retention < " + c.name + " (AZ-11)", false
		}
	}
	return "", true
}

type SubjectStatus string

const (
	SubjectStatusOK      SubjectStatus = "OK"
	SubjectStatusFrozen  SubjectStatus = "FROZEN"
	SubjectStatusInDebt  SubjectStatus = "IN_DEBT"
	SubjectStatusUnknown SubjectStatus = "UNKNOWN"
)

type StatusLease struct {
	LeaseID          string
	BillingSubjectID string
	Status           SubjectStatus
	FreezeEpoch      int64
	IssuedAtUnix     int64
	NotAfterUnix     int64
}

func (l StatusLease) LeaseAdmits(nowUnix int64, observedFreezeEpoch int64) bool {
	if l.Status != SubjectStatusOK {
		return false
	}
	if nowUnix >= l.NotAfterUnix {
		return false
	}
	return l.FreezeEpoch >= observedFreezeEpoch
}

func (l StatusLease) ValidateLeaseBound(freezePropagationBoundSec, activationCacheBoundSec int64) (problem string, ok bool) {
	span := l.NotAfterUnix - l.IssuedAtUnix
	if span <= 0 {
		return "lease not_after must be after issued_at", false
	}
	if span > freezePropagationBoundSec {
		return "lease lifetime exceeds freeze propagation bound (AZ-35)", false
	}
	if span > activationCacheBoundSec {
		return "lease lifetime exceeds activation cache valid_until bound (AZ-35)", false
	}
	return "", true
}

type AdmissionRefusal struct {
	Condition  string
	HTTPStatus int
	Code       string
	RetryAfter bool
	Rule       string
}

func AdmissionRefusals() []AdmissionRefusal {
	return []AdmissionRefusal{
		{"confirmed insufficient available credit, or outstanding_debt > 0", 402, "insufficient_credit", false, "AZ-30"},
		{"wallet frozen (dispute)", 403, "billing_frozen", false, "AZ-30"},
		{"billing unreachable / activation state unknown / status lease expired", 503, "billing_unavailable", true, "AZ-31"},
		{"request shape not safely billable", 422, CodeNotSafelyBillable, false, "AZ-27"},
		{"authorize refused over a cancellation tombstone", 503, "billing_unavailable", true, "AZ-8"},
		{"principal provisioning incomplete", 503, "principal_provisioning", true, "A0 PP-2"},
	}
}
