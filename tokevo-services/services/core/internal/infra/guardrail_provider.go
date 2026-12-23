package infrastructure

import (
	"github.com/rs/zerolog"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/content/guardrail"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/infra/database/repository/content/guardrailrepo"
)

// ProvideGuardrailService wires guardrails (domain/content/guardrail).
// The feature switch resolves through the organization service; cloak keys
// derive from TOKEVO_GUARDRAILS_CLOAK_SECRET (empty: cloak rules mask).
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
