package deposits_test

import (
	"context"
	"testing"
	"time"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/infrastructure/ledger"
)

type listGateStore struct {
	*ledger.Store
	afterList func()
}

func (s listGateStore) ListAutoTopupCandidates(ctx context.Context, now time.Time, limit int) ([]billing.AutoTopupCandidate, error) {
	out, err := s.Store.ListAutoTopupCandidates(ctx, now, limit)
	if s.afterList != nil {
		s.afterList()
	}
	return out, err
}

func TestOverlappingAutoTopupPassesChargeAWalletOnce(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	subject := h.subject(t, 0x2530)
	h.saveCard(t, subject, "si-overlap", "visa", "4242")
	if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{
		SubjectID: subject, Enabled: true, Threshold: "10", Amount: "20",
	}); err != nil {
		t.Fatalf("enable: %v", err)
	}

	base := h.now
	oldListed := make(chan struct{})
	oldGo := make(chan struct{})
	oldStore := listGateStore{Store: h.store, afterList: func() {
		close(oldListed)
		<-oldGo
	}}
	oldPass, err := deposits.New(oldStore, h.registry, h.depositConfig(), deposits.NewMetrics(),
		func() time.Time { return base })
	if err != nil {
		t.Fatal(err)
	}
	newPass, err := deposits.New(h.store, h.registry, h.depositConfig(), deposits.NewMetrics(),
		func() time.Time { return base.Add(3 * time.Minute) })
	if err != nil {
		t.Fatal(err)
	}

	intentsBefore, _, _, _, _ := h.stripe.selfServeCounts()

	var oldRes, newRes deposits.AutoTopupResult
	var oldErr, newErr error
	oldDone := make(chan struct{})
	go func() {
		defer close(oldDone)
		oldRes, oldErr = oldPass.RunAutoTopup(ctx, 30*time.Second)
	}()
	<-oldListed

	hold := h.stripe.holdNext(&h.stripe.intentHold)
	newDone := make(chan struct{})
	go func() {
		defer close(newDone)
		newRes, newErr = newPass.RunAutoTopup(ctx, 30*time.Second)
	}()
	select {
	case <-hold.arrived:
	case <-time.After(20 * time.Second):
		t.Fatal("the new pass never reached the provider")
	}

	close(oldGo)
	select {
	case <-oldDone:
	case <-time.After(20 * time.Second):
		close(hold.release)
		t.Fatal("the old pass blocked behind the new pass's in-flight provider call")
	}
	close(hold.release)
	<-newDone

	if oldErr != nil || newErr != nil {
		t.Fatalf("passes: old err=%v new err=%v", oldErr, newErr)
	}
	intentsAfter, _, _, _, _ := h.stripe.selfServeCounts()
	deps, err := h.store.ListDepositsBySubject(ctx, billing.DepositHistoryQuery{SubjectID: subject})
	if err != nil {
		t.Fatalf("list deposits: %v", err)
	}
	t.Logf("old pass %+v; new pass %+v; provider intent creates %d; deposits %d",
		oldRes, newRes, intentsAfter-intentsBefore, len(deps))
	if got := intentsAfter - intentsBefore; got != 1 {
		t.Fatalf("overlapping passes asked the provider to charge the card %d times; want exactly 1", got)
	}
	if len(deps) != 1 || deps[0].Kind != billing.DepositKindAutoTopup {
		t.Fatalf("deposits = %+v; want exactly one auto top-up", deps)
	}
	if oldRes.Charged+newRes.Charged != 1 {
		t.Fatalf("charged old=%d new=%d; want exactly one", oldRes.Charged, newRes.Charged)
	}
	h.assertCreditedOnce(t, subject, deps[0].DepositID, "20")
	h.assertInvariants(t)
}
