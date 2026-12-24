package deposits

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"tokevo/billing/internal/domain/billing"
)

type fakeLease struct {
	held     bool
	err      error
	names    []string
	releases int
}

func (l *fakeLease) Owner() string { return "test-owner" }

func (l *fakeLease) Guarded(
	ctx context.Context, name string,
	_, _ time.Duration,
	_ func() time.Time,
	fn func(context.Context) error,
) (bool, error) {
	l.names = append(l.names, name)
	if l.err != nil {
		return false, l.err
	}
	if l.held {
		return false, nil
	}
	defer func() { l.releases++ }()
	return true, fn(ctx)
}

type sweepStore struct {
	billing.DepositStore

	page      []billing.Deposit
	pageErr   error
	pageCalls int

	inbox     []billing.PaymentEvent
	inboxErr  error
	inboxSeen int

	gauges     billing.DepositGaugeSnapshot
	gaugeErr   error
	gaugeCalls int
	outcomes   int
	watermarks map[billing.ProviderName]billing.DisputeDiscoveryWatermark
}

func (s *sweepStore) ListNonterminalDeposits(
	_ context.Context, _ billing.DepositSweepQuery) ([]billing.Deposit, error) {
	s.pageCalls++
	if s.pageErr != nil {
		return nil, s.pageErr
	}
	return s.page, nil
}

func (s *sweepStore) InboxBacklog(_ context.Context, _ time.Time) (int, time.Time, error) {
	s.inboxSeen++
	if s.inboxErr != nil || len(s.inbox) == 0 {
		return 0, time.Time{}, s.inboxErr
	}
	oldest := s.inbox[0].ReceivedAt
	for _, ev := range s.inbox {
		if ev.ReceivedAt.Before(oldest) {
			oldest = ev.ReceivedAt
		}
	}
	return len(s.inbox), oldest, nil
}

func (s *sweepStore) RecordReconcileOutcome(
	_ context.Context, _ string, _ int, _ time.Time, _ string) error {
	s.outcomes++
	return nil
}

func (s *sweepStore) DepositGauges(_ context.Context) (billing.DepositGaugeSnapshot, error) {
	s.gaugeCalls++
	if s.gaugeErr != nil {
		return billing.DepositGaugeSnapshot{}, s.gaugeErr
	}
	return s.gauges, nil
}

func (s *sweepStore) ReadDisputeDiscoveryWatermark(_ context.Context, p billing.ProviderName) (billing.DisputeDiscoveryWatermark, bool, error) {
	wm, ok := s.watermarks[p]
	return wm, ok, nil
}

func (s *sweepStore) PutDisputeDiscoveryWatermark(_ context.Context, wm billing.DisputeDiscoveryWatermark) error {
	if s.watermarks == nil {
		s.watermarks = map[billing.ProviderName]billing.DisputeDiscoveryWatermark{}
	}
	s.watermarks[wm.Provider] = wm
	return nil
}

type discoveringProvider struct {
	refusingProvider
	err   error
	calls *int
}

func (d discoveringProvider) Name() billing.ProviderName { return billing.ProviderAirwallex }
func (d discoveringProvider) Capabilities() billing.ProviderCapabilities {
	return billing.ProviderCapabilities{DisputeListingByTime: true}
}
func (d discoveringProvider) DiscoverDisputes(_ context.Context, _, _ time.Time) (billing.DisputeDiscovery, error) {
	*d.calls++
	if d.err != nil {
		return billing.DisputeDiscovery{}, d.err
	}
	return billing.DisputeDiscovery{Complete: true}, nil
}

func (f *cycleFixture) withDiscovery(t *testing.T, listErr error) *int {
	t.Helper()
	calls := new(int)
	r, err := billing.NewProviderRegistry(billing.ProviderStripe, refusingProvider{},
		discoveringProvider{err: listErr, calls: calls})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.providers = r
	f.store.watermarks = map[billing.ProviderName]billing.DisputeDiscoveryWatermark{
		billing.ProviderAirwallex: {Provider: billing.ProviderAirwallex, UpdatedAt: f.now.Add(-2 * time.Hour), Window: time.Hour},
	}
	return calls
}

type fakeDisputes struct {
	billing.DisputeStore
	snap  billing.DisputeGaugeSnapshot
	err   error
	calls int
}

func (d *fakeDisputes) ListDisputesForReread(
	_ context.Context, _ billing.DisputeRereadQuery) ([]billing.DisputeListing, error) {
	return nil, nil
}

func (d *fakeDisputes) DisputeGauges(_ context.Context) (billing.DisputeGaugeSnapshot, error) {
	d.calls++
	if d.err != nil {
		return billing.DisputeGaugeSnapshot{}, d.err
	}
	return d.snap, nil
}

type fakeRefunds struct {
	billing.RefundStore
	snap  billing.RefundGaugeSnapshot
	err   error
	calls int
}

func (r *fakeRefunds) ListRefundOrdersForResume(
	_ context.Context, _ billing.RefundOrderResumeQuery) ([]billing.RefundOrder, error) {
	return nil, nil
}

func (r *fakeRefunds) RefundGauges(_ context.Context) (billing.RefundGaugeSnapshot, error) {
	r.calls++
	if r.err != nil {
		return billing.RefundGaugeSnapshot{}, r.err
	}
	return r.snap, nil
}

type refusingProvider struct {
	billing.PaymentProvider
}

func (refusingProvider) Name() billing.ProviderName { return billing.ProviderStripe }
func (refusingProvider) Livemode() bool             { return false }
func (refusingProvider) Capabilities() billing.ProviderCapabilities {
	return billing.ProviderCapabilities{HostedSessions: true}
}
func (refusingProvider) IdempotencyPolicy() billing.IdempotencyPolicy {
	return billing.IdempotencyPolicy{MaxKeyLen: 255, RetentionWindow: 24 * time.Hour}
}
func (refusingProvider) ReadPayment(
	_ context.Context, _ string) (billing.ProviderPaymentFacts, error) {
	return billing.ProviderPaymentFacts{}, errors.New("provider unreachable")
}

func refusingRegistry(t *testing.T) *billing.ProviderRegistry {
	t.Helper()
	r, err := billing.NewProviderRegistry(billing.ProviderStripe, refusingProvider{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type cycleFixture struct {
	svc      *Service
	worker   *Worker
	metrics  *Metrics
	store    *sweepStore
	disputes *fakeDisputes
	refunds  *fakeRefunds
	lease    *fakeLease
	now      time.Time
}

func newCycleFixture(t *testing.T) *cycleFixture {
	t.Helper()
	f := &cycleFixture{
		metrics:  NewMetrics(),
		store:    &sweepStore{},
		disputes: &fakeDisputes{},
		refunds:  &fakeRefunds{},
		lease:    &fakeLease{},
		now:      time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC),
	}
	f.svc = &Service{
		store:     f.store,
		providers: refusingRegistry(t),
		disputes:  f.disputes,
		refunds:   f.refunds,
		cfg:       Config{ReturnBaseURL: "https://api.tokevo.test"}.withDefaults(),
		metrics:   f.metrics,
		now:       func() time.Time { return f.now },
	}
	f.worker = &Worker{
		svc:  f.svc,
		lock: f.lease,
		cfg:  WorkerConfig{}.withDefaults(),
		now:  func() time.Time { return f.now },
	}
	return f
}

func (f *cycleFixture) spec(job string) loopSpec {
	return loopSpec{
		name: "billing:" + job, job: job, kind: job,
		interval: time.Minute, atMostFor: time.Minute, atLeastFor: time.Second,
	}
}

func metricValue(t *testing.T, m prometheus.Metric) float64 {
	t.Helper()
	var out dto.Metric
	if err := m.Write(&out); err != nil {
		t.Fatalf("read metric: %v", err)
	}
	switch {
	case out.Gauge != nil:
		return out.Gauge.GetValue()
	case out.Counter != nil:
		return out.Counter.GetValue()
	}
	t.Fatalf("metric is neither a gauge nor a counter: %v", out.String())
	return 0
}

func lastSuccess(t *testing.T, m *Metrics, job string) float64 {
	t.Helper()
	return metricValue(t, m.JobLastSuccess.WithLabelValues(job))
}

func panicCount(t *testing.T, m *Metrics, job string) float64 {
	t.Helper()
	return metricValue(t, m.JobPanics.WithLabelValues(job))
}

func gaugeOf(t *testing.T, g prometheus.Gauge) float64 {
	t.Helper()
	return metricValue(t, g)
}

func TestACyclePanicIsContainedCountedAndTheLoopKeepsTicking(t *testing.T) {
	f := newCycleFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const wanted = 3
	calls := 0
	done := make(chan struct{})
	spec := f.spec(jobDepositScanFull)
	spec.interval = time.Millisecond

	go func() {
		defer close(done)
		f.worker.loop(ctx, spec, func(context.Context) error {
			calls++
			if calls >= wanted {
				cancel()
			}
			panic("a deposit row the sweep could not read")
		})
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop never returned; a panicking pass has hung or killed it")
	}

	if calls < wanted {
		t.Fatalf("the pass ran %d times, want at least %d: a loop that stops after the first "+
			"panic has taken the deposit machinery down with one bad row", calls, wanted)
	}
	if got := panicCount(t, f.metrics, jobDepositScanFull); got != float64(calls) {
		t.Errorf("tokevo_billing_job_panics_total{job=%q} = %v, want %v (one per panicking pass)",
			jobDepositScanFull, got, float64(calls))
	}
	if got := panicCount(t, f.metrics, jobInboxDrain); got != 0 {
		t.Errorf("the drain's panic counter moved to %v; the label is not per-loop", got)
	}
	if got := lastSuccess(t, f.metrics, jobDepositScanFull); got != 0 {
		t.Errorf("a panicking cycle stamped a success at %v", got)
	}
}

func TestAPanicLeavesTheLeaseReleasable(t *testing.T) {
	f := newCycleFixture(t)
	f.worker.runCycle(context.Background(), f.spec(jobDepositScanFull),
		func(context.Context) error { panic("boom") })
	if len(f.lease.names) != 1 {
		t.Fatalf("the cycle took the lease %d times, want 1", len(f.lease.names))
	}
	f.worker.runCycle(context.Background(), f.spec(jobDepositScanFull),
		func(context.Context) error { return nil })
	if got := lastSuccess(t, f.metrics, jobDepositScanFull); got != float64(f.now.Unix()) {
		t.Errorf("the cycle after a panic did not record a success (%v)", got)
	}
}

func TestALeaseHeldElsewhereIncrementsSkippedLock(t *testing.T) {
	f := newCycleFixture(t)
	f.lease.held = true
	spec := f.spec(jobDepositScanFull)
	spec.kind = string(ScanFull)

	f.worker.runCycle(context.Background(), spec, func(context.Context) error {
		t.Fatal("the pass ran while the lease was held elsewhere")
		return nil
	})

	got := metricValue(t, f.metrics.ReconcileSweeps.WithLabelValues(string(ScanFull), "skipped_lock"))
	if got != 1 {
		t.Errorf("reconcile_sweeps_total{kind=%q,outcome=\"skipped_lock\"} = %v, want 1",
			ScanFull, got)
	}
	if got := lastSuccess(t, f.metrics, jobDepositScanFull); got != 0 {
		t.Errorf("a skipped cycle stamped a success at %v", got)
	}
}

func TestAFailedDepositQueryStillRunsTheOtherPasses(t *testing.T) {
	f := newCycleFixture(t)
	f.store.pageErr = errors.New("deposits: relation does not exist")
	f.store.inbox = []billing.PaymentEvent{{
		ProviderEventID: "evt_stuck", Provider: "stripe", ReceivedAt: f.now.Add(-9 * time.Hour),
	}}
	f.disputes.snap = billing.DisputeGaugeSnapshot{
		OpenDisputes: 2, FrozenWallets: 1, OldestOpenedAt: f.now.Add(-72 * time.Hour),
	}
	f.refunds.snap = billing.RefundGaugeSnapshot{
		InFlight: 3, OldestCreatedAt: f.now.Add(-30 * time.Minute),
	}
	f.store.gauges = billing.DepositGaugeSnapshot{
		Nonterminal: 5, OldestCreatedAt: f.now.Add(-40 * time.Hour),
	}
	f.svc.markJobSuccess(jobDepositSweep)
	before := lastSuccess(t, f.metrics, jobDepositSweep)
	f.now = f.now.Add(time.Hour)

	err := f.worker.fullSweepOnce(context.Background())
	if err == nil {
		t.Fatal("a sweep whose deposit query failed returned nil; the scheduler cannot " +
			"distinguish it from a clean run")
	}

	if got := gaugeOf(t, f.metrics.StuckInboxEvents); got != 1 {
		t.Errorf("tokevo_billing_inbox_stuck_events = %v, want 1: the inbox pass did not run", got)
	}
	if got := gaugeOf(t, f.metrics.OpenDisputes); got != 2 {
		t.Errorf("tokevo_billing_disputes_open = %v, want 2: the dispute pass did not run", got)
	}
	if got := gaugeOf(t, f.metrics.FrozenWallets); got != 1 {
		t.Errorf("tokevo_billing_wallets_frozen_by_dispute = %v, want 1: the freeze signal "+
			"rides on the dispute pass and did not run", got)
	}
	if got := gaugeOf(t, f.metrics.RefundOrdersInFlight); got != 3 {
		t.Errorf("tokevo_billing_refund_orders_in_flight = %v, want 3: the refund pass did not run", got)
	}
	if got := gaugeOf(t, f.metrics.NonterminalDeposits); got != 5 {
		t.Errorf("tokevo_billing_deposits_nonterminal = %v, want 5: the deposit gauges come "+
			"from a different query and must survive a broken page", got)
	}
	if f.store.inboxSeen != 1 || f.disputes.calls != 1 || f.refunds.calls != 1 {
		t.Errorf("passes ran inbox=%d disputes=%d refunds=%d, want 1 each",
			f.store.inboxSeen, f.disputes.calls, f.refunds.calls)
	}

	if got := lastSuccess(t, f.metrics, jobDepositSweep); got != before {
		t.Errorf("the failed deposit pass stamped %v, want the stale %v: a job that failed "+
			"must not report a fresh success, or nothing can tell a stale gauge from a good one",
			got, before)
	}
	for _, job := range []string{jobInboxSweep, jobDisputeSweep, jobRefundOrderSweep} {
		if got := lastSuccess(t, f.metrics, job); got != float64(f.now.Unix()) {
			t.Errorf("last_success_timestamp_seconds{job=%q} = %v, want %v",
				job, got, float64(f.now.Unix()))
		}
	}
}

func TestEveryPassErrorIsCollected(t *testing.T) {
	f := newCycleFixture(t)
	f.store.pageErr = errors.New("deposit page is broken")
	f.store.inboxErr = errors.New("inbox listing is broken")
	f.disputes.err = errors.New("dispute gauges are broken")
	f.refunds.err = errors.New("refund gauges are broken")
	f.withDiscovery(t, errors.New("dispute listing is broken"))

	err := f.worker.fullSweepOnce(context.Background())
	if err == nil {
		t.Fatal("five failed passes returned nil")
	}
	for _, want := range []string{
		"deposit page is broken",
		"inbox listing is broken",
		"dispute gauges are broken",
		"dispute listing is broken",
		"refund gauges are broken",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the joined error does not mention %q:\n%s", want, err.Error())
		}
	}
	for _, job := range []string{jobDepositSweep, jobInboxSweep, jobDisputeSweep, jobDisputeDiscovery, jobRefundOrderSweep} {
		if got := lastSuccess(t, f.metrics, job); got != 0 {
			t.Errorf("job %q stamped a success (%v) on a pass that failed", job, got)
		}
	}
}

func TestAFailedDiscoveryPassIsIsolatedAndUnstamped(t *testing.T) {
	f := newCycleFixture(t)
	listed := f.withDiscovery(t, errors.New("airwallex dispute listing is down"))
	f.svc.markJobSuccess(jobDisputeDiscovery)
	before := lastSuccess(t, f.metrics, jobDisputeDiscovery)
	f.now = f.now.Add(time.Hour)

	err := f.worker.fullSweepOnce(context.Background())
	if err == nil || !strings.Contains(err.Error(), "airwallex dispute listing is down") {
		t.Fatalf("a failed discovery pass must fail the sweep and be named, got %v", err)
	}
	if *listed != 1 {
		t.Errorf("listed %d times, want 1", *listed)
	}
	if got := lastSuccess(t, f.metrics, jobDisputeDiscovery); got != before {
		t.Errorf("the failed discovery pass stamped %v, want the stale %v", got, before)
	}
	for _, job := range []string{jobDepositSweep, jobInboxSweep, jobDisputeSweep, jobRefundOrderSweep} {
		if got := lastSuccess(t, f.metrics, job); got != float64(f.now.Unix()) {
			t.Errorf("last_success_timestamp_seconds{job=%q} = %v, want %v: the other passes must still run",
				job, got, float64(f.now.Unix()))
		}
	}
	if f.store.inboxSeen != 1 || f.disputes.calls != 1 || f.refunds.calls != 1 {
		t.Errorf("passes ran inbox=%d disputes=%d refunds=%d, want 1 each",
			f.store.inboxSeen, f.disputes.calls, f.refunds.calls)
	}
}

func TestACleanSweepStampsEveryPass(t *testing.T) {
	f := newCycleFixture(t)
	listed := f.withDiscovery(t, nil)
	if err := f.worker.fullSweepOnce(context.Background()); err != nil {
		t.Fatalf("a clean sweep returned %v", err)
	}
	for _, job := range []string{jobDepositSweep, jobInboxSweep, jobDisputeSweep, jobDisputeDiscovery, jobRefundOrderSweep} {
		if got := lastSuccess(t, f.metrics, job); got != float64(f.now.Unix()) {
			t.Errorf("last_success_timestamp_seconds{job=%q} = %v, want %v",
				job, got, float64(f.now.Unix()))
		}
	}
	if *listed != 1 {
		t.Errorf("the discovery pass listed %d times, want 1: the clean stamp must come from a pass that RAN", *listed)
	}
	f.worker.runCycle(context.Background(), f.spec(jobDepositScanFull), f.worker.fullSweepOnce)
	if got := lastSuccess(t, f.metrics, jobDepositScanFull); got != float64(f.now.Unix()) {
		t.Errorf("the loop-level stamp for %q is %v, want %v",
			jobDepositScanFull, got, float64(f.now.Unix()))
	}
}

func depositOnPage(id string, created time.Time) billing.Deposit {
	return billing.Deposit{
		DepositID:         id,
		Provider:          billing.ProviderStripe,
		PaymentStatus:     billing.PaymentCheckoutCreated,
		ProviderSessionID: "cs_" + id,
		CreatedAt:         created,
	}
}

func TestTheAgeGaugeComesFromTheAggregateNotThePage(t *testing.T) {
	f := newCycleFixture(t)
	f.store.page = []billing.Deposit{
		depositOnPage("young-a", f.now.Add(-30*time.Minute)),
		depositOnPage("young-b", f.now.Add(-20*time.Minute)),
		depositOnPage("young-c", f.now.Add(-10*time.Minute)),
	}
	oldest := 11 * 24 * time.Hour
	f.store.gauges = billing.DepositGaugeSnapshot{
		Nonterminal:     9,
		OldestCreatedAt: f.now.Add(-oldest),
	}

	res, err := f.svc.Scan(context.Background(), ScanOptions{
		Kind: ScanFull, Limit: 3, AlertAfter: 6 * time.Hour,
	})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if res.Visited != 3 {
		t.Fatalf("the pass visited %d deposits, want its page of 3", res.Visited)
	}
	if got := gaugeOf(t, f.metrics.OldestNonterminalAgeSeconds); got != oldest.Seconds() {
		t.Errorf("tokevo_billing_deposits_oldest_nonterminal_age_seconds = %v, want %v: the "+
			"gauge is being computed from the sweep's page, which cannot contain the oldest "+
			"deposits when there is a backlog (the page's own oldest is %v)",
			got, oldest.Seconds(), (30 * time.Minute).Seconds())
	}
	if got := gaugeOf(t, f.metrics.NonterminalDeposits); got != 9 {
		t.Errorf("tokevo_billing_deposits_nonterminal = %v, want 9: a count taken off a capped "+
			"page stops growing at the cap and reports a healthy number for an unhealthy backlog", got)
	}
	if f.store.gaugeCalls != 1 {
		t.Errorf("the aggregate was read %d times, want exactly 1 per full sweep", f.store.gaugeCalls)
	}
}

func TestTheShortScanPublishesNoGauges(t *testing.T) {
	f := newCycleFixture(t)
	f.store.gauges = billing.DepositGaugeSnapshot{Nonterminal: 9}
	if _, err := f.svc.Scan(context.Background(), ScanOptions{
		Kind: ScanShort, Limit: 3, AlertAfter: time.Hour,
	}); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if f.store.gaugeCalls != 0 {
		t.Errorf("the short scan read the gauge aggregate %d times, want 0", f.store.gaugeCalls)
	}
}

func TestParkedDepositsAppearOnTheirOwnGauges(t *testing.T) {
	f := newCycleFixture(t)
	parkedFor := 4 * 24 * time.Hour
	f.store.gauges = billing.DepositGaugeSnapshot{
		Nonterminal:    0,
		Parked:         2,
		OldestParkedAt: f.now.Add(-parkedFor),
	}
	if _, err := f.svc.Scan(context.Background(), ScanOptions{
		Kind: ScanFull, Limit: 100, AlertAfter: 6 * time.Hour,
	}); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if got := gaugeOf(t, f.metrics.ParkedDeposits); got != 2 {
		t.Errorf("tokevo_billing_deposits_parked = %v, want 2", got)
	}
	if got := gaugeOf(t, f.metrics.OldestParkedAgeSeconds); got != parkedFor.Seconds() {
		t.Errorf("tokevo_billing_deposits_oldest_parked_age_seconds = %v, want %v",
			got, parkedFor.Seconds())
	}
	if got := gaugeOf(t, f.metrics.NonterminalDeposits); got != 0 {
		t.Errorf("tokevo_billing_deposits_nonterminal = %v, want 0", got)
	}
}

func TestAFailedAggregateLeavesTheGaugesAloneAndFailsThePass(t *testing.T) {
	f := newCycleFixture(t)
	f.store.gauges = billing.DepositGaugeSnapshot{Nonterminal: 7, Parked: 2,
		OldestCreatedAt: f.now.Add(-8 * time.Hour), OldestParkedAt: f.now.Add(-time.Hour)}
	if _, err := f.svc.Scan(context.Background(), ScanOptions{
		Kind: ScanFull, Limit: 10, AlertAfter: 6 * time.Hour,
	}); err != nil {
		t.Fatalf("the healthy pass failed: %v", err)
	}

	f.store.gaugeErr = errors.New("aggregate query failed")
	if _, err := f.svc.Scan(context.Background(), ScanOptions{
		Kind: ScanFull, Limit: 10, AlertAfter: 6 * time.Hour,
	}); err == nil {
		t.Fatal("a sweep that could not read its gauges returned nil, so its liveness stamp " +
			"would advance and the stale gauges would look fresh")
	}
	if got := gaugeOf(t, f.metrics.NonterminalDeposits); got != 7 {
		t.Errorf("tokevo_billing_deposits_nonterminal = %v after a failed read, want the "+
			"retained 7 (a published zero resolves every outstanding-money alert)", got)
	}
	if got := gaugeOf(t, f.metrics.ParkedDeposits); got != 2 {
		t.Errorf("tokevo_billing_deposits_parked = %v after a failed read, want the retained 2", got)
	}
	if got := metricValue(t,
		f.metrics.ReconcileSweeps.WithLabelValues(string(ScanFull), "gauge_error")); got != 1 {
		t.Errorf("reconcile_sweeps_total{kind=\"full\",outcome=\"gauge_error\"} = %v, want 1", got)
	}
}

func TestAStoreWithoutTheAggregatePortFallsBackToThePage(t *testing.T) {
	f := newCycleFixture(t)
	f.store.page = []billing.Deposit{depositOnPage("only", f.now.Add(-2*time.Hour))}
	f.svc.store = gaugelessStore{inner: f.store}
	if _, err := f.svc.Scan(context.Background(), ScanOptions{
		Kind: ScanFull, Limit: 10, AlertAfter: 6 * time.Hour,
	}); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if got := gaugeOf(t, f.metrics.OldestNonterminalAgeSeconds); got != (2 * time.Hour).Seconds() {
		t.Errorf("the fallback published %v, want the page's own %v",
			got, (2 * time.Hour).Seconds())
	}
}

type gaugelessStore struct {
	billing.DepositStore
	inner *sweepStore
}

func (g gaugelessStore) ListNonterminalDeposits(
	ctx context.Context, q billing.DepositSweepQuery) ([]billing.Deposit, error) {
	return g.inner.ListNonterminalDeposits(ctx, q)
}

func (g gaugelessStore) RecordReconcileOutcome(
	ctx context.Context, id string, attempts int, next time.Time, lastErr string) error {
	return g.inner.RecordReconcileOutcome(ctx, id, attempts, next, lastErr)
}

func (g gaugelessStore) ReadDeposit(ctx context.Context, id string) (billing.Deposit, error) {
	return g.inner.ReadDeposit(ctx, id)
}

func TestASweepThatFailedTwiceSaysSo(t *testing.T) {
	gaugeErr := errors.New("aggregate query failed")

	for _, tc := range []struct {
		name     string
		failed   int
		gaugeErr error
		want     string
	}{
		{"a clean pass", 0, nil, "ok"},
		{"deposits that would not reconcile", 3, nil, "partial"},
		{"a gauge that would not read", 0, gaugeErr, "gauge_error"},
		{"both, and neither hides the other", 3, gaugeErr, "partial_gauge_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sweepOutcome(tc.failed, tc.gaugeErr); got != tc.want {
				t.Errorf("sweepOutcome(%d, %v) = %q, want %q", tc.failed, tc.gaugeErr, got, tc.want)
			}
		})
	}
}
