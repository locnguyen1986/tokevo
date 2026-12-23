package jobs

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/people/authsync"
)

const stallLogInterval = time.Minute

type AuthSyncDispatcherJob struct {
	dispatcher *authsync.Dispatcher
	interval   time.Duration
	log        zerolog.Logger
	stop       chan struct{}
	wake       <-chan struct{}

	stalledID       uint
	stalledLoggedAt time.Time
}

func NewAuthSyncDispatcherJob(dispatcher *authsync.Dispatcher, interval time.Duration, log zerolog.Logger) *AuthSyncDispatcherJob {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	return &AuthSyncDispatcherJob{
		dispatcher: dispatcher,
		interval:   interval,
		log:        log.With().Str("component", "auth-sync-dispatcher-job").Logger(),
		stop:       make(chan struct{}),
	}
}

func (j *AuthSyncDispatcherJob) WithWake(wake <-chan struct{}) *AuthSyncDispatcherJob {
	if j != nil {
		j.wake = wake
	}
	return j
}

func (j *AuthSyncDispatcherJob) Start() {
	go j.run()
	j.log.Info().Dur("interval", j.interval).Msg("auth sync dispatcher job started")
}

func (j *AuthSyncDispatcherJob) Stop() {
	close(j.stop)
	j.log.Info().Msg("auth sync dispatcher job stopped")
}

func (j *AuthSyncDispatcherJob) run() {
	j.dispatch()

	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			j.dispatch()
		case <-j.wake:
			j.dispatch()
		case <-j.stop:
			return
		}
	}
}

func (j *AuthSyncDispatcherJob) dispatch() {
	if j.dispatcher == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	result, err := j.dispatcher.DispatchPending(ctx)
	if err != nil {
		j.log.Warn().Err(err).Msg("auth sync dispatch cycle failed")
		return
	}
	authsync.ObserveDispatch(result)
	if !result.Ran {
		return
	}
	if result.Sent > 0 {
		j.log.Debug().Int("sent", result.Sent).Msg("auth sync events delivered")
	}
	if result.Rejected > 0 {
		j.log.Error().Int("rejected", result.Rejected).
			Msg("auth sync events permanently rejected — inspect auth_sync_outbox.last_error")
	}
	j.reportStall(result.Stalled)
}

func (j *AuthSyncDispatcherJob) reportStall(stalled *authsync.StalledEvent) {
	if stalled == nil {
		if j.stalledID != 0 {
			j.log.Info().Uint("event_id", j.stalledID).
				Msg("auth sync queue recovered — events are draining again")
			j.stalledID, j.stalledLoggedAt = 0, time.Time{}
		}
		return
	}
	now := time.Now()
	if stalled.ID == j.stalledID && now.Sub(j.stalledLoggedAt) < stallLogInterval {
		return
	}
	j.stalledID, j.stalledLoggedAt = stalled.ID, now
	j.log.Warn().
		Uint("event_id", stalled.ID).
		Str("kind", string(stalled.Kind)).
		Int("attempts", stalled.Attempts).
		Str("age", stalled.Age.Round(time.Second).String()).
		Str("last_error", stalled.Err).
		Msg("auth sync queue stalled — this event and every event behind it are undelivered")
}
