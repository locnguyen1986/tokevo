package infrastructure

import (
	"github.com/rs/zerolog"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/content/guardrail"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/infra/database/repository/content/guardrailrepo"
)

func ProvideGuardrailService(cfg *config.Config, repo *guardrailrepo.Repository, orgs *organization.Service,
	log zerolog.Logger) *guardrail.Service {
	var secret []byte
	if cfg != nil && cfg.GuardrailsCloakSecret != "" {
		secret = []byte(cfg.GuardrailsCloakSecret)
	}
	if cfg != nil {
		guardrail.SetAPIKeyPrefix(cfg.APIKeyPrefix)
	}
	return guardrail.NewService(repo, orgs, secret, log)
}
