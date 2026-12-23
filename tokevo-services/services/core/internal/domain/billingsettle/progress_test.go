package billingsettle

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
)

type memEvidence map[uuid.UUID]SettleRequest

func (m memEvidence) Remember(_ context.Context, id uuid.UUID, req SettleRequest) (*SettleRequest, error) {
	if kept, ok := m[id]; ok && !kept.Provisional {
		return &kept, nil
	}
	req.Attempt = nil
	m[id] = req
	return &req, nil
}

func (m memEvidence) Recall(_ context.Context, id uuid.UUID) (*SettleRequest, error) {
	if req, ok := m[id]; ok {
		return &req, nil
	}
	return nil, nil
}

func finalizerWithEvidence(st *memStores, providers *memProviders, ev ProviderEvidence, kept memEvidence) *Finalizer {
	settler := testSettler(st)
	settler.deps.Evidence = kept
	return NewFinalizer(settler, memAttempts{s: st}, providers, ev, &fixedClock{at: testNow},
		FinalizerConfig{Batch: 10, Lease: time.Minute, OwnerID: "finalizer-test"}, zerolog.Nop())
}

// TestTheFinalizerChargesWhatWasReportedBeforeCoreDied: a request whose handler
// never came back is charged for the usage the provider had reported, instead of
// being released with nothing.
func TestTheFinalizerChargesWhatWasReportedBeforeCoreDied(t *testing.T) {
	s, kept := newStores(), memEvidence{}
	a := abandon(s, billableAttempt(s, "2.000000000000"))
	fin := finalizerWithEvidence(s, newProviders(), nil, kept)
	if err := fin.settler.RememberProgress(context.Background(), a, observedCost("0.300000000000"), "openai", "pv1"); err != nil {
		t.Fatal(err)
	}
	out, err := fin.Sweep(context.Background())
	if err != nil || out.Settled != 1 {
		t.Fatalf("sweep = %+v, %v; want one settlement", out, err)
	}
	res := s.resolutions[a.ExecutionID]
	if res.Kind != billingcontract.ResolutionCapture || !res.Money.CustomerCharge.Equal(decimal.RequireFromString("0.3")) {
		t.Fatalf("resolution = %s for %s, want a capture of 0.3", res.Kind, res.Money.CustomerCharge)
	}
}

// TestProgressNeverBeatsTheProvidersOwnAnswer: AT-26 prefers authoritative
// evidence, so a provider that can be asked is asked first.
func TestProgressNeverBeatsTheProvidersOwnAnswer(t *testing.T) {
	s, kept, providers := newStores(), memEvidence{}, newProviders()
	a := abandon(s, billableAttempt(s, "2.000000000000"))
	id := "req_1"
	annotatedChild(providers, a, "openai", "0.100000000000", &id)
	fin := finalizerWithEvidence(s, providers, &stubEvidence{queryable: true, found: true, obs: observedCost("1.200000000000")}, kept)
	if err := fin.settler.RememberProgress(context.Background(), a, observedCost("0.300000000000"), "openai", "pv1"); err != nil {
		t.Fatal(err)
	}
	if _, err := fin.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := s.resolutions[a.ExecutionID].Money.CustomerCharge; !got.Equal(decimal.RequireFromString("1.2")) {
		t.Fatalf("charge = %s, want the provider's 1.2", got)
	}
}

// TestProgressWaitsUntilTheRequestCannotBeRunning: a stranded attempt is
// claimable at once, but its handler may still arrive with the final report.
func TestProgressWaitsUntilTheRequestCannotBeRunning(t *testing.T) {
	s, kept := newStores(), memEvidence{}
	a := billableAttempt(s, "2.000000000000")
	a.State = billingcontract.AttemptUncertain
	s.attempts[a.ExecutionID] = *a
	fin := finalizerWithEvidence(s, newProviders(), nil, kept)
	if err := fin.settler.RememberProgress(context.Background(), a, observedCost("0.300000000000"), "openai", "pv1"); err != nil {
		t.Fatal(err)
	}
	out, err := fin.Sweep(context.Background())
	if err != nil || out.Settled != 0 || out.Deferred != 1 {
		t.Fatalf("sweep = %+v, %v; want it deferred", out, err)
	}
}
