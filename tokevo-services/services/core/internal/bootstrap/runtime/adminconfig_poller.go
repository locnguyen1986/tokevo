package runtime

import (
	"context"
	"errors"
	"time"

	"tokevo/core/internal/domain/platform/adminconfig"
	"tokevo/core/internal/infra/logger"
)

const adminConfigPollInterval = 30 * time.Second

type snapshotRebuilder interface {
	Fingerprint(ctx context.Context) (string, error)
	RebuildSnapshot(ctx context.Context) error
}

func startAdminConfigPoller(ctx context.Context, svc snapshotRebuilder) {
	if svc == nil {
		return
	}
	go func() {
		log := logger.GetLogger()
		last, err := svc.Fingerprint(ctx)
		if err != nil {
			log.Warn().Err(err).Msg("platform settings poller: initial fingerprint failed; will retry")
		}
		ticker := time.NewTicker(adminConfigPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				last = adminConfigPollTick(ctx, svc, last)
			}
		}
	}()
}

func adminConfigPollTick(ctx context.Context, svc snapshotRebuilder, last string) string {
	log := logger.GetLogger()
	fp, err := svc.Fingerprint(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("platform settings poller: fingerprint failed")
		return last
	}
	if fp == last {
		return last
	}
	if err := svc.RebuildSnapshot(ctx); err != nil {
		if errors.Is(err, adminconfig.ErrSnapshotNotPublished) {
			log.Warn().Err(err).Msg("platform settings poller: snapshot not published; will retry")
			return last
		}
		log.Warn().Err(err).Msg("platform settings poller: snapshot rebuilt with rejected overrides")
		return fp
	}
	log.Info().Msg("platform settings poller: runtime snapshot refreshed")
	return fp
}
