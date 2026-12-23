package deposits

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

func autoTopupPortMissing() error {
	return &billing.ProtocolError{
		Code: billing.CodeBillingUnavailable, Status: http.StatusServiceUnavailable,
		Message: "auto top-up needs the auto top-up port, which this store does not implement",
		Rule:    "P2-wiring", Alert: billingcontract.AlertPage, Retryable: true,
	}
}

func (s *Service) AutoTopupAvailable() bool {
	return s.autoTopup != nil && s.paymentMethods != nil
}

func (s *Service) ReadAutoTopup(ctx context.Context, subjectID string) (billing.AutoTopupPolicy, error) {
	if s.autoTopup == nil {
		return billing.AutoTopupPolicy{}, autoTopupPortMissing()
	}
	return s.autoTopup.ReadAutoTopup(ctx, subjectID)
}

type SetAutoTopupRequest struct {
	SubjectID string
	Enabled   bool
	Threshold string
	Amount    string
}

func (s *Service) SetAutoTopup(ctx context.Context, req SetAutoTopupRequest) (billing.AutoTopupPolicy, error) {
	if s.autoTopup == nil {
		return billing.AutoTopupPolicy{}, autoTopupPortMissing()
	}
	if err := billing.ValidateSubjectID(req.SubjectID); err != nil {
		return billing.AutoTopupPolicy{}, err
	}
	now := s.now()
	cmd := billing.SetAutoTopupCommand{SubjectID: req.SubjectID, Enabled: req.Enabled, Now: now}
	if raw := strings.TrimSpace(req.Threshold); raw != "" {
		v, err := money.Parse(raw)
		if err != nil {
			return billing.AutoTopupPolicy{}, billing.ErrInvalidRequest("threshold: " + err.Error())
		}
		if v.IsNegative() {
			return billing.AutoTopupPolicy{}, billing.ErrInvalidRequest("threshold must not be negative")
		}
		if req.Enabled && v.IsZero() {
			return billing.AutoTopupPolicy{}, billing.ErrInvalidRequest(
				"threshold must be positive to enable auto top-up: the top-up fires when the " +
					"available balance falls below it, and a balance is never below zero")
		}
		cmd.Threshold = v
	} else if req.Enabled {
		return billing.AutoTopupPolicy{}, billing.ErrInvalidRequest("threshold is required to enable auto top-up")
	}
	if raw := strings.TrimSpace(req.Amount); raw != "" {
		if req.Enabled {
			if _, _, _, err := s.quoteFor(ctx, req.SubjectID, s.cfg.Currency, raw, now); err != nil {
				return billing.AutoTopupPolicy{}, err
			}
		}
		v, err := money.Parse(raw)
		if err != nil {
			return billing.AutoTopupPolicy{}, billing.ErrInvalidRequest("amount: " + err.Error())
		}
		cmd.Amount = v
	} else if req.Enabled {
		return billing.AutoTopupPolicy{}, billing.ErrInvalidRequest("amount is required to enable auto top-up")
	}
	return s.autoTopup.SetAutoTopup(ctx, cmd)
}

type AutoTopupResult struct {
	Candidates int
	Charged    int
	Declined   int
	Replayed   int
	Errors     int
}

func (s *Service) RunAutoTopup(ctx context.Context, interval time.Duration) (AutoTopupResult, error) {
	var out AutoTopupResult
	if !s.AutoTopupAvailable() {
		return out, nil
	}
	if interval <= 0 {
		interval = 30 * time.Second
	}
	now := s.now()
	candidates, err := s.autoTopup.ListAutoTopupCandidates(ctx, now, 100)
	if err != nil {
		s.metrics.AutotopupRuns.WithLabelValues("error").Inc()
		return out, err
	}
	out.Candidates = len(candidates)
	seconds := int64(interval / time.Second)
	if seconds <= 0 {
		seconds = 1
	}
	bucket := now.Unix() / seconds
	for _, c := range candidates {
		if ctx.Err() != nil {
			break
		}
		outcome := s.topUpOne(ctx, c, bucket)
		s.metrics.AutotopupRuns.WithLabelValues(outcome).Inc()
		switch outcome {
		case "charged":
			out.Charged++
		case "declined", "disabled":
			out.Declined++
		case "replayed":
			out.Replayed++
		default:
			out.Errors++
		}
	}
	if n, cerr := s.autoTopup.CountAutoTopupDisabled(ctx); cerr == nil {
		s.metrics.AutotopupDisabledWallets.Set(float64(n))
	}
	return out, nil
}

func (s *Service) topUpOne(ctx context.Context, c billing.AutoTopupCandidate, bucket int64) string {
	res, err := s.Create(ctx, CreateRequest{
		SubjectID:       c.SubjectID,
		ClientOpKey:     billing.AutoTopupClientKey(c.WalletID, bucket),
		Amount:          c.Amount.String(),
		Currency:        s.cfg.Currency,
		Kind:            billing.DepositKindAutoTopup,
		Provider:        c.DefaultCard.Provider,
		PaymentMethodID: c.DefaultCard.ProviderPaymentMethodID,
		OffSession:      true,
	})
	if err != nil {
		pe := billing.AsProtocolError(err)
		code := ""
		if pe != nil {
			code = pe.Code
		}
		if autoTopupAmountRefused(pe) {
			return s.disableUnpurchasableAutoTopup(ctx, c, code, err)
		}
		if code == billing.CodeCardUnusable {
			return s.recordAutoTopupDecline(ctx, c, "", code)
		}
		log.Warn().Err(err).Str("billing_subject_id", c.SubjectID).Str("code", code).
			Msg("auto top-up attempt did not reach the provider's verdict")
		return "error"
	}
	if res.Replayed {
		return "replayed"
	}
	if res.FailureCode != "" {
		return s.recordAutoTopupDecline(ctx, c, res.DepositID, res.FailureCode)
	}
	if _, rerr := s.autoTopup.RecordAutoTopupOutcome(ctx, billing.AutoTopupOutcomeCommand{
		SubjectID: c.SubjectID, DepositID: res.DepositID, Now: s.now(),
	}); rerr != nil {
		log.Error().Err(rerr).Str("billing_subject_id", c.SubjectID).Msg("could not record the auto top-up outcome")
	}
	log.Info().Str("billing_subject_id", c.SubjectID).Str("deposit_id", res.DepositID).
		Str("status", res.Status).Str("amount", c.Amount.String()).Msg("auto top-up charged")
	return "charged"
}

func (s *Service) recordAutoTopupDecline(ctx context.Context, c billing.AutoTopupCandidate, depositID, reason string) string {
	policy, rerr := s.autoTopup.RecordAutoTopupOutcome(ctx, billing.AutoTopupOutcomeCommand{
		SubjectID: c.SubjectID, DepositID: depositID, Failed: true,
		Reason: reason, MaxFailures: s.cfg.AutoTopupMaxFailures, Now: s.now(),
	})
	if rerr != nil {
		log.Error().Err(rerr).Str("billing_subject_id", c.SubjectID).Msg("could not record the auto top-up decline")
		return "error"
	}
	if !policy.Enabled {
		log.Warn().Str("billing_subject_id", c.SubjectID).Str("reason", policy.DisabledReason).
			Int("failures", policy.Failures).
			Msg("auto top-up switched off after repeated declines")
		return "disabled"
	}
	return "declined"
}

func autoTopupAmountRefused(pe *billing.ProtocolError) bool {
	return pe != nil && pe.Status == http.StatusUnprocessableEntity && !pe.Retryable
}

func (s *Service) disableUnpurchasableAutoTopup(ctx context.Context, c billing.AutoTopupCandidate, code string, cause error) string {
	policy, rerr := s.autoTopup.RecordAutoTopupOutcome(ctx, billing.AutoTopupOutcomeCommand{
		SubjectID: c.SubjectID, Failed: true, Permanent: true,
		Reason: billing.AutoTopupDisabledAmountNotPurchasable, MaxFailures: s.cfg.AutoTopupMaxFailures, Now: s.now(),
	})
	if rerr != nil {
		log.Error().Err(rerr).Str("billing_subject_id", c.SubjectID).
			Msg("could not switch off an auto top-up whose amount the fee schedule refuses")
		return "error"
	}
	log.Error().Err(cause).Str("billing_subject_id", c.SubjectID).Str("code", code).
		Str("amount", c.Amount.String()).Str("reason", policy.DisabledReason).Str("alert", "alert").
		Msg("auto top-up switched off: the stored amount is one the fee schedule now refuses, so every pass would refuse it")
	return "disabled"
}
