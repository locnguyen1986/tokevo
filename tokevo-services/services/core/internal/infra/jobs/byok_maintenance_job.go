package jobs

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/routing/orgcredential"
)

type BYOKMaintenanceJob struct {
	service     *orgcredential.Service
	interval    time.Duration
	verifyEvery time.Duration
	batch       int
	lastVerify  time.Time
	log         zerolog.Logger
	stop        chan struct{}
}

func NewBYOKMaintenanceJob(service *orgcredential.Service, log zerolog.Logger) *BYOKMaintenanceJob {
	return &BYOKMaintenanceJob{
		service:     service,
		interval:    time.Hour,
		verifyEvery: 24 * time.Hour,
		batch:       200,
		lastVerify:  time.Now(),
		log:         log.With().Str("component", "byok-maintenance-job").Logger(),
		stop:        make(chan struct{}),
	}
}

func (j *BYOKMaintenanceJob) Start() {
	if j.service == nil {
		return
	}
	go j.run()
	j.log.Info().Dur("interval", j.interval).Dur("verify_every", j.verifyEvery).Msg("byok maintenance job started")
}

func (j *BYOKMaintenanceJob) Stop() {
	select {
	case <-j.stop:
	default:
		close(j.stop)
	}
}

func (j *BYOKMaintenanceJob) run() {
	j.rekey()
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			j.rekey()
			if time.Since(j.lastVerify) >= j.verifyEvery {
				j.reverify()
				j.lastVerify = time.Now()
			}
		case <-j.stop:
			return
		}
	}
}

func (j *BYOKMaintenanceJob) rekey() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		n, err := j.service.Rekey(ctx, j.batch)
		cancel()
		if err != nil {
			j.log.Warn().Err(err).Msg("byok rekey sweep failed")
			return
		}
		if n > 0 {
			j.log.Info().Int("rewritten", n).Msg("organization keys re-encrypted under the current key")
		}
		if n < j.batch {
			return
		}
	}
}

func (j *BYOKMaintenanceJob) reverify() {
	var after int64
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		next, err := j.service.Reverify(ctx, after, 50)
		cancel()
		if err != nil {
			j.log.Warn().Err(err).Msg("byok daily key check failed")
			return
		}
		if next == 0 {
			return
		}
		after = next
	}
}
