package usagetracking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type ClaimJournal interface {
	JournalIntake
	Claim(ctx context.Context, limit int) (lease string, entries []ClaimedEntry, err error)
	Persist(ctx context.Context, lease string, entries []ClaimedEntry,
		write func(ctx context.Context, held []ClaimedEntry) (settle []ClaimedEntry, err error)) error
	Settle(ctx context.Context, lease, id string, settle func(ctx context.Context) error) (held bool, err error)
	Fail(ctx context.Context, lease string, ids []string, cause error, final bool) error
	Release(ctx context.Context, lease string, ids []string) error
	Drain(ctx context.Context, limit int) (int, error)
	Backlog(ctx context.Context) (JournalBacklog, error)
}

type JournalIntake interface {
	Put(UsageEvent) error
}

type ClaimedEntry struct {
	ID        string
	Event     UsageEvent
	Attempts  int
	Persisted bool
}

type JournalBacklog struct {
	Pending      int
	DeadLettered int
	OldestAge    time.Duration
}

func IsClientTelemetry(event UsageEvent) bool { return isClientTelemetry(event) }

const (
	claimBacklogEvery = 10 * time.Second
	claimDrainBudget  = 2 * time.Second
	releaseTimeout    = 2 * time.Second
)

func (w *batchWriter) replayClaimed(j ClaimJournal) {
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()
	if n, err := j.Drain(ctx, w.cfg.BatchSize); err != nil {
		w.svc.logger.Error().Err(err).Msg("usage_journal_fallback_drain_failed")
	} else if n > 0 {
		usageJournalDrained.Add(float64(n))
		w.svc.logger.Info().Int("entries", n).Msg("usage_journal_fallback_drained")
	}
	if now := time.Now(); now.Sub(w.backlogAt) >= claimBacklogEvery {
		if b, err := j.Backlog(ctx); err == nil {
			w.backlogAt = now
			usageJournalPending.Set(float64(b.Pending))
			usageJournalDeadLettered.Set(float64(b.DeadLettered))
			usageJournalOldestAge.Set(max(b.OldestAge.Seconds(), 0))
		} else {
			w.svc.logger.Warn().Err(err).Msg("usage_journal_backlog_failed")
		}
	}
	started := time.Now()
	for ctx.Err() == nil {
		n := w.replayClaimedPage(ctx, j)
		if n < w.cfg.BatchSize || time.Since(started) >= claimDrainBudget {
			return
		}
	}
}

func (w *batchWriter) replayClaimedPage(ctx context.Context, j ClaimJournal) int {
	lease, entries, err := j.Claim(ctx, w.cfg.BatchSize)
	if err != nil {
		w.svc.logger.Error().Err(err).Msg("usage_journal_claim_failed")
		return 0
	}
	if len(entries) == 0 {
		return 0
	}
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.ID
	}
	defer func() {
		rctx, rcancel := context.WithTimeout(context.Background(), releaseTimeout)
		defer rcancel()
		if err := j.Release(rctx, lease, ids); err != nil {
			w.svc.logger.Warn().Err(err).Msg("usage_journal_release_failed")
		}
	}()

	var fresh, retried, settle []ClaimedEntry
	for _, e := range entries {
		switch {
		case isClientTelemetry(e.Event):
			w.svc.logger.Error().Err(ErrClientTelemetryNotUsage).Str("journal_id", e.ID).
				Msg("usage_journal_nonbilling_telemetry_retained")
			w.fail(ctx, j, lease, []ClaimedEntry{e}, ErrClientTelemetryNotUsage, true)
		case e.Persisted:
			settle = append(settle, e)
		case e.Attempts == 0:
			fresh = append(fresh, e)
		default:
			retried = append(retried, e)
		}
	}
	settle = append(settle, w.persistClaimed(ctx, j, lease, fresh, true)...)
	for _, e := range retried {
		settle = append(settle, w.persistClaimed(ctx, j, lease, []ClaimedEntry{e}, false)...)
	}
	for _, e := range settle {
		if ctx.Err() != nil {
			break
		}
		w.settleClaimed(ctx, j, lease, e)
	}
	return len(entries)
}

func (w *batchWriter) persistClaimed(ctx context.Context, j ClaimJournal, lease string, entries []ClaimedEntry, ladder bool) []ClaimedEntry {
	if len(entries) == 0 || ctx.Err() != nil {
		return nil
	}
	var (
		settle   []ClaimedEntry
		observed []UsageEvent
		inserted int64
		rowCount int
	)
	attempt := func() error {
		settle, observed, inserted, rowCount = nil, nil, 0, 0
		return j.Persist(ctx, lease, entries, func(txctx context.Context, held []ClaimedEntry) ([]ClaimedEntry, error) {
			rows := make([]*tokenusage.TokenUsage, 0, len(held))
			for _, e := range held {
				if e.Event.RecordTokenUsage {
					rows = append(rows, buildTokenUsage(e.Event))
				}
			}
			if len(rows) > 0 {
				if w.svc.tokenUsageSvc == nil {
					return nil, fmt.Errorf("%w: usage persistence unavailable", errNoRetry)
				}
				usageWriterFlushRows.Observe(float64(len(rows)))
				n, err := w.svc.tokenUsageSvc.RecordUsageBatch(txctx, rows)
				if err != nil {
					if isIdentityConflict(err) {
						return nil, fmt.Errorf("%w: %w", errNoRetry, err)
					}
					return nil, err
				}
				inserted, rowCount = n, len(rows)
			}
			var out []ClaimedEntry
			var seen []UsageEvent
			i := 0
			for _, e := range held {
				event := e.Event
				if event.RecordTokenUsage {
					row := rows[i]
					i++
					event.CostUSD = row.EstimatedCostUSD
					if row.Inserted || inserted == int64(len(rows)) {
						seen = append(seen, event)
					}
				}
				if event.UsageLimitReservationGroupID != nil && w.svc.usageLimitFinalizer != nil {
					e.Event = event
					out = append(out, e)
				}
			}
			observed, settle = seen, out
			return out, nil
		})
	}
	var err error
	if ladder {
		err = w.svc.withRetry(ctx, "token_usage_batch", attempt)
	} else {
		err = attempt()
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		if len(entries) > 1 {
			mid := len(entries) / 2
			left := w.persistClaimed(ctx, j, lease, entries[:mid], false)
			return append(left, w.persistClaimed(ctx, j, lease, entries[mid:], false)...)
		}
		conflict := isIdentityConflict(err)
		result := "failed"
		if conflict {
			result = "conflict"
		}
		usageWriteResults.WithLabelValues(result).Inc()
		w.svc.logger.Error().Err(err).Str("journal_id", entries[0].ID).Msg("usage_journal_pending")
		w.fail(ctx, j, lease, entries, err, conflict)
		return nil
	}
	if rowCount > 0 {
		usageWriteResults.WithLabelValues("inserted").Add(float64(inserted))
		usageWriteResults.WithLabelValues("replay").Add(float64(int64(rowCount) - inserted))
	}
	for _, e := range observed {
		observeEvent(e)
	}
	return settle
}

func (w *batchWriter) settleClaimed(ctx context.Context, j ClaimJournal, lease string, e ClaimedEntry) {
	event := e.Event
	err := w.svc.withRetry(ctx, "usage_limit_finalize", func() error {
		_, err := j.Settle(ctx, lease, e.ID, func(txctx context.Context) error {
			if event.UsageLimitReservationGroupID == nil || w.svc.usageLimitFinalizer == nil {
				return nil
			}
			return w.svc.usageLimitFinalizer.FinalizeReservationGroup(txctx, *event.UsageLimitReservationGroupID,
				usagelimits.Amount{Requests: 1, TotalTokens: int64(event.TotalTokens), CostUSD: event.CostUSD})
		})
		return err
	})
	if err != nil && ctx.Err() == nil {
		w.svc.logger.Error().Err(err).Str("journal_id", e.ID).Msg("usage_journal_pending")
		w.fail(ctx, j, lease, []ClaimedEntry{e}, err, false)
	}
}

func (w *batchWriter) fail(ctx context.Context, j ClaimJournal, lease string, entries []ClaimedEntry, cause error, final bool) {
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.ID
	}
	if err := j.Fail(ctx, lease, ids, cause, final); err != nil {
		w.svc.logger.Warn().Err(err).Msg("usage_journal_fail_record_failed")
	}
}

func isIdentityConflict(err error) bool {
	return err != nil && strings.Contains(err.Error(), "usage_identity_conflict")
}

var errJournalIntakeUnsupported = errors.New("usage journal implements neither EventJournal nor ClaimJournal")
