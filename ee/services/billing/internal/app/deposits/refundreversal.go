package deposits

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func (s *Service) refundChargeID(
	ctx context.Context, provider billing.PaymentProvider, class billing.EventClassification,
) (string, error) {
	if class.ChargeID != "" {
		return class.ChargeID, nil
	}
	unresolvable := func(detail string) error {
		s.metrics.ExternalRefunds.WithLabelValues("unresolvable").Inc()
		log.Error().
			Str("refund_id", class.RefundID).
			Str("payment_intent_id", class.PaymentIntentID).
			Msg("a refund notification names no charge we can re-read; refusing and recording it")
		return &billing.ProtocolError{
			Code: billing.CodeDisputeUnattributable, Status: http.StatusConflict,
			Message: "refund " + class.RefundID + " names no charge: " + detail,
			Rule:    "B4a-attribution", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	intentID := class.PaymentIntentID
	if class.RefundID != "" {
		facts, err := provider.ReadRefund(ctx, class.RefundID)
		if err != nil {
			return "", err
		}
		if err := providerIdentity(provider, &facts.Refund.Provider, "a refund"); err != nil {
			return "", err
		}
		if facts.Refund.RefundID != class.RefundID {
			return "", &billing.ProtocolError{
				Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
				Message: "a read of refund " + class.RefundID + " returned refund " + facts.Refund.RefundID,
				Rule:    "B4a-provenance", Alert: billingcontract.AlertPage, Terminal: true,
			}
		}
		if facts.ChargeID != "" {
			return facts.ChargeID, nil
		}
		if facts.IntentID != "" {
			intentID = facts.IntentID
		}
	}
	if intentID == "" {
		return "", unresolvable("and no payment intent either, so there is nothing to resolve it through")
	}
	resolved, how, rerr := s.resolveDeposit(ctx, billing.ProviderPaymentFacts{
		Provider:        provider.Name(),
		PaymentIntentID: intentID,
		Source:          "webhook:charge.refund.updated",
	})
	if rerr != nil {
		pe := billing.AsProtocolError(rerr)
		if pe != nil && pe.Code == billing.CodeDepositNotFound {
			return "", unresolvable("its payment intent " + intentID +
				" resolves to no deposit of ours")
		}
		return "", rerr
	}
	if how != resolvedByProviderID {
		return "", unresolvable("only a provider id of ours may substitute for the missing charge")
	}
	if resolved.Provider != provider.Name() {
		return "", unresolvable("deposit " + resolved.DepositID + " belongs to provider " +
			string(resolved.Provider) + ", not " + string(provider.Name()))
	}
	if resolved.ProviderChargeID == "" {
		return "", unresolvable("deposit " + resolved.DepositID +
			" has no charge recorded, so there is no provider object to re-read")
	}
	return resolved.ProviderChargeID, nil
}

func (s *Service) handleRefundEvent(
	ctx context.Context, provider billing.PaymentProvider, ev billing.PaymentEvent, class billing.EventClassification,
) error {
	chargeID, err := s.refundChargeID(ctx, provider, class)
	if err != nil {
		return err
	}
	charge, err := provider.ReadCharge(ctx, chargeID)
	if err != nil {
		return err
	}
	if err := providerIdentity(provider, &charge.Provider, "a charge"); err != nil {
		return err
	}
	if charge.ChargeID != chargeID {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "the provider returned charge " + charge.ChargeID + " for a read of " + chargeID,
			Rule:    "B4a-verify", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if charge.Livemode != provider.Livemode() {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "charge " + charge.ChargeID + " is livemode=" + boolStr(charge.Livemode) +
				" but this process is livemode=" + boolStr(provider.Livemode()),
			Rule: "B4a-band", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if class.PaymentIntentID != "" && charge.IntentID != "" &&
		class.PaymentIntentID != charge.IntentID {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "the event says charge " + charge.ChargeID + " belongs to intent " +
				class.PaymentIntentID + ", the provider says " + charge.IntentID,
			Rule: "B4a-provenance", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if err := chargeCarriesRefund(charge, class.RefundID); err != nil {
		return err
	}

	dep, err := s.attributeReversal(ctx, reversalAttribution{
		kind:       "refund",
		providerID: charge.ChargeID,
		provider:   charge.Provider,
		chargeID:   charge.ChargeID,
		intentID:   charge.IntentID,
		depositID:  charge.DepositID,
		subjectID:  charge.SubjectID,
		binding:    charge.Binding,
		source:     "webhook:" + ev.EventType,
	})
	if err != nil {
		return err
	}

	if err := s.driveDepositRefundOrders(ctx, dep.DepositID, "webhook:"+ev.EventType); err != nil {
		return err
	}
	out, err := s.reverseExternalRefunds(ctx, dep, charge)
	if err != nil {
		return err
	}
	out.DepositID = dep.DepositID
	s.metrics.ExternalRefunds.WithLabelValues(string(out.Outcome)).Inc()
	return s.store.FinishInboxEvent(ctx, ev.Claim(), out, s.now())
}

func chargeCarriesRefund(charge billing.ProviderChargeFacts, refundID string) error {
	if refundID == "" {
		return nil
	}
	for _, r := range charge.Refunds {
		if r.RefundID == refundID {
			return nil
		}
	}
	return &billing.ProtocolError{
		Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
		Message: "refund " + refundID + " is not among the refunds of charge " + charge.ChargeID,
		Rule:    "B4a-provenance", Alert: billingcontract.AlertPage, Retryable: true,
	}
}

func (s *Service) reverseExternalRefunds(
	ctx context.Context, dep billing.Deposit, charge billing.ProviderChargeFacts,
) (billing.InboxResult, error) {
	out := billing.InboxResult{
		SettlementCommand: billing.ExternalRefundCommand(charge.ChargeID),
		Outcome:           billing.OutcomeRefundNotSettled,
		Detail:            "no settled refund on this charge",
	}
	if err := validateRefundSnapshot(charge); err != nil {
		return billing.InboxResult{}, err
	}
	settled := charge.SucceededRefunds()
	if len(settled) == 0 {
		out.SettlementCommand = ""
		return out, nil
	}

	claimed, cerr := s.claimedRefundIDs(ctx, dep.DepositID)
	if cerr != nil {
		return billing.InboxResult{}, cerr
	}
	var (
		notes                       []string
		reversals, mine, noExposure int
		deferred                    *billing.ProtocolError
		deferrals                   int
	)
	for _, r := range settled {
		if r.Provider == "" {
			r.Provider = charge.Provider
		}
		if r.Provider != charge.Provider {
			return billing.InboxResult{}, &billing.ProtocolError{
				Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
				Message: "charge " + charge.ChargeID + " lists refund " + r.RefundID + " belonging to provider " + string(r.Provider),
				Rule:    "MP-4", Alert: billingcontract.AlertPage, Terminal: true,
			}
		}
		if claimed[r.Key()] {
			mine++
			notes = append(notes, r.RefundID+": claimed by our own refund order")
			continue
		}
		internal, err := s.disputes.InternalRefundExists(ctx, r.Key())
		if err != nil {
			return billing.InboxResult{}, err
		}
		if internal {
			mine++
			notes = append(notes, r.RefundID+": issued by our own refund flow")
			continue
		}
		res, err := s.disputes.ApplyExternalRefund(ctx, billing.ExternalRefundApplyCommand{
			DepositID: dep.DepositID,
			Charge:    charge,
			Refund:    r,
			Now:       s.now(),
		})
		if err != nil {
			wait := deferredRefund(err)
			if wait == nil {
				return billing.InboxResult{}, err
			}
			deferrals++
			if deferred == nil {
				deferred = wait
			}
			notes = append(notes, r.RefundID+": deferred until a dispute verdict decides its split")
			continue
		}
		if !res.Plan.Reversal.IsPositive() {
			if res.Settled {
				s.metrics.ExternalRefundLoss.Add(amountFloat(res.Plan.PlatformLoss))
			}
			noExposure++
			notes = append(notes, r.RefundID+": no remaining reversible exposure")
			continue
		}
		if res.Applied {
			if res.Plan.PlatformLoss.IsPositive() {
				s.metrics.ExternalRefundLoss.Add(amountFloat(res.Plan.PlatformLoss))
			}
		}
		reversals++
		note := r.RefundID + ": reversed " + res.Plan.Reversal.String()
		if !res.Applied {
			note += " (already applied)"
		}
		notes = append(notes, note)
		log.Warn().
			Str("deposit_id", dep.DepositID).
			Str("billing_subject_id", dep.SubjectID).
			Str("charge_id", charge.ChargeID).
			Str("refund_id", r.RefundID).
			Str("reversed", res.Plan.Reversal.String()).
			Str("platform_loss", res.Plan.PlatformLoss.String()).
			Str("debt_created", res.Reversal.DebtCreated.String()).
			Bool("applied_now", res.Applied).
			Msg("reversed a refund issued outside our refund flow")
	}
	if deferred != nil {
		return billing.InboxResult{}, deferredWithProgress(deferred, deferrals, reversals, notes)
	}
	switch {
	case reversals > 0:
		out.Outcome = billing.OutcomeExternalRefundReversed
	case noExposure > 0:
		out.Outcome = billing.OutcomeExternalRefundNoExposure
	case mine > 0:
		out.Outcome = billing.OutcomeInternalRefund
	}
	out.Detail = strings.Join(notes, "; ")
	if reversals == 0 {
		out.SettlementCommand = ""
	}
	return out, nil
}

func deferredRefund(err error) *billing.ProtocolError {
	pe := billing.AsProtocolError(err)
	if pe == nil || pe.Code != billing.CodeRefundAwaitsDispute {
		return nil
	}
	return pe
}

func deferredWithProgress(
	pe *billing.ProtocolError, deferrals, reversals int, notes []string,
) *billing.ProtocolError {
	out := *pe
	out.Message += "; " + strconv.Itoa(deferrals) + " of " + strconv.Itoa(len(notes)) +
		" refunds on this charge are waiting and " + strconv.Itoa(reversals) +
		" were reversed now (" + strings.Join(notes, "; ") + ")"
	return &out
}

func validateRefundSnapshot(charge billing.ProviderChargeFacts) error {
	refuse := func(detail string) error {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "charge " + charge.ChargeID + ": " + detail,
			Rule:    "B4a-refund-consistency", Alert: billingcontract.AlertPage, Retryable: true,
		}
	}
	if !charge.RefundsComplete {
		return refuse("its refunds could not be enumerated in full, and reversing part of them " +
			"would leave the rest unaccounted for")
	}
	var settled int64
	seen := make(map[string]bool, len(charge.Refunds))
	for _, r := range charge.Refunds {
		if r.RefundID == "" {
			return refuse("it carries a refund with no id, which no ledger effect could be keyed on")
		}
		if seen[r.RefundID] {
			return refuse("it lists refund " + r.RefundID + " twice")
		}
		seen[r.RefundID] = true
		if r.AmountMinor < 0 {
			return refuse("refund " + r.RefundID + " carries a negative amount")
		}
		if !r.SucceededStatus() {
			continue
		}
		if !strings.EqualFold(r.Currency, charge.Currency) {
			return refuse("refund " + r.RefundID + " is in " + r.Currency +
				" but the charge is in " + charge.Currency)
		}
		next := settled + r.AmountMinor
		if next < settled {
			return refuse("its settled refunds overflow an int64, which no real charge does")
		}
		settled = next
	}
	if settled != charge.AmountRefundedMinor {
		return refuse("it reports " + strconv.FormatInt(charge.AmountRefundedMinor, 10) +
			" refunded and its settled refund objects sum to " + strconv.FormatInt(settled, 10) +
			"; the snapshot does not account for the money it says went back")
	}
	if charge.AmountRefundedMinor > charge.AmountMinor && charge.AmountMinor > 0 {
		return refuse("it reports more refunded than it ever charged")
	}
	return nil
}

func (s *Service) reconsiderRestoredExposure(
	ctx context.Context, dep billing.Deposit, res billing.SettleDisputeResult,
) error {
	if !res.Dispute.Compensated() || res.Dispute.ChargeID == "" {
		return nil
	}
	provider, err := s.providerFor(dep)
	if err != nil {
		return err
	}
	charge, err := provider.ReadCharge(ctx, res.Dispute.ChargeID)
	if err != nil {
		return err
	}
	if err := providerIdentity(provider, &charge.Provider, "a charge"); err != nil {
		return err
	}
	if charge.AmountRefundedMinor == 0 {
		return nil
	}
	fresh, ferr := s.store.ReadDeposit(ctx, dep.DepositID)
	if ferr != nil {
		return ferr
	}
	out, rerr := s.reverseExternalRefunds(ctx, fresh, charge)
	if rerr != nil {
		return rerr
	}
	if out.Outcome == billing.OutcomeExternalRefundReversed {
		log.Warn().
			Str("dispute_id", res.Dispute.DisputeID).
			Str("deposit_id", dep.DepositID).
			Str("charge_id", charge.ChargeID).
			Str("detail", out.Detail).
			Msg("a compensation restored exposure that an earlier refund had found empty; " +
				"the refund is now applied")
	}
	return nil
}

func (s *Service) reconcileChargeReversals(
	ctx context.Context, dep billing.Deposit, facts billing.ProviderPaymentFacts,
) (string, error) {
	if dep.ProviderChargeID == "" && facts.ChargeID == "" {
		return "", &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "deposit " + dep.DepositID + " reports a refund or dispute with no charge " +
				"recorded, so the reversal cannot be identified",
			Rule: "B4a-gate", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	chargeID := dep.ProviderChargeID
	if chargeID == "" {
		chargeID = facts.ChargeID
	}
	provider, err := s.providerFor(dep)
	if err != nil {
		return "", err
	}
	var notes []string
	if facts.AmountRefundedMinor > 0 {
		charge, err := provider.ReadCharge(ctx, chargeID)
		if err != nil {
			return "", err
		}
		if err := providerIdentity(provider, &charge.Provider, "a charge"); err != nil {
			return "", err
		}
		res, rerr := s.reverseExternalRefunds(ctx, dep, charge)
		if rerr != nil {
			return "", rerr
		}
		notes = append(notes, "refund: "+res.Detail)
	}
	if facts.Disputed {
		listing, err := provider.ListChargeDisputes(ctx, chargeID)
		if err != nil {
			return "", err
		}
		if !listing.Complete {
			return "", &billing.ProtocolError{
				Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
				Message: "the dispute list for charge " + chargeID + " could not be enumerated in full",
				Rule:    "B4a-gate", Alert: billingcontract.AlertPage, Retryable: true,
			}
		}
		list := listing.Disputes
		if len(list) == 0 {
			return "", &billing.ProtocolError{
				Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
				Message: "charge " + chargeID + " reports itself disputed and the provider lists no " +
					"dispute for it",
				Rule: "B4a-gate", Alert: billingcontract.AlertPage, Retryable: true,
			}
		}
		for _, d := range list {
			if d.ChargeID != "" && d.ChargeID != chargeID {
				return "", &billing.ProtocolError{
					Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
					Message: "the dispute list for charge " + chargeID + " returned dispute " +
						d.DisputeID + ", which names charge " + d.ChargeID,
					Rule: "B4a-provenance", Alert: billingcontract.AlertPage, Terminal: true,
				}
			}
			if err := providerIdentity(provider, &d.Provider, "a dispute"); err != nil {
				return "", err
			}
			res, serr := s.settleDispute(ctx, dep, d, nil, "")
			if serr != nil {
				return "", serr
			}
			if rerr := s.reconsiderRestoredExposure(ctx, dep, res); rerr != nil {
				return "", rerr
			}
			notes = append(notes, "dispute "+d.DisputeID+": "+string(disputeOutcome(res, d).Outcome))
		}
	}
	if len(notes) == 0 {
		return "", nil
	}
	return strings.Join(notes, "; "), nil
}
