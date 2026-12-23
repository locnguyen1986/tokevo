package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func claimOne(t *testing.T, h *harness, owner string, lease time.Duration) billing.PaymentEvent {
	t.Helper()
	events, err := h.store.ClaimInboxEvents(context.Background(), owner, lease, 1, h.now)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("claimed %d events, want 1", len(events))
	}
	return events[0]
}

func TestAStaleWorkerCannotFinishAReclaimedEvent(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBB01)
	res := h.create(t, subject, "op-fence-finish", "25.00")
	paid := h.stripe.pay(res.SessionID)
	h.ingest(t, checkoutCompletedEvent("evt_fence_finish", paid, false))

	stale := claimOne(t, h, "worker-a", time.Second)

	h.advance(2 * time.Second)
	current := claimOne(t, h, "worker-a", time.Minute)
	if current.ClaimGeneration <= stale.ClaimGeneration {
		t.Fatalf("the generation did not advance on re-claim: %d -> %d",
			stale.ClaimGeneration, current.ClaimGeneration)
	}

	err := h.store.FinishInboxEvent(context.Background(), stale.Claim(), billing.InboxResult{
		SettlementCommand: billing.DepositCreditCommand(res.DepositID),
		DepositID:         res.DepositID,
		Outcome:           billing.OutcomeCredited,
	}, h.now)
	if err == nil {
		t.Fatal("a stale claim must not be able to mark an event processed")
	}
	if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billingcontract.CodeFencedOut {
		t.Errorf("error = %v, want a fenced_out refusal", err)
	}
	if state := h.inboxState(t, "evt_fence_finish"); state != "processing" {
		t.Errorf("inbox state = %q, want processing: the current holder still owns it", state)
	}

	if err := h.store.FinishInboxEvent(context.Background(), current.Claim(), billing.InboxResult{
		SettlementCommand: billing.DepositCreditCommand(res.DepositID),
		DepositID:         res.DepositID,
		Outcome:           billing.OutcomeCredited,
	}, h.now); err != nil {
		t.Fatalf("the current holder must be able to finish: %v", err)
	}
	if state := h.inboxState(t, "evt_fence_finish"); state != "processed" {
		t.Errorf("inbox state = %q, want processed", state)
	}
}

func TestAStaleWorkerCannotOverwriteAnOperatorReplay(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBB02)
	res := h.create(t, subject, "op-fence-replay", "25.00")
	paid := h.stripe.pay(res.SessionID)
	h.ingest(t, checkoutCompletedEvent("evt_fence_replay", paid, false))

	stale := claimOne(t, h, "worker-a", time.Second)
	h.advance(2 * time.Second)

	replayed, err := h.store.ReplayInboxEvent(context.Background(), "evt_fence_replay",
		"oncall@tokevo.test", "", "customer reports no credit", h.now)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replayed.ClaimGeneration <= stale.ClaimGeneration {
		t.Fatalf("a replay must advance the fencing token: %d -> %d",
			stale.ClaimGeneration, replayed.ClaimGeneration)
	}

	ferr := h.store.FailInboxEvent(context.Background(), stale.Claim(),
		"whatever the stale worker thought", h.now.Add(time.Hour), "")
	if ferr == nil {
		t.Fatal("a stale claim must not be able to fail an event an operator just re-opened")
	}
	if state := h.inboxState(t, "evt_fence_replay"); state != "received" {
		t.Errorf("inbox state = %q, want received: the replay must survive", state)
	}

	h.drain(t)
	h.assertCreditedOnce(t, subject, res.DepositID, "25.00")
}

func TestAFencedOutDrainDoesNotRecordAFailure(t *testing.T) {
	h := newHarness(t)
	subject := h.subject(t, 0xBB03)
	res := h.create(t, subject, "op-fence-drain", "25.00")
	sess := h.stripe.session(res.SessionID)
	h.ingest(t, unboundIntentSucceededEvent("evt_fence_drain", "pi_fence_001", sess, false,
		subject, res.DepositID, ""))

	stale := claimOne(t, h, "worker-a", time.Second)
	h.advance(2 * time.Second)
	current := claimOne(t, h, "worker-b", time.Minute)

	if err := h.store.FailInboxEvent(context.Background(), stale.Claim(),
		"stale failure", h.now.Add(time.Hour), ""); err == nil {
		t.Fatal("the stale failure must be refused")
	}
	if state := h.inboxState(t, "evt_fence_drain"); state != "processing" {
		t.Errorf("inbox state = %q, want processing", state)
	}
	if err := h.store.FailInboxEvent(context.Background(), current.Claim(),
		"the real failure", h.now.Add(time.Hour), ""); err != nil {
		t.Fatalf("the current holder must be able to fail the event: %v", err)
	}
	if state := h.inboxState(t, "evt_fence_drain"); state != "failed" {
		t.Errorf("inbox state = %q, want failed", state)
	}
	if d := h.deposit(t, res.DepositID); !d.CreditedPrincipal.IsZero() {
		t.Errorf("credited %s along the way", d.CreditedPrincipal)
	}
}
