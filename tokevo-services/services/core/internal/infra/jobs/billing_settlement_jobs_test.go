package jobs

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/domain/billing/billingsettle"
)

type panicSink struct {
	mu     sync.Mutex
	panics []string
}

func (p *panicSink) ChargeOutboxLag(int64, time.Duration, int64) {}
func (p *panicSink) UncertainBacklog(int64)                      {}
func (p *panicSink) ReconcileState(int64, int64)                 {}
func (p *panicSink) BreakerWorkPending(int64)                    {}

func (p *panicSink) CyclePanic(loop string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.panics = append(p.panics, loop)
}

func (p *panicSink) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.panics...)
}

type panickingGate struct{ calls atomic.Int64 }

func (g *panickingGate) DeliveryEnabled() bool {
	g.calls.Add(1)
	panic("malformed outbox row: index out of range [3] with length 0")
}

type stubChargeRepo struct{ billingcharge.Repository }

type stubChargeClock struct{}

func (stubChargeClock) Now() time.Time { return time.Unix(0, 0) }

type panickingAttempts struct {
	billingattempt.Repository
	calls atomic.Int64
}

func (p *panickingAttempts) ListFinalizable(context.Context, time.Time, int) ([]billingattempt.Attempt, error) {
	p.calls.Add(1)
	panic("malformed attempt row: nil AuthorizedAmount on a CREDIT_AUTHORIZED attempt")
}

type panickingReconcileRepo struct {
	billingsettle.ReconcileRepository
	calls atomic.Int64
}

func (p *panickingReconcileRepo) Watermark(context.Context) (time.Time, *uuid.UUID, error) {
	p.calls.Add(1)
	panic("reconciliation watermark: unexpected null in cursor id")
}

type erroringReconcileRepo struct {
	billingsettle.ReconcileRepository
}

func (erroringReconcileRepo) Watermark(context.Context) (time.Time, *uuid.UUID, error) {
	return time.Time{}, nil, errors.New("connection reset by peer")
}

type reconcileSink struct {
	panicSink
	inconsistent, undelivered int64
	writes                    int
}

func (r *reconcileSink) ReconcileState(inconsistent, undelivered int64) {
	r.inconsistent = inconsistent
	r.undelivered = undelivered
	r.writes++
}

type settleClock struct{}

func (settleClock) Now() time.Time { return time.Unix(0, 0) }

func TestTheChargeDispatcherSurvivesAPanickingPass(t *testing.T) {
	out := &syncWriter{}
	gate := &panickingGate{}
	sink := &panicSink{}
	d := billingcharge.NewDispatcher(&stubChargeRepo{}, nil, gate, stubChargeClock{}, "w",
		billingcharge.DispatcherConfig{}, zerolog.New(out))
	job := NewBillingChargeDispatcherJob(d, sink, time.Hour, zerolog.New(out))

	job.dispatch()

	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("the gate was called %d times, want 1 — the panic must have been raised "+
			"inside the pass", got)
	}
	assertPanicObserved(t, out, sink, job.PanicCount(), chargeDispatcherLoop)
}

func TestTheFinalizerSurvivesAPanickingPass(t *testing.T) {
	out := &syncWriter{}
	attempts := &panickingAttempts{}
	sink := &panicSink{}
	f := billingsettle.NewFinalizer(
		billingsettle.NewSettler(billingsettle.Deps{}, zerolog.New(out)),
		attempts, nil, nil, settleClock{}, billingsettle.FinalizerConfig{}, zerolog.New(out))
	job := NewBillingSettlementFinalizerJob(f, nil, sink, time.Hour, zerolog.New(out))

	job.sweep()

	if got := attempts.calls.Load(); got != 1 {
		t.Fatalf("the attempt store was called %d times, want 1", got)
	}
	assertPanicObserved(t, out, sink, job.PanicCount(), finalizerLoop)
}

func TestTheReconcilerSurvivesAPanickingPass(t *testing.T) {
	out := &syncWriter{}
	repo := &panickingReconcileRepo{}
	sink := &panicSink{}
	r := billingsettle.NewReconciler(repo, settleClock{}, 0, zerolog.New(out))
	job := NewBillingSettlementReconcilerJob(r, sink, true, time.Hour, zerolog.New(out))

	job.check()

	if got := repo.calls.Load(); got != 1 {
		t.Fatalf("the reconcile store was called %d times, want 1", got)
	}
	assertPanicObserved(t, out, sink, job.PanicCount(), reconcilerLoop)
}

func TestTheBreakerWorkDrainHasItsOwnGuard(t *testing.T) {
	out := &syncWriter{}
	sink := &panicSink{}
	settler := billingsettle.NewSettler(billingsettle.Deps{
		BreakerWork: &panickingBreakerWork{},
		Breaker:     stubTripper{},
	}, zerolog.New(out))
	job := NewBillingSettlementFinalizerJob(nil, settler, sink, time.Hour, zerolog.New(out))

	job.drainBreakerWork()

	if got := job.PanicCount(); got != 1 {
		t.Fatalf("PanicCount() = %d, want 1", got)
	}
	if seen := sink.seen(); len(seen) != 1 || seen[0] != breakerWorkLoop {
		t.Errorf("CyclePanic labels = %v, want exactly [%s]: the drain is a distinct loop "+
			"from the sweep it shares a goroutine with", seen, breakerWorkLoop)
	}
}

type panickingBreakerWork struct{ billingsettle.BreakerWork }

func (p *panickingBreakerWork) ClaimPending(context.Context, time.Time, int) ([]billingsettle.PendingTrip, error) {
	panic("breaker work: invalid decimal in excess column")
}

type stubTripper struct{}

func (stubTripper) Trip(context.Context, billingroute.Producer, string, string, decimal.Decimal, string) error {
	return nil
}

func assertPanicObserved(t *testing.T, out *syncWriter, sink *panicSink, count uint64, loop string) {
	t.Helper()
	if count != 1 {
		t.Errorf("PanicCount() = %d, want 1 — a recovered panic that is not counted is a "+
			"silent outage", count)
	}
	if seen := sink.seen(); len(seen) != 1 || seen[0] != loop {
		t.Errorf("CyclePanic labels = %v, want exactly [%s]. Without the metric, "+
			"\"this loop is crash-looping on one row\" is a log-reading exercise", seen, loop)
	}
	logged := out.String()
	if !strings.Contains(logged, `"level":"error"`) {
		t.Errorf("the panic was not logged at error level; log was:\n%s", logged)
	}
	if !strings.Contains(logged, `"loop":"`+loop+`"`) {
		t.Errorf("the log line does not name the loop; log was:\n%s", logged)
	}
	if !strings.Contains(logged, `"panics_total":1`) {
		t.Errorf("the running panic count was not logged; log was:\n%s", logged)
	}
	if !strings.Contains(logged, "billing_settlement_jobs.go") {
		t.Errorf("the logged stack does not reach the job, so the panic cannot be located; "+
			"log was:\n%s", logged)
	}
}

func TestASettlementLoopSurvivesRepeatedPanics(t *testing.T) {
	gate := &panickingGate{}
	d := billingcharge.NewDispatcher(&stubChargeRepo{}, nil, gate, stubChargeClock{}, "w",
		billingcharge.DispatcherConfig{}, testJobLogger())
	job := NewBillingChargeDispatcherJob(d, &panicSink{}, time.Millisecond, testJobLogger())

	job.Start()
	defer job.Stop()

	deadline := time.Now().Add(5 * time.Second)
	for job.PanicCount() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("the loop stopped after %d panics; a cycle panic must skip the cycle, "+
				"not end the loop", job.PanicCount())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestSettlementJobsStopCancelsThePassContext(t *testing.T) {
	t.Run("charge dispatcher", func(t *testing.T) {
		j := NewBillingChargeDispatcherJob(nil, nil, 0, testJobLogger())
		if err := j.jobContext().Err(); err != nil {
			t.Fatalf("a fresh job's context must be live, got %v", err)
		}
		j.Stop()
		requireCanceled(t, j.jobContext())

		ctx, cancel := context.WithTimeout(j.jobContext(), time.Minute)
		defer cancel()
		requireCanceled(t, ctx)
	})

	t.Run("finalizer", func(t *testing.T) {
		j := NewBillingSettlementFinalizerJob(nil, nil, nil, 0, testJobLogger())
		if err := j.jobContext().Err(); err != nil {
			t.Fatalf("a fresh job's context must be live, got %v", err)
		}
		j.Stop()
		requireCanceled(t, j.jobContext())
	})

	t.Run("reconciler", func(t *testing.T) {
		j := NewBillingSettlementReconcilerJob(nil, nil, true, 0, testJobLogger())
		if err := j.jobContext().Err(); err != nil {
			t.Fatalf("a fresh job's context must be live, got %v", err)
		}
		j.Stop()
		requireCanceled(t, j.jobContext())
	})

	t.Run("a disabled reconciler still releases its context", func(t *testing.T) {
		j := NewBillingSettlementReconcilerJob(nil, nil, false, 0, testJobLogger())
		j.Start()
		j.Stop()
		j.Stop()
		requireCanceled(t, j.jobContext())
	})

	t.Run("hand-built zero jobs do not panic", func(t *testing.T) {
		var dispatcher BillingChargeDispatcherJob
		var finalizer BillingSettlementFinalizerJob
		var reconciler BillingSettlementReconcilerJob
		for _, ctx := range []context.Context{
			dispatcher.jobContext(), finalizer.jobContext(), reconciler.jobContext(),
		} {
			if err := ctx.Err(); err != nil {
				t.Fatalf("a zero-valued job's context must be usable, got %v", err)
			}
		}
	})
}

func requireCanceled(t *testing.T, ctx context.Context) {
	t.Helper()
	if err := ctx.Err(); err != context.Canceled {
		t.Errorf("context error = %v, want context.Canceled: Stop must cancel the context "+
			"every pass derives from, or a shutdown waits out the pass's whole timeout", err)
	}
}

func TestAnUnknownDLQDepthDoesNotBecomeAFalsePage(t *testing.T) {
	const accumulating = "accumulating in the dead-letter queue"

	t.Run("a failed count is not compared and is not remembered", func(t *testing.T) {
		out := &syncWriter{}
		job := NewBillingChargeDispatcherJob(nil, &panicSink{}, time.Hour, zerolog.New(out))

		job.reportDLQ(billingcharge.UnknownCount)
		if strings.Contains(out.String(), accumulating) {
			t.Fatalf("a failed DLQ count paged about growth: %s", out.String())
		}
		job.reportDLQ(0)
		if strings.Contains(out.String(), accumulating) {
			t.Fatalf("an empty dead-letter queue paged after one failed count — the "+
				"sentinel was remembered as a depth: %s", out.String())
		}
	})

	t.Run("the last known depth survives a failed count", func(t *testing.T) {
		out := &syncWriter{}
		job := NewBillingChargeDispatcherJob(nil, &panicSink{}, time.Hour, zerolog.New(out))

		job.lastDLQ = 4
		job.reportDLQ(billingcharge.UnknownCount)
		job.reportDLQ(4)
		if strings.Contains(out.String(), accumulating) {
			t.Fatalf("an unchanged depth of 4 paged again after a failed count in "+
				"between; re-announcing a standing total is how the alert gets "+
				"muted: %s", out.String())
		}
		job.reportDLQ(5)
		if !strings.Contains(out.String(), accumulating) {
			t.Fatalf("growth from 4 to 5 did not page: %s", out.String())
		}
		if !strings.Contains(out.String(), `"new_since_last_pass":1`) {
			t.Errorf("the arrival count was not measured from the last KNOWN depth: %s",
				out.String())
		}
	})
}

type lagSink struct {
	panicSink
	pending, dlq int64
	oldest       time.Duration
	writes       int
}

func (l *lagSink) ChargeOutboxLag(pending int64, oldest time.Duration, dlq int64) {
	l.pending, l.oldest, l.dlq = pending, oldest, dlq
	l.writes++
}

func TestAFailedDispatchCyclePublishesTheUnknownSentinel(t *testing.T) {
	sink := &lagSink{}
	job := NewBillingChargeDispatcherJob(nil, sink, time.Hour, zerolog.Nop())

	ok := job.reportOutboxLag(billingcharge.DispatchResult{Pending: 7}, errors.New("connection reset"))
	if ok {
		t.Fatal("a failed cycle must stop the pass")
	}
	if sink.writes != 1 {
		t.Fatalf("the gauges were written %d times on a failed cycle, want 1 (the sentinel)", sink.writes)
	}
	if sink.pending != billingcharge.UnknownCount || sink.dlq != billingcharge.UnknownCount ||
		sink.oldest != billingcharge.UnknownAge {
		t.Errorf("a failed cycle published pending=%d oldest=%s dlq=%d, want the unknown sentinel on "+
			"all three: a frozen gauge is indistinguishable from a healthy one", sink.pending, sink.oldest, sink.dlq)
	}

	if !job.reportOutboxLag(billingcharge.DispatchResult{Pending: 3, OldestPending: time.Minute, DLQDepth: 1}, nil) {
		t.Fatal("a healthy cycle must continue")
	}
	if sink.pending != 3 || sink.oldest != time.Minute || sink.dlq != 1 {
		t.Errorf("healthy figures = %d/%s/%d", sink.pending, sink.oldest, sink.dlq)
	}
}

func TestAPanickingDispatchCyclePublishesTheUnknownSentinel(t *testing.T) {
	sink := &lagSink{}
	gate := &panickingGate{}
	d := billingcharge.NewDispatcher(&stubChargeRepo{}, nil, gate, stubChargeClock{}, "w",
		billingcharge.DispatcherConfig{}, testJobLogger())
	job := NewBillingChargeDispatcherJob(d, sink, time.Hour, testJobLogger())

	job.dispatch()

	if job.PanicCount() != 1 {
		t.Fatalf("PanicCount() = %d, want 1 — the panic must have been raised and recovered", job.PanicCount())
	}
	if sink.writes != 1 {
		t.Fatalf("the gauges were written %d times on a panicking cycle, want 1 (the sentinel)", sink.writes)
	}
	if sink.pending != billingcharge.UnknownCount || sink.dlq != billingcharge.UnknownCount ||
		sink.oldest != billingcharge.UnknownAge {
		t.Errorf("a panicking cycle published pending=%d oldest=%s dlq=%d, want the unknown sentinel "+
			"on all three: a frozen gauge is indistinguishable from a healthy one", sink.pending, sink.oldest, sink.dlq)
	}

	idle := &lagSink{}
	NewBillingChargeDispatcherJob(nil, idle, time.Hour, testJobLogger()).dispatch()
	if idle.writes != 0 {
		t.Errorf("a nil dispatcher wrote the gauges %d times, want 0", idle.writes)
	}
}

type finalizerSink struct {
	panicSink
	uncertain, breakerWork         int64
	uncertainWrites, breakerWrites int
}

func (f *finalizerSink) UncertainBacklog(n int64) {
	f.uncertain = n
	f.uncertainWrites++
}

func (f *finalizerSink) BreakerWorkPending(n int64) {
	f.breakerWork = n
	f.breakerWrites++
}

type erroringAttempts struct{ billingattempt.Repository }

func (erroringAttempts) ListFinalizable(context.Context, time.Time, int) ([]billingattempt.Attempt, error) {
	return nil, errors.New("connection reset by peer")
}

type erroringBreakerWork struct {
	billingsettle.BreakerWork
	depthOnly bool
}

func (e erroringBreakerWork) ClaimPending(context.Context, time.Time, int) ([]billingsettle.PendingTrip, error) {
	if e.depthOnly {
		return nil, nil
	}
	return nil, errors.New("connection reset by peer")
}

func (erroringBreakerWork) PendingCount(context.Context) (int64, error) {
	return 0, errors.New("connection reset by peer")
}

func TestTheFinalizerGaugesDoNotFreezeDuringAnOutage(t *testing.T) {
	newFinalizer := func(attempts billingattempt.Repository) *billingsettle.Finalizer {
		return billingsettle.NewFinalizer(
			billingsettle.NewSettler(billingsettle.Deps{}, testJobLogger()),
			attempts, nil, nil, settleClock{}, billingsettle.FinalizerConfig{}, testJobLogger())
	}

	t.Run("a failed sweep publishes the sentinel on the UNCERTAIN backlog", func(t *testing.T) {
		sink := &finalizerSink{}
		job := NewBillingSettlementFinalizerJob(newFinalizer(erroringAttempts{}), nil, sink, time.Hour, testJobLogger())

		job.sweep()

		if sink.uncertainWrites != 1 || sink.uncertain != billingcharge.UnknownCount {
			t.Errorf("UncertainBacklog writes=%d value=%d, want one write of the -1 sentinel",
				sink.uncertainWrites, sink.uncertain)
		}
	})

	t.Run("a panicking sweep publishes the sentinel on the UNCERTAIN backlog", func(t *testing.T) {
		sink := &finalizerSink{}
		job := NewBillingSettlementFinalizerJob(newFinalizer(&panickingAttempts{}), nil, sink, time.Hour, testJobLogger())

		job.sweep()

		if job.PanicCount() != 1 {
			t.Fatalf("PanicCount() = %d, want 1", job.PanicCount())
		}
		if sink.uncertainWrites != 1 || sink.uncertain != billingcharge.UnknownCount {
			t.Errorf("UncertainBacklog writes=%d value=%d after a panic, want one write of the -1 "+
				"sentinel: recovery that only counts leaves the gauge frozen", sink.uncertainWrites, sink.uncertain)
		}
	})

	t.Run("a failed drain publishes the sentinel on the breaker-work depth", func(t *testing.T) {
		sink := &finalizerSink{}
		settler := billingsettle.NewSettler(billingsettle.Deps{
			BreakerWork: erroringBreakerWork{},
			Breaker:     stubTripper{},
		}, testJobLogger())
		job := NewBillingSettlementFinalizerJob(nil, settler, sink, time.Hour, testJobLogger())

		job.drainBreakerWork()

		if sink.breakerWrites != 1 || sink.breakerWork != billingcharge.UnknownCount {
			t.Errorf("BreakerWorkPending writes=%d value=%d, want one write of the -1 sentinel",
				sink.breakerWrites, sink.breakerWork)
		}
	})

	t.Run("a failed depth read publishes the sentinel", func(t *testing.T) {
		sink := &finalizerSink{}
		settler := billingsettle.NewSettler(billingsettle.Deps{
			BreakerWork: erroringBreakerWork{depthOnly: true},
			Breaker:     stubTripper{},
		}, testJobLogger())
		job := NewBillingSettlementFinalizerJob(nil, settler, sink, time.Hour, testJobLogger())

		job.drainBreakerWork()

		if sink.breakerWrites != 1 || sink.breakerWork != billingcharge.UnknownCount {
			t.Errorf("BreakerWorkPending writes=%d value=%d, want one write of the -1 sentinel",
				sink.breakerWrites, sink.breakerWork)
		}
	})

	t.Run("a panicking drain publishes the sentinel", func(t *testing.T) {
		sink := &finalizerSink{}
		settler := billingsettle.NewSettler(billingsettle.Deps{
			BreakerWork: &panickingBreakerWork{},
			Breaker:     stubTripper{},
		}, testJobLogger())
		job := NewBillingSettlementFinalizerJob(nil, settler, sink, time.Hour, testJobLogger())

		job.drainBreakerWork()

		if job.PanicCount() != 1 {
			t.Fatalf("PanicCount() = %d, want 1", job.PanicCount())
		}
		if sink.breakerWrites != 1 || sink.breakerWork != billingcharge.UnknownCount {
			t.Errorf("BreakerWorkPending writes=%d value=%d after a panic, want one write of the -1 sentinel",
				sink.breakerWrites, sink.breakerWork)
		}
	})

	t.Run("a disabled deployment publishes nothing", func(t *testing.T) {
		sink := &finalizerSink{}
		job := NewBillingSettlementFinalizerJob(nil, nil, sink, time.Hour, testJobLogger())
		job.sweep()
		job.drainBreakerWork()
		if sink.uncertainWrites != 0 || sink.breakerWrites != 0 {
			t.Errorf("a disabled finalizer wrote uncertain=%d breaker=%d times, want 0/0",
				sink.uncertainWrites, sink.breakerWrites)
		}
	})
}

func TestTheReconcilerGaugesDoNotFreezeDuringAnOutage(t *testing.T) {
	t.Run("a failed pass publishes the sentinel on both figures", func(t *testing.T) {
		sink := &reconcileSink{}
		r := billingsettle.NewReconciler(erroringReconcileRepo{}, settleClock{}, 0, testJobLogger())
		job := NewBillingSettlementReconcilerJob(r, sink, true, time.Hour, testJobLogger())

		job.check()

		if sink.writes != 1 || sink.inconsistent != billingcharge.UnknownCount || sink.undelivered != billingcharge.UnknownCount {
			t.Errorf("ReconcileState writes=%d inconsistent=%d undelivered=%d, want one write of the -1 sentinel on both",
				sink.writes, sink.inconsistent, sink.undelivered)
		}
	})

	t.Run("a panicking pass publishes the sentinel on both figures", func(t *testing.T) {
		sink := &reconcileSink{}
		r := billingsettle.NewReconciler(&panickingReconcileRepo{}, settleClock{}, 0, testJobLogger())
		job := NewBillingSettlementReconcilerJob(r, sink, true, time.Hour, testJobLogger())

		job.check()

		if job.PanicCount() != 1 {
			t.Fatalf("PanicCount() = %d, want 1", job.PanicCount())
		}
		if sink.writes != 1 || sink.inconsistent != billingcharge.UnknownCount || sink.undelivered != billingcharge.UnknownCount {
			t.Errorf("ReconcileState writes=%d inconsistent=%d undelivered=%d after a panic, want one write of the -1 "+
				"sentinel: recovery that only counts leaves the gauges frozen", sink.writes, sink.inconsistent, sink.undelivered)
		}
	})

	t.Run("a disabled deployment publishes nothing", func(t *testing.T) {
		sink := &reconcileSink{}
		NewBillingSettlementReconcilerJob(nil, sink, true, time.Hour, testJobLogger()).check()
		if sink.writes != 0 {
			t.Errorf("a nil reconciler wrote the gauges %d times, want 0", sink.writes)
		}
	})
}

type recordingBreakerWork struct {
	billingsettle.BreakerWork
	claims atomic.Int32
}

func (r *recordingBreakerWork) ClaimPending(context.Context, time.Time, int) ([]billingsettle.PendingTrip, error) {
	r.claims.Add(1)
	return nil, nil
}

func (r *recordingBreakerWork) PendingCount(context.Context) (int64, error) { return 0, nil }

func TestASettlerWithoutAFinalizerStillDrainsBreakerWork(t *testing.T) {
	out := &syncWriter{}
	work := &recordingBreakerWork{}
	settler := billingsettle.NewSettler(billingsettle.Deps{
		BreakerWork: work,
		Breaker:     stubTripper{},
		Clock:       settleClock{},
	}, zerolog.New(out))
	job := NewBillingSettlementFinalizerJob(nil, settler, &panicSink{}, time.Hour, zerolog.New(out))

	job.sweep()

	if got := work.claims.Load(); got != 1 {
		t.Fatalf("the breaker-work drain claimed %d times during a finalizer-less sweep, want 1: "+
			"owed trips are never discharged in a settler-only deployment", got)
	}
	if got := job.PanicCount(); got != 0 {
		t.Errorf("PanicCount() = %d, want 0", got)
	}
}
