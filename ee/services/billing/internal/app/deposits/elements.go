package deposits

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func (s *Service) resolveKind(
	ctx context.Context, req CreateRequest,
) (billing.DepositKind, string, billing.PaymentProvider, error) {
	if req.Kind == billing.DepositKindAutoTopup {
		if req.PaymentMethodID == "" {
			return "", "", nil, billing.ErrInternal("an auto top-up deposit needs a saved payment method", nil)
		}
		card, err := s.resolveOwnedCard(ctx, req.SubjectID, req.PaymentMethodID)
		if err != nil {
			return "", "", nil, err
		}
		if req.Provider != "" && req.Provider != card.Provider {
			return "", "", nil, billing.ErrInvalidRequest("auto top-up names provider " + string(req.Provider) +
				" but the wallet's card lives at " + string(card.Provider))
		}
		provider, err := s.providerNamed(card.Provider)
		if err != nil {
			return "", "", nil, err
		}
		return billing.DepositKindAutoTopup, card.ProviderPaymentMethodID, provider, nil
	}
	if req.Kind != "" && req.Kind != billing.DepositKindCheckout && req.Kind != billing.DepositKindElements {
		return "", "", nil, billing.ErrInvalidRequest("unknown deposit kind " + string(req.Kind))
	}
	if req.Provider != "" {
		return "", "", nil, billing.ErrInvalidRequest("a purchase request does not choose its payment provider")
	}
	mode := s.cfg.CardEntry
	if raw := strings.TrimSpace(req.Mode); raw != "" {
		m, ok := billing.ParseCardEntryMode(raw)
		if !ok {
			return "", "", nil, billing.ErrInvalidRequest("mode must be \"elements\" or \"checkout\"")
		}
		mode = m
	}
	if mode == billing.CardEntryCheckout {
		if req.PaymentMethodID != "" || req.SavePaymentMethod {
			return "", "", nil, billing.ErrInvalidRequest(
				"payment_method_id and save_payment_method are elements-mode fields; a hosted checkout " +
					"collects its own card")
		}
		provider, err := s.defaultProvider()
		if err != nil {
			return "", "", nil, err
		}
		if !provider.Capabilities().ServerMintedCheckoutURL {
			if err := s.assertClientConfigured(provider); err != nil {
				return "", "", nil, err
			}
		}
		return billing.DepositKindCheckout, "", provider, nil
	}
	if req.PaymentMethodID == "" {
		provider, err := s.defaultProvider()
		if err != nil {
			return "", "", nil, err
		}
		if err := s.assertClientConfigured(provider); err != nil {
			return "", "", nil, err
		}
		if req.SavePaymentMethod && !provider.Capabilities().SaveCardDuringPayment {
			return "", "", nil, billing.ErrInvalidRequest(
				"save_payment_method is not supported for payment provider " + string(provider.Name()) +
					"; save the card through the setup flow instead")
		}
		return billing.DepositKindElements, "", provider, nil
	}
	if req.SavePaymentMethod {
		return "", "", nil, billing.ErrInvalidRequest(
			"save_payment_method cannot be combined with a saved payment_method_id")
	}
	card, err := s.resolveOwnedCard(ctx, req.SubjectID, req.PaymentMethodID)
	if err != nil {
		return "", "", nil, err
	}
	provider, err := s.providerNamed(card.Provider)
	if err != nil {
		return "", "", nil, err
	}
	if err := s.assertClientConfigured(provider); err != nil {
		return "", "", nil, err
	}
	return billing.DepositKindElements, card.ProviderPaymentMethodID, provider, nil
}

func (s *Service) assertClientConfigured(provider billing.PaymentProvider) error {
	if s.cfg.ClientConfigured == nil || !s.cfg.ClientConfigured(provider.Name()) {
		return billing.ErrCardEntryUnavailable()
	}
	return nil
}

func (s *Service) assertCardUsable(ctx context.Context, provider billing.PaymentProvider, providerCardID string) error {
	if providerCardID == "" || !provider.Capabilities().PausableCards {
		return nil
	}
	card, err := provider.ReadPaymentMethod(ctx, providerCardID)
	if err != nil {
		return err
	}
	if !card.Usable {
		return billing.ErrCardUnusable(providerCardID)
	}
	return nil
}

func (s *Service) resolveOwnedCard(
	ctx context.Context, subjectID, id string,
) (billing.PaymentMethod, error) {
	if s.paymentMethods == nil {
		return billing.PaymentMethod{}, billing.ErrPaymentMethodNotFound(id)
	}
	cards, err := s.paymentMethods.ListPaymentMethods(ctx, subjectID)
	if err != nil {
		return billing.PaymentMethod{}, err
	}
	var matches []billing.PaymentMethod
	for _, c := range cards {
		if c.PaymentMethodID == id {
			matches = []billing.PaymentMethod{c}
			break
		}
		if c.ProviderPaymentMethodID != "" && c.ProviderPaymentMethodID == id {
			matches = append(matches, c)
		}
	}
	if len(matches) > 1 {
		return billing.PaymentMethod{}, billing.ErrInvalidRequest("payment method " + id +
			" is ambiguous: more than one saved card carries that provider id; use the card's payment_method_id")
	}
	if len(matches) == 1 && matches[0].ProviderPaymentMethodID != "" {
		return matches[0], nil
	}
	return billing.PaymentMethod{}, billing.ErrPaymentMethodNotFound(id)
}

func (s *Service) createIntentDeposit(
	ctx context.Context, req CreateRequest, provider billing.PaymentProvider, kind billing.DepositKind,
	key, currency string, schedule billing.FeeSchedule, principalMinor int64, quote billing.FeeQuote, now time.Time,
) (CreateResponse, error) {
	if err := s.assertCardUsable(ctx, provider, strings.TrimSpace(req.PaymentMethodID)); err != nil {
		return CreateResponse{}, err
	}
	depositID := uuid.NewString()
	in := billing.CreatePaymentIntentInput{
		DepositID:      depositID,
		SubjectID:      req.SubjectID,
		GrossMinor:     quote.GrossMinor,
		Currency:       quote.Currency,
		PrincipalMinor: quote.PrincipalMinor,
		FeeMinor:       quote.FeeMinor,
		Description:    checkoutDescription,
		IdempotencyKey: billing.PaymentIntentIdempotencyKey(depositID),
		Binding: s.binder.Sign(billing.DepositBinding{
			DepositID:    depositID,
			SubjectID:    req.SubjectID,
			GrossMinor:   quote.GrossMinor,
			QuoteVersion: quote.ScheduleID,
		}),
		PaymentMethodID:  strings.TrimSpace(req.PaymentMethodID),
		SaveForFutureUse: req.SavePaymentMethod,
		OffSession:       req.OffSession,
		CustomerEmail:    strings.TrimSpace(req.PrincipalEmail),
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return CreateResponse{}, billing.ErrInternal("encode the provider request", err)
	}
	claimed, err := s.store.CreatePurchase(ctx, billing.CreatePurchaseCommand{
		SubjectID:   req.SubjectID,
		ClientOpKey: key,
		RequestHash: billing.HashPurchaseRequestTerms(billing.PurchaseRequestTerms{
			Currency:          currency,
			PrincipalMinor:    principalMinor,
			Kind:              kind,
			PaymentMethodID:   in.PaymentMethodID,
			SavePaymentMethod: in.SaveForFutureUse,
			OffSession:        in.OffSession,
		}),
		DepositID:                  depositID,
		Provider:                   provider.Name(),
		ProviderIdempotencyKey:     in.IdempotencyKey,
		ProviderIdempotencyKeySent: sentKeyFor(provider, in.IdempotencyKey),
		ProviderRequest:            raw,
		Kind:                       kind,
		Quote:                      quote,
		ReviewedQuoteID:            req.ReviewedQuoteID,
		Livemode:                   provider.Livemode(),
		CreditExpiresAt:            s.creditExpiry(now),
		CreditRefundableUntil:      ptrTime(now.Add(s.cfg.RefundWindow)),
		Now:                        now,
	})
	if err != nil {
		return CreateResponse{}, err
	}
	if claimed.Replayed {
		return s.replayResponse(ctx, claimed)
	}
	pi, dep, err := s.startPaymentIntent(ctx, claimed)
	if err != nil {
		return CreateResponse{}, err
	}
	out := intentCreateResponse(dep, pi, schedule.MinorUnitScale)
	body, merr := json.Marshal(out) //nolint:gosec // G117: the stored purchase response keeps the Stripe client_secret so a replay can resume the browser confirmation; it is a one-intent capability, not an account credential
	if merr != nil {
		return CreateResponse{}, billing.ErrInternal("encode purchase response", merr)
	}
	if serr := s.store.StampPurchaseResponse(ctx, claimed.Operation.ID, body); serr != nil {
		log.Warn().Err(serr).Str("deposit_id", depositID).
			Msg("could not store the purchase response; a replay will be answered from the deposit row")
	}
	return out, nil
}

func intentCreateResponse(dep billing.Deposit, pi billing.PaymentIntent, scale int) CreateResponse {
	return CreateResponse{
		DepositID:       dep.DepositID,
		Status:          string(dep.PaymentStatus),
		Provider:        string(dep.Provider),
		Quote:           quoteToDTO(dep.Quote, scale),
		DepositKind:     string(dep.Kind),
		PaymentIntentID: pi.ID,
		ClientSecret:    pi.ClientSecret,
		RequiresAction:  pi.RequiresAction(),
		FailureCode:     dep.FailureCode,
		FailureMessage:  dep.FailureMessage,
	}
}

func (s *Service) startPaymentIntent(ctx context.Context, claimed billing.PurchaseResult) (billing.PaymentIntent, billing.Deposit, error) {
	dep := claimed.Deposit
	provider, err := s.providerFor(dep)
	if err != nil {
		return billing.PaymentIntent{}, dep, err
	}
	in, err := persistedPaymentIntentInput(claimed.Operation)
	if err != nil {
		return billing.PaymentIntent{}, dep, err
	}
	customerID, err := s.bindCustomer(ctx, provider, dep.SubjectID, dep.WalletID, in.CustomerEmail)
	if err != nil {
		return billing.PaymentIntent{}, dep, err
	}
	in.CustomerID = customerID
	separateConfirm := provider.Capabilities().SeparateConfirm && in.PaymentMethodID != ""
	confirms, hasConfirms := s.store.(confirmRequestStore)
	if separateConfirm && !hasConfirms {
		return billing.PaymentIntent{}, dep, &billing.ProtocolError{
			Code: billing.CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
			Message: "payment provider " + string(provider.Name()) + " confirms a saved-card charge in a " +
				"second call, and this store cannot persist the confirm request that makes a crash " +
				"between the two recoverable",
			Rule: "MP-15", Alert: billingcontract.AlertPage, Retryable: true,
		}
	}
	pi, err := provider.CreatePaymentIntent(ctx, in)
	if err != nil {
		return billing.PaymentIntent{}, dep, err
	}
	if pi.AmountMinor != dep.Quote.GrossMinor ||
		!strings.EqualFold(pi.Currency, dep.Quote.Currency) ||
		pi.Livemode != dep.Livemode ||
		(pi.Provider != "" && pi.Provider != dep.Provider) {
		return billing.PaymentIntent{}, dep, billing.ErrInternal(
			"the provider created a payment intent that disagrees with the quote for deposit "+
				dep.DepositID, nil)
	}
	if separateConfirm && !pi.Declined {
		pi, err = s.confirmSeparately(ctx, provider, confirms, claimed, in, customerID, pi)
		if err != nil {
			return billing.PaymentIntent{}, dep, err
		}
	}

	cmd := billing.AdvanceDepositCommand{
		DepositID:          dep.DepositID,
		ProviderCustomerID: customerID,
		ProviderPaymentID:  pi.ID,
		Now:                s.now(),
	}
	switch {
	case pi.Declined:
		cmd.To = billing.PaymentFailed
		cmd.FailureCode = pi.FailureCode
		cmd.FailureMessage = pi.FailureMessage
	default:
		cmd.To = pi.PaymentStatus()
		if cmd.To == billing.PaymentSucceeded {
			cmd.To = billing.PaymentProcessing
		}
	}
	updated, err := s.store.AdvanceDeposit(ctx, cmd)
	if err != nil {
		pe := billing.AsProtocolError(err)
		if pe == nil || pe.Code != billing.CodeDepositTerminal {
			return billing.PaymentIntent{}, dep, err
		}
		log.Info().Str("deposit_id", dep.DepositID).
			Msg("payment intent recorded after the payment already advanced the deposit")
		updated = dep
		if fresh, rerr := s.store.ReadDeposit(ctx, dep.DepositID); rerr != nil {
			log.Warn().Err(rerr).Str("deposit_id", dep.DepositID).
				Msg("could not re-read the deposit the webhook advanced; answering with the claimed row")
		} else {
			updated = fresh
		}
	}
	if pi.Declined {
		log.Warn().Str("deposit_id", dep.DepositID).Str("failure_code", pi.FailureCode).
			Str("kind", string(dep.Kind)).Msg("the provider declined the card; the deposit is FAILED")
		return pi, updated, nil
	}
	if pi.Succeeded() {
		if credited, cerr := s.reconcileExisting(ctx, updated); cerr != nil {
			log.Warn().Err(cerr).Str("deposit_id", dep.DepositID).
				Msg("the payment intent settled but the immediate credit failed; the webhook and the sweep still will")
		} else {
			updated = credited
		}
	}
	return pi, updated, nil
}

type confirmRequestStore interface {
	PersistConfirmRequest(ctx context.Context, purchaseOperationID string, request []byte, keySent string) error
}

func (s *Service) confirmSeparately(
	ctx context.Context, provider billing.PaymentProvider, confirms confirmRequestStore,
	claimed billing.PurchaseResult, in billing.CreatePaymentIntentInput, customerID string,
	created billing.PaymentIntent,
) (billing.PaymentIntent, error) {
	dep := claimed.Deposit
	confirm := billing.ConfirmPaymentIntentInput{
		DepositID:       dep.DepositID,
		PaymentIntentID: created.ID,
		PaymentMethodID: in.PaymentMethodID,
		OffSession:      in.OffSession,
		IdempotencyKey:  billing.ConfirmIdempotencyKey(dep.DepositID),
	}
	body, err := json.Marshal(confirm)
	if err != nil {
		return billing.PaymentIntent{}, billing.ErrInternal("encode the confirm request", err)
	}
	if err := confirms.PersistConfirmRequest(ctx, claimed.Operation.ID, body,
		sentKeyFor(provider, confirm.IdempotencyKey)); err != nil {
		return billing.PaymentIntent{}, err
	}
	if _, err := s.store.AdvanceDeposit(ctx, billing.AdvanceDepositCommand{
		DepositID:          dep.DepositID,
		To:                 billing.PaymentCheckoutCreated,
		ProviderCustomerID: customerID,
		ProviderPaymentID:  created.ID,
		Now:                s.now(),
	}); err != nil {
		pe := billing.AsProtocolError(err)
		if pe == nil || pe.Code != billing.CodeDepositTerminal {
			return billing.PaymentIntent{}, err
		}
		fresh, rerr := s.store.ReadDeposit(ctx, dep.DepositID)
		if rerr != nil {
			return billing.PaymentIntent{}, rerr
		}
		if fresh.PaymentStatus != billing.PaymentCheckoutCreated || fresh.ProviderPaymentID != created.ID {
			log.Warn().Str("deposit_id", dep.DepositID).Str("payment_status", string(fresh.PaymentStatus)).
				Str("bound_payment_id", fresh.ProviderPaymentID).
				Msg("the deposit moved before its saved-card confirm was sent; the confirm is NOT sent")
			return created, nil
		}
	}
	confirmed, err := provider.ConfirmPaymentIntent(ctx, confirm)
	if err != nil {
		return billing.PaymentIntent{}, err
	}
	if err := providerIdentity(provider, &confirmed.Provider, "a confirmed payment intent"); err != nil {
		return billing.PaymentIntent{}, err
	}
	if confirmed.ID != created.ID {
		return billing.PaymentIntent{}, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "confirming payment intent " + created.ID + " answered intent " + confirmed.ID,
			Rule:    "MP-15", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	if confirmed.ClientSecret == "" {
		confirmed.ClientSecret = created.ClientSecret
	}
	return confirmed, nil
}

func sentKeyFor(provider billing.PaymentProvider, key string) string {
	if d, ok := provider.(interface{ DerivedIdempotencyKey(string) string }); ok {
		if sent := d.DerivedIdempotencyKey(key); sent != key {
			return sent
		}
	}
	return ""
}

func persistedPaymentIntentInput(op billing.PurchaseOperation) (billing.CreatePaymentIntentInput, error) {
	if len(op.ProviderRequest) == 0 {
		return billing.CreatePaymentIntentInput{}, &billing.ProtocolError{
			Code: billing.CodeOperatorReview, Status: http.StatusConflict,
			Message: "deposit " + op.DepositID + " has no persisted provider request, so a re-drive " +
				"could not present the provider a byte-identical body under the same idempotency key",
			Rule: "B3-redrive-body", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	var in billing.CreatePaymentIntentInput
	if err := json.Unmarshal(op.ProviderRequest, &in); err != nil {
		return billing.CreatePaymentIntentInput{}, billing.ErrInternal(
			"decode the persisted provider request for deposit "+op.DepositID, err)
	}
	return in, nil
}

func (s *Service) abandonStaleIntent(ctx context.Context, dep billing.Deposit, facts billing.ProviderPaymentFacts) billing.ProviderPaymentFacts {
	if !dep.AnchoredOnPaymentIntent() || facts.Paid {
		return facts
	}
	switch facts.Status {
	case billing.PaymentCheckoutCreated, billing.PaymentRequiresAction:
	default:
		return facts
	}
	if s.now().Sub(dep.CreatedAt) < s.cfg.CheckoutSessionTTL {
		return facts
	}
	provider, perr := s.providerFor(dep)
	if perr != nil {
		log.Warn().Err(perr).Str("deposit_id", dep.DepositID).
			Msg("could not resolve the provider to cancel an abandoned payment intent")
		return facts
	}
	cancelled, err := provider.CancelPaymentIntent(ctx, dep.ProviderPaymentID)
	if err != nil {
		log.Warn().Err(err).Str("deposit_id", dep.DepositID).
			Msg("could not cancel an abandoned payment intent; the sweep will try again")
		return facts
	}
	log.Info().Str("deposit_id", dep.DepositID).Str("payment_intent_id", dep.ProviderPaymentID).
		Dur("age", s.now().Sub(dep.CreatedAt)).
		Msg("cancelled an abandoned payment intent at the provider")
	return cancelled
}
