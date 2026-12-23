package deposits_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
)

type discoveringStripe struct {
	billing.PaymentProvider
	mu       sync.Mutex
	items    []billing.DiscoveredDispute
	complete bool
	err      error
	windows  [][2]time.Time
	failures []billing.DisputeDiscoveryFailure
}

func (d *discoveringStripe) Capabilities() billing.ProviderCapabilities {
	c := d.PaymentProvider.Capabilities()
	c.DisputeListingByTime = true
	return c
}

func (d *discoveringStripe) DiscoverDisputes(_ context.Context, from, to time.Time) (billing.DisputeDiscovery, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.windows = append(d.windows, [2]time.Time{from, to})
	if d.err != nil {
		return billing.DisputeDiscovery{}, d.err
	}
	return billing.DisputeDiscovery{Disputes: append([]billing.DiscoveredDispute(nil), d.items...),
		Failures: d.failures, Complete: d.complete, Pages: 1}, nil
}

func (d *discoveringStripe) set(items []billing.DiscoveredDispute, complete bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.items, d.complete, d.err = items, complete, err
}

func TestDisputeDiscoveryPassFollowsTheWindowRule(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	stripe, err := h.registry.Get(billing.ProviderStripe)
	if err != nil {
		t.Fatal(err)
	}
	disc := &discoveringStripe{PaymentProvider: stripe, complete: true}
	registry, err := billing.NewProviderRegistry(billing.ProviderStripe, disc)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := deposits.New(h.store, registry, h.depositConfig(), deposits.NewMetrics(), h.clock)
	if err != nil {
		t.Fatal(err)
	}
	subject := h.subject(t, 1)
	_, sess := h.creditedDeposit(t, subject, "disc", "30.00")
	h.stripe.openDispute(sess.ID, "du_discovered", "needs_response", sess.AmountTotal)
	facts, err := stripe.ReadDispute(ctx, "du_discovered")
	if err != nil {
		t.Fatal(err)
	}
	disc.set([]billing.DiscoveredDispute{{Facts: facts, UpdatedAt: h.now}}, true, nil)

	rep, err := svc.DiscoverDisputes(ctx, 0)
	if err != nil || rep.Providers != 1 || rep.Settled != 0 || len(disc.windows) != 0 {
		t.Fatalf("first pass: rep=%+v err=%v windows=%d", rep, err, len(disc.windows))
	}
	wm, found, err := h.store.ReadDisputeDiscoveryWatermark(ctx, billing.ProviderStripe)
	if err != nil || !found || !wm.UpdatedAt.Equal(h.now) || wm.Window != billing.DisputeDiscoveryWindowStart || wm.AdvancedAt != nil {
		t.Fatalf("planted watermark = %+v (found=%v err=%v)", wm, found, err)
	}
	planted := wm.UpdatedAt

	h.advance(2 * time.Hour)
	rep, err = svc.DiscoverDisputes(ctx, 0)
	if err != nil || rep.Settled != 1 || rep.Advanced != 1 || rep.Unattributable != 0 {
		t.Fatalf("second pass: rep=%+v err=%v", rep, err)
	}
	if len(disc.windows) != 1 || !disc.windows[0][0].Equal(planted.Add(-billing.DisputeDiscoveryOverlap)) || !disc.windows[0][1].Equal(h.now) {
		t.Fatalf("listed windows = %v, want [planted−24h, now]", disc.windows)
	}
	row := h.disputeRow(t, "du_discovered")
	if row.State != billing.DisputeNeedsResponse || row.Provider != billing.ProviderStripe {
		t.Fatalf("discovered dispute row = %+v", row)
	}
	if holds := h.freezeHolds(t, subject); len(holds) == 0 {
		t.Fatal("a discovered open dispute must freeze the wallet exactly as a webhook would")
	}
	wm, _, _ = h.store.ReadDisputeDiscoveryWatermark(ctx, billing.ProviderStripe)
	if !wm.UpdatedAt.Equal(h.now) || wm.AdvancedAt == nil || wm.Window != billing.DisputeDiscoveryWindowStart {
		t.Fatalf("advanced watermark = %+v", wm)
	}

	h.stripe.plantForeignDispute("du_foreign", "ch_foreign", 1000, nil)
	foreign, err := stripe.ReadDispute(ctx, "du_foreign")
	if err != nil {
		t.Fatal(err)
	}
	h.advance(time.Hour)
	seenAt := h.now.Add(-time.Minute)
	disc.set([]billing.DiscoveredDispute{{Facts: foreign, UpdatedAt: seenAt}, {Facts: facts, UpdatedAt: seenAt}}, true, nil)
	rep, err = svc.DiscoverDisputes(ctx, 0)
	if err != nil || rep.Unattributable != 1 || rep.Settled != 1 || rep.Advanced != 1 {
		t.Fatalf("third pass: rep=%+v err=%v", rep, err)
	}
	eventID := billing.DisputeDiscoveryEventID(billing.ProviderStripe, "du_foreign", seenAt)
	var state string
	if err := h.pool(t).QueryRow(ctx, `SELECT state FROM payment_events WHERE provider_event_id = $1`, eventID).Scan(&state); err != nil {
		t.Fatalf("the unattributable dispute must be recorded as an inbox event %s: %v", eventID, err)
	}
	h.drain(t)
	if err := h.pool(t).QueryRow(ctx, `SELECT state FROM payment_events WHERE provider_event_id = $1`, eventID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "failed" {
		t.Fatalf("discovery event state = %s, want failed", state)
	}
	var lastError string
	if err := h.pool(t).QueryRow(ctx, `SELECT coalesce(last_error,'') FROM payment_events WHERE provider_event_id = $1`, eventID).Scan(&lastError); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastError, "unattributable") && !strings.Contains(lastError, "matches it") {
		t.Fatalf("discovery event last_error = %q, want the unattributable refusal", lastError)
	}
	h.advance(time.Hour)
	if rep, err = svc.DiscoverDisputes(ctx, 0); err != nil || rep.Unattributable != 1 {
		t.Fatalf("re-run: rep=%+v err=%v", rep, err)
	}
	var events int
	if err := h.pool(t).QueryRow(ctx, `SELECT count(*) FROM payment_events WHERE provider_event_id LIKE 'discovery:du_foreign:%'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("discovery events for du_foreign = %d, want exactly 1", events)
	}
	wm, _, _ = h.store.ReadDisputeDiscoveryWatermark(ctx, billing.ProviderStripe)
	advancedTo := wm.UpdatedAt

	disc.set(nil, false, nil)
	h.advance(time.Hour)
	rep, err = svc.DiscoverDisputes(ctx, 0)
	if err != nil || rep.Truncated != 1 || rep.Advanced != 0 {
		t.Fatalf("truncated pass: rep=%+v err=%v", rep, err)
	}
	wm, _, _ = h.store.ReadDisputeDiscoveryWatermark(ctx, billing.ProviderStripe)
	if !wm.UpdatedAt.Equal(advancedTo) || wm.Window != billing.DisputeDiscoveryWindowStart/2 {
		t.Fatalf("after a truncated pass the watermark must stand and the window halve: %+v", wm)
	}

	disc.set(nil, true, nil)
	h.advance(time.Hour)
	if _, err = svc.DiscoverDisputes(ctx, 0); err != nil {
		t.Fatal(err)
	}
	wm, _, _ = h.store.ReadDisputeDiscoveryWatermark(ctx, billing.ProviderStripe)
	if !wm.UpdatedAt.Equal(h.now) || wm.Window != billing.DisputeDiscoveryWindowStart {
		t.Fatalf("after a complete pass: %+v", wm)
	}
	advancedTo = wm.UpdatedAt

	wrong := facts
	wrong.Provider = billing.ProviderAirwallex
	disc.set([]billing.DiscoveredDispute{{Facts: wrong, UpdatedAt: h.now}}, true, nil)
	h.advance(time.Hour)
	rep, err = svc.DiscoverDisputes(ctx, 0)
	if err == nil || rep.ItemFailures != 1 || rep.Truncated != 0 {
		t.Fatalf("a foreign-provider item must prevent advancement: rep=%+v err=%v", rep, err)
	}
	disc.set(nil, true, errors.New("airwallex is down"))
	rep, err = svc.DiscoverDisputes(ctx, 0)
	if err == nil || rep.ProviderFailures != 1 || rep.Truncated != 0 {
		t.Fatalf("a listing failure must be an error: rep=%+v err=%v", rep, err)
	}
	wm, _, _ = h.store.ReadDisputeDiscoveryWatermark(ctx, billing.ProviderStripe)
	if !wm.UpdatedAt.Equal(advancedTo) {
		t.Fatalf("watermark moved on a failed pass: %+v", wm)
	}
}

func TestDisputeDiscoveryIsSkippedWithoutTheCapability(t *testing.T) {
	h := newHarness(t)
	rep, err := h.svc.DiscoverDisputes(context.Background(), 0)
	if err != nil || rep.Providers != 0 {
		t.Fatalf("rep=%+v err=%v", rep, err)
	}
	if _, found, _ := h.store.ReadDisputeDiscoveryWatermark(context.Background(), billing.ProviderStripe); found {
		t.Fatal("no watermark is planted for a provider that cannot list")
	}
}

func TestDisputeDiscoveryContinuesAfterBadItemsWithoutAdvancing(t *testing.T) {
	for _, failure := range []string{"wrong_provider", "missing_id", "wrong_band", "unknown_status"} {
		t.Run(failure, func(t *testing.T) {
			h := newHarness(t)
			ctx := context.Background()
			stripe, err := h.registry.Get(billing.ProviderStripe)
			if err != nil {
				t.Fatal(err)
			}
			disc := &discoveringStripe{PaymentProvider: stripe, complete: true}
			registry, err := billing.NewProviderRegistry(billing.ProviderStripe, disc)
			if err != nil {
				t.Fatal(err)
			}
			svc, err := deposits.New(h.store, registry, h.depositConfig(), deposits.NewMetrics(), h.clock)
			if err != nil {
				t.Fatal(err)
			}
			subject := h.subject(t, 1)
			_, sess := h.creditedDeposit(t, subject, "isolated-discovery", "30.00")
			h.stripe.openDispute(sess.ID, "du_after_bad", "needs_response", sess.AmountTotal)
			good, err := stripe.ReadDispute(ctx, "du_after_bad")
			if err != nil {
				t.Fatal(err)
			}
			bad := good
			bad.DisputeID = "du_bad"
			switch failure {
			case "wrong_provider":
				bad.Provider = billing.ProviderAirwallex
			case "missing_id":
				bad.DisputeID = ""
			case "wrong_band":
				bad.Livemode = !stripe.Livemode()
			case "unknown_status":
				bad.Status = "unrecognized_dispute_status"
				bad.State = ""
			}
			if _, err := svc.DiscoverDisputes(ctx, 0); err != nil {
				t.Fatal(err)
			}
			planted, _, _ := h.store.ReadDisputeDiscoveryWatermark(ctx, billing.ProviderStripe)
			h.advance(time.Hour)
			disc.set([]billing.DiscoveredDispute{{Facts: bad, UpdatedAt: h.now}, {Facts: good, UpdatedAt: h.now}}, true, nil)
			for pass := 0; pass < 2; pass++ {
				rep, err := svc.DiscoverDisputes(ctx, 0)
				if err == nil || rep.ItemFailures != 1 || rep.Truncated != 0 || rep.Settled != 1 || rep.Advanced != 0 {
					t.Fatalf("pass %d: healthy item must settle while coverage remains incomplete: rep=%+v err=%v", pass, rep, err)
				}
				wm, _, _ := h.store.ReadDisputeDiscoveryWatermark(ctx, billing.ProviderStripe)
				if !wm.UpdatedAt.Equal(planted.UpdatedAt) || wm.AdvancedAt != nil {
					t.Fatal("watermark advanced past a failed item")
				}
			}
			if row := h.disputeRow(t, "du_after_bad"); row.State != billing.DisputeNeedsResponse {
				t.Fatalf("healthy dispute was not processed: %+v", row)
			}
			if holds := h.freezeHolds(t, subject); len(holds) != 1 {
				t.Fatalf("replay created duplicate holds: %d", len(holds))
			}
			disc.set([]billing.DiscoveredDispute{{Facts: bad}, {Facts: bad}, {Facts: good}}, false, nil)
			rep, err := svc.DiscoverDisputes(ctx, 0)
			if err == nil || rep.ItemFailures != 2 || rep.Truncated != 1 || rep.ProviderFailures != 0 || rep.Settled != 1 {
				t.Fatalf("item failures conflated with budget truncation: %+v, %v", rep, err)
			}
			wm, _, _ := h.store.ReadDisputeDiscoveryWatermark(ctx, billing.ProviderStripe)
			if !wm.UpdatedAt.Equal(planted.UpdatedAt) || wm.Window != planted.Window/2 {
				t.Fatalf("failed items must not prevent budget window shrinking: %+v", wm)
			}
		})
	}
}

func TestReconcileRefusesACandidateOfTheWrongShape(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 1)
	res := h.create(t, subject, "shape-key", "30.00")
	_, err := h.svc.ReconcileNow(ctx, res.DepositID, billing.ReconcileCandidate{PaymentIntentID: "int_x"})
	if pe := billing.AsProtocolError(err); pe == nil || pe.Status != 422 {
		t.Fatalf("a candidate intent for a session deposit = %v, want 422", err)
	}
	_, err = h.svc.ReconcileNow(ctx, res.DepositID, billing.ReconcileCandidate{SessionID: "cs_x", PaymentIntentID: "int_x"})
	if pe := billing.AsProtocolError(err); pe == nil || pe.Status != 422 {
		t.Fatalf("both candidates = %v, want 422", err)
	}
}
