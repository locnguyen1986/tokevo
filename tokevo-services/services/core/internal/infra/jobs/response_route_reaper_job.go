package jobs

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/routing/responseroute"
)

type ResponseRouteReaperJob struct {
	routes    responseroute.Repository
	interval  time.Duration
	retention time.Duration
	log       zerolog.Logger
	stop      chan struct{}
	cancel    context.CancelFunc
	done      chan struct{}
}

const maxRetentionDays = 3650

func NewResponseRouteReaperJob(routes responseroute.Repository, retentionDays int, log zerolog.Logger) *ResponseRouteReaperJob {
	if retentionDays <= 0 {
		retentionDays = 30
	}
	if retentionDays > maxRetentionDays {
		retentionDays = maxRetentionDays
	}
	return &ResponseRouteReaperJob{
		routes:    routes,
		interval:  24 * time.Hour,
		retention: time.Duration(retentionDays) * 24 * time.Hour,
		log:       log.With().Str("component", "response-route-reaper-job").Logger(),
		stop:      make(chan struct{}),
	}
}

func (j *ResponseRouteReaperJob) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	j.done = make(chan struct{})
	go j.run(ctx)
	j.log.Info().Dur("interval", j.interval).Dur("retention", j.retention).Msg("response route reaper job started")
}

func (j *ResponseRouteReaperJob) Stop() {
	close(j.stop)
	if j.cancel != nil {
		j.cancel()
	}
	if j.done != nil {
		<-j.done
	}
	j.log.Info().Msg("response route reaper job stopped")
}

func (j *ResponseRouteReaperJob) run(ctx context.Context) {
	defer close(j.done)
	j.reap(ctx)
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			j.reap(ctx)
		case <-j.stop:
			return
		}
	}
}

func (j *ResponseRouteReaperJob) reap(parent context.Context) {
	if j.routes == nil {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	removed, err := j.routes.Prune(ctx, time.Now().Add(-j.retention))
	if err != nil {
		if parent.Err() == nil {
			j.log.Warn().Err(err).Msg("response route reaper sweep failed")
		}
		return
	}
	if removed > 0 {
		j.log.Info().Int64("rows", removed).Msg("pruned expired response routes")
	}
}
