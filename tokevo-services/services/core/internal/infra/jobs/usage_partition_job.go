package jobs

import (
	"context"
	"time"

	"github.com/rs/zerolog"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/usage/usageretention"
)

type UsagePartitionJob struct {
	db            *gorm.DB
	schema        string
	retentionDays int
	interval      time.Duration
	log           zerolog.Logger
	stop          chan struct{}
}

func NewUsagePartitionJob(db *gorm.DB, schema string, retentionDays int, log zerolog.Logger) *UsagePartitionJob {
	return &UsagePartitionJob{
		db:            db,
		schema:        schema,
		retentionDays: retentionDays,
		interval:      24 * time.Hour,
		log:           log.With().Str("component", "usage-partition-job").Logger(),
		stop:          make(chan struct{}),
	}
}

func (j *UsagePartitionJob) Start() {
	go j.run()
	j.log.Info().
		Dur("interval", j.interval).
		Int("retention_days", j.retentionDays).
		Msg("usage partition job started")
}

func (j *UsagePartitionJob) Stop() {
	close(j.stop)
	j.log.Info().Msg("usage partition job stopped")
}

func (j *UsagePartitionJob) run() {
	j.sweep()

	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			j.sweep()
		case <-j.stop:
			return
		}
	}
}

const partitionAdvisoryLock int64 = 7101071

func (j *UsagePartitionJob) sweep() {
	if j.db == nil {
		return
	}

	j.pruneClientTelemetry()

	if ok := j.withLock(2*time.Minute, func(ctx context.Context) {
		if !j.isPartitioned(ctx) {
			j.log.Debug().Msg("token_usage is not partitioned; partition maintenance idle")
			return
		}
		j.ensureUpcoming(ctx)
	}); !ok {
		return
	}

	j.reportBlockedRetention()
}

func (j *UsagePartitionJob) withLock(budget time.Duration, fn func(context.Context)) bool {
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()

	acquired := false
	err := j.db.WithContext(ctx).Connection(func(tx *gorm.DB) error {
		if err := tx.Raw(`SELECT pg_try_advisory_lock(?)`, partitionAdvisoryLock).
			Scan(&acquired).Error; err != nil {
			return err
		}
		if !acquired {
			return nil
		}
		defer func() {
			if err := tx.Exec(`SELECT pg_advisory_unlock(?)`, partitionAdvisoryLock).Error; err != nil {
				j.log.Warn().Err(err).Msg("usage partition advisory unlock failed")
			}
		}()

		fn(ctx)
		return nil
	})
	if err != nil {
		j.log.Warn().Err(err).Msg("usage partition advisory lock failed")
		return false
	}
	if !acquired {
		j.log.Debug().Msg("another replica holds the usage partition lock; skipping this sweep")
		return false
	}
	return true
}

func (j *UsagePartitionJob) isPartitioned(ctx context.Context) bool {
	var partitioned bool
	err := j.db.WithContext(ctx).Raw(
		`SELECT EXISTS (
		   SELECT 1
		     FROM pg_partitioned_table pt
		     JOIN pg_class c ON c.oid = pt.partrelid
		     JOIN pg_namespace n ON n.oid = c.relnamespace
		    WHERE n.nspname = ? AND c.relname = 'token_usage')`, j.schema).
		Scan(&partitioned).Error
	if err != nil {
		j.log.Warn().Err(err).Msg("usage partition state probe failed")
		return false
	}
	return partitioned
}

func (j *UsagePartitionJob) ensureUpcoming(ctx context.Context) {
	for _, month := range usageretention.UpcomingMonths(time.Now(), 1) {
		if err := j.db.WithContext(ctx).Exec(`SELECT "`+j.schema+`".ensure_usage_partition(?)`, month).Error; err != nil {
			j.log.Warn().Err(err).Msg("usage partition creation deferred; facts remain queryable in DEFAULT; populated DEFAULT requires operator relocation")
		}
	}
}

func (j *UsagePartitionJob) reportBlockedRetention() {
	if j.retentionDays > 0 {
		j.log.Warn().Int("retention_days", j.retentionDays).Msg("usage_retention_blocked: raw evidence retained; archival is required before deletion")
	}
}

func (j *UsagePartitionJob) pruneClientTelemetry() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for ctx.Err() == nil {
		result := j.db.WithContext(ctx).Exec(`DELETE FROM client_telemetry_events WHERE id IN
   (SELECT id FROM client_telemetry_events WHERE occurred_at < NOW() - INTERVAL '93 days'
    ORDER BY occurred_at LIMIT 10000 FOR UPDATE SKIP LOCKED)`)
		if result.Error != nil {
			j.log.Warn().Err(result.Error).Msg("client telemetry retention failed")
			return
		}
		if result.RowsAffected < 10000 {
			break
		}
	}
	if err := j.db.WithContext(ctx).Exec(`DELETE FROM client_sessions WHERE last_seen_at < NOW() - INTERVAL '93 days'`).Error; err != nil {
		j.log.Warn().Err(err).Msg("client session retention failed")
	}
}
