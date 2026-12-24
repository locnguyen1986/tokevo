package deposits

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

type verificationFailure struct {
	field string
	got   string
	want  string
}

func (v verificationFailure) String() string {
	return v.field + ": provider says " + v.got + ", deposit says " + v.want
}

func verify(dep billing.Deposit, facts billing.ProviderPaymentFacts, expectLivemode bool) []verificationFailure {
	var out []verificationFailure
	add := func(field, got, want string) { out = append(out, verificationFailure{field, got, want}) }

	if !facts.Paid {
		add("payment_status", "unpaid", "paid")
		return out
	}
	if facts.Provider != "" && dep.Provider != "" && facts.Provider != dep.Provider {
		add("provider", string(facts.Provider), string(dep.Provider))
	}
	if facts.DepositID != "" && facts.DepositID != dep.DepositID {
		add("metadata.deposit_id", facts.DepositID, dep.DepositID)
	}
	if facts.SubjectID != "" && facts.SubjectID != dep.SubjectID {
		add("metadata.billing_subject_id", facts.SubjectID, dep.SubjectID)
	}
	if facts.AmountTotalMinor != dep.Quote.GrossMinor {
		add("amount_total", strconv.FormatInt(facts.AmountTotalMinor, 10),
			strconv.FormatInt(dep.Quote.GrossMinor, 10))
	}
	if !strings.EqualFold(facts.Currency, dep.Quote.Currency) {
		add("currency", facts.Currency, dep.Quote.Currency)
	}
	if facts.Livemode != dep.Livemode {
		add("livemode", strconv.FormatBool(facts.Livemode), strconv.FormatBool(dep.Livemode))
	}
	if facts.Livemode != expectLivemode {
		add("livemode_band", strconv.FormatBool(facts.Livemode), strconv.FormatBool(expectLivemode))
	}
	if facts.AmountRefundedMinor > 0 {
		add("amount_refunded", strconv.FormatInt(facts.AmountRefundedMinor, 10), "0")
	}
	if facts.Disputed {
		add("disputed", "true", "false")
	}
	if facts.CheckoutSessionID != "" && dep.ProviderSessionID != "" &&
		facts.CheckoutSessionID != dep.ProviderSessionID {
		add("checkout_session_id", facts.CheckoutSessionID, dep.ProviderSessionID)
	}
	if facts.PaymentIntentID != "" && dep.ProviderPaymentID != "" &&
		facts.PaymentIntentID != dep.ProviderPaymentID {
		add("payment_intent_id", facts.PaymentIntentID, dep.ProviderPaymentID)
	}
	if facts.ChargeID != "" && dep.ProviderChargeID != "" &&
		facts.ChargeID != dep.ProviderChargeID {
		add("charge_id", facts.ChargeID, dep.ProviderChargeID)
	}
	if facts.BalanceTransactionID != "" && dep.ProviderSettlementID != "" &&
		facts.BalanceTransactionID != dep.ProviderSettlementID {
		add("balance_transaction_id", facts.BalanceTransactionID, dep.ProviderSettlementID)
	}
	if facts.CustomerID != "" && dep.ProviderCustomerID != "" &&
		facts.CustomerID != dep.ProviderCustomerID {
		add("customer_id", facts.CustomerID, dep.ProviderCustomerID)
	}
	return out
}

func onlyReversalDisagreements(failures []verificationFailure) bool {
	if len(failures) == 0 {
		return false
	}
	for _, f := range failures {
		switch f.field {
		case "amount_refunded", "disputed":
		default:
			return false
		}
	}
	return true
}

type CreditResult struct {
	Applied bool
	Deposit billing.Deposit
	Skipped bool
	Reason  string
}

func (s *Service) Credit(ctx context.Context, facts billing.ProviderPaymentFacts) (CreditResult, error) {
	if !facts.Provider.Valid() {
		return CreditResult{}, billing.ErrInvalidRequest("provider payment facts must name their provider")
	}
	dep, how, err := s.resolveDeposit(ctx, facts)
	if err != nil {
		return CreditResult{}, err
	}
	if perr := provenanceAgrees(dep, facts); perr != nil {
		return CreditResult{}, perr
	}
	if !facts.Paid {
		return CreditResult{Deposit: dep, Skipped: true,
			Reason: "the provider has not settled this payment yet"}, nil
	}
	if how == resolvedByMetadata {
		if aerr := s.metadataAttributionAllowed(dep, facts); aerr != nil {
			return CreditResult{}, aerr
		}
	}
	confirmed, cerr := s.confirmPayment(ctx, dep, facts.Source)
	if cerr != nil {
		return CreditResult{}, cerr
	}
	if !confirmed.Paid {
		if how == resolvedByMetadata {
			s.metrics.MetadataRecoveries.WithLabelValues("not_paid_on_reread").Inc()
		}
		return CreditResult{Deposit: dep, Skipped: true,
			Reason: "the configured provider account does not report this payment as settled"}, nil
	}
	if how == resolvedByMetadata {
		s.metrics.MetadataRecoveries.WithLabelValues("confirmed").Inc()
		log.Warn().
			Str("deposit_id", dep.DepositID).
			Str("source", facts.Source).
			Str("provider", string(dep.Provider)).
			Str("checkout_session_id", dep.ProviderSessionID).
			Msg("crediting a metadata-attributed payment after verifying its product binding and " +
				"re-reading the session this deposit owns through the configured provider account")
	}
	return s.creditDeposit(ctx, dep, confirmed)
}

func provenanceAgrees(dep billing.Deposit, facts billing.ProviderPaymentFacts) error {
	err := dep.ProvenanceConflict(facts)
	if err == nil {
		return nil
	}
	log.Error().
		Err(err).
		Str("deposit_id", dep.DepositID).
		Str("source", facts.Source).
		Msg("refusing provider facts that name a different provider object than the deposit is bound to")
	return err
}

func (s *Service) confirmPayment(
	ctx context.Context, dep billing.Deposit, source string,
) (billing.ProviderPaymentFacts, error) {
	facts, err := s.readAuthoritative(ctx, dep)
	if err != nil {
		return billing.ProviderPaymentFacts{}, err
	}
	if source != "" {
		facts.Source = source + "+account-confirmed"
	}
	return facts, nil
}

func (s *Service) readAuthoritative(ctx context.Context, dep billing.Deposit) (billing.ProviderPaymentFacts, error) {
	anchor := dep.Anchor()
	if anchor.Kind == billing.AnchorNone {
		return billing.ProviderPaymentFacts{}, billing.ErrUnconfirmablePayment(dep.DepositID,
			"no checkout session or payment intent is recorded for it, so there is no provider object to re-read")
	}
	provider, err := s.providerFor(dep)
	if err != nil {
		return billing.ProviderPaymentFacts{}, err
	}
	var facts billing.ProviderPaymentFacts
	switch anchor.Kind {
	case billing.AnchorSession:
		facts, err = provider.ReadPayment(ctx, anchor.ID)
	default:
		facts, err = provider.ReadPaymentIntent(ctx, anchor.ID)
	}
	if err != nil {
		return billing.ProviderPaymentFacts{}, err
	}
	if err := providerIdentity(provider, &facts.Provider, "a payment"); err != nil {
		return billing.ProviderPaymentFacts{}, err
	}
	return facts, nil
}

func (s *Service) metadataAttributionAllowed(dep billing.Deposit, facts billing.ProviderPaymentFacts) error {
	s.metrics.MetadataRecoveries.WithLabelValues("attempted").Inc()
	refuse := func(reason, label string) error {
		s.metrics.MetadataRecoveries.WithLabelValues(label).Inc()
		log.Error().
			Str("deposit_id", dep.DepositID).
			Str("source", facts.Source).
			Str("reason", reason).
			Msg("refusing to act on a metadata-only attribution: the provider object is not provably ours")
		return billing.ErrUnboundProviderObject(dep.DepositID, reason)
	}
	if !s.binder.Enabled() {
		return refuse("no deposit binding secret is configured, so a provider object that "+
			"carries no id of ours cannot be proved to belong to this product "+
			"(set TOKEVO_BILLING_DEPOSIT_BINDING_SECRETS)", "no_secret")
	}
	if facts.SubjectID == "" {
		return refuse("the object carries no billing subject", "no_subject")
	}
	if facts.SubjectID != dep.SubjectID {
		return refuse("the object names billing subject "+facts.SubjectID+
			", the deposit belongs to "+dep.SubjectID, "subject_mismatch")
	}
	if facts.DepositID != dep.DepositID {
		return refuse("the object names a different deposit", "deposit_mismatch")
	}
	if !s.binder.Verify(billing.BindingOf(dep), facts.Binding) {
		return refuse("the object carries no valid product binding for this deposit, "+
			"amount and quote version", "binding_invalid")
	}
	if !dep.HasProviderObject() {
		return refuse("this deposit has no recorded checkout session or payment intent, so a "+
			"metadata-only claim cannot be converged onto a provider object we created", "no_stored_session")
	}
	return nil
}

func (s *Service) creditDeposit(ctx context.Context, dep billing.Deposit, facts billing.ProviderPaymentFacts) (CreditResult, error) {
	provider, perr := s.providerFor(dep)
	if perr != nil {
		return CreditResult{}, perr
	}
	if failures := verify(dep, facts, provider.Livemode()); len(failures) > 0 {
		if len(failures) == 1 && failures[0].field == "payment_status" {
			s.metrics.VerificationRefused.WithLabelValues("payment_status").Inc()
			return CreditResult{Deposit: dep, Skipped: true,
				Reason: "the provider has not settled this payment yet"}, nil
		}
		if s.disputes != nil && onlyReversalDisagreements(failures) && dep.CreditedPrincipal.IsPositive() {
			note, rerr := s.reconcileChargeReversals(ctx, dep, facts)
			if rerr != nil {
				return CreditResult{}, rerr
			}
			s.metrics.VerificationRefused.WithLabelValues("reversal_reconciled").Inc()
			log.Warn().
				Str("deposit_id", dep.DepositID).
				Str("source", facts.Source).
				Str("reversals", note).
				Msg("a settled payment has been refunded or disputed since it was credited; " +
					"the reversal is accounted for and the replay is a no-op")
			final, ferr := s.store.ReadDeposit(ctx, dep.DepositID)
			if ferr != nil {
				return CreditResult{}, ferr
			}
			return CreditResult{Deposit: final, Skipped: true,
				Reason: "this payment was already credited and has since been reversed: " + note}, nil
		}
		reasons := make([]string, 0, len(failures))
		for _, f := range failures {
			s.metrics.VerificationRefused.WithLabelValues(f.field).Inc()
			reasons = append(reasons, f.String())
		}
		detail := strings.Join(reasons, "; ")
		log.Error().
			Str("deposit_id", dep.DepositID).
			Str("source", facts.Source).
			Str("disagreements", detail).
			Msg("refusing to credit a deposit whose provider payment disagrees with its quote")
		return CreditResult{}, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "the provider payment for deposit " + dep.DepositID +
				" disagrees with its quote (" + detail + ")",
			Rule: "B3-verify", Alert: billingcontract.AlertPage,
			Terminal: true,
		}
	}

	res, err := s.store.SettleDeposit(ctx, billing.SettleDepositCommand{
		DepositID: dep.DepositID,
		Verified:  facts,
	})
	if err != nil {
		return CreditResult{}, err
	}
	outcome := "credited"
	if res.Duplicate {
		outcome = "replayed"
	}
	s.metrics.DepositsCredited.WithLabelValues(outcome).Inc()
	log.Info().
		Str("deposit_id", dep.DepositID).
		Str("source", facts.Source).
		Str("outcome", outcome).
		Str("debt_repaid", res.DebtRepaid.String()).
		Str("spendable", res.Spendable.String()).
		Msg("deposit settlement command applied")
	return CreditResult{Applied: !res.Duplicate, Deposit: res.Deposit}, nil
}

type resolution int

const (
	resolvedByProviderID resolution = iota
	resolvedByMetadata
)

func (s *Service) resolveDeposit(ctx context.Context, facts billing.ProviderPaymentFacts) (billing.Deposit, resolution, error) {
	type lookup struct {
		name string
		id   string
		how  resolution
		fn   func(context.Context, string) (billing.Deposit, error)
	}
	byID := func(ctx context.Context, id string) (billing.Deposit, error) {
		return s.store.ReadDeposit(ctx, id)
	}
	provider := facts.Provider
	resolver, _ := s.store.(depositResolver)
	var candidates []lookup
	if resolver != nil && provider != "" {
		candidates = append(candidates,
			lookup{"checkout_session", facts.CheckoutSessionID, resolvedByProviderID,
				func(ctx context.Context, id string) (billing.Deposit, error) {
					return resolver.ReadDepositByCheckoutSession(ctx, provider, id)
				}},
			lookup{"payment_intent", facts.PaymentIntentID, resolvedByProviderID,
				func(ctx context.Context, id string) (billing.Deposit, error) {
					return resolver.ReadDepositByPaymentIntent(ctx, provider, id)
				}},
		)
	}
	if s.disputes != nil && provider != "" {
		candidates = append(candidates,
			lookup{"charge", facts.ChargeID, resolvedByProviderID,
				func(ctx context.Context, id string) (billing.Deposit, error) {
					return s.disputes.ReadDepositByCharge(ctx, provider, id)
				}})
	}
	candidates = append(candidates, lookup{"metadata", facts.DepositID, resolvedByMetadata, byID})

	var lastErr error
	for _, c := range candidates {
		if c.id == "" {
			continue
		}
		dep, err := c.fn(ctx, c.id)
		if err == nil {
			return dep, c.how, nil
		}
		pe := billing.AsProtocolError(err)
		if pe == nil || pe.Code != billing.CodeDepositNotFound {
			return billing.Deposit{}, c.how, err
		}
		lastErr = err
	}
	if lastErr != nil {
		return billing.Deposit{}, resolvedByMetadata, lastErr
	}
	return billing.Deposit{}, resolvedByMetadata, &billing.ProtocolError{
		Code: billing.CodeDepositNotFound, Status: http.StatusNotFound,
		Message: "the provider event carries no identifier that resolves to a deposit",
		NoStore: true,
	}
}

type depositResolver interface {
	ReadDepositByCheckoutSession(ctx context.Context, provider billing.ProviderName, sessionID string) (billing.Deposit, error)
	ReadDepositByPaymentIntent(ctx context.Context, provider billing.ProviderName, intentID string) (billing.Deposit, error)
}

func (s *Service) Reconcile(ctx context.Context, dep billing.Deposit) (billing.Deposit, error) {
	if !dep.HasProviderObject() && !dep.Nonterminal() {
		return dep, nil
	}
	if !dep.HasProviderObject() {
		return s.redriveCheckout(ctx, dep)
	}
	return s.reconcileExisting(ctx, dep)
}

func (s *Service) reconcileExisting(ctx context.Context, dep billing.Deposit) (billing.Deposit, error) {
	if !dep.HasProviderObject() {
		return dep, billing.ErrUnconfirmablePayment(dep.DepositID,
			"this deposit has no recorded checkout session or payment intent, so there is no provider "+
				"object to re-read; an event that asserts a payment must never be allowed to create one")
	}
	facts, err := s.readAuthoritative(ctx, dep)
	if err != nil {
		return dep, err
	}
	if parked, perr := s.parkAmbiguousConfirm(ctx, dep, facts); perr != nil {
		return parked, perr
	}
	facts = s.abandonStaleIntent(ctx, dep, facts)
	if facts.Paid {
		res, cerr := s.creditDeposit(ctx, dep, facts)
		if cerr != nil {
			return dep, cerr
		}
		if !res.Skipped {
			return res.Deposit, nil
		}
	}
	status := statusFromFacts(facts)
	if status == billing.PaymentSucceeded {
		log.Warn().Str("deposit_id", dep.DepositID).Str("source", facts.Source).
			Msg("reconcile reached the status branch with a settled payment; leaving the deposit alone")
		return dep, nil
	}
	updated, err := s.store.AdvanceDeposit(ctx, billing.AdvanceDepositCommand{
		DepositID:          dep.DepositID,
		To:                 status,
		ProviderSessionID:  facts.CheckoutSessionID,
		ProviderPaymentID:  facts.PaymentIntentID,
		ProviderCustomerID: facts.CustomerID,
		ClearPark:          dep.Parked() && status.IsTerminal(),
		Now:                s.now(),
	})
	if err != nil {
		pe := billing.AsProtocolError(err)
		if pe != nil && pe.Code == billing.CodeDepositTerminal {
			return updated, nil
		}
		return dep, err
	}
	return updated, nil
}

const confirmInFlightGrace = 5 * time.Minute

func (s *Service) parkAmbiguousConfirm(ctx context.Context, dep billing.Deposit, facts billing.ProviderPaymentFacts) (billing.Deposit, error) {
	if dep.Parked() || facts.Paid || !dep.AnchoredOnPaymentIntent() || dep.ProviderPaymentID == "" {
		return dep, nil
	}
	if dep.PaymentStatus.IsTerminal() {
		return dep, nil
	}
	if statusFromFacts(facts) != billing.PaymentCheckoutCreated {
		return dep, nil
	}
	provider, perr := s.providerFor(dep)
	if perr != nil {
		return dep, nil
	}
	if !provider.Capabilities().SeparateConfirm {
		return dep, nil
	}
	op, oerr := s.purchaseOperationFor(ctx, dep)
	if oerr != nil || len(op.ProviderConfirmRequest) == 0 {
		return dep, nil
	}
	if op.UpdatedAge < confirmInFlightGrace {
		return dep, nil
	}
	if provider.IdempotencyPolicy().ReDriveAllowed(s.now().Sub(dep.CreatedAt)) {
		return dep, nil
	}
	reason := "confirm_ambiguous: a saved-card confirm was sent for payment intent " + dep.ProviderPaymentID +
		" and its outcome was never recorded; the provider still reports the intent awaiting a payment method, " +
		"and its idempotency retention is undocumented, so it is not re-confirmed automatically"
	refusal := &billing.ProtocolError{
		Code: billing.CodeOperatorReview, Status: http.StatusConflict,
		Message: "deposit " + dep.DepositID + " has a confirm of unknown outcome on payment intent " +
			dep.ProviderPaymentID + "; it is parked rather than re-confirmed (MP-15). " +
			"POST /internal/v1/ops/deposits/" + dep.DepositID + "/reconcile re-reads it: a settled intent " +
			"credits, an unconfirmed one is cancelled after the checkout TTL",
		Rule: "MP-15-confirm-ambiguous", Alert: billingcontract.AlertPage, Terminal: true,
	}
	return s.park(ctx, dep, reason, refusal)
}

func statusFromFacts(facts billing.ProviderPaymentFacts) billing.PaymentStatus {
	if facts.Paid {
		return billing.PaymentSucceeded
	}
	if facts.Status.Valid() {
		return facts.Status
	}
	if facts.PaymentIntentID == "" && facts.CheckoutSessionID != "" {
		return billing.PaymentCheckoutCreated
	}
	return billing.PaymentProcessing
}

func (s *Service) AgeAlert(kind string, count int, oldest time.Duration, threshold time.Duration) {
	switch kind {
	case "deposit":
		s.metrics.NonterminalDeposits.Set(float64(count))
		s.metrics.OldestNonterminalAgeSeconds.Set(oldest.Seconds())
	case "inbox":
		s.metrics.StuckInboxEvents.Set(float64(count))
	}
	if oldest >= threshold && count > 0 {
		log.Error().
			Str("kind", kind).
			Int("count", count).
			Dur("oldest_age", oldest).
			Dur("threshold", threshold).
			Msg("billing has unresolved provider state older than the alert threshold")
	}
}
