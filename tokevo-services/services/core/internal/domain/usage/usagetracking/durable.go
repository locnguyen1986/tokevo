package usagetracking

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type EventJournal interface {
	Put(UsageEvent) error
	Pending(int) ([]JournalEntry, error)
	Ack(string) error
}

type JournalEntry struct {
	ID    string
	Event UsageEvent
}

func (s *Service) ConfigureJournal(j JournalIntake) {
	_, file := j.(EventJournal)
	_, shared := j.(ClaimJournal)
	if j != nil && !file && !shared {
		panic(errJournalIntakeUnsupported)
	}
	s.journal = j
}

type JournalStats interface {
	Stats() (depth int, oldest time.Time, err error)
}

const (
	maxReplaySuspects = 4096
	replaySuspectTTL  = time.Hour
)

type replaySuspect struct {
	level int
	seen  time.Time
}

type replayState struct {
	suspects map[string]replaySuspect
}

func (r *replayState) touch(entries []JournalEntry, now time.Time) {
	if len(r.suspects) == 0 {
		return
	}
	for _, entry := range entries {
		if s, ok := r.suspects[entry.ID]; ok {
			s.seen = now
			r.suspects[entry.ID] = s
		}
	}
	for id, s := range r.suspects {
		if now.Sub(s.seen) > replaySuspectTTL {
			delete(r.suspects, id)
		}
	}
}

func (r *replayState) failed(entries []JournalEntry, now time.Time) {
	if r.suspects == nil {
		r.suspects = make(map[string]replaySuspect)
	}
	for _, entry := range entries {
		if s, ok := r.suspects[entry.ID]; ok {
			s.level = min(s.level, len(entries))
			s.seen = now
			r.suspects[entry.ID] = s
		} else if len(r.suspects) < maxReplaySuspects {
			r.suspects[entry.ID] = replaySuspect{level: len(entries), seen: now}
		}
	}
}

func (r *replayState) cleared(entries []JournalEntry) {
	for _, entry := range entries {
		delete(r.suspects, entry.ID)
	}
}

type replayChunk struct {
	entries     []JournalEntry
	quarantined bool
}

func (r *replayState) plan(entries []JournalEntry) []replayChunk {
	var fresh, quarantined []JournalEntry
	byLevel := map[int][]JournalEntry{}
	for _, entry := range entries {
		s, ok := r.suspects[entry.ID]
		switch {
		case !ok:
			fresh = append(fresh, entry)
		case s.level <= 1:
			quarantined = append(quarantined, entry)
		default:
			byLevel[s.level] = append(byLevel[s.level], entry)
		}
	}
	levels := make([]int, 0, len(byLevel))
	for level := range byLevel {
		levels = append(levels, level)
	}
	sort.Ints(levels)
	var out []replayChunk
	if len(fresh) > 0 {
		out = append(out, replayChunk{entries: fresh})
	}
	for _, level := range levels {
		group, size := byLevel[level], (level+1)/2
		for len(group) > 0 {
			n := min(size, len(group))
			out = append(out, replayChunk{entries: group[:n]})
			group = group[n:]
		}
	}
	if len(quarantined) > 0 {
		out = append(out, replayChunk{entries: quarantined, quarantined: true})
	}
	return out
}

func (r *replayState) publish() {
	suspect, quarantined := 0, 0
	for _, s := range r.suspects {
		if s.level <= 1 {
			quarantined++
		} else {
			suspect++
		}
	}
	usageJournalSuspects.WithLabelValues("suspect").Set(float64(suspect))
	usageJournalSuspects.WithLabelValues("quarantined").Set(float64(quarantined))
}

func (w *batchWriter) replay() {
	if shared, ok := w.svc.journal.(ClaimJournal); ok {
		w.replayClaimed(shared)
		return
	}
	journal, ok := w.svc.journal.(EventJournal)
	if !ok {
		return
	}
	if stats, ok := w.svc.journal.(JournalStats); ok {
		if depth, oldest, err := stats.Stats(); err == nil {
			usageJournalPending.Set(float64(depth))
			age := 0.0
			if depth > 0 && !oldest.IsZero() {
				age = max(time.Since(oldest).Seconds(), 0)
			}
			usageJournalOldestAge.Set(age)
		}
	} else if counter, ok := w.svc.journal.(interface{ Depth() (int, error) }); ok {
		if depth, err := counter.Depth(); err == nil {
			usageJournalPending.Set(float64(depth))
		}
	}
	entries, err := journal.Pending(w.cfg.BatchSize)
	if err != nil {
		w.svc.logger.Error().Err(err).Msg("usage_journal_read_failed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()
	w.replayBatch(ctx, entries)
}

func (w *batchWriter) replayBatch(ctx context.Context, entries []JournalEntry) {
	if len(entries) == 0 || ctx.Err() != nil {
		return
	}
	eligible := make([]JournalEntry, 0, len(entries))
	for _, entry := range entries {
		if isClientTelemetry(entry.Event) {
			w.svc.logger.Error().Err(ErrClientTelemetryNotUsage).Str("journal_id", entry.ID).
				Msg("usage_journal_nonbilling_telemetry_retained")
			continue
		}
		eligible = append(eligible, entry)
	}
	w.state.touch(eligible, time.Now())
	defer w.state.publish()
	for _, chunk := range w.state.plan(eligible) {
		if ctx.Err() != nil {
			return
		}
		w.replayChunk(ctx, chunk.entries, chunk.quarantined)
	}
}

func (w *batchWriter) replayChunk(ctx context.Context, entries []JournalEntry, quarantined bool) {
	if len(entries) == 0 || ctx.Err() != nil {
		return
	}
	rows := make([]*tokenusage.TokenUsage, 0, len(entries))
	for _, entry := range entries {
		if entry.Event.RecordTokenUsage {
			rows = append(rows, buildTokenUsage(entry.Event))
		}
	}
	var inserted int64
	if len(rows) > 0 {
		usageWriterFlushRows.Observe(float64(len(rows)))
		write := func() error {
			if w.svc.tokenUsageSvc == nil {
				return fmt.Errorf("%w: usage persistence unavailable", errNoRetry)
			}
			var err error
			inserted, err = w.svc.tokenUsageSvc.RecordUsageBatch(ctx, rows)
			if err != nil && strings.Contains(err.Error(), "usage_identity_conflict") {
				return fmt.Errorf("%w: %w", errNoRetry, err)
			}
			return err
		}
		var err error
		if quarantined {
			err = write()
		} else {
			err = w.svc.withRetry(ctx, "token_usage_batch", write)
		}
		if err != nil {
			if ctx.Err() == nil {
				w.state.failed(entries, time.Now())
			}
			if len(entries) > 1 {
				mid := len(entries) / 2
				w.replayChunk(ctx, entries[:mid], quarantined)
				w.replayChunk(ctx, entries[mid:], quarantined)
			} else {
				result := "failed"
				if strings.Contains(err.Error(), "usage_identity_conflict") {
					result = "conflict"
				}
				usageWriteResults.WithLabelValues(result).Inc()
				w.svc.logger.Error().Err(err).Str("journal_id", entries[0].ID).Msg("usage_journal_pending")
			}
			return
		}
		usageWriteResults.WithLabelValues("inserted").Add(float64(inserted))
		usageWriteResults.WithLabelValues("replay").Add(float64(int64(len(rows)) - inserted))
	}
	w.state.cleared(entries)
	rowIndex := 0
	for _, entry := range entries {
		event := entry.Event
		if event.RecordTokenUsage {
			row := rows[rowIndex]
			rowIndex++
			event.CostUSD = row.EstimatedCostUSD
			if row.Inserted || inserted == int64(len(rows)) {
				observeEvent(event)
			}
		}
		if event.UsageLimitReservationGroupID != nil && w.svc.usageLimitFinalizer != nil {
			err := w.svc.withRetry(ctx, "usage_limit_finalize", func() error {
				return w.svc.usageLimitFinalizer.FinalizeReservationGroup(ctx, *event.UsageLimitReservationGroupID,
					usagelimits.Amount{Requests: 1, TotalTokens: int64(event.TotalTokens), CostUSD: event.CostUSD})
			})
			if err != nil {
				w.svc.logger.Error().Err(err).Str("journal_id", entry.ID).Msg("usage_journal_pending")
				continue
			}
		}
		if err := w.svc.journal.(EventJournal).Ack(entry.ID); err != nil {
			w.svc.logger.Error().Err(err).Msg("usage_journal_ack_failed")
		}
	}
}

func (w *batchWriter) durableLoop() {
	defer w.wg.Done()
	ticker := time.NewTicker(w.cfg.FlushInterval)
	defer ticker.Stop()
	w.replay()
	for {
		select {
		case _, ok := <-w.ch:
			if !ok {
				return
			}
		case <-ticker.C:
			w.replay()
		}
	}
}
