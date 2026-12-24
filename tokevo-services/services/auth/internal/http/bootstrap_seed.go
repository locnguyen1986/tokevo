package httpapi

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/application"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

func startExpirySweeper(parent context.Context, store *authpostgres.Store) {
	if store == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-parent.Done():
				return
			case <-ticker.C:
			}
			ctx, cancel := context.WithTimeout(parent, 30*time.Second)
			swept, skipped, err := store.SweepExpiredGrants(ctx)
			cancel()
			if err != nil {
				log.Warn().Err(err).Msg("rbac expiry sweep failed")
				continue
			}
			if swept > 0 {
				log.Info().Int64("rows", swept).Msg("rbac expiry sweep removed expired grants")
			}
			if skipped > 0 {
				log.Warn().Int64("rows", skipped).
					Msg("rbac expiry sweep kept expired last-owner assignments — transfer ownership to release them")
			}
		}
	}()
}

func startProvisioningReaper(parent context.Context, svc *application.OrgProvisioningService) {
	if svc == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-parent.Done():
				return
			case <-ticker.C:
			}
			ctx, cancel := context.WithTimeout(parent, 30*time.Second)
			closed, err := svc.SweepExpired(ctx, time.Now().UTC())
			cancel()
			if err != nil {
				log.Warn().Err(err).Msg("org provisioning deadline sweep failed")
				continue
			}
			if len(closed) > 0 {
				log.Warn().Int("intents", len(closed)).
					Msg("org provisioning intents timed out; their api keys were revoked")
			}
		}
	}()
}

func seedPlatformOwners(ctx context.Context, store *authpostgres.Store, emails []string) {
	if store == nil || len(emails) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, email := range emails {
		granted, err := store.EnsurePlatformOwnerByEmail(ctx, email)
		if err != nil {
			log.Warn().Err(err).Str("email", email).
				Msg("system_admin_email seed: platform-owner grant failed")
			continue
		}
		if granted > 0 {
			log.Info().Str("email", email).Int("users_granted", granted).
				Msg("system_admin_email seed: granted platform/owner")
		}
	}
}
