package billingsettle

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingcharge"
)

type Finding struct {
	ExecutionID      uuid.UUID
	Rule             string
	Detail           string
	awaitingDelivery bool
}

type Report struct {
	Checked      int64
	Findings     []Finding
	Inconsistent int64

	AdvancedTo           time.Time
	AdvancedID           *uuid.UUID
	UndeliveredEnvelopes int64
	DeadLettered         int64
}

func (r Report) Clean() bool { return r.Inconsistent == 0 }

const maxFindingsPerPass = 50

type ReconcileRepository interface {
	HistoricalPage(context.Context, int, func([]SettledRow) error) error
	Watermark(ctx context.Context) (at time.Time, id *uuid.UUID, err error)

	AdvanceWatermark(ctx context.Context, at time.Time, id *uuid.UUID,
		checked, inconsistent int64, ranAt time.Time) error

	SettledSince(ctx context.Context, at time.Time, id *uuid.UUID, limit int) ([]SettledRow, error)

	UndeliveredEnvelopeCount(ctx context.Context) (int64, error)
	DeadLetteredCount(ctx context.Context) (int64, error)
}

type SettledRow struct {
	ExecutionID    uuid.UUID
	StateChangedAt time.Time

	AdmissionKind    billingcontract.AdmissionKind
	ChargeEventID    *uuid.UUID
	BillingSubjectID string
	AttemptFence     int64

	ResolutionKind           billingcontract.SettlementResolution
	ResolutionFence          *int64
	ResolutionChargeEventID  *uuid.UUID
	ResolutionCustomerCharge string
	ResolutionRatedActual    string
	ResolutionPricingVersion string
	ResolutionPolicyVersion  string
	ResolutionCurrency       string
	ResolutionEvidenceKind   string
	ResolutionLossKind       string
	ResolutionRatedKnown     *bool
	ResolutionEpoch          *time.Time

	EnvelopePresent        bool
	EnvelopeFence          *int64
	EnvelopeDelivered      bool
	EnvelopeDeadLettered   bool
	EnvelopeChargeEventID  string
	EnvelopeResolutionKind string
	EnvelopeCustomerCharge string
	EnvelopeRatedActual    string
	EnvelopePricingVersion string
	EnvelopePolicyVersion  string
	EnvelopeCurrency       string
	EnvelopeEvidenceKind   string
	EnvelopeLossKind       string
	EnvelopeRatedKnown     *bool
	EnvelopeEpoch          *time.Time
	EnvelopeEpochRaw       string
	EnvelopeFenceInPayload *int64
	EnvelopeVersion        int

	EnvelopeRowChargeEventID string

	EnvelopeRowSubject string

	UsageSealed bool

	UsageCost string

	ObservationPresent bool

	UsageRows int

	UsageRollupShort bool
}

const deliveryGrace = time.Minute

type Reconciler struct {
	repo  ReconcileRepository
	clock Clock
	batch int
	log   zerolog.Logger
}

func NewReconciler(repo ReconcileRepository, clock Clock, batch int, log zerolog.Logger) *Reconciler {
	if batch <= 0 {
		batch = 500
	}
	return &Reconciler{
		repo: repo, clock: clock, batch: batch,
		log: log.With().Str("component", "billing-settlement-reconciler").Logger(),
	}
}

func (r *Reconciler) Check(ctx context.Context) (Report, error) {
	var out Report
	if r == nil || r.repo == nil {
		return out, nil
	}
	at, id, err := r.repo.Watermark(ctx)
	if err != nil {
		return out, fmt.Errorf("billingsettle: read the reconciliation watermark: %w", err)
	}
	rows, err := r.repo.SettledSince(ctx, at, id, r.batch)
	if err != nil {
		return out, fmt.Errorf("billingsettle: read settled attempts since the watermark: %w", err)
	}

	advanceTo, advanceID, stalled := at, id, false

	now := r.clock.Now()
	for i := range rows {
		row := rows[i]
		out.Checked++
		found := checkRow(row)
		if now.Sub(row.StateChangedAt) < deliveryGrace {
			reported := len(found)
			found = slices.DeleteFunc(found, func(f Finding) bool { return f.awaitingDelivery })
			stalled = stalled || len(found) < reported
		}
		if len(found) == 0 {
			if !stalled {
				advanceTo, advanceID = row.StateChangedAt, &rows[i].ExecutionID
			}
			continue
		}
		stalled = true
		out.Inconsistent += int64(len(found))
		for _, f := range found {
			if len(out.Findings) < maxFindingsPerPass {
				out.Findings = append(out.Findings, f)
			}
			r.log.Error().
				Str("event", InconsistencyEvent).
				Str("alert", "page").
				Str("execution_id", f.ExecutionID.String()).
				Str("rule", f.Rule).
				Msg("settlement reconciliation found an inconsistency: " + f.Detail)
		}
	}

	out.AdvancedTo, out.AdvancedID = advanceTo, advanceID
	if err := r.repo.AdvanceWatermark(ctx, advanceTo, advanceID,
		out.Checked, out.Inconsistent, r.clock.Now()); err != nil {
		return out, fmt.Errorf("billingsettle: advance the reconciliation watermark: %w", err)
	}
	if n, err := r.repo.UndeliveredEnvelopeCount(ctx); err == nil {
		out.UndeliveredEnvelopes = n
	}
	if n, err := r.repo.DeadLetteredCount(ctx); err == nil {
		out.DeadLettered = n
	}
	return out, nil
}

const InconsistencyEvent = "billing_settlement_reconcile_inconsistent"

func checkRow(row SettledRow) []Finding {
	var out []Finding
	add := func(rule, detail string) {
		out = append(out, Finding{ExecutionID: row.ExecutionID, Rule: rule, Detail: detail})
	}

	if row.ResolutionKind == "" {
		add("AT-I3", "the attempt is SETTLED and carries no settlement resolution, so there is "+
			"no financial statement for it at all")
		return out
	}

	if !billingcontract.ResolutionAllowedFor(row.AdmissionKind, row.ResolutionKind) {
		add("AT-18", fmt.Sprintf(
			"admission kind %s cannot produce resolution %s", row.AdmissionKind, row.ResolutionKind))
	}

	if row.ResolutionFence == nil || *row.ResolutionFence != row.AttemptFence {
		add("AT-25", fmt.Sprintf(
			"the attempt records fence %d and its resolution records %s", row.AttemptFence,
			fenceString(row.ResolutionFence)))
	}

	if !sameID(row.ChargeEventID, row.ResolutionChargeEventID) {
		add("AT-3", fmt.Sprintf(
			"the attempt authorizes %s and its resolution resolves %s; a settlement applied "+
				"to another attempt's authorization debits the wrong customer and leaves this "+
				"one's hold standing", idString(row.ChargeEventID),
			idString(row.ResolutionChargeEventID)))
	}

	switch row.ResolutionKind {
	case billingcontract.ResolutionShadowObservation:
		if row.ChargeEventID != nil {
			add("AT-I10", "a shadow observation carries a charge_event_id, which is a money key "+
				"attached to something that must never be debited")
		}
		if row.EnvelopePresent {
			add("AT-I10", "a shadow observation has a resolution envelope queued for the "+
				"authorization surface, which AT-22 forbids it from ever reaching")
		}
		if !row.ObservationPresent {
			add("AT-4", "a shadow settlement recorded no observation, so the soak has no "+
				"counterfactual for it and the settlement is unverifiable")
		}
	default:
		if row.ChargeEventID == nil {
			add("AT-3", "a "+string(row.ResolutionKind)+" resolution has no charge_event_id, so "+
				"there is no authorization for it to resolve")
		}
		if !row.EnvelopePresent {
			add("AT-I11", "a billable settlement has no resolution envelope, so billing will "+
				"never be told about it and the hold stands forever")
			break
		}
		if row.EnvelopeFence == nil || *row.EnvelopeFence != row.AttemptFence {
			add("AT-25", fmt.Sprintf(
				"the attempt records fence %d and its envelope records %s; billing evaluates "+
					"precedence from the envelope, so the two must agree",
				row.AttemptFence, fenceString(row.EnvelopeFence)))
		}
		checkEnvelopeField(add, "charge_event_id", idString(row.ChargeEventID),
			row.EnvelopeChargeEventID,
			"billing resolves the authorization the PAYLOAD names")
		checkEnvelopeField(add, "resolution", string(row.ResolutionKind),
			row.EnvelopeResolutionKind,
			"billing applies the payload, so this settlement's own record would not "+
				"describe what happens")
		if row.EnvelopeRowSubject != "" && row.BillingSubjectID != "" &&
			row.EnvelopeRowSubject != row.BillingSubjectID {
			add("AT-19", fmt.Sprintf(
				"the attempt belongs to subject %s and its outbox row is filed under %s; the "+
					"operator surface and the dead-letter listing would show it against the "+
					"wrong customer", row.BillingSubjectID, row.EnvelopeRowSubject))
		}
		checkEnvelopeField(add, "pricing_version", row.ResolutionPricingVersion,
			row.EnvelopePricingVersion,
			"the audit trail and the delivered message would disagree about which "+
				"prices applied")
		checkEnvelopeField(add, "settlement_policy_version", row.ResolutionPolicyVersion,
			row.EnvelopePolicyVersion,
			"the matrix the settlement was decided under would not be the one it "+
				"reports")
		checkEnvelopeField(add, "currency", row.ResolutionCurrency, row.EnvelopeCurrency,
			"an amount without its own currency is not a money value, and a different "+
				"one is a different amount")
		checkEnvelopeField(add, "loss_kind", row.ResolutionLossKind, row.EnvelopeLossKind,
			"billing would book the platform's loss under a classification this "+
				"settlement did not decide")
		switch {
		case row.ResolutionRatedKnown == nil:
			add("AT-I3", "the resolution records no rated_actual_known; AT-28l makes it the "+
				"flag that decides whether a charge is lawful at all, so a settlement "+
				"without it is not a complete financial statement")
		case row.EnvelopeRatedKnown == nil:
			add("AT-19c", "the stored envelope carries no rated_actual_known; billing "+
				"cannot classify the settlement without it (AT-28l)")
		case *row.EnvelopeRatedKnown != *row.ResolutionRatedKnown:
			add("AT-19", fmt.Sprintf(
				"the settlement records rated_actual_known = %v and the envelope will send "+
					"%v; that flag is what makes a capture lawful (AT-28l)",
				*row.ResolutionRatedKnown, *row.EnvelopeRatedKnown))
		}
		switch {
		case row.ResolutionKind == billingcontract.ResolutionRelease &&
			!recognisedEvidenceKind(row.ResolutionEvidenceKind):
			add("AT-28l", fmt.Sprintf(
				"a RELEASE records evidence_kind %q, which is not one the contract defines; "+
					"not knowing the cost is not the same as there being none, so a release "+
					"must state what was observed in terms the protocol can read",
				row.ResolutionEvidenceKind))
		case row.ResolutionKind == billingcontract.ResolutionCapture &&
			row.ResolutionEvidenceKind != "":
			add("AZ-6b", fmt.Sprintf(
				"a CAPTURE records evidence_kind %q; a capture makes no evidence statement, "+
					"so the field is EMPTY on one rather than carrying a release's semantics",
				row.ResolutionEvidenceKind))
		}
		if row.EnvelopeEvidenceKind != row.ResolutionEvidenceKind {
			add("AT-19", fmt.Sprintf(
				"the settlement records evidence_kind %q and the envelope will send %q",
				row.ResolutionEvidenceKind, row.EnvelopeEvidenceKind))
		}
		switch {
		case row.ResolutionEpoch == nil:
			add("AT-I3", "the resolution records no operation_epoch, so there is no instant "+
				"for its envelope's to be checked against and nothing states when this "+
				"operation was created (AZ-17)")
		case row.EnvelopeEpoch == nil && row.EnvelopeEpochRaw != "":
			add("AT-19c", fmt.Sprintf(
				"the stored envelope's operation_epoch is %q, which is not a timestamp; "+
					"billing refuses a message it cannot read an instant from (AZ-17)",
				row.EnvelopeEpochRaw))
		case row.EnvelopeEpoch == nil:
			add("AT-19c", "the stored envelope carries no operation_epoch; billing refuses "+
				"a message without one (AZ-17) before it reads any other field")
		case !row.EnvelopeEpoch.Truncate(time.Microsecond).Equal(*row.ResolutionEpoch):
			add("AT-19", fmt.Sprintf(
				"the settlement was created at %s and its envelope claims %s; billing "+
					"evaluates its replay horizon from the envelope's instant (AZ-18)",
				row.ResolutionEpoch.UTC(), row.EnvelopeEpoch.UTC()))
		}
		checkEnvelopeField(add, "charge_event_id (outbox routing column)",
			idString(row.ChargeEventID), row.EnvelopeRowChargeEventID,
			"the dispatcher derives the URL from this column, so the message would be "+
				"POSTed to another authorization")
		checkEnvelopeField(add, "customer_charge", row.ResolutionCustomerCharge,
			row.EnvelopeCustomerCharge, "the customer would be debited an amount this "+
				"settlement's own resolution does not record")
		checkEnvelopeField(add, "rated_actual", row.ResolutionRatedActual,
			row.EnvelopeRatedActual, "the loss classification billing derives would be "+
				"computed from a different cost")
		if row.EnvelopeFenceInPayload == nil || *row.EnvelopeFenceInPayload != row.AttemptFence {
			add("AT-25", fmt.Sprintf(
				"the attempt records fence %d and the envelope's PAYLOAD carries %s; billing "+
					"evaluates precedence from the payload, so the row's copy agreeing is not "+
					"enough", row.AttemptFence, fenceString(row.EnvelopeFenceInPayload)))
		}
		switch {
		case !row.EnvelopeDelivered && row.EnvelopeVersion != billingcharge.EnvelopeVersion:
			add("AT-19", fmt.Sprintf(
				"the stored envelope is at version %d and this build speaks %d, so it cannot "+
					"be delivered by anything running now", row.EnvelopeVersion,
				billingcharge.EnvelopeVersion))
		case !billingcharge.SupportedEnvelopeVersion(row.EnvelopeVersion):
			add("AT-19c", fmt.Sprintf(
				"the stored envelope claims version %d, which is not a version this system "+
					"has ever spoken; it cannot be replayed and it was never a valid message",
				row.EnvelopeVersion))
		}
		switch {
		case row.EnvelopeDelivered:
		case row.EnvelopeDeadLettered:
			add("AT-19b", "the resolution envelope is dead-lettered: billing has not been told "+
				"about this settlement and will not be until an operator redrives it, so the "+
				"customer's hold is still standing")
		default:
			add("AT-19b", "the resolution envelope has not been delivered; the settlement is "+
				"committed on this side and unknown on the other")
			out[len(out)-1].awaitingDelivery = true
		}
		if row.ObservationPresent {
			add("AT-4", "a billable settlement also wrote a shadow observation, so one attempt "+
				"is recorded as both charged and counterfactual")
		}
	}

	if row.ResolutionKind != billingcontract.ResolutionShadowObservation && row.UsageRows == 1 {
		switch {
		case row.UsageCost == "":
			add("AT-30", "the settlement's usage row carries no cost at all, so the charge "+
				"is invisible to the customer and to every rollup even though the row exists")
		case row.ResolutionCustomerCharge == "":
			add("AT-I3", "the resolution records no customer charge, so there is no "+
				"financial statement to check the usage row against")
		case !sameExactMoney(row.UsageCost, row.ResolutionCustomerCharge):
			add("AT-30", fmt.Sprintf(
				"the settlement charged %s and the customer's usage row shows %s",
				row.ResolutionCustomerCharge, row.UsageCost))
		}
		if !row.UsageSealed {
			add("AT-30", "the settlement's usage row is not sealed, so the customer-facing "+
				"copy of this charge can still be rewritten — and reconciliation runs "+
				"forward from a watermark, so a later rewrite would never be re-examined")
		}
		if row.UsageSealed && row.UsageRollupShort {
			add("B2", "the settlement's charge is missing from the 5-minute usage bucket for "+
				"its created_at: the bucket holds less than its own sealed source rows sum to, "+
				"so the customer's Spend tab and every rollup reader under-report this charge; "+
				"repair_settled_usage_rollups(from, to) adds the shortfall back, as the "+
				"usage-maintenance owner once the boundary is installed")
		}
	}

	switch {
	case row.UsageRows == 0:
		add("EX-3", "the settlement wrote no token_usage row, so the charge is invisible to the "+
			"customer and to every usage rollup")
	case row.UsageRows > 1:
		add("EX-3", fmt.Sprintf(
			"%d token_usage rows carry this execution_id; the cost is double-counted in the "+
				"5-minute and daily rollups, which only ever grow — repair_settled_usage_rollups "+
				"adds a shortfall and can never take a surplus back out", row.UsageRows))
	}
	return out
}

func fenceString(v *int64) string {
	if v == nil {
		return "none"
	}
	return strconv.FormatInt(*v, 10)
}

func recognisedEvidenceKind(kind string) bool {
	for _, k := range billingcontract.AllEvidenceKinds() {
		if k != billingcontract.EvidenceUnspecified && string(k) == kind {
			return true
		}
	}
	return false
}

func checkEnvelopeField(add func(rule, detail string), field, want, got, consequence string) {
	if got == "" {
		add("AT-19c", fmt.Sprintf(
			"the stored envelope carries no %s; AT-19c makes the field set mandatory and "+
				"billing refuses a message missing one, so this settlement can never be "+
				"delivered", field))
		return
	}
	if want == "" {
		add("AT-I3", fmt.Sprintf(
			"the settlement records no %s, so there is nothing for its envelope's %q to "+
				"be checked against; the resolution is the financial statement and it is "+
				"incomplete", field, got))
		return
	}
	if got != want {
		add("AT-19", fmt.Sprintf(
			"the settlement records %s = %q and the envelope will send %q; %s",
			field, want, got, consequence))
	}
}

func sameID(a, b *uuid.UUID) bool {
	switch {
	case a == nil && b == nil:
		return true
	case a == nil || b == nil:
		return false
	default:
		return *a == *b
	}
}

func idString(v *uuid.UUID) string {
	if v == nil {
		return "none"
	}
	return v.String()
}

func sameExactMoney(a, b string) bool {
	x, err := decimal.NewFromString(a)
	if err != nil {
		return false
	}
	y, err := decimal.NewFromString(b)
	return err == nil && x.Equal(y)
}
