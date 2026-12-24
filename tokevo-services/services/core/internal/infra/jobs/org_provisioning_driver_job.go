package jobs

import (
	"context"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/people/orgprovisioning"
)

type OrgProvisioningDriverJob struct {
	driver   *orgprovisioning.Driver
	enabled  bool
	interval time.Duration
	log      zerolog.Logger
	stop     chan struct{}
	stopOnce sync.Once
	wake     <-chan struct{}
	panics   atomic.Uint64
}

func NewOrgProvisioningDriverJob(driver *orgprovisioning.Driver, enabled bool, interval time.Duration, log zerolog.Logger) *OrgProvisioningDriverJob {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	return &OrgProvisioningDriverJob{
		driver:   driver,
		enabled:  enabled,
		interval: interval,
		log:      log.With().Str("component", "org-provisioning-driver-job").Logger(),
		stop:     make(chan struct{}),
	}
}

func (j *OrgProvisioningDriverJob) WithWake(wake <-chan struct{}) *OrgProvisioningDriverJob {
	if j != nil {
		j.wake = wake
	}
	return j
}

func (j *OrgProvisioningDriverJob) Start() {
	if j == nil {
		return
	}
	if !j.enabled {
		j.log.Info().Msg("org provisioning driver disabled (ORG_PROVISIONING_ENABLED=false)")
		return
	}
	if !j.driver.Configured() {
		j.log.Error().Msg("org provisioning driver enabled but not configured; check AUTH_SERVICE_URL and TOKEVO_AUTH_SERVICE_TOKEN")
		return
	}
	go j.run()
	j.log.Info().Dur("interval", j.interval).Msg("org provisioning driver job started")
}

func (j *OrgProvisioningDriverJob) Stop() {
	if j == nil {
		return
	}
	j.stopOnce.Do(func() {
		close(j.stop)
		if j.enabled {
			j.log.Info().Msg("org provisioning driver job stopped")
		}
	})
}

func (j *OrgProvisioningDriverJob) run() {
	j.drive()

	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			j.drive()
		case <-j.wake:
			j.drive()
		case <-j.stop:
			return
		}
	}
}

func (j *OrgProvisioningDriverJob) PanicCount() uint64 {
	if j == nil {
		return 0
	}
	return j.panics.Load()
}

func (j *OrgProvisioningDriverJob) recoverCycle() {
	r := recover()
	if r == nil {
		return
	}
	j.log.Error().
		Interface("panic", r).
		Uint64("panics_total", j.panics.Add(1)).
		Str("stack", string(debug.Stack())).
		Msg("PAGE: org provisioning cycle panicked; the cycle was abandoned and the loop continues")
}

func (j *OrgProvisioningDriverJob) drive() {
	defer j.recoverCycle()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	stats, err := j.driver.RunOnce(ctx)
	if err != nil {
		j.log.Warn().Err(err).
			Int("examined", stats.Examined).
			Int("advanced", stats.Advanced).
			Msg("org provisioning cycle ended early")
		return
	}
	if stats.Examined == 0 {
		return
	}
	j.log.Info().
		Int("examined", stats.Examined).
		Int("orgs_created", stats.OrgsCreated).
		Int("advanced", stats.Advanced).
		Int("failed", stats.Failed).
		Int("blocked", stats.Blocked).
		Int("conflicts", stats.Conflicts).
		Int("skipped", stats.Skipped).
		Int("permanent_drops", stats.PermanentDrops).
		Msg("org provisioning cycle complete")

	if stats.PermanentDrops > 0 {
		j.log.Error().Int("permanent_drops", stats.PermanentDrops).
			Msg("org provisioning intents permanently dropped — inspect the per-intent error logs")
	}
	if stats.Blocked > 0 {
		j.log.Error().Int("blocked", stats.Blocked).
			Msg("org provisioning intents blocked; their keys are revoked")
	}
}
