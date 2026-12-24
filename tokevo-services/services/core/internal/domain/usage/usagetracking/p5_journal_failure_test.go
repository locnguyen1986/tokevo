package usagetracking

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type p5Trace struct {
	mu  sync.Mutex
	ops []string
}

func (t *p5Trace) add(op string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ops = append(t.ops, op)
}

func (t *p5Trace) snapshot() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.ops...)
}

type p5Journal struct {
	mu         sync.Mutex
	trace      *p5Trace
	entries    map[string]UsageEvent
	ackErr     func(id string) error
	pendingErr error
	ackCalls   map[string]int
}

func newP5Journal(trace *p5Trace) *p5Journal {
	return &p5Journal{trace: trace, entries: map[string]UsageEvent{}, ackCalls: map[string]int{}}
}

func (j *p5Journal) Put(e UsageEvent) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries[fmt.Sprintf("%03d.json", len(j.entries))] = e
	return nil
}

func (j *p5Journal) Pending(limit int) ([]JournalEntry, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	ids := make([]string, 0, len(j.entries))
	for id := range j.entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]JournalEntry, 0, limit)
	for _, id := range ids {
		if len(out) == limit {
			break
		}
		out = append(out, JournalEntry{ID: id, Event: j.entries[id]})
	}
	return out, j.pendingErr
}

func (j *p5Journal) Ack(id string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.ackCalls[id]++
	if j.ackErr != nil {
		if err := j.ackErr(id); err != nil {
			return err
		}
	}
	delete(j.entries, id)
	if j.trace != nil {
		j.trace.add("ack:" + id)
	}
	return nil
}

func (j *p5Journal) pendingIDs() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	ids := make([]string, 0, len(j.entries))
	for id := range j.entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

type p5Repo struct {
	tokenusage.Repository
	mu        sync.Mutex
	trace     *p5Trace
	calls     int
	sizes     []int
	committed map[string]*tokenusage.TokenUsage
	hook      func(call int, rows []*tokenusage.TokenUsage) (commit bool, err error)
	block     bool
}

func newP5Repo(trace *p5Trace) *p5Repo {
	return &p5Repo{trace: trace, committed: map[string]*tokenusage.TokenUsage{}}
}

func (r *p5Repo) CreateBatchWithRollups(ctx context.Context, rows []*tokenusage.TokenUsage) (int64, error) {
	r.mu.Lock()
	r.calls++
	call := r.calls
	r.sizes = append(r.sizes, len(rows))
	block, hook := r.block, r.hook
	r.mu.Unlock()
	if block {
		<-ctx.Done()
		return 0, ctx.Err()
	}
	commit, err := true, error(nil)
	if hook != nil {
		commit, err = hook(call, rows)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var inserted int64
	if commit {
		for _, row := range rows {
			row.Inserted = false
			if _, ok := r.committed[*row.ExecutionID]; !ok {
				copied := *row
				r.committed[*row.ExecutionID] = &copied
				row.Inserted = true
				inserted++
			}
		}
		if r.trace != nil {
			r.trace.add(fmt.Sprintf("persist:%d", len(rows)))
		}
	}
	if err != nil {
		return 0, err
	}
	return inserted, nil
}

func (r *p5Repo) rowCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.committed)
}

type p5Finalizer struct {
	mu      sync.Mutex
	trace   *p5Trace
	calls   map[string]int
	effects map[string]int
	amounts map[string]usagelimits.Amount
	fail    func(group string, call int) error
	block   bool
}

func newP5Finalizer(trace *p5Trace) *p5Finalizer {
	return &p5Finalizer{trace: trace, calls: map[string]int{}, effects: map[string]int{}, amounts: map[string]usagelimits.Amount{}}
}

func (f *p5Finalizer) FinalizeReservationGroup(ctx context.Context, group string, actual usagelimits.Amount) error {
	f.mu.Lock()
	f.calls[group]++
	call := f.calls[group]
	block, fail := f.block, f.fail
	f.mu.Unlock()
	if block {
		<-ctx.Done()
		return ctx.Err()
	}
	if fail != nil {
		if err := fail(group, call); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.effects[group] == 0 {
		f.effects[group]++
		f.amounts[group] = actual
	}
	if f.trace != nil {
		f.trace.add("finalize:" + group)
	}
	return nil
}

func p5FastRetries(t *testing.T) {
	t.Helper()
	saved := recordRetryBackoff
	recordRetryBackoff = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { recordRetryBackoff = saved })
}

func p5Event(model, group string, cost string) UsageEvent {
	e := UsageEvent{
		Model: model, ExecutionID: NewExecutionID(), RecordTokenUsage: true,
		InputTokens: 10, OutputTokens: 5, TotalTokens: 15, UserID: 7,
		CostUSD: decimal.RequireFromString(cost), HasExplicitCost: true,
		OrganizationResolved: true, CreatedAt: time.Now().UTC(),
	}
	if group != "" {
		g := group
		e.UsageLimitReservationGroupID = &g
	}
	return e
}

type p5Rig struct {
	trace     *p5Trace
	journal   *p5Journal
	repo      *p5Repo
	finalizer *p5Finalizer
	writer    *batchWriter
}

func newP5Rig(t *testing.T) *p5Rig {
	t.Helper()
	trace := &p5Trace{}
	rig := &p5Rig{trace: trace, journal: newP5Journal(trace), repo: newP5Repo(trace), finalizer: newP5Finalizer(trace)}
	svc := NewService(tokenusage.NewService(rig.repo), rig.finalizer, nil, zerolog.Nop())
	svc.ConfigureJournal(rig.journal)
	rig.writer = newBatchWriter(svc, WriterConfig{BatchSize: 50})
	return rig
}

func (r *p5Rig) put(t *testing.T, events ...UsageEvent) {
	t.Helper()
	for _, e := range events {
		require.NoError(t, r.journal.Put(e))
	}
}

func (r *p5Rig) replay() { r.writer.replay() }

func TestP5JournalAckOnlyAfterPersistAndFinalize(t *testing.T) {
	rig := newP5Rig(t)
	rig.put(t, p5Event("m", "g0", "0.0001234567"), p5Event("m", "", "0.5"))
	rig.replay()
	require.Equal(t, []string{"persist:2", "finalize:g0", "ack:000.json", "ack:001.json"}, rig.trace.snapshot(),
		"persistence precedes finalization, which precedes each acknowledgement")
	require.Empty(t, rig.journal.pendingIDs())
	require.True(t, decimal.RequireFromString("0.0001234567").Equal(rig.finalizer.amounts["g0"].CostUSD),
		"settled amount is the exact explicit decimal cost")
	require.Equal(t, int64(15), rig.finalizer.amounts["g0"].TotalTokens)
	require.Equal(t, int64(1), rig.finalizer.amounts["g0"].Requests)
}

func TestP5JournalPersistenceOutageRetainsEverything(t *testing.T) {
	p5FastRetries(t)
	rig := newP5Rig(t)
	rig.repo.hook = func(int, []*tokenusage.TokenUsage) (bool, error) { return false, errors.New("database unavailable") }
	rig.put(t, p5Event("a", "ga", "1"), p5Event("b", "gb", "2"), p5Event("c", "", "3"))
	rig.replay()
	require.Equal(t, []string{"000.json", "001.json", "002.json"}, rig.journal.pendingIDs(), "nothing acknowledged on a failed write")
	require.Empty(t, rig.journal.ackCalls, "Ack is never even attempted")
	require.Empty(t, rig.finalizer.calls, "no reservation settles without its usage row")
	require.Zero(t, rig.repo.rowCount())
	require.Equal(t, (2*3-1)*(len(recordRetryBackoff)+1), rig.repo.calls)

	rig.repo.hook = nil
	rig.replay()
	require.Empty(t, rig.journal.pendingIDs(), "recovery drains the journal")
	require.Equal(t, 3, rig.repo.rowCount())
	require.Equal(t, map[string]int{"ga": 1, "gb": 1}, rig.finalizer.effects)
}

func TestP5JournalFinalizeFailureRedeliversWithoutDoubleEffect(t *testing.T) {
	p5FastRetries(t)
	rig := newP5Rig(t)
	rig.finalizer.fail = func(group string, call int) error {
		if group == "g1" && call <= len(recordRetryBackoff)+1 {
			return errors.New("usage limits store unavailable")
		}
		return nil
	}
	rig.put(t, p5Event("m", "g0", "0.25"), p5Event("m", "g1", "0.75"))
	rig.replay()
	require.Equal(t, []string{"001.json"}, rig.journal.pendingIDs(), "only the unfinalized entry is retained")
	require.Equal(t, 2, rig.repo.rowCount(), "its usage row is already durable")

	rig.replay()
	require.Empty(t, rig.journal.pendingIDs())
	require.Equal(t, 2, rig.repo.rowCount(), "re-delivery does not duplicate the row")
	require.Equal(t, map[string]int{"g0": 1, "g1": 1}, rig.finalizer.effects)
	require.Equal(t, []int{2, 1}, rig.repo.sizes, "the retained entry is re-persisted (as an idempotent replay)")
	require.True(t, decimal.RequireFromString("0.75").Equal(rig.finalizer.amounts["g1"].CostUSD))
}

func TestP5JournalLostAckRedeliversSafely(t *testing.T) {
	rig := newP5Rig(t)
	lost := true
	rig.journal.ackErr = func(id string) error {
		if lost {
			return errors.New("fsync: input/output error")
		}
		return nil
	}
	rig.put(t, p5Event("m", "g0", "0.01"), p5Event("m", "", "0.02"))
	rig.replay()
	require.Equal(t, []string{"000.json", "001.json"}, rig.journal.pendingIDs(), "a failed Ack leaves the entry for re-delivery")
	require.Equal(t, 2, rig.repo.rowCount())
	require.Equal(t, 1, rig.finalizer.calls["g0"])

	lost = false
	rig.replay()
	require.Empty(t, rig.journal.pendingIDs())
	require.Equal(t, 2, rig.repo.rowCount(), "re-delivery after a lost Ack does not duplicate usage")
	require.Equal(t, 2, rig.finalizer.calls["g0"])
	require.Equal(t, 1, rig.finalizer.effects["g0"])
}

func TestP5JournalLostCommitReceiptRetriesAsReplay(t *testing.T) {
	p5FastRetries(t)
	rig := newP5Rig(t)
	rig.repo.hook = func(call int, _ []*tokenusage.TokenUsage) (bool, error) {
		if call == 1 {
			return true, errors.New("driver: bad connection")
		}
		return true, nil
	}
	rig.put(t, p5Event("m", "g0", "0.3"), p5Event("m", "g1", "0.4"))
	rig.replay()
	require.Equal(t, 2, rig.repo.calls, "withRetry retried the whole page once")
	require.Equal(t, 2, rig.repo.rowCount(), "the retry is an idempotent replay, not a second row")
	require.Empty(t, rig.journal.pendingIDs())
	require.Equal(t, map[string]int{"g0": 1, "g1": 1}, rig.finalizer.calls,
		"finalization still happens although the retry inserted nothing new")
}

func TestP5JournalDuplicateExecutionInOnePageHasOneEffect(t *testing.T) {
	rig := newP5Rig(t)
	e := p5Event("m", "g0", "0.5")
	rig.put(t, e, e)
	rig.replay()
	require.Empty(t, rig.journal.pendingIDs(), "both copies are acknowledged")
	require.Equal(t, 1, rig.repo.rowCount())
	require.Equal(t, 1, rig.finalizer.effects["g0"])
}

func TestP5JournalPoisonIsBisectedOut(t *testing.T) {
	p5FastRetries(t)
	for _, tc := range []struct {
		name         string
		err          error
		attemptsEach int
	}{
		{"identity_conflict_is_not_retried", errors.New("usage_identity_conflict"), 1},
		{"transient_looking_error_is_retried", errors.New("pq: value too long"), len(recordRetryBackoff) + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newP5Rig(t)
			for i := 0; i < 8; i++ {
				model := "ok"
				if i == 5 {
					model = "poison"
				}
				rig.put(t, p5Event(model, fmt.Sprintf("g%d", i), "0.001"))
			}
			rig.repo.hook = func(_ int, rows []*tokenusage.TokenUsage) (bool, error) {
				for _, row := range rows {
					if row.Model == "poison" {
						return false, tc.err
					}
				}
				return true, nil
			}
			rig.replay()
			require.Equal(t, []string{"005.json"}, rig.journal.pendingIDs(), "only the poison entry is retained")
			require.Equal(t, 7, rig.repo.rowCount())
			require.Zero(t, rig.finalizer.calls["g5"], "poison never settles")
			require.Len(t, rig.finalizer.effects, 7)
			failed := func(size int) []int {
				out := make([]int, tc.attemptsEach)
				for i := range out {
					out[i] = size
				}
				return out
			}
			var want []int
			want = append(want, failed(8)...)
			want = append(want, 4)
			want = append(want, failed(4)...)
			want = append(want, failed(2)...)
			want = append(want, 1)
			want = append(want, failed(1)...)
			want = append(want, 2)
			require.Equal(t, want, rig.repo.sizes)

			rig.put(t, p5Event("late", "late", "0.002"))
			rig.replay()
			require.Equal(t, []string{"005.json"}, rig.journal.pendingIDs())
			require.Equal(t, 1, rig.finalizer.effects["late"])
		})
	}
}

func p5PoisonTicks(t *testing.T, deadline time.Duration, maxTicks int) (*p5Rig, int) {
	t.Helper()
	p5FastRetries(t)
	rig := newP5Rig(t)
	poison := map[int]bool{10: true, 30: true, 45: true, 60: true}
	for i := 0; i < 64; i++ {
		model := "ok"
		if poison[i] {
			model = "poison"
		}
		rig.put(t, p5Event(model, fmt.Sprintf("g%02d", i), "0.001"))
	}
	rig.repo.hook = func(_ int, rows []*tokenusage.TokenUsage) (bool, error) {
		for _, row := range rows {
			if row.Model == "poison" {
				time.Sleep(5 * time.Millisecond)
				return false, errors.New("pq: value too long for type")
			}
		}
		return true, nil
	}
	ticks := 0
	for ; ticks < maxTicks && len(rig.journal.pendingIDs()) > len(poison); ticks++ {
		entries, err := rig.journal.Pending(200)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), deadline)
		rig.writer.replayBatch(ctx, entries)
		cancel()
	}
	t.Logf("ticks=%d remaining=%d", ticks, len(rig.journal.pendingIDs()))
	return rig, ticks
}

func TestP5JournalRetriedPoisonsConvergeAcrossTicks(t *testing.T) {
	rig, _ := p5PoisonTicks(t, 400*time.Millisecond, 30)
	require.Equal(t, []string{"010.json", "030.json", "045.json", "060.json"}, rig.journal.pendingIDs())
	require.Equal(t, 60, rig.repo.rowCount())
	require.Len(t, rig.finalizer.effects, 60)
}

func TestP5JournalSlowPoisonsCanStallReplay(t *testing.T) {
	rig, ticks := p5PoisonTicks(t, 80*time.Millisecond, 30)
	require.Equal(t, []string{"010.json", "030.json", "045.json", "060.json"}, rig.journal.pendingIDs())
	require.Less(t, ticks, 15, "convergence is bounded by the bisection depth, not by luck")
	require.Equal(t, 60, rig.repo.rowCount())
	require.Len(t, rig.finalizer.effects, 60)
	for _, id := range rig.journal.pendingIDs() {
		require.Zero(t, rig.journal.ackCalls[id], "a poison is never acknowledged")
	}
	for i, n := range []int{10, 30, 45, 60} {
		require.Zero(t, rig.finalizer.calls[fmt.Sprintf("g%02d", n)], "poison %d never settles", i)
	}

	rig.put(t, p5Event("late", "late", "0.002"))
	before := len(rig.repo.sizes)
	entries, err := rig.journal.Pending(200)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	rig.writer.replayBatch(ctx, entries)
	cancel()
	require.Equal(t, 1, rig.repo.sizes[before], "the first write of the tick is the new entry alone")
	require.Equal(t, 1, rig.finalizer.effects["late"])
	require.Equal(t, []string{"010.json", "030.json", "045.json", "060.json"}, rig.journal.pendingIDs())
	quarantined := 0
	for _, s := range rig.writer.state.suspects {
		if s.level == 1 {
			quarantined++
		}
	}
	require.Equal(t, 4, quarantined)
}

func TestP5JournalQuarantinedEntriesDrainTogetherAfterOutage(t *testing.T) {
	p5FastRetries(t)
	rig := newP5Rig(t)
	rig.repo.hook = func(int, []*tokenusage.TokenUsage) (bool, error) { return false, errors.New("database unavailable") }
	rig.put(t, p5Event("a", "ga", "1"), p5Event("b", "gb", "2"), p5Event("c", "", "3"))
	rig.replay()
	require.Len(t, rig.writer.state.suspects, 3)
	for _, s := range rig.writer.state.suspects {
		require.Equal(t, 1, s.level)
	}

	rig.repo.hook = nil
	before := len(rig.repo.sizes)
	rig.replay()
	require.Equal(t, []int{3}, rig.repo.sizes[before:], "one batch, one attempt")
	require.Empty(t, rig.journal.pendingIDs())
	require.Empty(t, rig.writer.state.suspects, "persisted entries are forgotten")
}

func TestP5JournalDeadlineFailureIsNotRecordedAsPoison(t *testing.T) {
	rig := newP5Rig(t)
	rig.repo.block = true
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	rig.writer.replayBatch(ctx, []JournalEntry{{ID: "a.json", Event: p5Event("m", "g", "1")}, {ID: "b.json", Event: p5Event("m", "", "1")}})
	require.Empty(t, rig.writer.state.suspects)
}

func TestP5JournalReplaySuspectsAreBounded(t *testing.T) {
	var state replayState
	now := time.Now()
	entries := make([]JournalEntry, maxReplaySuspects+10)
	for i := range entries {
		entries[i] = JournalEntry{ID: fmt.Sprintf("%05d.json", i)}
	}
	state.failed(entries, now)
	require.Len(t, state.suspects, maxReplaySuspects, "past the cap, failures are not remembered")
	state.failed(entries[:1], now)
	require.Equal(t, 1, state.suspects["00000.json"].level, "known entries still refine")

	state.touch(entries[:1], now.Add(replaySuspectTTL+time.Minute))
	require.Len(t, state.suspects, 1, "ids no page has returned within the TTL are forgotten")
}

func TestP5JournalSharedDeadlineBoundsReplay(t *testing.T) {
	t.Run("failing_database", func(t *testing.T) {
		rig := newP5Rig(t)
		rig.repo.hook = func(int, []*tokenusage.TokenUsage) (bool, error) { return false, errors.New("database unavailable") }
		entries := make([]JournalEntry, 0, 16)
		for i := 0; i < 16; i++ {
			entries = append(entries, JournalEntry{ID: fmt.Sprintf("%03d.json", i), Event: p5Event("m", fmt.Sprintf("g%d", i), "1")})
		}
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		start := time.Now()
		rig.writer.replayBatch(ctx, entries)
		require.Less(t, time.Since(start), time.Second, "a 31-call bisection would take ~37s without the shared deadline")
		require.Empty(t, rig.journal.ackCalls)
		require.Empty(t, rig.finalizer.calls)
		require.Equal(t, 1, rig.repo.calls, "bisection stops once the deadline has passed")
	})
	t.Run("hung_database", func(t *testing.T) {
		rig := newP5Rig(t)
		rig.repo.block = true
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		start := time.Now()
		rig.writer.replayBatch(ctx, []JournalEntry{{ID: "a.json", Event: p5Event("m", "g", "1")}, {ID: "b.json", Event: p5Event("m", "", "1")}})
		require.Less(t, time.Since(start), time.Second)
		require.Empty(t, rig.journal.ackCalls)
		require.Empty(t, rig.finalizer.calls)
	})
	t.Run("hung_finalizer_after_persist", func(t *testing.T) {
		rig := newP5Rig(t)
		rig.finalizer.block = true
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		start := time.Now()
		rig.writer.replayBatch(ctx, []JournalEntry{{ID: "a.json", Event: p5Event("m", "g", "1")}, {ID: "b.json", Event: p5Event("m", "", "1")}})
		require.Less(t, time.Since(start), time.Second)
		require.Equal(t, 2, rig.repo.rowCount(), "the page persisted before the deadline")
		require.Zero(t, rig.journal.ackCalls["a.json"], "the unsettled entry is not acknowledged")
		require.Equal(t, 1, rig.journal.ackCalls["b.json"])
	})
	t.Run("expired_before_start", func(t *testing.T) {
		rig := newP5Rig(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rig.writer.replayBatch(ctx, []JournalEntry{{ID: "a.json", Event: p5Event("m", "g", "1")}})
		require.Zero(t, rig.repo.calls)
		require.Empty(t, rig.journal.ackCalls)
	})
}

func TestP5JournalPendingErrorStillReplaysReadableEntries(t *testing.T) {
	rig := newP5Rig(t)
	rig.put(t, p5Event("m", "g0", "0.1"))
	rig.journal.pendingErr = errors.New("usage journal zz.json requires repair")
	rig.replay()
	require.Empty(t, rig.journal.pendingIDs(), "entries read before the corrupt file are still replayed")
	require.Equal(t, 1, rig.finalizer.effects["g0"])
}
