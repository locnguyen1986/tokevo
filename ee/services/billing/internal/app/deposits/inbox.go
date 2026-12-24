package deposits

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func (s *Service) Ingest(ctx context.Context, ev billing.ProviderEvent) (bool, error) {
	if ev.Provider == "" || ev.ID == "" {
		return false, billing.ErrInvalidRequest("a provider event needs a provider and an id")
	}
	provider, err := s.providerNamed(ev.Provider)
	if err != nil {
		return false, err
	}
	if ev.Livemode != provider.Livemode() {
		return false, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusBadRequest,
			Message: "event " + ev.ID + " is livemode=" + boolStr(ev.Livemode) +
				" but the " + string(provider.Name()) + " adapter is livemode=" + boolStr(provider.Livemode()),
			Rule: "B3-band", Terminal: true,
		}
	}
	payload, err := billing.MarshalInboxPayload(ev.Payload)
	if err != nil {
		return false, err
	}
	duplicate, err := s.store.InsertInboxEvent(ctx, billing.PaymentEvent{
		ProviderEventID: ev.Key(),
		Provider:        string(ev.Provider),
		EventType:       ev.Type,
		Livemode:        ev.Livemode,
		APIVersion:      ev.APIVersion,
		Payload:         payload,
		ReceivedAt:      s.now(),
	})
	if err != nil {
		return false, err
	}
	if duplicate {
		s.metrics.InboxProcessed.WithLabelValues("duplicate_delivery").Inc()
		log.Debug().Str("event_id", ev.Key()).Str("type", ev.Type).
			Msg("provider event redelivered; already in the inbox")
		return false, nil
	}
	s.metrics.InboxProcessed.WithLabelValues("received").Inc()
	return true, nil
}

type DrainOptions struct {
	Owner string
	Lease time.Duration
	Limit int
}

func (s *Service) Drain(ctx context.Context, opts DrainOptions) (int, error) {
	if opts.Lease <= 0 {
		opts.Lease = 2 * time.Minute
	}
	if opts.Limit <= 0 {
		opts.Limit = 50
	}
	if opts.Owner == "" {
		opts.Owner = "billing"
	}
	events, err := s.store.ClaimInboxEvents(ctx, opts.Owner, opts.Lease, opts.Limit, s.now())
	if err != nil {
		return 0, err
	}
	handled := 0
	for _, ev := range events {
		if ctx.Err() != nil {
			break
		}
		if err := s.handleEvent(ctx, ev); err != nil {
			if fenced(err) {
				s.metrics.InboxProcessed.WithLabelValues("fenced_out").Inc()
				log.Info().Str("event_id", ev.ProviderEventID).
					Msg("inbox claim was taken over while this worker was processing it; leaving it alone")
				continue
			}
			s.failEvent(ctx, ev, err)
			continue
		}
		handled++
	}
	return handled, nil
}

func (s *Service) handleEvent(ctx context.Context, ev billing.PaymentEvent) error {
	providerName, ok := billing.ParseProviderName(ev.Provider)
	if !ok {
		return &billing.ProtocolError{
			Code: billing.CodeProviderNotConfigured, Status: http.StatusConflict,
			Message: "inbox event " + ev.ProviderEventID + " names provider " + ev.Provider +
				", which this binary does not know",
			Rule: "MP-4", Alert: billingcontract.AlertPage, Terminal: true,
		}
	}
	provider, err := s.providerNamed(providerName)
	if err != nil {
		return err
	}
	if ev.Livemode != provider.Livemode() {
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: 409,
			Message: "inbox event " + ev.ProviderEventID + " is livemode=" +
				boolStr(ev.Livemode) + " but the " + string(provider.Name()) + " adapter is livemode=" +
				boolStr(provider.Livemode()),
			Rule: "B3-band", Terminal: true,
		}
	}

	_, bareID := billing.SplitProviderKey(ev.ProviderEventID)
	if ev.EventType == billing.EventTypeDisputeDiscovered {
		var p billing.DisputeDiscoveredPayload
		if jerr := json.Unmarshal(ev.Payload, &p); jerr != nil || p.DisputeID == "" {
			return &billing.ProtocolError{
				Code: billing.CodeVerificationFailed, Status: 409,
				Message: "inbox event " + ev.ProviderEventID + " is a discovery event with no readable dispute id",
				Rule:    "B4a", Terminal: true,
			}
		}
		if s.disputes == nil {
			return errDisputePortMissing(ev)
		}
		return s.handleDisputeEvent(ctx, provider, ev, billing.EventClassification{
			Actionable: true, Kind: billing.EventKindDispute,
			DisputeID: p.DisputeID, ChargeID: p.ChargeID, PaymentIntentID: p.PaymentIntentID,
			DisputeStatusHint: p.Status,
		})
	}
	class, err := provider.Classify(billing.ProviderEvent{
		Provider:   providerName,
		ID:         bareID,
		Type:       ev.EventType,
		Livemode:   ev.Livemode,
		APIVersion: ev.APIVersion,
		Payload:    ev.Payload,
		ReceivedAt: ev.ReceivedAt,
	})
	if err != nil {
		return err
	}
	if !class.Actionable {
		s.metrics.InboxProcessed.WithLabelValues("ignored").Inc()
		return s.finish(ctx, ev, billing.InboxResult{Outcome: billing.OutcomeIgnored})
	}

	switch class.Kind {
	case billing.EventKindDispute:
		if s.disputes == nil {
			return errDisputePortMissing(ev)
		}
		return s.handleDisputeEvent(ctx, provider, ev, class)
	case billing.EventKindRefund:
		if s.disputes == nil {
			return errDisputePortMissing(ev)
		}
		return s.handleRefundEvent(ctx, provider, ev, class)
	case billing.EventKindPaymentMethod:
		return s.handlePaymentMethodEvent(ctx, provider, ev, class)
	case billing.EventKindPayment:
	}

	dep, how, err := s.resolveDeposit(ctx, billing.ProviderPaymentFacts{
		Provider:          providerName,
		DepositID:         class.DepositID,
		CheckoutSessionID: class.SessionID,
		PaymentIntentID:   class.PaymentIntentID,
	})
	if err != nil {
		pe := billing.AsProtocolError(err)
		if pe != nil && pe.Code == billing.CodeDepositNotFound {
			s.metrics.InboxProcessed.WithLabelValues("unattributed").Inc()
			log.Info().Str("event_id", ev.ProviderEventID).Str("type", ev.EventType).
				Msg("provider event does not resolve to a deposit; recording it and moving on")
			return s.finish(ctx, ev, billing.InboxResult{
				Outcome: billing.OutcomeUnattributed,
				Detail:  "no deposit resolves from this event's identifiers",
			})
		}
		return err
	}

	if err := provenanceAgrees(dep, billing.ProviderPaymentFacts{
		Provider:          providerName,
		CheckoutSessionID: class.SessionID,
		PaymentIntentID:   class.PaymentIntentID,
		ChargeID:          class.ChargeID,
		Source:            "webhook:" + ev.EventType,
	}); err != nil {
		return err
	}

	if class.ReReadRequested {
		if how == resolvedByMetadata {
			if err := s.metadataAttributionAllowed(dep, billing.ProviderPaymentFacts{
				Provider:  providerName,
				DepositID: class.DepositID,
				SubjectID: class.SubjectID,
				Binding:   class.Binding,
				Source:    "webhook:" + ev.EventType,
			}); err != nil {
				return err
			}
		}
		updated, rerr := s.reconcileExisting(ctx, dep)
		if rerr != nil {
			return rerr
		}
		s.metrics.InboxProcessed.WithLabelValues("status_recorded").Inc()
		detail := "re-read the provider object on the event's request; status " + string(updated.PaymentStatus)
		if class.FailureCode != "" {
			detail += " (event carried failure " + class.FailureCode + ")"
		}
		return s.finish(ctx, ev, billing.InboxResult{
			DepositID: dep.DepositID,
			Outcome:   billing.OutcomeStatusRecorded,
			Detail:    detail,
		})
	}

	if class.PaidClaim || how == resolvedByMetadata {
		return s.applyFromProvider(ctx, providerName, ev, dep, how, class)
	}

	if class.StatusHint != "" {
		_, aerr := s.store.AdvanceDeposit(ctx, billing.AdvanceDepositCommand{
			DepositID:         dep.DepositID,
			To:                class.StatusHint,
			ProviderSessionID: class.SessionID,
			ProviderPaymentID: class.PaymentIntentID,
			FailureCode:       class.FailureCode,
			FailureMessage:    class.FailureMsg,
			Now:               s.now(),
		})
		if aerr != nil {
			pe := billing.AsProtocolError(aerr)
			if pe == nil || pe.Code != billing.CodeDepositTerminal {
				return aerr
			}
			s.metrics.InboxProcessed.WithLabelValues("regression_refused").Inc()
			log.Info().
				Str("event_id", ev.ProviderEventID).
				Str("deposit_id", dep.DepositID).
				Str("refused_transition_to", string(class.StatusHint)).
				Msg("provider event would have regressed the deposit's payment status; refused")
			return s.finish(ctx, ev, billing.InboxResult{
				DepositID: dep.DepositID,
				Outcome:   billing.OutcomeRegressionRefused,
				Detail:    "refused a transition to " + string(class.StatusHint),
			})
		}
	}
	s.metrics.InboxProcessed.WithLabelValues("status_recorded").Inc()
	return s.finish(ctx, ev, billing.InboxResult{
		DepositID: dep.DepositID,
		Outcome:   billing.OutcomeStatusRecorded,
		Detail:    "recorded provider status " + string(class.StatusHint),
	})
}

func (s *Service) finish(ctx context.Context, ev billing.PaymentEvent, res billing.InboxResult) error {
	return s.store.FinishInboxEvent(ctx, ev.Claim(), res, s.now())
}

func errDisputePortMissing(ev billing.PaymentEvent) error {
	return &billing.ProtocolError{
		Code: billing.CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
		Message: "event " + ev.ProviderEventID + " (" + ev.EventType + ") needs the dispute " +
			"port, which this store does not implement",
		Rule: "B4a-wiring", Alert: billingcontract.AlertPage, Retryable: true,
	}
}

func (s *Service) applyFromProvider(
	ctx context.Context, providerName billing.ProviderName, ev billing.PaymentEvent, dep billing.Deposit,
	how resolution, class billing.EventClassification,
) error {
	if how == resolvedByMetadata {
		if err := s.metadataAttributionAllowed(dep, billing.ProviderPaymentFacts{
			Provider:  providerName,
			DepositID: class.DepositID,
			SubjectID: class.SubjectID,
			Binding:   class.Binding,
			Source:    "webhook:" + ev.EventType,
		}); err != nil {
			return err
		}
	}
	before := dep.CreditedPrincipal
	updated, err := s.reconcileExisting(ctx, dep)
	if err != nil {
		return err
	}

	command := ""
	outcome := billing.OutcomeStatusReconciled
	switch {
	case updated.CreditedPrincipal.IsPositive() && before.IsZero():
		command, outcome = billing.DepositCreditCommand(dep.DepositID), billing.OutcomeCredited
	case updated.CreditedPrincipal.IsPositive():
		command, outcome = billing.DepositCreditCommand(dep.DepositID), billing.OutcomeCreditReplayed
	case class.PaidClaim:
		s.metrics.InboxProcessed.WithLabelValues("paid_claim_unconfirmed").Inc()
		return &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
			Message: "event " + ev.ProviderEventID + " asserts that deposit " + dep.DepositID +
				" was paid, but the configured provider account does not report the payment as " +
				"settled (provider status " + string(updated.PaymentStatus) + ")",
			Rule: "B3-confirm", Alert: billingcontract.AlertWarn, Retryable: true,
		}
	}
	if ev.ReplayedAt != nil {
		log.Warn().
			Str("event_id", ev.ProviderEventID).
			Str("deposit_id", dep.DepositID).
			Str("replayed_by", ev.ReplayedBy).
			Str("outcome", string(outcome)).
			Msg("operator replay resolved against the provider's current state")
	}
	s.metrics.InboxProcessed.WithLabelValues(string(outcome)).Inc()
	return s.finish(ctx, ev, billing.InboxResult{
		SettlementCommand: command,
		DepositID:         dep.DepositID,
		Outcome:           outcome,
	})
}

func (s *Service) failEvent(ctx context.Context, ev billing.PaymentEvent, cause error) {
	pe := billing.AsProtocolError(cause)
	terminal := pe != nil && pe.Terminal
	next := s.now().Add(billing.InboxBackoff(ev.Attempts))
	label := "failed_retryable"
	if pe != nil && pe.Code == billing.CodeRefundAwaitsDispute {
		if floor := s.now().Add(6 * time.Hour); next.Before(floor) {
			next = floor
		}
		label = "deferred_on_dispute"
	}
	if terminal {
		next = s.now().Add(6 * time.Hour)
		label = "failed_terminal"
	}
	s.metrics.InboxProcessed.WithLabelValues(label).Inc()
	log.Error().Err(cause).
		Str("event_id", ev.ProviderEventID).
		Str("type", ev.EventType).
		Int("attempts", ev.Attempts).
		Bool("terminal", terminal).
		Time("next_attempt", next).
		Msg("inbox event processing failed")
	blockedOn := ""
	if pe != nil {
		blockedOn = pe.BlockedOnDepositID
	}
	if err := s.store.FailInboxEvent(ctx, ev.Claim(), cause.Error(), next, blockedOn); err != nil {
		if fenced(err) {
			log.Info().Str("event_id", ev.ProviderEventID).
				Msg("inbox failure was fenced out; another worker or an operator holds the event")
			return
		}
		log.Error().Err(err).Str("event_id", ev.ProviderEventID).
			Msg("could not record the inbox failure; the claim will expire and the event will be retried")
	}
}

func fenced(err error) bool {
	pe := billing.AsProtocolError(err)
	return pe != nil && pe.Code == billingcontract.CodeFencedOut
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
