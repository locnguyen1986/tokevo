package deposits

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func paymentMethodPortMissing() error {
	return &billing.ProtocolError{
		Code: billing.CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
		Message: "saved cards need the payment-method port, which this store does not implement",
		Rule:    "P2-wiring", Alert: billingcontract.AlertPage, Retryable: true,
	}
}

type SetupIntentResponse struct {
	SetupIntentID string `json:"setup_intent_id"`
	ClientSecret  string `json:"client_secret"`
	Provider      string `json:"provider"`
	CustomerID    string `json:"customer_id,omitempty"`
	Replayed      bool   `json:"replayed"`
}

func (s *Service) CreateSetupIntent(ctx context.Context, subjectID, clientOpKey, email string) (SetupIntentResponse, error) {
	if s.paymentMethods == nil {
		return SetupIntentResponse{}, paymentMethodPortMissing()
	}
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return SetupIntentResponse{}, err
	}
	key := strings.TrimSpace(clientOpKey)
	if key == "" {
		return SetupIntentResponse{}, billing.ErrInvalidRequest(
			"client_operation_key is required: without it a retried request is indistinguishable from a second setup")
	}
	if len(key) > 255 {
		return SetupIntentResponse{}, billing.ErrInvalidRequest("client_operation_key must be at most 255 characters")
	}
	wallet, err := s.walletOf(ctx, subjectID)
	if err != nil {
		return SetupIntentResponse{}, err
	}
	provider, err := s.defaultProvider()
	if err != nil {
		return SetupIntentResponse{}, err
	}
	claim, replayed, err := s.paymentMethods.ClaimSetupIntent(ctx, subjectID, key, provider.Name(),
		billing.SetupIntentIdempotencyKey(wallet.WalletID, key), s.now())
	if err != nil {
		return SetupIntentResponse{}, err
	}
	if claim.Provider != "" && claim.Provider != provider.Name() {
		if provider, err = s.providerNamed(claim.Provider); err != nil {
			return SetupIntentResponse{}, err
		}
	}
	if claim.SetupIntentID != "" {
		si, rerr := provider.ReadSetupIntent(ctx, claim.SetupIntentID)
		if rerr != nil {
			return SetupIntentResponse{}, rerr
		}
		return SetupIntentResponse{SetupIntentID: si.ID, ClientSecret: si.ClientSecret, CustomerID: si.CustomerID,
			Provider: string(provider.Name()), Replayed: true}, nil
	}
	if claim.Closed(provider.IdempotencyPolicy(), s.now()) {
		return SetupIntentResponse{}, billing.ErrSetupClosed(key)
	}
	customerID, err := s.bindCustomer(ctx, provider, subjectID, claim.WalletID, strings.TrimSpace(email))
	if err != nil {
		return SetupIntentResponse{}, err
	}
	in := billing.CreateSetupIntentInput{
		WalletID:       claim.WalletID,
		SubjectID:      subjectID,
		CustomerID:     customerID,
		IdempotencyKey: claim.ProviderIdempotencyKey,
	}
	if len(claim.ProviderRequest) > 0 {
		if uerr := json.Unmarshal(claim.ProviderRequest, &in); uerr != nil {
			return SetupIntentResponse{}, billing.ErrInternal("decode the persisted setup request", uerr)
		}
	} else {
		body, merr := json.Marshal(in)
		if merr != nil {
			return SetupIntentResponse{}, billing.ErrInternal("encode the setup request", merr)
		}
		if perr := s.paymentMethods.PersistSetupRequest(ctx, subjectID, key, body,
			sentKeyFor(provider, in.IdempotencyKey)); perr != nil {
			return SetupIntentResponse{}, perr
		}
	}
	if claim.Attempts > 0 {
		if lookup, ok := provider.(setupLookup); ok {
			found, ok, lerr := lookup.LookupSetup(ctx, customerID, claim.ProviderIdempotencyKey)
			if lerr != nil {
				return SetupIntentResponse{}, lerr
			}
			if ok && found.ID != "" {
				if serr := s.paymentMethods.StampSetupIntent(ctx, subjectID, key, found.ID); serr != nil {
					return SetupIntentResponse{}, serr
				}
				return SetupIntentResponse{SetupIntentID: found.ID, ClientSecret: found.ClientSecret, CustomerID: found.CustomerID,
					Provider: string(provider.Name()), Replayed: true}, nil
			}
		}
	}
	if _, aerr := s.paymentMethods.RecordSetupAttempt(ctx, subjectID, key); aerr != nil {
		return SetupIntentResponse{}, aerr
	}
	si, err := provider.CreateSetupIntent(ctx, in)
	if err != nil {
		return SetupIntentResponse{}, err
	}
	if serr := s.paymentMethods.StampSetupIntent(ctx, subjectID, key, si.ID); serr != nil {
		log.Warn().Err(serr).Str("billing_subject_id", subjectID).
			Msg("could not record the setup intent id; a replay will re-present the idempotency key")
	}
	return SetupIntentResponse{SetupIntentID: si.ID, ClientSecret: si.ClientSecret, CustomerID: si.CustomerID,
		Provider: string(provider.Name()), Replayed: replayed}, nil
}

type setupLookup interface {
	LookupSetup(ctx context.Context, customerID, idempotencyKey string) (billing.SetupIntent, bool, error)
}

func (s *Service) ListPaymentMethods(ctx context.Context, subjectID string) ([]billing.PaymentMethod, error) {
	if s.paymentMethods == nil {
		return nil, paymentMethodPortMissing()
	}
	customers, err := s.customersOf(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	if len(customers) == 0 {
		return []billing.PaymentMethod{}, nil
	}
	known, err := s.paymentMethods.ListPaymentMethods(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	var (
		attached  []billing.PaymentMethod
		asked     int
		firstErr  error
		anyFailed bool
	)
	names := make([]billing.ProviderName, 0, len(customers))
	for name := range customers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		customerID := customers[name]
		if customerID == "" {
			continue
		}
		provider, perr := s.providerNamed(name)
		if perr != nil {
			anyFailed = true
			if firstErr == nil {
				firstErr = perr
			}
			log.Warn().Err(perr).Str("billing_subject_id", subjectID).Str("provider", string(name)).
				Msg("skipping a provider's card reconciliation; its cards are left as they were")
			continue
		}
		knownIDs := make([]string, 0, len(known))
		for _, k := range known {
			if k.Provider == name {
				knownIDs = append(knownIDs, k.ProviderPaymentMethodID)
			}
		}
		cards, lerr := provider.ListPaymentMethods(ctx, customerID)
		if lerr != nil {
			anyFailed = true
			if firstErr == nil {
				firstErr = lerr
			}
			log.Warn().Err(lerr).Str("billing_subject_id", subjectID).Str("provider", string(name)).
				Msg("a provider's card listing failed; its cards are left as they were")
			continue
		}
		for i := range cards {
			if err := providerIdentity(provider, &cards[i].Provider, "a saved card"); err != nil {
				return nil, err
			}
		}
		out, rerr := s.paymentMethods.ReconcilePaymentMethods(ctx, subjectID, name, cards, knownIDs, s.now())
		if rerr != nil {
			return nil, rerr
		}
		attached = out
		asked++
	}
	if anyFailed {
		return nil, firstErr
	}
	if asked == 0 {
		return s.paymentMethods.ListPaymentMethods(ctx, subjectID)
	}
	return attached, nil
}

func (s *Service) SetDefaultPaymentMethod(ctx context.Context, subjectID, paymentMethodID string) (billing.PaymentMethod, error) {
	if s.paymentMethods == nil {
		return billing.PaymentMethod{}, paymentMethodPortMissing()
	}
	pm, err := s.paymentMethods.ReadPaymentMethod(ctx, subjectID, paymentMethodID)
	if err != nil {
		return billing.PaymentMethod{}, err
	}
	if !pm.Attached() {
		return billing.PaymentMethod{}, billing.ErrSelfServeConflict("payment method " + paymentMethodID + " is detached")
	}
	if err := s.mirrorProviderDefault(ctx, subjectID, pm); err != nil {
		return billing.PaymentMethod{}, err
	}
	return s.paymentMethods.SetDefaultPaymentMethod(ctx, subjectID, paymentMethodID, s.now())
}

func (s *Service) mirrorProviderDefault(ctx context.Context, subjectID string, pm billing.PaymentMethod) error {
	provider, err := s.providerNamed(pm.Provider)
	if err != nil {
		return err
	}
	if !provider.Capabilities().ProviderDefaultCard {
		return nil
	}
	customers, err := s.customersOf(ctx, subjectID)
	if err != nil {
		return err
	}
	customerID := customers[pm.Provider]
	if customerID == "" {
		return nil
	}
	return provider.SetCustomerDefaultPaymentMethod(ctx, customerID, pm.ProviderPaymentMethodID)
}

func (s *Service) DetachPaymentMethod(ctx context.Context, subjectID, paymentMethodID string) (billing.DetachResult, error) {
	if s.paymentMethods == nil {
		return billing.DetachResult{}, paymentMethodPortMissing()
	}
	pm, err := s.paymentMethods.ReadPaymentMethod(ctx, subjectID, paymentMethodID)
	if err != nil {
		return billing.DetachResult{}, err
	}
	if !pm.Attached() {
		return billing.DetachResult{Detached: pm}, nil
	}
	if s.autoTopup != nil {
		policy, perr := s.autoTopup.ReadAutoTopup(ctx, subjectID)
		if perr != nil {
			return billing.DetachResult{}, perr
		}
		cards, lerr := s.paymentMethods.ListPaymentMethods(ctx, subjectID)
		if lerr != nil {
			return billing.DetachResult{}, lerr
		}
		if policy.Enabled && len(cards) <= 1 {
			return billing.DetachResult{}, billing.ErrSelfServeConflict(
				"this is the only saved card and auto top-up is enabled; disable auto top-up " +
					"or add another card before removing it")
		}
	}
	provider, err := s.providerNamed(pm.Provider)
	if err != nil {
		return billing.DetachResult{}, err
	}
	res, err := s.paymentMethods.DetachPaymentMethod(ctx, subjectID, paymentMethodID, s.now(),
		func(ctx context.Context, providerPaymentMethodID string) error {
			ctx, cancel := context.WithTimeout(ctx, providerDetachTimeout)
			defer cancel()
			return provider.DetachPaymentMethod(ctx, providerPaymentMethodID)
		})
	if err != nil {
		return billing.DetachResult{}, err
	}
	if res.PromotedDefault != nil {
		if perr := s.mirrorProviderDefault(ctx, subjectID, *res.PromotedDefault); perr != nil {
			log.Warn().Err(perr).Str("billing_subject_id", subjectID).
				Msg("could not mirror the promoted default card onto the provider customer")
		}
	}
	return res, nil
}

const providerDetachTimeout = 10 * time.Second

type providerCustomerReader interface {
	ReadProviderCustomers(ctx context.Context, subjectID string) (map[billing.ProviderName]string, error)
}

func (s *Service) customersOf(ctx context.Context, subjectID string) (map[billing.ProviderName]string, error) {
	if r, ok := s.store.(providerCustomerReader); ok {
		return r.ReadProviderCustomers(ctx, subjectID)
	}
	w, err := s.walletOf(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	out := map[billing.ProviderName]string{}
	if w.StripeCustomerID != "" {
		out[billing.ProviderStripe] = w.StripeCustomerID
	}
	return out, nil
}

func (s *Service) walletOf(ctx context.Context, subjectID string) (billing.Wallet, error) {
	reader, ok := s.store.(interface {
		ReadWallet(context.Context, string) (billing.Wallet, error)
	})
	if !ok {
		return billing.Wallet{}, billing.ErrInternal("the deposit store cannot read wallets", nil)
	}
	return reader.ReadWallet(ctx, subjectID)
}

func (s *Service) handlePaymentMethodEvent(
	ctx context.Context, provider billing.PaymentProvider, ev billing.PaymentEvent, class billing.EventClassification,
) error {
	if s.paymentMethods == nil {
		return &billing.ProtocolError{
			Code: billing.CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
			Message: "event " + ev.ProviderEventID + " (" + ev.EventType + ") needs the payment-method " +
				"port, which this store does not implement",
			Rule: "P2-wiring", Alert: billingcontract.AlertPage, Retryable: true,
		}
	}
	switch class.PaymentMethodAction {
	case billing.PaymentMethodDetach:
		return s.handlePaymentMethodDetach(ctx, provider, ev, class)
	case billing.PaymentMethodAttach:
	default:
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "event " + ev.ProviderEventID + " (" + ev.EventType + ") is a payment-method event " +
				"with no attach/detach action, which the adapter should have decided",
			Rule: "MP-6", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}

	si, err := provider.ReadSetupIntent(ctx, class.SetupIntentID)
	if err != nil {
		return err
	}
	if si.Livemode != provider.Livemode() {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "setup intent " + si.ID + " is livemode=" + boolStr(si.Livemode) +
				" but this process is livemode=" + boolStr(provider.Livemode()),
			Rule: "B3-band", Terminal: true,
		}
	}
	if si.PaymentMethodID == "" || !si.Succeeded() {
		s.metrics.InboxProcessed.WithLabelValues("ignored").Inc()
		return s.finish(ctx, ev, billing.InboxResult{Outcome: billing.OutcomeIgnored,
			Detail: "setup intent " + si.ID + " reports status " + si.Status + " with no payment method"})
	}
	card, err := provider.ReadPaymentMethod(ctx, si.PaymentMethodID)
	if err != nil {
		return err
	}
	if err := providerIdentity(provider, &card.Provider, "a saved card"); err != nil {
		return err
	}
	customerID := card.CustomerID
	if customerID == "" {
		customerID = si.CustomerID
	}
	if customerID == "" {
		customerID = class.CustomerID
	}
	subjectID, err := s.paymentMethods.ReadSubjectByProviderCustomer(ctx, provider.Name(), customerID)
	if err != nil {
		pe := billing.AsProtocolError(err)
		if pe != nil && pe.Code == billing.CodeWalletNotFound {
			s.metrics.InboxProcessed.WithLabelValues("unattributed").Inc()
			return s.finish(ctx, ev, billing.InboxResult{Outcome: billing.OutcomeUnattributed,
				Detail: "customer " + customerID + " is not bound to any wallet"})
		}
		return err
	}
	pm, created, err := s.paymentMethods.UpsertPaymentMethod(ctx, billing.UpsertPaymentMethodCommand{
		SubjectID: subjectID, Card: card, MakeDefaultIfFirst: true, Now: s.now(),
	})
	if err != nil {
		return err
	}
	if created && pm.IsDefault && provider.Capabilities().ProviderDefaultCard {
		if perr := provider.SetCustomerDefaultPaymentMethod(ctx, customerID, pm.ProviderPaymentMethodID); perr != nil {
			log.Warn().Err(perr).Str("billing_subject_id", subjectID).
				Msg("could not mirror the first saved card as the provider default")
		}
	}
	s.metrics.InboxProcessed.WithLabelValues("status_recorded").Inc()
	detail := "recorded payment method " + pm.PaymentMethodID
	if !created {
		detail = "payment method " + pm.PaymentMethodID + " was already recorded"
	}
	return s.finish(ctx, ev, billing.InboxResult{Outcome: billing.OutcomeStatusRecorded, Detail: detail})
}

func (s *Service) handlePaymentMethodDetach(
	ctx context.Context, provider billing.PaymentProvider, ev billing.PaymentEvent, class billing.EventClassification,
) error {
	if class.PaymentMethodID == "" {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "event " + ev.ProviderEventID + " asks to detach a payment method and names none",
			Rule:    "MP-6", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	pm, found, err := s.paymentMethods.MarkPaymentMethodDetached(ctx, provider.Name(), class.PaymentMethodID, s.now())
	if err != nil {
		return err
	}
	if found {
		s.metrics.InboxProcessed.WithLabelValues("status_recorded").Inc()
		return s.finish(ctx, ev, billing.InboxResult{Outcome: billing.OutcomeStatusRecorded,
			Detail: "marked payment method " + pm.PaymentMethodID + " detached"})
	}
	resolver, ok := provider.(detachedMethodResolver)
	if !ok || class.CustomerID == "" {
		s.metrics.InboxProcessed.WithLabelValues("unattributed").Inc()
		return s.finish(ctx, ev, billing.InboxResult{Outcome: billing.OutcomeUnattributed,
			Detail: "payment method " + class.PaymentMethodID + " was never recorded here"})
	}
	subjectID, err := s.paymentMethods.ReadSubjectByProviderCustomer(ctx, provider.Name(), class.CustomerID)
	if err != nil {
		pe := billing.AsProtocolError(err)
		if pe != nil && pe.Code == billing.CodeWalletNotFound {
			s.metrics.InboxProcessed.WithLabelValues("unattributed").Inc()
			return s.finish(ctx, ev, billing.InboxResult{Outcome: billing.OutcomeUnattributed,
				Detail: "customer " + class.CustomerID + " is not bound to any wallet"})
		}
		return err
	}
	handles, err := resolver.ChargeableHandlesForDetachedMethod(ctx, class.CustomerID, class.PaymentMethodID)
	if err != nil {
		return err
	}
	var marked []string
	for _, handle := range handles {
		card, rerr := provider.ReadPaymentMethod(ctx, handle)
		if rerr != nil {
			return rerr
		}
		if card.Usable || card.ID != "" {
			continue
		}
		if _, ok, merr := s.paymentMethods.MarkPaymentMethodDetached(ctx, provider.Name(), handle, s.now()); merr != nil {
			return merr
		} else if ok {
			marked = append(marked, handle)
		}
	}
	if len(marked) == 0 {
		s.metrics.InboxProcessed.WithLabelValues("ignored").Inc()
		return s.finish(ctx, ev, billing.InboxResult{Outcome: billing.OutcomeIgnored,
			Detail: "no chargeable handle of wallet " + subjectID + " is reported gone for method " + class.PaymentMethodID})
	}
	s.metrics.InboxProcessed.WithLabelValues("status_recorded").Inc()
	return s.finish(ctx, ev, billing.InboxResult{Outcome: billing.OutcomeStatusRecorded,
		Detail: "marked " + strings.Join(marked, ", ") + " detached"})
}

type detachedMethodResolver interface {
	ChargeableHandlesForDetachedMethod(ctx context.Context, customerID, paymentMethodID string) ([]string, error)
}
