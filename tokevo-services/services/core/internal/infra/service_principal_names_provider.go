package infrastructure

import (
	"github.com/rs/zerolog"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/user"
	"tokevo/core/internal/infra/auth"
	"tokevo/core/internal/infra/jobs"
)

func ProvideServicePrincipalNamesJob(service *user.Service, client *auth.RBACAdminClient, cfg *config.Config, log zerolog.Logger) *jobs.ServicePrincipalNamesJob {
	if cfg.AuthServiceURL == "" || cfg.AuthServiceToken == "" {
		return nil
	}
	return jobs.NewServicePrincipalNamesJob(service, client, log)
}
