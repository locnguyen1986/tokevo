package usagereport

import (
	"context"
	"fmt"
	"time"

	"tokevo/core/internal/domain/platform/jobmetrics"
)

type Job struct {
	svc      *Service
	weekly   *WeeklyService
	spend    *SpendAlertService
	interval time.Duration
	periodic time.Duration
	stop     chan struct{}
	done     chan struct{}
}

func NewJob(svc *Service, interval, periodic time.Duration) *Job {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if periodic <= 0 {
		periodic = 5 * time.Minute
	}
	return &Job{svc: svc, interval: interval, periodic: periodic, stop: make(chan struct{}), done: make(chan struct{})}
}

func (j *Job) WithWeekly(weekly *WeeklyService) *Job {
	j.weekly = weekly
	return j
}

func (j *Job) WithSpendAlerts(spend *SpendAlertService) *Job {
	j.spend = spend
	return j
}

func (j *Job) Start() {
	go func() {
		defer close(j.done)
		t := time.NewTicker(j.interval)
		defer t.Stop()
		var last time.Time
		for {
			j.tick(&last)
			select {
			case <-t.C:
			case <-j.stop:
				return
			}
		}
	}()
}

func (j *Job) tick(last *time.Time) {
	start := time.Now()
	var failed error
	defer func() { jobmetrics.ObserveRun(jobmetrics.UsageReport, start, failed) }()
	ctx := context.Background()
	if time.Since(*last) >= j.periodic {
		*last = time.Now()
		j.guard("schedule", &failed, func() error {
			n, err := j.svc.ScheduleOnce(ctx)
			if err != nil {
				j.svc.log.Warn().Err(err).Msg("scheduling monthly usage reports failed")
			} else if n > 0 {
				j.svc.log.Info().Int("queued", n).Msg("monthly usage reports queued")
			}
			return err
		})
		j.guard("notify", &failed, func() error {
			_, err := j.svc.NotifyOnce(ctx)
			if err != nil {
				j.svc.log.Warn().Err(err).Msg("usage report emails failed")
			}
			return err
		})
		if j.weekly != nil {
			j.guard("weekly", &failed, func() error {
				_, err := j.weekly.NotifyOnce(ctx)
				if err != nil {
					j.svc.log.Warn().Err(err).Msg("weekly summary emails failed")
				}
				return err
			})
		}
		if j.spend != nil {
			j.guard("spend alert", &failed, func() error {
				_, err := j.spend.NotifyOnce(ctx)
				if err != nil {
					j.svc.log.Warn().Err(err).Msg("spend alert emails failed")
				}
				return err
			})
		}
	}
	j.guard("generate", &failed, func() error {
		for j.svc.RunOnce(ctx) {
		}
		return nil
	})
}

func (j *Job) guard(phase string, failed *error, fn func() error) {
	defer func() {
		if p := recover(); p != nil {
			j.svc.log.Error().Str("phase", phase).Interface("panic", p).Msg("usage report job pass panicked")
			*failed = fmt.Errorf("usage report job %s phase panicked", phase)
		}
	}()
	if err := fn(); err != nil {
		*failed = err
	}
}

func (j *Job) Stop() {
	select {
	case <-j.done:
		return
	default:
	}
	close(j.stop)
	<-j.done
}
