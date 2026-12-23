package deposits

import (
	"context"
	"net/http"
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func (s *Service) handleDisputeEvent(
	ctx context.Context, provider billing.PaymentProvider, ev billing.PaymentEvent, class billing.EventClassification,
) error {
	facts, err := s.readDisputeFacts(ctx, provider, class.DisputeID, "webhook:"+ev.EventType)
	if err != nil {
		return err
	}
	if err := disputeFactsAgree(class, facts); err != nil {
		return err
	}
	res, err := s.settleAuthoritativeFacts(ctx, facts, nil, "")
	if err != nil {
		return err
	}
	out := disputeOutcome(res, facts)
	s.metrics.Disputes.WithLabelValues(string(out.Outcome)).Inc()
	out.DepositID = res.Dispute.DepositID
	out.DisputeID = facts.Key()
	return s.store.FinishInboxEvent(ctx, ev.Claim(), out, s.now())
}

func (s *Service) settleDispute(
	ctx context.Context, dep billing.Deposit, facts billing.ProviderDisputeFacts,
	audit *billing.DisputeOpsAuditCommand, writeOff billing.WriteOffDecision,
) (billing.SettleDisputeResult, error) {
	res, err := s.disputes.SettleDispute(ctx, billing.SettleDisputeCommand{
		Facts:     facts,
		DepositID: dep.DepositID,
		Audit:     audit,
		WriteOff:  writeOff,
		Now:       s.now(),
	})
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	entry := log.Info()
	if res.Debited || res.Compensated {
		entry = log.Warn()
	}
	entry.
		Str("dispute_id", facts.DisputeID).
		Str("deposit_id", dep.DepositID).
		Str("billing_subject_id", dep.SubjectID).
		Str("provider_status", facts.Status).
		Str("state", string(res.Dispute.State)).
		Bool("debited", res.Debited).
		Bool("debit_deferred", res.DebitDeferred).
		Str("reversal", res.Plan.Reversal.String()).
		Str("platform_loss", res.Plan.PlatformLoss.String()).
		Str("debt_created", res.Reversal.DebtCreated.String()).
		Bool("compensated", res.Compensated).
		Bool("froze_wallet", res.FrozeWallet).
		Bool("thawed_wallet", res.ThawedWallet).
		Bool("freeze_suppressed_by_override", res.FreezeSuppressed).
		Int("remaining_freeze_holds", res.RemainingFreezes).
		Msg("dispute settlement applied")
	switch {
	case res.WriteOffReview.IsPositive():
		log.Error().
			Str("dispute_id", res.Dispute.DisputeID).
			Str("deposit_id", dep.DepositID).
			Str("billing_subject_id", dep.SubjectID).
			Str("written_off", res.WriteOffReview.String()).
			Msg("a chargeback needs a person: part of its credit was written off when it lapsed. " +
				"The wallet stays frozen until an operator says whether the customer owes that part " +
				"or the platform bears it")
	case res.DebitDeferred:
		log.Warn().
			Str("dispute_id", facts.DisputeID).
			Str("deposit_id", dep.DepositID).
			Str("billing_subject_id", dep.SubjectID).
			Int64("withdrawn_minor", facts.AmountMinor).
			Str("held_by_other_disputes", res.DebitDeferredBy.String()).
			Msg("a chargeback's debit is waiting on another dispute's verdict; the wallet is " +
				"frozen and the debit will be applied when that dispute closes")
	}
	if res.FreezeSuppressed {
		log.Warn().
			Str("dispute_id", facts.DisputeID).
			Str("billing_subject_id", dep.SubjectID).
			Str("state", string(res.Dispute.State)).
			Msg("an audited freeze override is keeping this wallet unfrozen while its dispute is open")
	}
	s.recordDisputeLoss(dep, res)
	return res, nil
}

func (s *Service) recordDisputeLoss(dep billing.Deposit, res billing.SettleDisputeResult) {
	if res.Debited && !res.Compensated && res.Plan.PlatformLoss.IsPositive() {
		s.metrics.DisputeLossExposure.Add(amountFloat(res.Plan.PlatformLoss))
		log.Warn().
			Str("dispute_id", res.Dispute.DisputeID).
			Str("deposit_id", dep.DepositID).
			Str("platform_loss_exposure", res.Plan.PlatformLoss.String()).
			Msg("a dispute withdrew more than the deposit's remaining reversible exposure; " +
				"the difference is exposure the platform absorbs IF the dispute stands — " +
				"never customer debt, and not yet a realized loss")
	}
	if res.StateChanged && res.Dispute.State == billing.DisputeLost &&
		res.Dispute.PlatformLossAmount.IsPositive() {
		s.metrics.DisputeLoss.Add(amountFloat(res.Dispute.PlatformLossAmount))
		log.Warn().
			Str("dispute_id", res.Dispute.DisputeID).
			Str("deposit_id", dep.DepositID).
			Str("realized_loss", res.Dispute.PlatformLossAmount.String()).
			Msg("a dispute was LOST; the uncovered part of its withdrawal is now realized platform loss")
	}
}

func disputeOutcome(res billing.SettleDisputeResult, facts billing.ProviderDisputeFacts) billing.InboxResult {
	switch {
	case res.TransitionRefused:
		return billing.InboxResult{
			Outcome: billing.OutcomeDisputeTransitionRefused,
			Detail: "the provider asserts " + string(facts.State) +
				" and we hold " + string(res.Dispute.State) + ", which is not a monotone advance",
		}
	case res.Debited && res.Compensated:
		return billing.InboxResult{
			SettlementCommand: billing.DisputeReversalCommand(res.Dispute.DisputeID),
			Outcome:           billing.OutcomeDisputeCompensated,
			Detail: "debited " + res.Plan.Reversal.String() +
				" and compensated it in the same pass (first seen already " +
				string(res.Dispute.State) + ")",
		}
	case res.Compensated:
		return billing.InboxResult{
			SettlementCommand: billing.DisputeReversalCommand(res.Dispute.DisputeID),
			Outcome:           billing.OutcomeDisputeCompensated,
			Detail:            "compensated " + res.Dispute.CompensatedAmount.String(),
		}
	case res.Debited:
		return billing.InboxResult{
			SettlementCommand: billing.DisputeDebitCommand(res.Dispute.DisputeID),
			Outcome:           billing.OutcomeDisputeDebited,
			Detail: "reversed " + res.Plan.Reversal.String() +
				", platform loss " + res.Plan.PlatformLoss.String(),
		}
	default:
		return billing.InboxResult{
			Outcome: billing.OutcomeDisputeRecorded,
			Detail:  "state " + string(res.Dispute.State),
		}
	}
}

type reversalAttribution struct {
	kind, providerID string
	provider         billing.ProviderName
	chargeID         string
	intentID         string
	depositID        string
	subjectID        string
	binding          string
	source           string
}

func (s *Service) attributeReversal(ctx context.Context, in reversalAttribution) (billing.Deposit, error) {
	facts := billing.ProviderPaymentFacts{
		Provider:        in.provider,
		ChargeID:        in.chargeID,
		PaymentIntentID: in.intentID,
		DepositID:       in.depositID,
		SubjectID:       in.subjectID,
		Binding:         in.binding,
		Source:          in.source,
	}
	dep, how, err := s.resolveDeposit(ctx, facts)
	if err != nil {
		pe := billing.AsProtocolError(err)
		if pe != nil && pe.Code == billing.CodeDepositNotFound {
			s.unattributableCounter(in.kind).WithLabelValues("unattributable").Inc()
			log.Error().
				Str("kind", in.kind).
				Str("provider_id", in.providerID).
				Str("charge_id", in.chargeID).
				Str("payment_intent_id", in.intentID).
				Str("metadata_deposit_id", in.depositID).
				Msg("a provider withdrawal does not resolve to any deposit; refusing and recording it")
			return billing.Deposit{}, billing.ErrDisputeUnattributable(in.kind, in.providerID,
				"no charge, payment intent or verifiable metadata of ours matches it")
		}
		return billing.Deposit{}, err
	}
	if perr := provenanceAgrees(dep, facts); perr != nil {
		return billing.Deposit{}, perr
	}
	if how == resolvedByMetadata {
		if aerr := s.metadataAttributionAllowed(dep, facts); aerr != nil {
			return billing.Deposit{}, aerr
		}
		if cerr := s.convergeOnBoundCharge(ctx, dep, in); cerr != nil {
			return billing.Deposit{}, cerr
		}
	}
	return dep, nil
}

func (s *Service) unattributableCounter(kind string) *prometheus.CounterVec {
	if kind == "refund" {
		return s.metrics.ExternalRefunds
	}
	return s.metrics.Disputes
}

func (s *Service) convergeOnBoundCharge(ctx context.Context, dep billing.Deposit, in reversalAttribution) error {
	if in.chargeID == "" {
		return billing.ErrUnboundProviderObject(dep.DepositID,
			"the "+in.kind+" names no charge, so a metadata-only attribution cannot be "+
				"converged onto a provider object we created")
	}
	confirmed, err := s.confirmPayment(ctx, dep, in.source)
	if err != nil {
		return err
	}
	if confirmed.ChargeID == "" || confirmed.ChargeID != in.chargeID {
		s.metrics.MetadataRecoveries.WithLabelValues("charge_convergence_failed").Inc()
		log.Error().
			Str("deposit_id", dep.DepositID).
			Str("kind", in.kind).
			Str("claimed_charge_id", in.chargeID).
			Str("our_charge_id", confirmed.ChargeID).
			Msg("refusing a metadata-only withdrawal: the deposit's own session does not name that charge")
		return billing.ErrUnboundProviderObject(dep.DepositID,
			"the deposit's own checkout session names charge "+quoteOrNone(confirmed.ChargeID)+
				", not "+in.chargeID)
	}
	return nil
}

func quoteOrNone(s string) string {
	if s == "" {
		return "no charge"
	}
	return s
}

func disputeFactsAgree(class billing.EventClassification, facts billing.ProviderDisputeFacts) error {
	for _, c := range []struct{ field, claimed, actual string }{
		{"charge", class.ChargeID, facts.ChargeID},
		{"payment intent", class.PaymentIntentID, facts.IntentID},
	} {
		if c.claimed == "" || c.actual == "" || c.claimed == c.actual {
			continue
		}
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "the event says dispute " + facts.DisputeID + " is against " + c.field + " " +
				c.claimed + ", the provider says " + c.actual,
			Rule: "B4a-provenance", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	return nil
}

func (s *Service) SettleDisputeNow(
	ctx context.Context, providerName billing.ProviderName, disputeID, source string,
	audit *billing.DisputeOpsAuditCommand,
) (billing.SettleDisputeResult, error) {
	provider, err := s.providerNamed(providerName)
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	facts, err := s.readDisputeFacts(ctx, provider, disputeID, source)
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	return s.settleAuthoritativeFacts(ctx, facts, audit, "")
}

func (s *Service) readDisputeFacts(
	ctx context.Context, provider billing.PaymentProvider, disputeID, source string,
) (billing.ProviderDisputeFacts, error) {
	facts, err := provider.ReadDispute(ctx, disputeID)
	if err != nil {
		return billing.ProviderDisputeFacts{}, err
	}
	if err := providerIdentity(provider, &facts.Provider, "a dispute"); err != nil {
		return billing.ProviderDisputeFacts{}, err
	}
	if facts.DisputeID != disputeID {
		return billing.ProviderDisputeFacts{}, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "a read of dispute " + disputeID + " returned dispute " + facts.DisputeID,
			Rule:    "B4a-provenance", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if facts.Livemode != provider.Livemode() {
		return billing.ProviderDisputeFacts{}, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "dispute " + disputeID + " is livemode=" + boolStr(facts.Livemode) +
				" but this process is livemode=" + boolStr(provider.Livemode()),
			Rule: "B4a-band", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if source != "" {
		facts.Source = source
	}
	return facts, nil
}

func (s *Service) settleAuthoritativeFacts(
	ctx context.Context, facts billing.ProviderDisputeFacts,
	audit *billing.DisputeOpsAuditCommand, writeOff billing.WriteOffDecision,
) (billing.SettleDisputeResult, error) {
	dep, err := s.attributeReversal(ctx, reversalAttribution{
		kind: "dispute", providerID: facts.Key(), provider: facts.Provider,
		chargeID: facts.ChargeID, intentID: facts.IntentID,
		depositID: facts.DepositID, subjectID: facts.SubjectID, binding: facts.Binding,
		source: facts.Source,
	})
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	res, err := s.settleDispute(ctx, dep, facts, audit, writeOff)
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	if err := s.reconsiderRestoredExposure(ctx, dep, res); err != nil {
		return billing.SettleDisputeResult{}, err
	}
	return res, nil
}

func (s *Service) CloseDisputeManually(ctx context.Context, disputeKey, actor, reason string) (billing.SettleDisputeResult, error) {
	providerName, disputeID := billing.SplitProviderKey(disputeKey)
	provider, err := s.providerNamed(providerName)
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	facts, err := s.readDisputeFacts(ctx, provider, disputeID, "ops:manual-close")
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	if !facts.State.Valid() || !facts.State.Terminal() {
		return billing.SettleDisputeResult{}, billing.ErrDisputeNotTerminal(disputeID, facts.Status)
	}
	res, err := s.settleAuthoritativeFacts(ctx, facts, nil, "")
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	log.Warn().
		Str("dispute_id", disputeID).
		Str("actor", actor).
		Str("reason", reason).
		Str("state", string(res.Dispute.State)).
		Bool("compensated", res.Compensated).
		Bool("thawed_wallet", res.ThawedWallet).
		Msg("operator recorded a provider-side terminal dispute verdict the webhook missed")
	return res, nil
}

func (s *Service) DecideWriteOff(ctx context.Context, audit billing.DisputeOpsAuditCommand,
	decision billing.WriteOffDecision) (billing.SettleDisputeResult, error) {
	providerName, disputeID := billing.SplitProviderKey(audit.DisputeID)
	provider, err := s.providerNamed(providerName)
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	facts, err := s.readDisputeFacts(ctx, provider, disputeID, "ops:write-off")
	if err != nil {
		return billing.SettleDisputeResult{}, err
	}
	res, err := s.settleAuthoritativeFacts(ctx, facts, &audit, decision)
	if err == nil && !res.Debited {
		return billing.SettleDisputeResult{}, billing.ErrDisputeNotInReview(audit.DisputeID)
	}
	return res, err
}

func amountFloat(a money.Amount) float64 {
	f, err := strconv.ParseFloat(a.String(), 64)
	if err != nil {
		return 0
	}
	return f
}
