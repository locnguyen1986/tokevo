package infrastructure

import (
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/orgdomain"
	"tokevo/core/internal/infra/auth"
	"tokevo/core/internal/infra/database/repository/people/organizationrepo"
	"tokevo/core/internal/infra/jobs"
)

func ProvideOrgDomainService(cfg *config.Config, repo *organizationrepo.PostgresRepository, sso *auth.SSOClient) *orgdomain.Service {
	server, grace := "", orgdomain.DefaultFailureGrace
	if cfg != nil {
		server, grace = cfg.OrgDomainDNSServer, cfg.OrgDomainRecheckGrace
	}
	svc := orgdomain.NewService(repo, repo, orgdomain.NewResolver(server), grace)
	svc.SetDomainReleaser(sso)
	return svc
}

func ProvideSSOClient(cfg *config.Config) *auth.SSOClient {
	return auth.NewSSOClient(cfg)
}

func ProvideOrgDomainRecheckJob(svc *orgdomain.Service, cfg *config.Config, log zerolog.Logger) *jobs.OrgDomainRecheckJob {
	interval, batch := time.Duration(0), 0
	if cfg != nil {
		interval, batch = cfg.OrgDomainRecheckInterval, cfg.OrgDomainRecheckBatchSize
	}
	return jobs.NewOrgDomainRecheckJob(svc, interval, batch, log)
}
