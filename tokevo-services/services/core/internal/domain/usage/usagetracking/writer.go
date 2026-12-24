package usagetracking

import (
	"context"
	"sync"
	"time"

	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type WriterConfig struct {
	BufferSize    int
	BatchSize     int
	FlushInterval time.Duration
}

const flushTimeout = 15 * time.Second

func (c WriterConfig) withDefaults() WriterConfig {
	if c.BufferSize <= 0 {
		c.BufferSize = 2048
	}
	if c.BatchSize <= 0 {
		c.BatchSize = 200
	}
	if c.FlushInterval <= 0 {
		c.FlushInterval = 500 * time.Millisecond
	}
	return c
}

type batchWriter struct {
	svc    *Service
	cfg    WriterConfig
	ch     chan UsageEvent
	wg     sync.WaitGroup
	intake sync.WaitGroup

	mu     sync.Mutex
	closed bool

	state     replayState
	backlogAt time.Time
}

func newBatchWriter(svc *Service, cfg WriterConfig) *batchWriter {
	cfg = cfg.withDefaults()
	return &batchWriter{
		svc: svc,
		cfg: cfg,
		ch:  make(chan UsageEvent, cfg.BufferSize),
	}
}

func (w *batchWriter) start() {
	w.wg.Add(1)
	if w.svc.journal != nil {
		go w.durableLoop()
	} else {
		go w.loop()
	}
}

func (w *batchWriter) stop() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		w.intake.Wait()
		w.wg.Wait()
		return
	}
	w.closed = true
	close(w.ch)
	w.mu.Unlock()
	w.intake.Wait()
	w.wg.Wait()
}

func (w *batchWriter) submit(event UsageEvent) bool {
	if isClientTelemetry(event) {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return false
	}
	select {
	case w.ch <- event:
		return true
	default:
		usageEventsDropped.WithLabelValues("queue_full").Inc()
		return false
	}
}

func (w *batchWriter) loop() {
	defer w.wg.Done()
	ticker := time.NewTicker(w.cfg.FlushInterval)
	defer ticker.Stop()

	batch := make([]UsageEvent, 0, w.cfg.BatchSize)
	for {
		select {
		case event, ok := <-w.ch:
			if !ok {
				if len(batch) > 0 {
					w.flush(batch)
				}
				return
			}
			batch = append(batch, event)
			if len(batch) >= w.cfg.BatchSize {
				w.flush(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			usageWriterQueueDepth.Set(float64(len(w.ch)))
			if len(batch) > 0 {
				w.flush(batch)
				batch = batch[:0]
			}
		}
	}
}

func (w *batchWriter) flush(events []UsageEvent) {
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()

	normalized := make([]UsageEvent, 0, len(events))
	rows := make([]*tokenusage.TokenUsage, 0, len(events))
	skipped := make([]UsageEvent, 0)
	for _, event := range events {
		if isClientTelemetry(event) {
			usageEventsDropped.WithLabelValues("nonbilling_telemetry").Inc()
			w.svc.logger.Warn().Err(ErrClientTelemetryNotUsage).Msg("usage_batch_client_telemetry_rejected")
			continue
		}
		n := event.normalize()
		if !n.RecordTokenUsage {
			if n.UsageLimitReservationGroupID != nil {
				skipped = append(skipped, n)
			}
			continue
		}
		n = w.svc.withOrganization(ctx, n)
		n = w.svc.ensureExecutionID(n)
		normalized = append(normalized, n)
		rows = append(rows, buildTokenUsage(n))
	}

	if len(rows) > 0 {
		usageWriterFlushRows.Observe(float64(len(rows)))

		writeErr := w.svc.withRetry(ctx, "token_usage_batch", func() error {
			_, err := w.svc.tokenUsageSvc.RecordUsageBatch(ctx, rows)
			return err
		})
		if writeErr != nil {
			usageEventsDropped.WithLabelValues("write_failed").Add(float64(len(rows)))
			w.svc.logDropped(writeErr, "token_usage_batch", normalized[0])
		} else {
			for i, n := range normalized {
				n.CostUSD = rows[i].EstimatedCostUSD
				observeEvent(n)
			}
		}
	}

	if w.svc.usageLimitFinalizer == nil {
		return
	}
	finalize := func(n UsageEvent, amount usagelimits.Amount) {
		groupID := *n.UsageLimitReservationGroupID
		if err := w.svc.withRetry(ctx, "usage_limit_finalize", func() error {
			return w.svc.usageLimitFinalizer.FinalizeReservationGroup(ctx, groupID, amount)
		}); err != nil {
			w.svc.logDropped(err, "usage_limit_finalize", n)
		}
	}
	for i, n := range normalized {
		if n.UsageLimitReservationGroupID == nil {
			continue
		}
		finalize(n, usagelimits.Amount{
			Requests:    1,
			TotalTokens: int64(rows[i].TotalTokens),
			CostUSD:     rows[i].EstimatedCostUSD,
		})
	}
	for _, n := range skipped {
		finalize(n, usagelimits.Amount{
			Requests:    1,
			TotalTokens: int64(n.TotalTokens),
			CostUSD:     n.CostUSD,
		})
	}
}
