package jobs

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/routing/claudepool"
)

type ClaudePoolRekeyJob struct {
	service  *claudepool.Service
	enabled  bool
	interval time.Duration
	batch    int
	log      zerolog.Logger
	stop     chan struct{}
}

func NewClaudePoolRekeyJob(service *claudepool.Service, enabled bool, log zerolog.Logger) *ClaudePoolRekeyJob {
	return &ClaudePoolRekeyJob{
		service:  service,
		enabled:  enabled,
		interval: time.Hour,
		batch:    200,
		log:      log.With().Str("component", "claude-pool-rekey-job").Logger(),
		stop:     make(chan struct{}),
	}
}

func (j *ClaudePoolRekeyJob) Start() {
	if !j.enabled || j.service == nil {
		j.log.Debug().Msg("claude pool rekey job inert (pool disabled)")
		return
	}
	go j.run()
	j.log.Info().Dur("interval", j.interval).Int("batch", j.batch).Msg("claude pool rekey job started")
}

func (j *ClaudePoolRekeyJob) Stop() {
	select {
	case <-j.stop:
	default:
		close(j.stop)
	}
	j.log.Info().Msg("claude pool rekey job stopped")
}

func (j *ClaudePoolRekeyJob) run() {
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

func (j *ClaudePoolRekeyJob) sweep() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		n, err := j.service.Rekey(ctx, j.batch)
		cancel()
		if err != nil {
			j.log.Warn().Err(err).Msg("claude pool rekey sweep failed")
			return
		}
		if n > 0 {
			j.log.Info().Int("rewritten", n).Msg("claude pool credentials re-encrypted under the current key")
		}
		if n < j.batch {
			return
		}
	}
}
