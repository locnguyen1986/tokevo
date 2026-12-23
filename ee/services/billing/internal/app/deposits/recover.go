package deposits

import (
	"context"
	"net/http"
	"strings"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func (s *Service) ReconcileNow(ctx context.Context, depositID string, offered billing.ReconcileCandidate) (billing.Deposit, error) {
	dep, err := s.store.ReadDeposit(ctx, depositID)
	if err != nil {
		return billing.Deposit{}, err
	}
	candidate := strings.TrimSpace(offered.SessionID)
	candidateIntent := strings.TrimSpace(offered.PaymentIntentID)
	if candidate != "" && candidateIntent != "" {
		return dep, billing.ErrInvalidRequest("offer either checkout_session_id or provider_payment_id, not both")
	}
	if s.expectsPaymentIntent(dep) {
		if candidate != "" {
			return dep, billing.ErrInvalidRequest("deposit " + depositID + " is anchored on a payment " +
				"intent; it takes no checkout_session_id (supply provider_payment_id)")
		}
		if dep.ProviderPaymentID != "" {
			if candidateIntent != "" {
				if perr := provenanceAgrees(dep, billing.ProviderPaymentFacts{
					PaymentIntentID: candidateIntent, Source: "ops:operator-supplied-intent",
				}); perr != nil {
					return dep, perr
				}
			}
			return s.reconcileExisting(ctx, dep)
		}
		if candidateIntent != "" {
			return s.settleCandidateIntent(ctx, dep, candidateIntent)
		}
		if dep.Parked() {
			return dep, &billing.ProtocolError{
				Code: billing.CodeOperatorReview, Status: http.StatusConflict,
				Message: "deposit " + depositID + " has no recorded payment intent, so there is nothing " +
					"to re-read; find the intent at the provider (by customer, amount, time and the " +
					"merchant order id, which is the deposit id) and supply its id as provider_payment_id. " +
					"The deposit stays parked until one verifies.",
				Rule: "B3-candidate-intent", Alert: billingcontract.AlertNone,
			}
		}
		return s.redriveCheckout(ctx, dep)
	}
	if candidateIntent != "" {
		return dep, billing.ErrInvalidRequest("deposit " + depositID + " is anchored on a hosted checkout " +
			"session; it takes no provider_payment_id (supply checkout_session_id)")
	}
	if dep.ProviderSessionID != "" {
		if perr := provenanceAgrees(dep, billing.ProviderPaymentFacts{
			CheckoutSessionID: candidate, Source: "ops:operator-supplied-session",
		}); perr != nil {
			return dep, perr
		}
		return s.reconcileExisting(ctx, dep)
	}
	if candidate == "" {
		return dep, &billing.ProtocolError{
			Code: billing.CodeOperatorReview, Status: http.StatusConflict,
			Message: "deposit " + depositID + " has no recorded checkout session, so there is " +
				"nothing to re-read; find the session at the provider (by customer, amount and " +
				"time — a crashed create may have left one whose response we lost) and supply its " +
				"id as checkout_session_id. The deposit stays parked until one verifies.",
			Rule: "B3-candidate-session", Alert: billingcontract.AlertNone,
		}
	}
	return s.settleCandidateSession(ctx, dep, candidate)
}

func (s *Service) settleCandidateSession(
	ctx context.Context, dep billing.Deposit, sessionID string,
) (billing.Deposit, error) {
	refuse := func(reason, label string) (billing.Deposit, error) {
		s.metrics.CandidateSessions.WithLabelValues(label).Inc()
		log.Error().
			Str("deposit_id", dep.DepositID).
			Str("candidate_session_id", sessionID).
			Str("reason", reason).
			Msg("refusing an operator-supplied checkout session; the deposit stays parked")
		return dep, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "checkout session " + sessionID + " cannot be attached to deposit " +
				dep.DepositID + ": " + reason + ". The deposit stays parked.",
			Rule: "B3-candidate-session", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	s.metrics.CandidateSessions.WithLabelValues("attempted").Inc()
	if !s.binder.Enabled() {
		return refuse("no deposit binding secret is configured, so a session this deposit has no "+
			"record of cannot be proved to belong to it "+
			"(set TOKEVO_BILLING_DEPOSIT_BINDING_SECRETS)", "no_secret")
	}

	provider, perr := s.providerFor(dep)
	if perr != nil {
		return dep, perr
	}
	if !provider.Capabilities().HostedSessions {
		return refuse("this deposit's provider has no hosted session object; supply its payment intent "+
			"id as provider_payment_id instead", "no_sessions")
	}
	confirmed, err := provider.ReadPayment(ctx, sessionID)
	if err != nil {
		return dep, err
	}
	if !s.binder.Verify(billing.BindingOf(dep), confirmed.Binding) {
		return refuse("it carries no valid product binding for this deposit, amount and quote "+
			"version, so it is not a session we created for it", "binding_invalid")
	}
	confirmed.Source = "ops:operator-supplied-session"

	res, cerr := s.creditDeposit(ctx, dep, confirmed)
	if cerr != nil {
		return dep, cerr
	}
	if res.Skipped {
		return refuse("the provider reports it as unsettled, so there is no payment to "+
			"recover; close the deposit instead", "not_paid")
	}
	s.metrics.CandidateSessions.WithLabelValues("recovered").Inc()
	log.Warn().
		Str("deposit_id", dep.DepositID).
		Str("checkout_session_id", sessionID).
		Str("credited", res.Deposit.CreditedPrincipal.String()).
		Msg("recovered a parked deposit from an operator-supplied checkout session: binding " +
			"verified, payment confirmed, session bound, park cleared and ledger credited")
	return res.Deposit, nil
}

func (s *Service) settleCandidateIntent(
	ctx context.Context, dep billing.Deposit, intentID string,
) (billing.Deposit, error) {
	refuse := func(reason, label string) (billing.Deposit, error) {
		s.metrics.CandidateSessions.WithLabelValues(label).Inc()
		log.Error().
			Str("deposit_id", dep.DepositID).
			Str("candidate_payment_intent_id", intentID).
			Str("reason", reason).
			Msg("refusing an operator-supplied payment intent; the deposit stays parked")
		return dep, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "payment intent " + intentID + " cannot be attached to deposit " +
				dep.DepositID + ": " + reason + ". The deposit stays as it was.",
			Rule: "B3-candidate-intent", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	s.metrics.CandidateSessions.WithLabelValues("attempted").Inc()
	if !s.binder.Enabled() {
		return refuse("no deposit binding secret is configured, so an intent this deposit has no "+
			"record of cannot be proved to belong to it "+
			"(set TOKEVO_BILLING_DEPOSIT_BINDING_SECRETS)", "no_secret")
	}
	provider, perr := s.providerFor(dep)
	if perr != nil {
		return dep, perr
	}
	facts, err := provider.ReadPaymentIntent(ctx, intentID)
	if err != nil {
		return dep, err
	}
	if facts.PaymentIntentID != intentID {
		return refuse("the provider answered a read of "+intentID+" with intent "+facts.PaymentIntentID, "identity")
	}
	if facts.Provider != "" && facts.Provider != dep.Provider {
		return refuse("it belongs to payment provider "+string(facts.Provider)+", not "+string(dep.Provider), "provider")
	}
	if !s.binder.Verify(billing.BindingOf(dep), facts.Binding) {
		return refuse("it carries no valid product binding for this deposit, amount and quote "+
			"version, so it is not an intent we created for it", "binding_invalid")
	}
	facts.Source = "ops:operator-supplied-intent"
	if facts.Paid {
		res, cerr := s.creditDeposit(ctx, dep, facts)
		if cerr != nil {
			return dep, cerr
		}
		if !res.Skipped {
			s.metrics.CandidateSessions.WithLabelValues("recovered").Inc()
			log.Warn().
				Str("deposit_id", dep.DepositID).
				Str("payment_intent_id", intentID).
				Str("credited", res.Deposit.CreditedPrincipal.String()).
				Msg("recovered a parked deposit from an operator-supplied payment intent: binding " +
					"verified, payment confirmed, intent bound, park cleared and ledger credited")
			return res.Deposit, nil
		}
	}
	if facts.AmountTotalMinor != dep.Quote.GrossMinor || !strings.EqualFold(facts.Currency, dep.Quote.Currency) ||
		facts.Livemode != dep.Livemode {
		return refuse("its amount, currency or livemode disagrees with this deposit's quote", "quote_mismatch")
	}
	status := statusFromFacts(facts)
	if status == billing.PaymentSucceeded {
		status = billing.PaymentProcessing
	}
	updated, aerr := s.store.AdvanceDeposit(ctx, billing.AdvanceDepositCommand{
		DepositID:          dep.DepositID,
		To:                 status,
		ProviderPaymentID:  intentID,
		ProviderCustomerID: facts.CustomerID,
		ClearPark:          true,
		PaymentIDMustAgree: true,
		Now:                s.now(),
	})
	if aerr != nil {
		pe := billing.AsProtocolError(aerr)
		if pe != nil && pe.Code == billing.CodeVerificationFailed && pe.Rule == "B3-provenance" {
			s.metrics.CandidateSessions.WithLabelValues("refused_bound_elsewhere").Inc()
			return updated, aerr
		}
		if pe == nil || pe.Code != billing.CodeDepositTerminal {
			return dep, aerr
		}
		return updated, nil
	}
	if updated.ProviderPaymentID != intentID {
		return updated, billing.ErrInternal("the candidate bind returned a row naming another payment intent", nil)
	}
	s.metrics.CandidateSessions.WithLabelValues("bound").Inc()
	log.Warn().
		Str("deposit_id", dep.DepositID).
		Str("payment_intent_id", intentID).
		Str("status", string(status)).
		Msg("bound an operator-supplied payment intent to a parked deposit: binding verified, not paid; " +
			"the park is cleared so the sweep can credit a later payment or cancel it after the checkout TTL")
	return updated, nil
}

func (s *Service) expectsPaymentIntent(dep billing.Deposit) bool {
	if kind := dep.Anchor().Kind; kind != "" {
		return kind == billing.AnchorPaymentIntent
	}
	if dep.Kind == billing.DepositKindElements {
		return true
	}
	if p, err := s.providerFor(dep); err == nil && !p.Capabilities().HostedSessions {
		return true
	}
	return false
}

func (s *Service) redriveCheckout(ctx context.Context, dep billing.Deposit) (billing.Deposit, error) {
	if err := s.redriveAllowed(ctx, dep); err != nil {
		return dep, err
	}
	op, err := s.purchaseOperationFor(ctx, dep)
	if err != nil {
		return dep, err
	}
	if dep.Kind.AnchoredOnPaymentIntent() {
		_, _, err = s.startPaymentIntent(ctx, billing.PurchaseResult{Operation: op, Deposit: dep})
	} else {
		_, err = s.startCheckout(ctx, billing.PurchaseResult{Operation: op, Deposit: dep})
	}
	if err != nil {
		if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeOperatorReview {
			return s.park(ctx, dep, pe.Message, err)
		}
		return dep, err
	}
	return s.store.ReadDeposit(ctx, dep.DepositID)
}

func (s *Service) park(ctx context.Context, dep billing.Deposit, reason string, cause error) (billing.Deposit, error) {
	parked, parkedNow, perr := s.store.ParkDeposit(ctx, billing.ParkDepositCommand{
		DepositID: dep.DepositID, Reason: reason, Now: s.now(),
	})
	if perr != nil {
		log.Error().Err(perr).Str("deposit_id", dep.DepositID).
			Msg("could not park the deposit; it will be revisited and refuse again")
		return dep, cause
	}
	if parkedNow {
		s.metrics.RedrivesParked.Inc()
		log.Error().
			Str("deposit_id", dep.DepositID).
			Str("billing_subject_id", dep.SubjectID).
			Str("reason", reason).
			Msg("deposit parked for operator review: no safe automatic action remains " +
				"(POST /internal/v1/ops/deposits/<id>/reconcile to re-read the provider)")
	}
	return parked, cause
}

const createInFlightGrace = confirmInFlightGrace

func (s *Service) redriveAllowed(ctx context.Context, dep billing.Deposit) error {
	provider, perr := s.providerFor(dep)
	if perr != nil {
		return perr
	}
	policy := provider.IdempotencyPolicy()
	age := s.now().Sub(dep.CreatedAt)
	if policy.ReDriveAllowed(age) {
		return nil
	}
	if age < createInFlightGrace {
		return &billing.ProtocolError{
			Code: billing.CodePurchaseInProgress, Status: http.StatusConflict,
			Message: "deposit " + dep.DepositID + " is still being created at the payment provider; " +
				"retry with the same key in a few minutes",
			Rule: "B3-redrive-window", Retryable: true,
		}
	}
	window := "undocumented for " + string(provider.Name())
	if policy.RetentionWindow > 0 {
		window = policy.RetentionWindow.String()
	}
	reason := "no provider object was recorded and the deposit is past the provider's " +
		"idempotency retention (" + window + "), so re-creating one could leave two " +
		"payable sessions on one deposit"
	refusal := &billing.ProtocolError{
		Code: billing.CodeOperatorReview, Status: http.StatusConflict,
		Message: "deposit " + dep.DepositID + " has no provider object and is past the " +
			"provider's idempotency retention window (" + window + "), so re-creating one could " +
			"produce a second payable session for the same deposit; it needs an operator verdict",
		Rule: "B3-redrive-window", Alert: billingcontract.AlertPage,
		Terminal: true,
	}
	_, err := s.park(ctx, dep, reason, refusal)
	return err
}

func (s *Service) purchaseOperationFor(ctx context.Context, dep billing.Deposit) (billing.PurchaseOperation, error) {
	reader, ok := s.store.(purchaseReader)
	if !ok {
		key := billing.CheckoutIdempotencyKey(dep.DepositID)
		if dep.Kind.AnchoredOnPaymentIntent() {
			key = billing.PaymentIntentIdempotencyKey(dep.DepositID)
		}
		return billing.PurchaseOperation{DepositID: dep.DepositID, ProviderIdempotencyKey: key}, nil
	}
	return reader.ReadPurchaseOperationByDeposit(ctx, dep.DepositID)
}

type purchaseReader interface {
	ReadPurchaseOperationByDeposit(ctx context.Context, depositID string) (billing.PurchaseOperation, error)
}
