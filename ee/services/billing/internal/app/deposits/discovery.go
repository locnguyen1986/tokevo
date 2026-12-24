package deposits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

const jobDisputeDiscovery = "dispute-discovery"

type DiscoveryReport struct {
	Providers        int
	Settled          int
	Unattributable   int
	Truncated        int
	ItemFailures     int
	ProviderFailures int
	Advanced         int
}

type activationReader interface {
	ActivatedAt() time.Time
}

func (s *Service) DiscoverDisputes(ctx context.Context, stuckAfter time.Duration) (DiscoveryReport, error) {
	var rep DiscoveryReport
	if s.disputes == nil || s.providers == nil {
		return rep, nil
	}
	wmStore, ok := s.store.(billing.DisputeDiscoveryStore)
	if !ok {
		return rep, nil
	}
	var errs []error
	s.providers.Each(func(p billing.PaymentProvider) {
		if !p.Capabilities().DisputeListingByTime {
			return
		}
		disc, ok := p.(billing.DisputeDiscoverer)
		if !ok {
			log.Error().Str("provider", string(p.Name())).
				Msg("adapter declares DisputeListingByTime but implements no DiscoverDisputes; the discovery pass is skipped")
			return
		}
		rep.Providers++
		if err := s.discoverFor(ctx, p, disc, wmStore, stuckAfter, &rep); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Name(), err))
		}
	})
	return rep, errors.Join(errs...)
}

func (s *Service) discoverFor(
	ctx context.Context, p billing.PaymentProvider, disc billing.DisputeDiscoverer,
	store billing.DisputeDiscoveryStore, stuckAfter time.Duration, rep *DiscoveryReport,
) error {
	name := string(p.Name())
	passStart := s.now()
	wm, found, err := store.ReadDisputeDiscoveryWatermark(ctx, p.Name())
	if err != nil {
		return err
	}
	if !found {
		start := passStart
		if a, ok := p.(activationReader); ok && !a.ActivatedAt().IsZero() && a.ActivatedAt().Before(start) {
			start = a.ActivatedAt()
		}
		wm = billing.DisputeDiscoveryWatermark{Provider: p.Name(), UpdatedAt: start, Window: billing.DisputeDiscoveryWindowStart}
		if err := store.PutDisputeDiscoveryWatermark(ctx, wm); err != nil {
			return err
		}
		log.Info().Str("provider", name).Time("watermark", start).
			Msg("dispute discovery watermark initialised at the adapter's activation time")
	}
	defer func() { s.publishDiscoveryAge(name, passStart, wm, stuckAfter) }()

	windowEnd := wm.UpdatedAt.Add(wm.Window)
	if windowEnd.After(passStart) {
		windowEnd = passStart
	}
	if !windowEnd.After(wm.UpdatedAt) {
		return nil
	}
	from := wm.UpdatedAt.Add(-billing.DisputeDiscoveryOverlap)
	res, err := disc.DiscoverDisputes(ctx, from, windowEnd)
	if err != nil {
		rep.ProviderFailures++
		s.metrics.DisputeDiscoveryTruncated.WithLabelValues(name, "provider_error").Inc()
		return err
	}
	var itemErrors []error
	recordFailure := func(id string, err error) {
		itemErrors = append(itemErrors, err)
		rep.ItemFailures++
		s.metrics.DisputeDiscoveryItems.WithLabelValues(name, "error").Inc()
		log.Error().Err(err).Str("provider", name).Str("dispute_id", id).
			Msg("a discovered dispute failed; processing remaining items without advancing the watermark")
	}
	for _, f := range res.Failures {
		recordFailure(f.DisputeID, f.Err)
	}
	for _, item := range res.Disputes {
		facts := item.Facts
		if facts.Provider == "" {
			facts.Provider = p.Name()
		}
		if facts.Provider != p.Name() || facts.DisputeID == "" {
			recordFailure(facts.DisputeID, &billing.ProtocolError{
				Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
				Message: "the " + name + " dispute listing returned an item for provider " + string(facts.Provider) +
					" (id " + facts.DisputeID + "); refusing this item",
				Rule: "MP-4", Alert: billingcontract.AlertPage, Terminal: true,
			})
			continue
		}
		if facts.Livemode != p.Livemode() {
			recordFailure(facts.DisputeID, &billing.ProtocolError{
				Code: billing.CodeVerificationFailed, Status: http.StatusConflict,
				Message: "dispute " + facts.DisputeID + " is livemode=" + boolStr(facts.Livemode) +
					" but the " + name + " adapter is livemode=" + boolStr(p.Livemode()),
				Rule: "B4a-band", Alert: billingcontract.AlertPage, Terminal: true,
			})
			continue
		}
		if facts.Source == "" {
			facts.Source = "discovery:dispute.list"
		}
		now := s.now()
		_, serr := s.settleAuthoritativeFacts(ctx, facts, &billing.DisputeOpsAuditCommand{
			Action:    "dispute_sweep_settled",
			DisputeID: facts.Key(),
			Actor:     "system:dispute-discovery",
			Reason: "the dispute discovery pass listed this dispute as updated at " +
				item.UpdatedAt.UTC().Format(time.RFC3339) + " inside the window [" +
				from.UTC().Format(time.RFC3339) + ", " + windowEnd.UTC().Format(time.RFC3339) + "]",
			Detail: map[string]any{
				"provider":   name,
				"updated_at": item.UpdatedAt,
				"read_at":    now,
				"source":     facts.Source,
			},
			Now: now,
		}, "")
		switch {
		case serr == nil:
			rep.Settled++
			s.metrics.DisputeDiscoveryItems.WithLabelValues(name, "settled").Inc()
		case billing.AsProtocolError(serr) != nil && billing.AsProtocolError(serr).Code == billing.CodeDisputeUnattributable:
			rep.Unattributable++
			s.metrics.DisputeDiscoveryItems.WithLabelValues(name, "unattributable").Inc()
			if rerr := s.recordUnattributableDiscovery(ctx, p, item); rerr != nil {
				recordFailure(facts.DisputeID, rerr)
			}
		default:
			recordFailure(facts.DisputeID, serr)
		}
	}
	if len(itemErrors) > 0 {
		s.metrics.DisputeDiscoveryTruncated.WithLabelValues(name, "settlement_error").Inc()
		if res.Complete {
			return errors.Join(itemErrors...)
		}
	}
	if !res.Complete {
		rep.Truncated++
		s.metrics.DisputeDiscoveryTruncated.WithLabelValues(name, "budget").Inc()
		next := wm.Window / 2
		if next < billing.DisputeDiscoveryWindowFloor {
			next = billing.DisputeDiscoveryWindowFloor
		}
		if next == billing.DisputeDiscoveryWindowFloor && wm.Window == billing.DisputeDiscoveryWindowFloor {
			log.Error().Str("provider", name).Int("pages", res.Pages).Int("items", len(res.Disputes)).
				Msg("a one-hour dispute discovery window still exceeds the listing budget; this is an incident, " +
					"not a loop — discovery cannot advance until it is investigated")
		} else {
			log.Warn().Str("provider", name).Dur("window", wm.Window).Dur("next_window", next).
				Int("pages", res.Pages).Msg("dispute discovery spent its listing budget; halving the window")
		}
		wm.Window = next
		return errors.Join(errors.Join(itemErrors...), store.PutDisputeDiscoveryWatermark(ctx, wm))
	}
	advanced := s.now()
	wm.UpdatedAt = windowEnd
	wm.AdvancedAt = &advanced
	if wm.Window*2 <= billing.DisputeDiscoveryWindowStart {
		wm.Window *= 2
	} else {
		wm.Window = billing.DisputeDiscoveryWindowStart
	}
	if err := store.PutDisputeDiscoveryWatermark(ctx, wm); err != nil {
		return err
	}
	rep.Advanced++
	log.Info().Str("provider", name).Time("watermark", windowEnd).Dur("window", wm.Window).
		Int("items", len(res.Disputes)).Int("pages", res.Pages).Msg("dispute discovery window completed")
	return nil
}

func (s *Service) publishDiscoveryAge(provider string, passStart time.Time, wm billing.DisputeDiscoveryWatermark, stuckAfter time.Duration) {
	age := passStart.Sub(wm.UpdatedAt)
	if age < 0 {
		age = 0
	}
	s.metrics.DisputeDiscoveryWatermarkAge.WithLabelValues(provider).Set(age.Seconds())
	if stuckAfter > 0 && age > stuckAfter {
		log.Error().Str("provider", provider).Dur("watermark_age", age).Dur("threshold", stuckAfter).
			Dur("window", wm.Window).
			Msg("the dispute discovery watermark is stuck: discovery cannot complete even small windows")
	}
}

func (s *Service) recordUnattributableDiscovery(ctx context.Context, p billing.PaymentProvider, item billing.DiscoveredDispute) error {
	facts := item.Facts
	eventID := billing.DisputeDiscoveryEventID(p.Name(), facts.DisputeID, item.UpdatedAt)
	raw, err := json.Marshal(billing.DisputeDiscoveredPayload{
		DisputeID: facts.DisputeID, PaymentIntentID: facts.IntentID, ChargeID: facts.ChargeID,
		Status: facts.Status, UpdatedAt: item.UpdatedAt.UTC(), Source: "discovery:dispute.list",
	})
	if err != nil {
		return billing.ErrInternal("encode the discovery event", err)
	}
	payload, err := billing.MarshalInboxPayload(raw)
	if err != nil {
		return err
	}
	duplicate, err := s.store.InsertInboxEvent(ctx, billing.PaymentEvent{
		ProviderEventID: eventID,
		Provider:        string(p.Name()),
		EventType:       billing.EventTypeDisputeDiscovered,
		Livemode:        p.Livemode(),
		Payload:         payload,
		ReceivedAt:      s.now(),
	})
	if err != nil {
		return err
	}
	entry := log.Error()
	if duplicate {
		entry = log.Warn().Bool("duplicate", true)
	}
	entry.Str("provider", string(p.Name())).Str("dispute_id", facts.DisputeID).
		Str("payment_intent_id", facts.IntentID).Str("event_id", eventID).
		Msg("a discovered dispute resolves to no deposit; recorded as a failed inbox event for the ops queue")
	return nil
}
