package ledgerjobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"tokevo/billing/internal/domain/billing"
)

type fakeStore struct {
	lots       []billing.LapsedGrant
	expireErr  map[string]error
	expired    []billing.ExpireGrantCommand
	subjects   []string
	checked    []string
	violations map[string][]billing.InvariantFailure
}

func (f *fakeStore) ListLapsedGrants(context.Context, time.Time, int) ([]billing.LapsedGrant, error) {
	return f.lots, nil
}
func (f *fakeStore) LapsedCreditTotals(context.Context, time.Time) (billing.LapsedCreditTotals, error) {
	return billing.LapsedCreditTotals{Lots: 2, Amount: "12.500000000000"}, nil
}
func (f *fakeStore) ExpireGrant(_ context.Context, cmd billing.ExpireGrantCommand) (billing.EffectResult, error) {
	f.expired = append(f.expired, cmd)
	return billing.EffectResult{}, f.expireErr[cmd.GrantID]
}
func (f *fakeStore) ListWalletSubjects(_ context.Context, after string, limit int) ([]string, error) {
	var out []string
	for _, s := range f.subjects {
		if s > after && len(out) < limit {
			out = append(out, s)
		}
	}
	return out, nil
}
func (f *fakeStore) CheckWalletInvariants(_ context.Context, subject string) ([]billing.InvariantFailure, error) {
	f.checked = append(f.checked, subject)
	return f.violations[subject], nil
}

func value(t *testing.T, m prometheus.Metric) float64 {
	t.Helper()
	var out dto.Metric
	if err := m.Write(&out); err != nil {
		t.Fatal(err)
	}
	return out.GetGauge().GetValue() + out.GetCounter().GetValue()
}

type openLease struct{}

func (openLease) Guarded(ctx context.Context, _ string, _, _ time.Duration, _ func() time.Time,
	fn func(context.Context) error) (bool, error) {
	return true, fn(ctx)
}

func newRunner(s Store, writeOff bool) *Runner {
	return New(s, openLease{}, writeOff, func() time.Time { return time.Unix(1_800_000_000, 0).UTC() })
}

// The write-off is irreversible, so with the setting off nothing may be expired
// while the operator can still see how much has lapsed.
func TestExpiryIsReportedButNotWrittenUnlessTurnedOn(t *testing.T) {
	store := &fakeStore{lots: []billing.LapsedGrant{{SubjectID: "org_a", GrantID: "g1"}}}
	r := newRunner(store, false)
	if err := r.expireOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.expired) != 0 {
		t.Fatalf("expired %+v with the write-off setting off", store.expired)
	}
	if got := value(t, r.metrics.lapsedAmount); got != 12.5 {
		t.Errorf("lapsed credit gauge = %v, want 12.5", got)
	}
	if got := value(t, r.metrics.lapsedLots); got != 2 {
		t.Errorf("lapsed lots gauge = %v, want 2", got)
	}
}

func TestOneLotCannotStopTheExpirySweep(t *testing.T) {
	store := &fakeStore{
		lots: []billing.LapsedGrant{{GrantID: "held"}, {GrantID: "broken"}, {GrantID: "good"}},
		expireErr: map[string]error{
			"held":   billing.ErrConflict(billing.CodeGrantHasActiveHolds, "held", "LG-3", ""),
			"broken": billing.ErrInvariant("LG-1", "broken wallet"),
		},
	}
	r := newRunner(store, true)
	err := r.expireOnce(context.Background())
	if err == nil {
		t.Fatal("a lot that failed must fail the pass, so the job goes stale and alerts")
	}
	if len(store.expired) != 3 {
		t.Fatalf("the sweep stopped after %d of 3 lots", len(store.expired))
	}
	for _, cmd := range store.expired {
		if !cmd.DeferIfFrozen {
			t.Errorf("lot %s expired without deferring to a freeze", cmd.GrantID)
		}
	}
	for outcome, want := range map[string]float64{"written": 1, "deferred": 1, "error": 1} {
		if got := value(t, r.metrics.expiries.WithLabelValues(outcome)); got != want {
			t.Errorf("%s = %v, want %v", outcome, got, want)
		}
	}
}

func TestReconcileCoversEveryWalletAndStartsAgain(t *testing.T) {
	store := &fakeStore{violations: map[string][]billing.InvariantFailure{}}
	for i := 0; i < reconcileLimit+1; i++ {
		store.subjects = append(store.subjects, string(rune(0x1000+i)))
	}
	store.violations[store.subjects[3]] = []billing.InvariantFailure{{Rule: "LG-1", Message: "drift"}}
	r := newRunner(store, false)
	for i := 0; i < 2; i++ {
		if err := r.reconcileOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(store.checked) != len(store.subjects) {
		t.Fatalf("two passes checked %d wallets, want each of %d once", len(store.checked), len(store.subjects))
	}
	if got := value(t, r.metrics.violations.WithLabelValues("LG-1")); got != 1 {
		t.Errorf("violations = %v, want 1", got)
	}
	if err := r.reconcileOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.checked[len(store.subjects)] != store.subjects[0] {
		t.Error("the rotation did not start again from the first wallet")
	}
}

func TestAPanicIsContainedAndAFailureDoesNotStampSuccess(t *testing.T) {
	r := newRunner(&fakeStore{}, false)
	r.runCycle(context.Background(), "j", time.Minute, func(context.Context) error { panic("boom") })
	r.runCycle(context.Background(), "j", time.Minute, func(context.Context) error { return errors.New("no") })
	if got := value(t, r.metrics.panics.WithLabelValues("j")); got != 1 {
		t.Errorf("panics = %v, want 1", got)
	}
	if got := value(t, r.metrics.lastSuccess.WithLabelValues("j")); got != 0 {
		t.Errorf("a failed pass stamped success: %v", got)
	}
	r.runCycle(context.Background(), "j", time.Minute, func(context.Context) error { return nil })
	if got := value(t, r.metrics.lastSuccess.WithLabelValues("j")); got == 0 {
		t.Error("a clean pass did not stamp success")
	}
}
